package questions

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/storage"
)

var ErrNotFound = errors.New("没有找到对应记录")
var ErrCapacity = errors.New("可用题池已满")

type Service struct{ Store *storage.Store }

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const bookColumns = `b.id,b.grade,b.subject_id,b.semester,b.edition,b.provider_edition_id,b.verified,b.revision,
 (SELECT count(*) FROM lessons l WHERE l.textbook_id=b.id AND l.is_course=1),
 (SELECT count(DISTINCT q.id) FROM questions q JOIN question_lessons ql ON ql.question_id=q.id JOIN lessons l ON l.id=ql.lesson_id WHERE l.textbook_id=b.id AND q.status='published' AND ql.verified=1 AND l.verified=1 AND l.is_course=1 AND b.verified=1),
 (SELECT count(DISTINCT q.id) FROM questions q JOIN question_lessons ql ON ql.question_id=q.id JOIN lessons l ON l.id=ql.lesson_id WHERE l.textbook_id=b.id AND q.active=1 AND q.status IN ('draft','published'))+
 (SELECT count(DISTINCT r.source_id) FROM source_reservations r JOIN lessons l ON l.id=r.lesson_id WHERE l.textbook_id=b.id)`

const lessonColumns = `l.id,l.textbook_id,l.provider_chapter_id,l.provider_parent_id,l.name,l.position,l.is_course,l.verified,
 (SELECT count(DISTINCT q.id) FROM questions q JOIN question_lessons ql ON ql.question_id=q.id JOIN textbooks b ON b.id=l.textbook_id WHERE ql.lesson_id=l.id AND q.status='published' AND ql.verified=1 AND l.verified=1 AND l.is_course=1 AND b.verified=1),
 (SELECT count(DISTINCT q.id) FROM questions q JOIN question_lessons ql ON ql.question_id=q.id WHERE ql.lesson_id=l.id AND q.active=1 AND q.status IN ('draft','published'))+
 (SELECT count(*) FROM source_reservations r WHERE r.lesson_id=l.id)`

func listBooks(ctx context.Context, db reader) ([]model.Book, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+bookColumns+" FROM textbooks b ORDER BY b.grade,b.subject_id,b.semester DESC,b.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []model.Book{}
	for rows.Next() {
		var book model.Book
		if err := rows.Scan(&book.ID, &book.Grade, &book.SubjectID, &book.Semester, &book.Edition, &book.ProviderEditionID, &book.Verified, &book.Revision, &book.LessonCount, &book.PublishedCount, &book.OccupiedCount); err != nil {
			return nil, err
		}
		result = append(result, book)
	}
	return result, rows.Err()
}

func listLessons(ctx context.Context, db reader, bookID int64) ([]model.Lesson, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+lessonColumns+" FROM lessons l WHERE (?=0 OR l.textbook_id=?) ORDER BY l.textbook_id,l.position,l.id", bookID, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []model.Lesson{}
	for rows.Next() {
		var lesson model.Lesson
		if err := rows.Scan(&lesson.ID, &lesson.BookID, &lesson.ProviderChapterID, &lesson.ProviderParentID, &lesson.Name, &lesson.Position, &lesson.IsCourse, &lesson.Verified, &lesson.PublishedCount, &lesson.OccupiedCount); err != nil {
			return nil, err
		}
		result = append(result, lesson)
	}
	return result, rows.Err()
}

func (s *Service) Books(ctx context.Context) ([]model.Book, error) { return listBooks(ctx, s.Store.DB) }
func (s *Service) Lessons(ctx context.Context, bookID int64) ([]model.Lesson, error) {
	return listLessons(ctx, s.Store.DB, bookID)
}

func readQuota(ctx context.Context, db reader) (model.Quota, error) {
	var quota model.Quota
	err := db.QueryRowContext(ctx, "SELECT baseline,lesson_cap,book_cap FROM curriculum_quota WHERE id=1").Scan(&quota.Baseline, &quota.LessonCap, &quota.BookCap)
	return quota, err
}

func (s *Service) Quota(ctx context.Context) (model.Quota, error) { return readQuota(ctx, s.Store.DB) }

