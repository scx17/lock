package offline

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/quiz"
)

type SettingsInput struct {
	UseLocal bool        `json:"useLocal"`
	Policy   quiz.Policy `json:"policy"`
}

type SettingsView struct {
	UseLocal bool           `json:"useLocal"`
	Policy   quiz.Policy    `json:"policy"`
	Books    []model.Book   `json:"books"`
	Lessons  []model.Lesson `json:"lessons"`
}

func currentChoices(ctx context.Context, db quiz.Reader) ([]model.Book, []model.Lesson, error) {
	rows, err := db.QueryContext(ctx, "SELECT json FROM cache")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	books := map[int64]model.Book{}
	lessons := map[int64]model.Lesson{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, nil, err
		}
		var item CachedQuestion
		if err := json.Unmarshal([]byte(raw), &item.Question); err != nil {
			return nil, nil, err
		}
		for _, a := range item.Question.Associations {
			if a.TextbookID <= 0 || a.LessonID <= 0 {
				continue
			}
			books[a.TextbookID] = model.Book{ID: a.TextbookID, Grade: a.Grade, SubjectID: a.SubjectID, Semester: a.Semester, Edition: a.TextbookName, Verified: true, Revision: a.Revision}
			lessons[a.LessonID] = model.Lesson{ID: a.LessonID, BookID: a.TextbookID, Name: a.LessonName, Position: a.Position, IsCourse: true, Verified: true}
		}
	}
	bookList, lessonList := []model.Book{}, []model.Lesson{}
	for _, book := range books {
		bookList = append(bookList, book)
	}
	for _, lesson := range lessons {
		lessonList = append(lessonList, lesson)
	}
	slices.SortFunc(bookList, func(a, b model.Book) int { return int(a.ID - b.ID) })
	slices.SortFunc(lessonList, func(a, b model.Lesson) int {
		if a.BookID != b.BookID {
			return int(a.BookID - b.BookID)
		}
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		return int(a.ID - b.ID)
	})
	return bookList, lessonList, rows.Err()
}

func cachedChoices(ctx context.Context, db quiz.Reader) ([]model.Book, []model.Lesson, error) {
	books, lessons := []model.Book{}, []model.Lesson{}
	rows, err := db.QueryContext(ctx, "SELECT json FROM cached_books ORDER BY id")
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var raw string
		var book model.Book
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(raw), &book); err != nil {
			rows.Close()
			return nil, nil, err
		}
		books = append(books, book)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, err
	}
	if len(books) == 0 {
		return currentChoices(ctx, db)
	}
	rows, err = db.QueryContext(ctx, "SELECT json FROM cached_lessons ORDER BY book_id,json_extract(json,'$.position'),id")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var lesson model.Lesson
		if err := rows.Scan(&raw); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(raw), &lesson); err != nil {
			return nil, nil, err
		}
		lessons = append(lessons, lesson)
	}
	return books, lessons, rows.Err()
}

// refreshChoices 保留已知课次，撤回该课最后一道题不会丢失既有范围的端点。
func refreshChoices(ctx context.Context, tx *sql.Tx) error {
	books, lessons, err := currentChoices(ctx, tx)
	if err != nil {
		return err
	}
	for _, book := range books {
		var old string
		err := tx.QueryRowContext(ctx, "SELECT json FROM cached_books WHERE id=?", book.ID).Scan(&old)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			var previous model.Book
			if err := json.Unmarshal([]byte(old), &previous); err != nil {
				return err
			}
			if previous.Revision != book.Revision {
				if _, err := tx.ExecContext(ctx, "DELETE FROM cached_lessons WHERE book_id=?", book.ID); err != nil {
					return err
				}
			}
		}
		raw, _ := json.Marshal(book)
		if _, err := tx.ExecContext(ctx, "INSERT INTO cached_books(id,json) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET json=excluded.json", book.ID, string(raw)); err != nil {
			return err
		}
	}
	for _, lesson := range lessons {
		raw, _ := json.Marshal(lesson)
		if _, err := tx.ExecContext(ctx, "INSERT INTO cached_lessons(id,book_id,json) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET book_id=excluded.book_id,json=excluded.json", lesson.ID, lesson.BookID, string(raw)); err != nil {
			return err
		}
	}
	return nil
}

