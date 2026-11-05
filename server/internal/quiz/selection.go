package quiz

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"quizlock.local/server/internal/model"
)

var ErrConflict = errors.New("当前状态已改变，请刷新后重试")
var ErrNotFound = errors.New("没有找到对应记录")
var ErrPool = errors.New("范围内至少需要两道已审核发布的不同小题")

type Reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type LessonRange struct {
	TextbookID   int64 `json:"textbookId"`
	FromLessonID int64 `json:"fromLessonId"`
	ToLessonID   int64 `json:"toLessonId"`
}

type Scope struct {
	Grades          []int          `json:"grades,omitempty"`
	SubjectIDs      []int          `json:"subjectIds,omitempty"`
	TextbookIDs     []int64        `json:"textbookIds,omitempty"`
	Semesters       []string       `json:"semesters,omitempty"`
	Kinds           []string       `json:"kinds,omitempty"`
	LessonRange     *LessonRange   `json:"lessonRange,omitempty"`
	LessonIDs       []int64        `json:"lessonIds,omitempty"`
	CatalogVersions map[string]int `json:"catalogVersions,omitempty"`
}

type Policy struct {
	IntervalSeconds int     `json:"intervalSeconds"`
	PolicyVersion   int64   `json:"policyVersion"`
	QuestionScopes  []Scope `json:"questionScopes"`
}

type Preview struct {
	Policy    Policy           `json:"policy"`
	Count     int              `json:"count"`
	Kinds     map[string]int   `json:"kinds"`
	Questions []PublicQuestion `json:"questions"`
	Ready     bool             `json:"ready"`
}

func contains[T comparable](values []T, value T) bool {
	return len(values) == 0 || slices.Contains(values, value)
}

// Resolve 同时用于预览和保存；客户端不能自行伪造课次及目录版本快照。
func Resolve(ctx context.Context, db Reader, policy Policy) (Policy, error) {
	if policy.IntervalSeconds < 30 || policy.IntervalSeconds > 86400 || len(policy.QuestionScopes) > 20 {
		return policy, errors.New("间隔需为 30～86400 秒，选题范围最多 20 组")
	}
	if len(policy.QuestionScopes) == 0 {
		policy.QuestionScopes = []Scope{{}}
	}
	for i := range policy.QuestionScopes {
		s := &policy.QuestionScopes[i]
		if s.LessonRange == nil && (len(s.LessonIDs) > 0 || len(s.CatalogVersions) > 0) {
			return policy, errors.New("课次快照必须对应完整课程区间")
		}
		for _, grade := range s.Grades {
			if grade < 2 || grade > 6 {
				return policy, errors.New("年级仅支持二至六年级")
			}
		}
		for _, subject := range s.SubjectIDs {
			if !slices.Contains([]int{1, 2, 3, 10, 11}, subject) {
				return policy, errors.New("未知科目")
			}
		}
		for _, kind := range s.Kinds {
			if !slices.Contains([]string{"single_choice", "multiple_choice", "true_false", "short_text"}, kind) {
				return policy, errors.New("未知题型")
			}
		}
		for _, semester := range s.Semesters {
			if semester != "upper" && semester != "lower" {
				return policy, errors.New("未知册次")
			}
		}
		for _, id := range s.TextbookIDs {
			var count int
			if err := db.QueryRowContext(ctx, "SELECT count(*) FROM textbooks WHERE id=? AND verified=1", id).Scan(&count); err != nil {
				return policy, err
			}
			if count != 1 {
				return policy, errors.New("教材不存在或尚未核准")
			}
		}
		s.LessonIDs, s.CatalogVersions = nil, nil
		if s.LessonRange == nil {
			continue
		}
		r := s.LessonRange
		if r.FromLessonID <= 0 || r.ToLessonID <= 0 || r.TextbookID < 0 {
			return policy, errors.New("课程区间必须完整填写首尾")
		}
		var bookID, endBookID int64
		var from, to, grade, subject, revision int
		var semester string
		err := db.QueryRowContext(ctx, `SELECT l.textbook_id,l.position,b.grade,b.subject_id,b.semester,b.revision FROM lessons l JOIN textbooks b ON b.id=l.textbook_id WHERE l.id=? AND l.verified=1 AND l.is_course=1 AND b.verified=1`, r.FromLessonID).Scan(&bookID, &from, &grade, &subject, &semester, &revision)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return policy, errors.New("起始课次尚未核准")
			}
			return policy, err
		}
		err = db.QueryRowContext(ctx, "SELECT textbook_id,position FROM lessons WHERE id=? AND verified=1 AND is_course=1", r.ToLessonID).Scan(&endBookID, &to)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return policy, errors.New("结束课次尚未核准")
			}
			return policy, err
		}
		if bookID != endBookID || (r.TextbookID != 0 && r.TextbookID != bookID) || from > to {
			return policy, errors.New("课程区间不能跨册、跨教材或逆序")
		}
		if !contains(s.Grades, grade) || !contains(s.SubjectIDs, subject) || !contains(s.TextbookIDs, bookID) || !contains(s.Semesters, semester) {
			return policy, errors.New("课次与已填写的年级、科目、教材或册次冲突")
		}
		r.TextbookID = bookID
		rows, err := db.QueryContext(ctx, "SELECT id FROM lessons WHERE textbook_id=? AND verified=1 AND is_course=1 AND position BETWEEN ? AND ? ORDER BY position,id", bookID, from, to)
		if err != nil {
			return policy, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return policy, err
			}
			s.LessonIDs = append(s.LessonIDs, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return policy, err
		}
		s.CatalogVersions = map[string]int{strconv.FormatInt(bookID, 10): revision}
	}
	return policy, nil
}

