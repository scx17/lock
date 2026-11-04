package questions

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"quizlock.local/server/internal/importer"
	"quizlock.local/server/internal/model"
)

const sourceColumns = `s.id,s.primary_provider_id,s.subject_id,s.grade,s.semester,s.source_type,s.prompt,s.options_json,s.answer_text,s.reference_text,s.fingerprint,s.structure_status,s.review_reasons_json,s.created_at,s.raw_json,(SELECT count(*) FROM source_identities i WHERE i.source_id=s.id),EXISTS(SELECT 1 FROM source_reservations r WHERE r.source_id=s.id)`
const questionColumns = `id,source_id,subject_id,kind,prompt,options_json,answer_json,status,active,reviewed,fingerprint,updated_at`

type scanner interface{ Scan(...any) error }

type Conflict struct {
	ProviderID int64
	Reason     string
	Reference  string
	CreatedAt  string
}

func (s *Service) Conflicts(ctx context.Context, sourceID int64) ([]Conflict, error) {
	rows, err := s.Store.DB.QueryContext(ctx, "SELECT provider_id,reason,raw_json,created_at FROM source_conflicts WHERE source_id=? ORDER BY id DESC LIMIT 30", sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Conflict{}
	for rows.Next() {
		var item Conflict
		var raw string
		if err := rows.Scan(&item.ProviderID, &item.Reason, &raw, &item.CreatedAt); err != nil {
			return nil, err
		}
		var incoming importer.RawQuestion
		if err := json.Unmarshal([]byte(raw), &incoming); err != nil {
			return nil, err
		}
		item.Reference = importer.PlainHTML(incoming.AnswerHTML)
		if item.Reference == "" {
			item.Reference = importer.PlainHTML(incoming.Answer)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func scanSource(row scanner) (model.Source, error) {
	var source model.Source
	var options, reasons, raw string
	err := row.Scan(&source.ID, &source.ProviderID, &source.SubjectID, &source.Grade, &source.Semester, &source.Kind, &source.Prompt, &options, &source.AnswerText, &source.Reference, &source.Fingerprint, &source.Structure, &reasons, &source.CreatedAt, &raw, &source.IdentityCount, &source.Reserved)
	if err != nil {
		return source, err
	}
	if err := json.Unmarshal([]byte(options), &source.Options); err != nil {
		return source, err
	}
	if err := json.Unmarshal([]byte(reasons), &source.Reasons); err != nil {
		return source, err
	}
	source.Raw = json.RawMessage(raw)
	return source, nil
}

func (s *Service) Sources(ctx context.Context, subject, limit, offset int) ([]model.Source, int, error) {
	if limit < 1 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := s.Store.DB.QueryRowContext(ctx, "SELECT count(*) FROM source_questions WHERE (?=0 OR subject_id=?)", subject, subject).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.Store.DB.QueryContext(ctx, "SELECT "+sourceColumns+" FROM source_questions s WHERE (?=0 OR s.subject_id=?) ORDER BY s.id LIMIT ? OFFSET ?", subject, subject, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	result := []model.Source{}
	for rows.Next() {
		source, err := scanSource(rows)
		if err != nil {
			return nil, 0, err
		}
		result = append(result, source)
	}
	return result, total, rows.Err()
}

func (s *Service) Source(ctx context.Context, id int64) (model.Source, error) {
	source, err := scanSource(s.Store.DB.QueryRowContext(ctx, "SELECT "+sourceColumns+" FROM source_questions s WHERE s.id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return source, err
}

func scanQuestion(row scanner) (model.Question, error) {
	var question model.Question
	var options, answer string
	if err := row.Scan(&question.ID, &question.SourceID, &question.SubjectID, &question.Kind, &question.Prompt, &options, &answer, &question.Status, &question.Active, &question.Reviewed, &question.Fingerprint, &question.UpdatedAt); err != nil {
		return question, err
	}
	if err := json.Unmarshal([]byte(options), &question.Options); err != nil {
		return question, err
	}
	return question, json.Unmarshal([]byte(answer), &question.Answer)
}

func (s *Service) Question(ctx context.Context, id string) (model.Question, error) {
	question, err := scanQuestion(s.Store.DB.QueryRowContext(ctx, "SELECT "+questionColumns+" FROM questions WHERE id=?", id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return question, err
	}
	rows, err := s.Store.DB.QueryContext(ctx, "SELECT lesson_id FROM question_lessons WHERE question_id=? ORDER BY lesson_id", id)
	if err != nil {
		return question, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return question, err
		}
		question.LessonIDs = append(question.LessonIDs, id)
	}
	return question, rows.Err()
}

func (s *Service) Questions(ctx context.Context, status string) ([]model.Question, error) {
	if status != "draft" && status != "published" && status != "withdrawn" {
		status = ""
	}
	rows, err := s.Store.DB.QueryContext(ctx, "SELECT "+questionColumns+" FROM questions WHERE (?='' OR status=?) ORDER BY updated_at DESC,id LIMIT 300", status, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []model.Question{}
	for rows.Next() {
		question, err := scanQuestion(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, question)
	}
	return result, rows.Err()
}

var optionID = regexp.MustCompile(`^[A-Z0-9]{1,4}$`)

func ValidateQuestion(question *model.Question) error {
	question.Prompt = strings.TrimSpace(question.Prompt)
	if question.SourceID <= 0 || question.SubjectID <= 0 || question.Prompt == "" || len(question.Prompt) > 32000 {
		return errors.New("请选择真实来源，题干不能为空且不能超过 32000 字节")
	}
	if question.Kind == "true_false" {
		question.Options = []model.Option{{ID: "T", Text: "正确"}, {ID: "F", Text: "错误"}}
	}
	switch question.Kind {
	case "single_choice", "multiple_choice", "true_false":
		if len(question.Options) < 2 || len(question.Options) > 12 {
			return errors.New("选择题需提供 2～12 个选项")
		}
		ids := map[string]bool{}
		texts := map[string]bool{}
		for _, option := range question.Options {
			value := strings.TrimSpace(option.Text)
			if !optionID.MatchString(option.ID) || ids[option.ID] || value == "" || texts[value] {
				return errors.New("选项 ID 或内容为空、重复或格式错误")
			}
			ids[option.ID], texts[value] = true, true
		}
		slices.Sort(question.Answer.ChoiceIDs)
		question.Answer.ChoiceIDs = slices.Compact(question.Answer.ChoiceIDs)
		if len(question.Answer.ChoiceIDs) == 0 || (question.Kind != "multiple_choice" && len(question.Answer.ChoiceIDs) != 1) {
			return errors.New("单选和判断需一个答案，多选需明确的答案集合")
		}
		for _, id := range question.Answer.ChoiceIDs {
			if !ids[id] {
				return errors.New("正确答案必须引用现有选项 ID")
			}
		}
		question.Answer.Blanks = nil
	case "short_text":
		question.Options = nil
		question.Answer.ChoiceIDs = nil
		if len(question.Answer.Blanks) == 0 || len(question.Answer.Blanks) > 20 {
			return errors.New("输入题需配置 1～20 空及每空可接受答案")
		}
		for _, accepted := range question.Answer.Blanks {
			if len(accepted) == 0 || len(accepted) > 20 {
				return errors.New("每空需配置 1～20 个明确可接受答案")
			}
			for _, answer := range accepted {
				value := strings.TrimSpace(answer)
				if value == "" || value == "略" || strings.Contains(value, "答案不唯一") || len(value) > 2000 {
					return errors.New("输入题答案必须明确，不能使用空值、略或答案不唯一")
				}
			}
		}
	default:
		return errors.New("不支持的规范题型")
	}
	return nil
}

func (s *Service) SaveQuestion(ctx context.Context, question model.Question, publish bool) (string, error) {
	if err := ValidateQuestion(&question); err != nil {
		return "", err
	}
	slices.Sort(question.LessonIDs)
	question.LessonIDs = slices.Compact(question.LessonIDs)
	if publish && (!question.Reviewed || len(question.LessonIDs) == 0) {
		return "", errors.New("发布前需明确审核答案并选择核准的课程")
	}
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var sourceSubject int
	if err := tx.QueryRowContext(ctx, "SELECT subject_id FROM source_questions WHERE id=?", question.SourceID).Scan(&sourceSubject); err != nil {
		return "", errors.New("未找到真实来源")
	}
	if sourceSubject != question.SubjectID {
		return "", errors.New("规范题与来源科目不一致")
	}
	if question.ID == "" {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return "", err
		}
		question.ID = "q_" + hex.EncodeToString(random[:])
	} else {
		var existing string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM questions WHERE id=?", question.ID).Scan(&existing); err != nil {
			return "", ErrNotFound
		}
	}
	fingerprint := importer.Fingerprint(question.SubjectID, question.Kind, question.Prompt, question.Options, nil, nil)
	var duplicateID string
	err = tx.QueryRowContext(ctx, "SELECT id FROM questions WHERE fingerprint=? AND id<>?", fingerprint, question.ID).Scan(&duplicateID)
	if err == nil {
		return "", fmt.Errorf("相同题目已存在：%s，请编辑已有小题", duplicateID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	// 同一来源拆成多个小题时，来源临时占位只释放一次，小题按实际数量申请容量。
	if _, err := tx.ExecContext(ctx, "DELETE FROM source_reservations WHERE source_id=?", question.SourceID); err != nil {
		return "", err
	}
	active := len(question.LessonIDs) > 0
	for _, lessonID := range question.LessonIDs {
		var subject int
		var bookVerified, lessonVerified, course bool
		if err := tx.QueryRowContext(ctx, "SELECT b.subject_id,b.verified,l.verified,l.is_course FROM lessons l JOIN textbooks b ON b.id=l.textbook_id WHERE l.id=?", lessonID).Scan(&subject, &bookVerified, &lessonVerified, &course); err != nil {
			return "", errors.New("选择的课次不存在")
		}
		if subject != question.SubjectID {
			return "", errors.New("题目与所选课程科目不一致")
		}
		if !bookVerified || !lessonVerified || !course {
			active = false
			if publish {
				return "", errors.New("所选教材或课程尚未核准")
			}
		}
	}
	if active {
		if err := checkCapacity(ctx, tx, question.ID, question.LessonIDs); err != nil {
			if publish || !errors.Is(err, ErrCapacity) {
				return "", err
			}
			active = false
		}
	}
	status := "draft"
	if publish {
		status = "published"
	}
	options, _ := json.Marshal(question.Options)
	answer, _ := json.Marshal(question.Answer)
	if _, err := tx.ExecContext(ctx, `INSERT INTO questions(id,source_id,subject_id,kind,prompt,options_json,answer_json,fingerprint,status,active,reviewed,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET source_id=excluded.source_id,subject_id=excluded.subject_id,kind=excluded.kind,prompt=excluded.prompt,options_json=excluded.options_json,answer_json=excluded.answer_json,fingerprint=excluded.fingerprint,status=excluded.status,active=excluded.active,reviewed=excluded.reviewed,updated_at=excluded.updated_at`, question.ID, question.SourceID, question.SubjectID, question.Kind, question.Prompt, string(options), string(answer), fingerprint, status, active, question.Reviewed, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM question_lessons WHERE question_id=?", question.ID); err != nil {
		return "", err
	}
	for _, lessonID := range question.LessonIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO question_lessons(question_id,lesson_id,verified) VALUES(?,?,?)", question.ID, lessonID, question.Reviewed); err != nil {
			return "", err
		}
	}
	return question.ID, tx.Commit()
}

func checkCapacity(ctx context.Context, tx *sql.Tx, questionID string, lessonIDs []int64) error {
	quota, err := readQuota(ctx, tx)
	if err != nil {
		return err
	}
	books := map[int64]bool{}
	for _, lessonID := range lessonIDs {
		var bookID int64
		if err := tx.QueryRowContext(ctx, "SELECT textbook_id FROM lessons WHERE id=?", lessonID).Scan(&bookID); err != nil {
			return err
		}
		books[bookID] = true
		var occupied int
		if err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(DISTINCT q.id) FROM questions q JOIN question_lessons ql ON ql.question_id=q.id WHERE ql.lesson_id=? AND q.active=1 AND q.status IN ('draft','published') AND q.id<>?)+
 (SELECT count(*) FROM source_reservations WHERE lesson_id=?)`, lessonID, questionID, lessonID).Scan(&occupied); err != nil {
			return err
		}
		if occupied >= quota.LessonCap {
			return fmt.Errorf("%w：课程名额不足，请保留为储备或先撤回已有题目", ErrCapacity)
		}
	}
	for bookID := range books {
		var occupied int
		if err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(DISTINCT q.id) FROM questions q JOIN question_lessons ql ON ql.question_id=q.id JOIN lessons l ON l.id=ql.lesson_id WHERE l.textbook_id=? AND q.active=1 AND q.status IN ('draft','published') AND q.id<>?)+
 (SELECT count(DISTINCT r.source_id) FROM source_reservations r JOIN lessons l ON l.id=r.lesson_id WHERE l.textbook_id=?)`, bookID, questionID, bookID).Scan(&occupied); err != nil {
			return err
		}
		if occupied >= quota.BookCap {
			return fmt.Errorf("%w：教材分册名额不足，请保留为储备或先撤回已有题目", ErrCapacity)
		}
	}
	return nil
}

func (s *Service) Withdraw(ctx context.Context, id string) error {
	result, err := s.Store.DB.ExecContext(ctx, "UPDATE questions SET status='withdrawn',active=0,updated_at=? WHERE id=?", time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Service) ReserveSource(ctx context.Context, sourceID, lessonID int64) (bool, error) {
	tx, err := s.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	reserved, err := ReserveInTransaction(ctx, tx, sourceID, lessonID)
	if err != nil {
		return false, err
	}
	return reserved, tx.Commit()
}

// ReserveInTransaction 只为已核准课次申请来源占位，不代表题目已审核或发布。
func ReserveInTransaction(ctx context.Context, tx *sql.Tx, sourceID, lessonID int64) (bool, error) {
	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM source_reservations WHERE source_id=?)+
 (SELECT count(*) FROM questions WHERE source_id=? AND active=1 AND status IN ('draft','published'))`, sourceID, sourceID).Scan(&existing); err != nil {
		return false, err
	}
	if existing > 0 {
		return false, nil
	}
	var sourceSubject, sourceGrade, bookSubject, bookGrade int
	var verified, course bool
	if err := tx.QueryRowContext(ctx, "SELECT subject_id,grade FROM source_questions WHERE id=?", sourceID).Scan(&sourceSubject, &sourceGrade); err != nil {
		return false, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT b.subject_id,b.grade,(b.verified=1 AND l.verified=1),l.is_course FROM lessons l JOIN textbooks b ON b.id=l.textbook_id WHERE l.id=?", lessonID).Scan(&bookSubject, &bookGrade, &verified, &course); err != nil {
		return false, err
	}
	if !verified || !course || sourceSubject != bookSubject || (sourceGrade != 0 && sourceGrade != bookGrade) {
		return false, nil
	}
	if err := checkCapacity(ctx, tx, "", []int64{lessonID}); err != nil {
		if errors.Is(err, ErrCapacity) {
			return false, nil
		}
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO source_reservations(source_id,lesson_id,created_at) VALUES(?,?,?)", sourceID, lessonID, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) ReleaseSource(ctx context.Context, sourceID int64) error {
	_, err := s.Store.DB.ExecContext(ctx, "DELETE FROM source_reservations WHERE source_id=?", sourceID)
	return err
}
