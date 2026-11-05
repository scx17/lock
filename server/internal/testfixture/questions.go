package testfixture

import (
	"encoding/json"
	"fmt"
	"testing"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/storage"
)

// Questions 仅供测试引用，所有夹具留在调用者的临时目录中。
func Questions(t testing.TB) *storage.Store {
	t.Helper()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := store.DB.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO textbooks(id,grade,subject_id,semester,edition,verified,revision) VALUES(1,2,2,'upper','测试教材',1,7),(2,3,2,'lower','测试教材',1,1),(3,2,1,'upper','测试教材',1,1)`)
	exec(`INSERT INTO lessons(id,textbook_id,name,position,is_course,verified) VALUES(110,1,'测试第一课',1,1,1),(105,1,'测试第二课',2,1,1),(101,1,'测试第三课',3,1,1),(201,2,'测试三年级课',1,1,1),(301,3,'测试语文课',1,1,1)`)
	kinds := []string{"single_choice", "multiple_choice", "true_false", "short_text"}
	for i := 0; i < 10; i++ {
		kind := kinds[i%4]
		subject, grade, lesson := 2, 2, int64([]int{110, 105, 101}[i%3])
		if i == 8 {
			kind, grade, lesson = "single_choice", 3, 201
		}
		if i == 9 {
			kind, subject, lesson = "short_text", 1, 301
		}
		options := []model.Option{{ID: "A", Text: "选项 $5$"}, {ID: "B", Text: "选项二"}, {ID: "C", Text: "选项三"}}
		answer := model.Answer{ChoiceIDs: []string{"A"}}
		if kind == "multiple_choice" {
			answer.ChoiceIDs = []string{"A", "C"}
		}
		if kind == "true_false" {
			options = []model.Option{{ID: "T", Text: "正确"}, {ID: "F", Text: "错误"}}
			answer.ChoiceIDs = []string{"T"}
		}
		if kind == "short_text" {
			options = nil
			answer = model.Answer{Blanks: [][]string{{"5 cm", "5厘米"}, {"ABC"}}, IgnoreCase: true, NormalizeWidth: true}
		}
		opts, _ := json.Marshal(options)
		ans, _ := json.Marshal(answer)
		id := fmt.Sprintf("fixture-%d", i)
		exec(`INSERT INTO source_questions(id,primary_provider_id,subject_id,grade,source_type,prompt,options_json,answer_text,reference_text,fingerprint,structure_status,review_reasons_json,raw_json,created_at) VALUES(?,?,?,?,?,'测试来源','[]','','',?,'test','[]','{}','2026-11-05T00:00:00Z')`, i+1, i+1, subject, grade, kind, id)
		exec(`INSERT INTO questions(id,source_id,subject_id,kind,prompt,options_json,answer_json,fingerprint,status,active,reviewed,updated_at) VALUES(?,?,?,?,?,?,?,?, 'published',1,1,'2026-11-05T00:00:00Z')`, id, i+1, subject, kind, fmt.Sprintf("[测试夹具 %d] 计算 $5 \\times 2$。<script>window.fixtureInjected=true</script>", i), string(opts), string(ans), id)
		exec(`INSERT INTO question_lessons(question_id,lesson_id,verified) VALUES(?,?,1)`, id, lesson)
	}
	exec(`INSERT INTO question_lessons(question_id,lesson_id,verified) VALUES('fixture-0',105,1)`)
	return store
}