// Pool 只读取已核准关联；同题关联多课、多个范围命中都只入选一次。
func Pool(ctx context.Context, db Reader, policy Policy) ([]model.Question, error) {
	for _, scope := range policy.QuestionScopes {
		if scope.LessonRange != nil && (len(scope.LessonIDs) == 0 || len(scope.CatalogVersions) != 1) {
			return nil, errors.New("课次快照缺失，请重新确认范围")
		}
		for id, revision := range scope.CatalogVersions {
			var current int
			if err := db.QueryRowContext(ctx, "SELECT revision FROM textbooks WHERE id=? AND verified=1", id).Scan(&current); err != nil {
				return nil, errors.New("教材状态已改变，请重新确认范围")
			}
			if current != revision {
				return nil, errors.New("教材目录已调整，请重新确认课程区间")
			}
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT q.id,q.subject_id,q.kind,q.prompt,q.options_json,q.answer_json,b.id,b.grade,b.subject_id,b.semester,l.id FROM questions q JOIN question_lessons ql ON ql.question_id=q.id JOIN lessons l ON l.id=ql.lesson_id JOIN textbooks b ON b.id=l.textbook_id WHERE q.status='published' AND q.active=1 AND q.reviewed=1 AND ql.verified=1 AND l.verified=1 AND l.is_course=1 AND b.verified=1 AND b.grade BETWEEN 2 AND 6 AND q.subject_id=b.subject_id ORDER BY q.id,l.position,l.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []model.Question{}
	seen := map[string]bool{}
	for rows.Next() {
		var q model.Question
		var options, answer, semester string
		var bookID, lessonID int64
		var grade, subject int
		if err := rows.Scan(&q.ID, &q.SubjectID, &q.Kind, &q.Prompt, &options, &answer, &bookID, &grade, &subject, &semester, &lessonID); err != nil {
			return nil, err
		}
		if seen[q.ID] {
			continue
		}
		matches := len(policy.QuestionScopes) == 0
		for _, scope := range policy.QuestionScopes {
			if contains(scope.Grades, grade) && contains(scope.SubjectIDs, subject) && contains(scope.TextbookIDs, bookID) && contains(scope.Semesters, semester) && contains(scope.Kinds, q.Kind) && contains(scope.LessonIDs, lessonID) {
				matches = true
				break
			}
		}
		if !matches {
			continue
		}
		if err := json.Unmarshal([]byte(options), &q.Options); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(answer), &q.Answer); err != nil {
			return nil, err
		}
		seen[q.ID] = true
		result = append(result, q)
	}
	return result, rows.Err()
}

func PreviewPolicy(ctx context.Context, db Reader, policy Policy) (Preview, error) {
	resolved, err := Resolve(ctx, db, policy)
	if err != nil {
		return Preview{}, err
	}
	pool, err := Pool(ctx, db, resolved)
	if err != nil {
		return Preview{}, err
	}
	result := Preview{Policy: resolved, Count: len(pool), Kinds: map[string]int{}, Questions: []PublicQuestion{}, Ready: len(pool) >= 2}
	for i, q := range pool {
		result.Kinds[q.Kind]++
		if i < 5 {
			result.Questions = append(result.Questions, project(q))
		}
	}
	return result, nil
}

func PolicyAt(ctx context.Context, db Reader, deviceID string, version int64) (Policy, error) {
	var raw string
	err := db.QueryRowContext(ctx, "SELECT policy_json FROM device_policies WHERE device_id=? AND version=?", deviceID, version).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Policy{}, fmt.Errorf("%w：未知策略版本", ErrConflict)
	}
	if err != nil {
		return Policy{}, err
	}
	var policy Policy
	err = json.Unmarshal([]byte(raw), &policy)
	return policy, err
}
