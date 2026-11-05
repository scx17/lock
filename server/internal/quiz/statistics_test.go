package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/storage"
	"quizlock.local/server/internal/testfixture"
)

func statisticsDevice(t *testing.T, store *storage.Store, id string) {
	t.Helper()
	if _, err := store.DB.Exec(`INSERT INTO devices(id,name,token_hash,suspension_id,actual_mode,desired_mode,password_ready,received_version) VALUES(?,?,?,'','enabled','enabled',1,1)`, id, "测试设备 "+id, id); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(Policy{IntervalSeconds: 300, PolicyVersion: 1, QuestionScopes: []Scope{{}}})
	if _, err := store.DB.Exec("INSERT INTO device_policies(device_id,version,policy_json) VALUES(?,1,?)", id, string(raw)); err != nil {
		t.Fatal(err)
	}
}

func statisticsAttempt(t *testing.T, store *storage.Store, deviceID, questionID string, correct bool, at time.Time) {
	t.Helper()
	ctx := context.Background()
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := RecordAttemptInTransaction(ctx, tx, deviceID, questionID, correct, at); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestWeightedSelectionMassScopeAndDeviceIsolation(t *testing.T) {
	store := testfixture.Questions(t)
	statisticsDevice(t, store, "A")
	statisticsDevice(t, store, "B")
	ctx := context.Background()
	now := time.Now()
	statisticsAttempt(t, store, "A", "fixture-0", false, now)
	for range 9 {
		statisticsAttempt(t, store, "A", "fixture-1", false, now)
	}
	statisticsAttempt(t, store, "A", "fixture-8", false, now)
	for range 2 {
		statisticsAttempt(t, store, "B", "fixture-2", false, now)
	}
	pool := []snapshot{{Question: model.Question{ID: "fixture-0"}}, {Question: model.Question{ID: "fixture-1"}}, {Question: model.Question{ID: "fixture-2"}}}
	weights, err := selectionWeights(ctx, store.DB, "A", pool, -1)
	if err != nil || !reflect.DeepEqual(weights, []int{3, 9, 1}) {
		t.Fatalf("错误设备或范围进入权重: %v %v", weights, err)
	}
	counts := make([]int, 3)
	for ticket := 0; ticket < 13; ticket++ {
		counts[indexForTicket(weights, ticket)]++
	}
	if !reflect.DeepEqual(counts, []int{3, 9, 1}) {
		t.Fatalf("抽取空间不符合相对权重: %v", counts)
	}
	other, err := selectionWeights(ctx, store.DB, "B", pool, -1)
	if err != nil || !reflect.DeepEqual(other, []int{1, 1, 5}) {
		t.Fatalf("错题权重跨设备串用: %v %v", other, err)
	}
	excluded, err := selectionWeights(ctx, store.DB, "A", pool, 1)
	if err != nil || !reflect.DeepEqual(excluded, []int{3, 0, 1}) {
		t.Fatal(excluded, err)
	}
	for ticket := 0; ticket < 4; ticket++ {
		if indexForTicket(excluded, ticket) == 1 {
			t.Fatal("刚答错的小题未排除")
		}
	}
	statisticsAttempt(t, store, "A", "fixture-1", true, now)
	weights, err = selectionWeights(ctx, store.DB, "A", pool, -1)
	if err != nil || weights[1] != 7 {
		t.Fatal("答对后未降低强化", weights, err)
	}
	for range 5 {
		statisticsAttempt(t, store, "A", "fixture-1", true, now)
	}
	weights, err = selectionWeights(ctx, store.DB, "A", pool, -1)
	if err != nil || weights[1] != 1 {
		t.Fatal("强化未回落到普通频率", weights, err)
	}
	if _, err := weightedIndex(ctx, store.DB, "A", pool[:1], 0); !errors.Is(err, ErrPool) {
		t.Fatal("排除后空题池未拒绝", err)
	}
}

func TestStatisticsSummaryCorrectionPersistenceAndWithdrawnQuestions(t *testing.T) {
	store := testfixture.Questions(t)
	statisticsDevice(t, store, "A")
	statisticsDevice(t, store, "B")
	ctx := context.Background()
	service := Service{Store: store}
	now := time.Date(2026, 11, 5, 2, 0, 0, 0, time.UTC)
	empty, err := service.Statistics(ctx, "", 1)
	if err != nil || empty.Total != 0 || empty.Summary.Attempts != 0 || empty.Summary.WrongRate != 0 {
		t.Fatal("空统计无效", empty, err)
	}
	statisticsAttempt(t, store, "A", "fixture-0", false, now)
	statisticsAttempt(t, store, "A", "fixture-0", false, now.Add(time.Minute))
	statisticsAttempt(t, store, "A", "fixture-0", true, now.Add(2*time.Minute))
	statisticsAttempt(t, store, "A", "fixture-1", true, now.Add(3*time.Minute))
	statisticsAttempt(t, store, "B", "fixture-0", false, now.Add(4*time.Minute))
	all, err := service.Statistics(ctx, "", 1)
	if err != nil || all.Summary.Attempts != 5 || all.Summary.WrongAnswers != 3 || all.Summary.WrongRate != 60 || all.Summary.WrongQuestions != 1 || all.Summary.ReviewQuestions != 1 || all.Total != 2 {
		t.Fatalf("汇总或题目去重错误: %+v %v", all, err)
	}
	a, err := service.Statistics(ctx, "A", 1)
	if err != nil || a.Summary.Attempts != 4 || a.Summary.WrongAnswers != 2 || a.Summary.WrongRate != 50 || len(a.Items) != 1 || a.Items[0].Weight != 3 {
		t.Fatal("设备统计错误", a, err)
	}
	wrongAt := a.Items[0].LastWrongAt
	statisticsAttempt(t, store, "A", "fixture-0", true, now.Add(5*time.Minute))
	if _, err := store.DB.Exec("UPDATE questions SET status='withdrawn' WHERE id='fixture-0'"); err != nil {
		t.Fatal(err)
	}
	a, err = service.Statistics(ctx, "A", 1)
	if err != nil || a.Summary.ReviewQuestions != 0 || a.Summary.WrongQuestions != 1 || a.Items[0].Weight != 1 || a.Items[0].LastWrongAt != wrongAt || a.Items[0].Status != "withdrawn" {
		t.Fatal("答对或下架丢失历史", a, err)
	}
	if _, err := service.Statistics(ctx, "missing", 1); !errors.Is(err, ErrNotFound) {
		t.Fatal("未知设备被当作汇总", err)
	}
	if _, err := service.Statistics(ctx, "", 0); err == nil {
		t.Fatal("无效页码被接受")
	}
	directory := store.DataDir
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	persisted, err := (&Service{Store: reopened}).Statistics(ctx, "A", 1)
	if err != nil || persisted.Summary.Attempts != 5 || persisted.Summary.WrongAnswers != 2 || persisted.Items[0].Weight != 1 {
		t.Fatal("重启丢失统计", persisted, err)
	}
}

func TestAnswerStatisticsConcurrentReplayAndRollback(t *testing.T) {
	store := testfixture.Questions(t)
	statisticsDevice(t, store, "A")
	ctx := context.Background()
	service := Service{Store: store}
	session, err := service.Create(ctx, "A", "stats-cycle", 1)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimPrefix(session.PlayURL, "/play/")
	first, err := service.Current(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	input := AnswerInput{RequestID: "same-request", AssignmentID: first.AssignmentID, ChoiceIDs: []string{"X"}}
	type answerResult struct {
		view View
		err  error
	}
	results := make(chan answerResult, 8)
	for range 8 {
		go func() { view, err := service.Answer(ctx, token, input); results <- answerResult{view, err} }()
	}
	var next View
	for range 8 {
		result := <-results
		if result.err != nil {
			t.Fatal(result.err)
		}
		if next.AssignmentID != "" && next.AssignmentID != result.view.AssignmentID {
			t.Fatal("并发重试重复换题")
		}
		next = result.view
	}
	stats, err := service.Statistics(ctx, "A", 1)
	if err != nil || stats.Summary.Attempts != 1 || stats.Summary.WrongAnswers != 1 || len(stats.Items) != 1 || stats.Items[0].QuestionID != first.Question.ID || stats.Items[0].Weight != 3 {
		t.Fatalf("重复计数或记到下一题: %+v %v", stats, err)
	}
	input.RequestID = "old-assignment"
	if _, err := service.Answer(ctx, token, input); !errors.Is(err, ErrConflict) {
		t.Fatal("旧分配仍被计数", err)
	}
	if _, err := store.DB.Exec(`CREATE TRIGGER fail_statistics_log BEFORE INSERT ON quiz_answers WHEN NEW.request_id='force-rollback' BEGIN SELECT RAISE(ABORT,'测试回滚'); END`); err != nil {
		t.Fatal(err)
	}
	correct := AnswerInput{RequestID: "force-rollback", AssignmentID: next.AssignmentID}
	switch next.Question.Kind {
	case "single_choice":
		correct.ChoiceIDs = []string{"A"}
	case "multiple_choice":
		correct.ChoiceIDs = []string{"A", "C"}
	case "true_false":
		correct.ChoiceIDs = []string{"T"}
	case "short_text":
		correct.Blanks = []string{"5厘米", "abc"}
	}
	if _, err := service.Answer(ctx, token, correct); err == nil {
		t.Fatal("故障日志未阻止事务提交")
	}
	after, err := service.Statistics(ctx, "A", 1)
	if err != nil || after.Summary.Attempts != 1 || after.Summary.WrongAnswers != 1 {
		t.Fatal("判题失败后统计未回滚", after, err)
	}
	current, err := service.Current(ctx, token)
	if err != nil || current.Passed || current.AssignmentID != next.AssignmentID {
		t.Fatal("统计事务失败仍改变会话", current, err)
	}
	if _, err := store.DB.Exec("DROP TRIGGER fail_statistics_log"); err != nil {
		t.Fatal(err)
	}
	correct.RequestID = "successful-correct"
	passed, err := service.Answer(ctx, token, correct)
	if err != nil || !passed.Passed {
		t.Fatal("恢复后无法正常判题", err)
	}
	if _, err := service.Answer(ctx, token, correct); err != nil {
		t.Fatal("答对后重复提交未保持幂等", err)
	}
	final, err := service.Statistics(ctx, "A", 1)
	if err != nil || final.Summary.Attempts != 2 || final.Summary.WrongAnswers != 1 {
		t.Fatal("正常答题未正确记账", final, err)
	}
}

func TestStatisticsPaginationKeepsGlobalSummary(t *testing.T) {
	store := testfixture.Questions(t)
	ctx := context.Background()
	now := time.Now()
	for _, id := range []string{"A", "B", "C", "D"} {
		statisticsDevice(t, store, id)
		for i := 0; i < 10; i++ {
			statisticsAttempt(t, store, id, "fixture-"+strconv.Itoa(i), false, now)
		}
	}
	service := Service{Store: store}
	first, err := service.Statistics(ctx, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Statistics(ctx, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if first.Total != 40 || len(first.Items) != 30 || len(second.Items) != 10 || first.Summary.Attempts != 40 || second.Summary.Attempts != 40 || first.Summary.WrongQuestions != 10 {
		t.Fatalf("分页汇总被截断: %+v %+v", first.Summary, second.Summary)
	}
	seen := map[string]bool{}
	for _, page := range []Statistics{first, second} {
		for _, item := range page.Items {
			key := item.DeviceID + ":" + item.QuestionID
			if seen[key] {
				t.Fatal("分页重复记录", key)
			}
			seen[key] = true
		}
	}
}
