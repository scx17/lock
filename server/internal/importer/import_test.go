package importer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/storage"
)

func sourceFixture(id int64, prompt, answer string) RawQuestion {
	return RawQuestion{ID: id, SubjectID: 2, GradeID: 120, TitleHTML: prompt, Kind: "单选题", AutoGrade: true, Options: map[string]string{"A": "1", "B": "2"}, Answer: answer, AnswerHTML: answer}
}

func openTestStore(t *testing.T) *storage.Store {
	t.Helper()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func count(t *testing.T, store *storage.Store, query string) int {
	t.Helper()
	var number int
	if err := store.DB.QueryRow(query).Scan(&number); err != nil {
		t.Fatal(err)
	}
	return number
}

func TestRealSeedBatchAndIdempotency(t *testing.T) {
	store := openTestStore(t)
	directory := filepath.Join("..", "..", "..", "data", "question-bank", "2026-11-04-batch01")
	result, err := ImportBatch(context.Background(), store, directory)
	if err != nil {
		t.Fatal(err)
	}
	if result.Records != 200 || result.Inserted != 199 || result.ContentDuplicates != 1 || result.Conflicts != 0 {
		t.Fatalf("首批统计与已核对记录不一致: %+v", result)
	}
	if count(t, store, "SELECT count(*) FROM source_identities") != 200 || count(t, store, "SELECT count(*) FROM source_questions") != 199 {
		t.Fatal("来源身份或规范题面数不正确")
	}
	if count(t, store, "SELECT count(*) FROM source_questions WHERE semester<>''") != 0 {
		t.Fatal("从请求上册错误推断了实际册次")
	}
	if count(t, store, "SELECT count(*) FROM textbooks") != 2 || count(t, store, "SELECT count(*) FROM lessons") != 233 {
		t.Fatal("候选教材目录不完整")
	}
	if count(t, store, "SELECT count(*) FROM lessons WHERE verified=1 OR is_course=1") != 0 {
		t.Fatal("原始目录节点被自动认证为真实课次")
	}
	var first, second int64
	store.DB.QueryRow("SELECT source_id FROM source_identities WHERE provider_id=33475618").Scan(&first)
	store.DB.QueryRow("SELECT source_id FROM source_identities WHERE provider_id=33500283").Scan(&second)
	if first == 0 || first != second {
		t.Fatal("已确认的同题没有关联到同一主来源")
	}
	result, err = ImportBatch(context.Background(), store, directory)
	if err != nil || result.Inserted != 0 || result.IDDuplicates != 200 || count(t, store, "SELECT count(*) FROM lessons") != 233 {
		t.Fatalf("重放产生新增或损坏: %+v, %v", result, err)
	}
}

func TestContentDifferenceAndConflictingAnswers(t *testing.T) {
	store := openTestStore(t)
	questions := []RawQuestion{sourceFixture(1, "<p>一加一？</p>", "B"), sourceFixture(2, "<div> 一加一？ </div>", "B"), sourceFixture(3, "<p>一加二？</p>", "A")}
	result, err := ImportQuestions(context.Background(), store, questions)
	if err != nil || result.Inserted != 2 || result.ContentDuplicates != 1 {
		t.Fatalf("同题去重或实质内容区分失败: %+v, %v", result, err)
	}
	if _, err := store.DB.Exec("INSERT INTO questions(id,source_id,subject_id,kind,prompt,options_json,answer_json,fingerprint,status,active,reviewed,updated_at) VALUES('fixture',1,2,'single_choice','一加一？','[]','{}','fixture','published',1,1,'now')"); err != nil {
		t.Fatal(err)
	}
	result, err = ImportQuestions(context.Background(), store, []RawQuestion{sourceFixture(4, "一加一？", "A")})
	if err != nil || result.Conflicts != 1 || result.Inserted != 0 {
		t.Fatalf("同题不同答案未隔离: %+v, %v", result, err)
	}
	var status string
	if err := store.DB.QueryRow("SELECT status FROM questions WHERE id='fixture'").Scan(&status); err != nil || status != "withdrawn" {
		t.Fatal("新增实质答案冲突未暂停已发布题的后续抽取")
	}
}

func TestImportTransactionRollback(t *testing.T) {
	store := openTestStore(t)
	_, err := ImportQuestions(context.Background(), store, []RawQuestion{sourceFixture(1, "一加一？", "B"), sourceFixture(0, "无效来源", "A")})
	if err == nil || count(t, store, "SELECT count(*) FROM source_questions") != 0 {
		t.Fatal("失败批次没有完整回滚")
	}
}

func TestFingerprintKeepsMathAndMediaMeaning(t *testing.T) {
	for _, pair := range [][2]string{{"2<sup>3</sup>", "23"}, {"$2 \\times 3$", "$2+3$"}, {"5米", "5厘米"}, {`<svg><circle fill="red" /></svg>`, `<svg><circle fill="blue" /></svg>`}} {
		if Fingerprint(2, "single_choice", pair[0], nil, nil, nil) == Fingerprint(2, "single_choice", pair[1], nil, nil, nil) {
			t.Fatalf("丢失区分信息: %q 与 %q", pair[0], pair[1])
		}
	}
	options := []model.Option{{ID: "A", Text: "<p>一</p>"}, {ID: "B", Text: "二"}}
	first := Fingerprint(2, "single_choice", "<p>题目</p>", options, []any{}, []string{})
	second := Fingerprint(2, "single_choice", "<div>题目</div>", options, nil, nil)
	if first != second {
		t.Fatal("展示标签和空集合造成了不必要的题面差异")
	}
	encoded, err := json.Marshal(model.Question{ID: "x", Answer: model.Answer{ChoiceIDs: []string{"A"}}})
	if err != nil || string(encoded) == "" {
		t.Fatal(err)
	}
	var public map[string]any
	json.Unmarshal(encoded, &public)
	if _, exists := public["answer"]; exists {
		t.Fatal("规范题默认 JSON 投影泄漏标准答案")
	}
}