func (s *Service) SaveQuota(ctx context.Context, quota model.Quota) error {
	if quota.Baseline < 2 || quota.LessonCap < quota.Baseline || quota.BookCap < quota.LessonCap || quota.BookCap > 100000 {
		return errors.New("基础覆盖至少 2 道，课上限不能低于基础，册上限不能低于课上限且不能超过 100000")
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	books, err := listBooks(ctx, tx)
	if err != nil {
		return err
	}
	lessons, err := listLessons(ctx, tx, 0)
	if err != nil {
		return err
	}
	for _, book := range books {
		if book.OccupiedCount > quota.BookCap || (book.Verified && book.LessonCount*quota.Baseline > quota.BookCap) {
			return errors.New("册容量低于已有占位或该册的基础覆盖需求")
		}
	}
	for _, lesson := range lessons {
		if lesson.OccupiedCount > quota.LessonCap {
			return errors.New("课容量低于已有占位")
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE curriculum_quota SET baseline=?,lesson_cap=?,book_cap=? WHERE id=1", quota.Baseline, quota.LessonCap, quota.BookCap); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) SaveBook(ctx context.Context, book model.Book) (int64, error) {
	book.Edition = strings.TrimSpace(book.Edition)
	if book.Grade < 2 || book.Grade > 6 || book.SubjectID <= 0 || (book.Semester != "upper" && book.Semester != "lower") || book.Edition == "" || len(book.Edition) > 200 {
		return 0, errors.New("请填写二至六年级、科目、上下册和教材版本")
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if book.ID == 0 {
		result, err := tx.ExecContext(ctx, "INSERT INTO textbooks(grade,subject_id,semester,edition,provider_edition_id,verified) VALUES(?,?,?,?,?,?)", book.Grade, book.SubjectID, book.Semester, book.Edition, book.ProviderEditionID, book.Verified)
		if err != nil {
			return 0, errors.New("该教材分册已存在，或无法保存")
		}
		book.ID, err = result.LastInsertId()
		if err != nil {
			return 0, err
		}
	} else {
		var grade, subject int
		var semester string
		if err := tx.QueryRowContext(ctx, "SELECT grade,subject_id,semester FROM textbooks WHERE id=?", book.ID).Scan(&grade, &subject, &semester); err != nil {
			return 0, ErrNotFound
		}
		if grade != book.Grade || subject != book.SubjectID || semester != book.Semester {
			return 0, errors.New("已有分册的年级、科目和上下册不能直接改写；请建立正确分册后重新关联")
		}
		if !book.Verified {
			books, err := listBooks(ctx, tx)
			if err != nil {
				return 0, err
			}
			for _, existing := range books {
				if existing.ID == book.ID && existing.OccupiedCount > 0 {
					return 0, errors.New("请先将该册已有题目和来源占位移回储备，再取消教材核准")
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE textbooks SET edition=?,provider_edition_id=?,verified=?,revision=revision+1 WHERE id=?", book.Edition, book.ProviderEditionID, book.Verified, book.ID); err != nil {
			return 0, err
		}
	}
	quota, err := readQuota(ctx, tx)
	if err != nil {
		return 0, err
	}
	var courseCount int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM lessons WHERE textbook_id=? AND is_course=1", book.ID).Scan(&courseCount); err != nil {
		return 0, err
	}
	if book.Verified && courseCount*quota.Baseline > quota.BookCap {
		return 0, errors.New("该目录课程过多，基础覆盖量超过册容量，请核对课程层级或容量")
	}
	return book.ID, tx.Commit()
}

func (s *Service) SaveLesson(ctx context.Context, lesson model.Lesson) (int64, error) {
	lesson.Name = strings.TrimSpace(lesson.Name)
	if lesson.BookID <= 0 || lesson.Name == "" || len(lesson.Name) > 500 || lesson.Position <= 0 {
		return 0, errors.New("课次名称、所属教材和正数顺序不能为空")
	}
	if lesson.Verified && !lesson.IsCourse {
		return 0, errors.New("请先确认这是需要覆盖的真实课程，再核准课次")
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var bookVerified bool
	if err := tx.QueryRowContext(ctx, "SELECT verified FROM textbooks WHERE id=?", lesson.BookID).Scan(&bookVerified); err != nil {
		return 0, ErrNotFound
	}
	if lesson.IsCourse && lesson.Verified {
		var duplicates int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM lessons WHERE textbook_id=? AND is_course=1 AND verified=1 AND position=? AND id<>?", lesson.BookID, lesson.Position, lesson.ID).Scan(&duplicates); err != nil {
			return 0, err
		}
		if duplicates > 0 {
			return 0, errors.New("同一册已核准课程的目录顺序不能重复")
		}
	}
	if lesson.ID > 0 && (!lesson.IsCourse || !lesson.Verified) {
		lessons, err := listLessons(ctx, tx, lesson.BookID)
		if err != nil {
			return 0, err
		}
		for _, existing := range lessons {
			if existing.ID == lesson.ID && existing.OccupiedCount > 0 {
				return 0, errors.New("请先将该课已有题目和来源占位移回储备，再取消课程核准")
			}
		}
	}
	if lesson.ID == 0 {
		result, err := tx.ExecContext(ctx, "INSERT INTO lessons(textbook_id,provider_chapter_id,provider_parent_id,name,position,is_course,verified) VALUES(?,?,?,?,?,?,?)", lesson.BookID, lesson.ProviderChapterID, lesson.ProviderParentID, lesson.Name, lesson.Position, lesson.IsCourse, lesson.Verified)
		if err != nil {
			return 0, err
		}
		lesson.ID, err = result.LastInsertId()
		if err != nil {
			return 0, err
		}
	} else {
		result, err := tx.ExecContext(ctx, "UPDATE lessons SET name=?,position=?,is_course=?,verified=?,provider_chapter_id=? WHERE id=? AND textbook_id=?", lesson.Name, lesson.Position, lesson.IsCourse, lesson.Verified, lesson.ProviderChapterID, lesson.ID, lesson.BookID)
		if err != nil {
			return 0, err
		}
		changed, _ := result.RowsAffected()
		if changed == 0 {
			return 0, ErrNotFound
		}
	}
	quota, err := readQuota(ctx, tx)
	if err != nil {
		return 0, err
	}
	var courses int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM lessons WHERE textbook_id=? AND is_course=1", lesson.BookID).Scan(&courses); err != nil {
		return 0, err
	}
	if bookVerified && courses*quota.Baseline > quota.BookCap {
		return 0, errors.New("实际课程基础覆盖需求超过册容量")
	}
	if _, err := tx.ExecContext(ctx, "UPDATE textbooks SET revision=revision+1 WHERE id=?", lesson.BookID); err != nil {
		return 0, err
	}
	return lesson.ID, tx.Commit()
}

func (s *Service) Stats(ctx context.Context) (model.Stats, error) {
	var stats model.Stats
	if err := s.Store.DB.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM source_questions), (SELECT count(*) FROM source_identities),
 (SELECT count(*) FROM questions),
 (SELECT count(*) FROM questions q WHERE q.status='published' AND EXISTS(SELECT 1 FROM question_lessons ql JOIN lessons l ON l.id=ql.lesson_id JOIN textbooks b ON b.id=l.textbook_id WHERE ql.question_id=q.id AND ql.verified=1 AND l.verified=1 AND l.is_course=1 AND b.verified=1)),
 (SELECT count(*) FROM questions WHERE active=1 AND status IN ('draft','published')),
 (SELECT count(*) FROM source_questions s WHERE NOT EXISTS(SELECT 1 FROM source_reservations r WHERE r.source_id=s.id) AND NOT EXISTS(SELECT 1 FROM questions q WHERE q.source_id=s.id AND q.active=1 AND q.status IN ('draft','published'))),
 (SELECT count(*) FROM textbooks), (SELECT count(*) FROM lessons l JOIN textbooks b ON b.id=l.textbook_id WHERE l.is_course=1 AND b.verified=1)`).Scan(&stats.Sources, &stats.SourceIDs, &stats.Questions, &stats.Published, &stats.Active, &stats.Reserve, &stats.Books, &stats.Courses); err != nil {
		return stats, err
	}
	lessons, err := s.Lessons(ctx, 0)
	if err != nil {
		return stats, err
	}
	quota, err := s.Quota(ctx)
	if err != nil {
		return stats, err
	}
	for _, lesson := range lessons {
		if lesson.IsCourse && lesson.Verified && lesson.PublishedCount >= quota.Baseline {
			stats.Covered++
		}
	}
	return stats, nil
}