func resolveLocalPolicy(ctx context.Context, db quiz.Reader, policy quiz.Policy) (quiz.Policy, error) {
	if policy.IntervalSeconds < 30 || policy.IntervalSeconds > 86400 || len(policy.QuestionScopes) > 1 {
		return policy, errors.New("本机间隔需为30～86400秒，选题范围为一组")
	}
	policy.PolicyVersion = 0
	if len(policy.QuestionScopes) == 0 {
		policy.QuestionScopes = []quiz.Scope{{}}
	}
	policy.QuestionScopes = slices.Clone(policy.QuestionScopes)
	scope := &policy.QuestionScopes[0]
	for _, grade := range scope.Grades {
		if grade < 2 || grade > 6 {
			return policy, errors.New("年级仅支持二至六年级")
		}
	}
	for _, subject := range scope.SubjectIDs {
		if !slices.Contains([]int{1, 2, 3, 10, 11}, subject) {
			return policy, errors.New("科目无效")
		}
	}
	for _, semester := range scope.Semesters {
		if semester != "upper" && semester != "lower" {
			return policy, errors.New("册次无效")
		}
	}
	for _, kind := range scope.Kinds {
		if !slices.Contains([]string{"single_choice", "multiple_choice", "true_false", "short_text"}, kind) {
			return policy, errors.New("题型无效")
		}
	}
	books, lessons, err := cachedChoices(ctx, db)
	if err != nil {
		return policy, err
	}
	for _, id := range scope.TextbookIDs {
		if !slices.ContainsFunc(books, func(book model.Book) bool { return book.ID == id }) {
			return policy, errors.New("请选择已经同步的教材")
		}
	}
	if scope.LessonRange == nil {
		if len(scope.LessonIDs) != 0 || len(scope.CatalogVersions) != 0 {
			return policy, errors.New("课次快照缺少课程区间")
		}
		return policy, nil
	}
	var from, to model.Lesson
	for _, lesson := range lessons {
		if lesson.ID == scope.LessonRange.FromLessonID {
			from = lesson
		}
		if lesson.ID == scope.LessonRange.ToLessonID {
			to = lesson
		}
	}
	ordered := []model.Lesson{}
	for _, lesson := range lessons {
		if lesson.BookID == from.BookID {
			ordered = append(ordered, lesson)
		}
	}
	fromIndex := slices.IndexFunc(ordered, func(item model.Lesson) bool { return item.ID == from.ID })
	toIndex := slices.IndexFunc(ordered, func(item model.Lesson) bool { return item.ID == to.ID })
	if from.ID == 0 || to.ID == 0 || from.BookID != to.BookID || fromIndex < 0 || toIndex < fromIndex || (scope.LessonRange.TextbookID != 0 && scope.LessonRange.TextbookID != from.BookID) {
		return policy, errors.New("课程首尾需来自同一教材，且起始课不能晚于结束课")
	}
	index := slices.IndexFunc(books, func(book model.Book) bool { return book.ID == from.BookID })
	if index < 0 {
		return policy, errors.New("课程所属教材尚未同步")
	}
	book := books[index]
	if (len(scope.Grades) > 0 && !slices.Contains(scope.Grades, book.Grade)) || (len(scope.SubjectIDs) > 0 && !slices.Contains(scope.SubjectIDs, book.SubjectID)) || (len(scope.Semesters) > 0 && !slices.Contains(scope.Semesters, book.Semester)) || (len(scope.TextbookIDs) > 0 && !slices.Contains(scope.TextbookIDs, book.ID)) {
		return policy, errors.New("课程范围与已选年级、科目或册次冲突")
	}
	key := strconv.FormatInt(book.ID, 10)
	if revision, exists := scope.CatalogVersions[key]; exists && revision != book.Revision {
		return policy, errors.New("课程目录已经调整，请重新选择课次范围")
	}
	rangeCopy := *scope.LessonRange
	rangeCopy.TextbookID = book.ID
	scope.LessonRange = &rangeCopy
	scope.LessonIDs = []int64{}
	scope.CatalogVersions = map[string]int{key: book.Revision}
	for _, lesson := range ordered[fromIndex : toIndex+1] {
		scope.LessonIDs = append(scope.LessonIDs, lesson.ID)
	}
	return policy, nil
}

func (e *Engine) Settings(ctx context.Context) (SettingsView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	books, lessons, err := cachedChoices(ctx, e.DB)
	if err != nil {
		return SettingsView{}, err
	}
	policy := e.state.PendingPolicy
	if e.state.LocalPolicy != nil {
		policy = *e.state.LocalPolicy
	}
	return SettingsView{UseLocal: e.state.LocalPolicy != nil, Policy: policy, Books: books, Lessons: lessons}, nil
}

func (e *Engine) SaveSettings(ctx context.Context, password string, input SettingsInput) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	correct, err := e.checkPasswordLocked(ctx, password)
	if err != nil {
		return err
	}
	if !correct {
		return errors.New("管理密码错误")
	}
	var policy *quiz.Policy
	if input.UseLocal {
		value, err := resolveLocalPolicy(ctx, e.DB, input.Policy)
		if err != nil {
			return err
		}
		policy = &value
	}
	return e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		s.LocalPolicy = policy
		return nil
	})
}
