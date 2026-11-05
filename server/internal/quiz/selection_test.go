package quiz_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/testfixture"
)

func TestScopesUnionIntersectionAndApprovedAssociations(t *testing.T) {
	store := testfixture.Questions(t)
	ctx := context.Background()
	for _, test := range []struct {
		name   string
		scopes []quiz.Scope
		count  int
	}{
		{"all", nil, 10}, {"empty", []quiz.Scope{{}}, 10}, {"grade", []quiz.Scope{{Grades: []int{2}}}, 9},
		{"intersection", []quiz.Scope{{Grades: []int{2}, SubjectIDs: []int{2}, Semesters: []string{"upper"}}}, 8},
		{"union", []quiz.Scope{{Grades: []int{3}}, {SubjectIDs: []int{1}}, {Grades: []int{3}}}, 2},
		{"kind", []quiz.Scope{{Kinds: []string{"multiple_choice"}}}, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			p, err := quiz.PreviewPolicy(ctx, store.DB, quiz.Policy{IntervalSeconds: 300, QuestionScopes: test.scopes})
			if err != nil || p.Count != test.count {
				t.Fatalf("匹配错误: %+v %v", p, err)
			}
			raw, _ := json.Marshal(p)
			for _, key := range []string{"answer", "sourceId", "fingerprint", "reviewed"} {
				if containsJSONKey(raw, key) {
					t.Fatalf("公开预览泄露 %s", key)
				}
			}
		})
	}
	if _, err := store.DB.Exec("UPDATE question_lessons SET verified=0 WHERE question_id='fixture-8'"); err != nil {
		t.Fatal(err)
	}
	p, err := quiz.PreviewPolicy(ctx, store.DB, quiz.Policy{IntervalSeconds: 300, QuestionScopes: []quiz.Scope{{Grades: []int{3}}}})
	if err != nil || p.Count != 0 || p.Ready {
		t.Fatalf("未核准关联进入题池: %+v %v", p, err)
	}
}

func containsJSONKey(raw []byte, key string) bool {
	var value any
	json.Unmarshal(raw, &value)
	var visit func(any) bool
	visit = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			for k, v := range x {
				if k == key || visit(v) {
					return true
				}
			}
		case []any:
			for _, v := range x {
				if visit(v) {
					return true
				}
			}
		}
		return false
	}
	return visit(value)
}

func TestInclusiveRangeSnapshotAndValidation(t *testing.T) {
	store := testfixture.Questions(t)
	ctx := context.Background()
	p, err := quiz.Resolve(ctx, store.DB, quiz.Policy{IntervalSeconds: 300, QuestionScopes: []quiz.Scope{{LessonRange: &quiz.LessonRange{FromLessonID: 110, ToLessonID: 101}}}})
	if err != nil {
		t.Fatal(err)
	}
	s := p.QuestionScopes[0]
	if s.LessonRange.TextbookID != 1 || !reflect.DeepEqual(s.LessonIDs, []int64{110, 105, 101}) || s.CatalogVersions["1"] != 7 {
		t.Fatalf("区间未按核准目录包含首尾: %+v", s)
	}
	single, err := quiz.PreviewPolicy(ctx, store.DB, quiz.Policy{IntervalSeconds: 300, QuestionScopes: []quiz.Scope{{LessonRange: &quiz.LessonRange{FromLessonID: 110, ToLessonID: 110}}}})
	if err != nil || single.Count != 3 || !reflect.DeepEqual(single.Policy.QuestionScopes[0].LessonIDs, []int64{110}) {
		t.Fatalf("单课范围错误: %+v %v", single, err)
	}
	for _, scope := range []quiz.Scope{
		{LessonRange: &quiz.LessonRange{FromLessonID: 101, ToLessonID: 110}},
		{LessonRange: &quiz.LessonRange{FromLessonID: 110, ToLessonID: 201}},
		{LessonRange: &quiz.LessonRange{FromLessonID: 110}},
		{Grades: []int{3}, LessonRange: &quiz.LessonRange{FromLessonID: 110, ToLessonID: 105}},
		{SubjectIDs: []int{999}}, {TextbookIDs: []int64{999}}, {Semesters: []string{"bad"}}, {Kinds: []string{"essay"}},
		{LessonIDs: []int64{999}},
	} {
		if _, err := quiz.Resolve(ctx, store.DB, quiz.Policy{IntervalSeconds: 300, QuestionScopes: []quiz.Scope{scope}}); err == nil {
			t.Fatalf("接受非法条件: %+v", scope)
		}
	}
	if _, err := store.DB.Exec("UPDATE textbooks SET revision=revision+1 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err := quiz.Pool(ctx, store.DB, p); err == nil {
		t.Fatal("目录变更后静默使用旧区间")
	}
}
