package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strconv"
	"testing"
	"time"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/questions"
	"quizlock.local/server/internal/storage"
)

type fakeAPI struct {
	quota       Quota
	calls       []url.Values
	sequence    int
	onQuestions func(url.Values) ([]byte, error)
	onQuota     func() (Quota, error)
}

func (a *fakeAPI) Quota(context.Context) (Quota, error) {
	if a.onQuota != nil {
		return a.onQuota()
	}
	return a.quota, nil
}

func (a *fakeAPI) page(params url.Values, count int) []byte {
	items := []any{}
	for i := 0; i < count; i++ {
		a.sequence++
		items = append(items, map[string]any{"id": a.sequence, "subject_id": intValue(params, "subject_id"), "grade_id": intValue(params, "grade_id"), "title": fmt.Sprintf("测试夹具第 %d 题", a.sequence), "question_type": "单选题", "options": map[string]string{"A": "一", "B": "二"}, "answer": "A", "answer_html": "A", "is_auto_gradable": true})
	}
	a.quota.Used += count
	a.quota.Remaining -= count
	if a.quota.MemberRemaining != nil {
		*a.quota.MemberRemaining -= count
	}
	raw, _ := json.Marshal(map[string]any{"items": items, "count": count, "quota_used_today": a.quota.Used, "quota_remaining_today": a.quota.Remaining})
	return raw
}

func intValue(v url.Values, key string) int { n, _ := strconv.Atoi(v.Get(key)); return n }

func (a *fakeAPI) Questions(_ context.Context, params url.Values) ([]byte, error) {
	a.calls = append(a.calls, params)
	if a.onQuestions != nil {
		return a.onQuestions(params)
	}
	return a.page(params, intValue(params, "limit")), nil
}

func fixture(t *testing.T) (*Collector, *fakeAPI, *time.Time) {
	t.Helper()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	now := time.Date(2026, 11, 4, 6, 0, 0, 0, shanghai)
	api := &fakeAPI{quota: Quota{Plan: "free", Date: "2026-11-04", DailyLimit: 200, Remaining: 200}}
	c := New(store, api, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.PageDelay = 0
	c.Now = func() time.Time { return now }
	return c, api, &now
}

func sqlCount(t *testing.T, c *Collector, query string) int {
	t.Helper()
	var count int
	if err := c.Store.DB.QueryRow(query).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestDailyBudgetAndIdempotentRestart(t *testing.T) {
	c, api, _ := fixture(t)
	if err := c.Tick(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	runs, _ := Runs(context.Background(), c.Store)
	if len(runs) != 1 || runs[0].Status != "complete" || runs[0].Fetched != 200 || runs[0].Inserted != 200 || runs[0].Remaining != 0 {
		t.Fatalf("日采集统计错误: %+v", runs)
	}
	if len(api.calls) != 20 {
		t.Fatalf("20 个科目分册基础预算未按各 10 分配: %d", len(api.calls))
	}
	for _, call := range api.calls {
		if intValue(call, "limit") != 10 {
			t.Fatal("基础配额错误", call)
		}
	}
	if sqlCount(t, c, "SELECT count(*) FROM questions") != 0 || sqlCount(t, c, "SELECT count(*) FROM source_reservations") != 0 {
		t.Fatal("待归类来源被自动发布或占位")
	}
	if err := c.Tick(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(api.calls) != 20 {
		t.Fatal("同日完成后重复取题")
	}
	restarted := New(c.Store, api, c.Logger)
	restarted.Now = c.Now
	restarted.PageDelay = 0
	if err := restarted.Tick(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(api.calls) != 20 {
		t.Fatal("重启重复取题")
	}
}

func TestYearFallbackAndReserveCapacity(t *testing.T) {
	c, api, _ := fixture(t)
	ctx := context.Background()
	s := questions.Service{Store: c.Store}
	if err := s.SaveQuota(ctx, model.Quota{Baseline: 2, LessonCap: 2, BookCap: 2}); err != nil {
		t.Fatal(err)
	}
	book, err := s.SaveBook(ctx, model.Book{Grade: 2, SubjectID: 1, Semester: "upper", Edition: "测试夹具教材", ProviderEditionID: 139, Verified: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SaveLesson(ctx, model.Lesson{BookID: book, Name: "测试课程", ProviderChapterID: 123, Position: 1, IsCourse: true, Verified: true})
	if err != nil {
		t.Fatal(err)
	}
	api.onQuestions = func(params url.Values) ([]byte, error) {
		if params.Get("chapter_id") == "123" {
			return api.page(params, intValue(params, "limit")), nil
		}
		if intValue(params, "grade_id")%10 != 0 || params.Get("edition_id") != "" {
			return api.page(params, 0), nil
		}
		return api.page(params, intValue(params, "limit")), nil
	}
	if err := c.Tick(ctx, false); err != nil {
		t.Fatal(err)
	}
	if api.quota.Remaining != 0 || sqlCount(t, c, "SELECT count(*) FROM source_questions") != 200 || sqlCount(t, c, "SELECT count(*) FROM source_reservations") != 2 {
		t.Fatal("可用池满额后未继续用完额度并存储储备")
	}
	if api.calls[0].Get("chapter_id") != "123" || api.calls[0].Get("limit") != "2" {
		t.Fatal("没有优先补课程基础或越过容量", api.calls[0])
	}
}

func TestMemberLimitAndRetryAfter(t *testing.T) {
	c, api, now := fixture(t)
	remaining := 3
	api.quota.MemberRemaining = &remaining
	if err := c.Tick(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if len(api.calls) != 1 || api.calls[0].Get("limit") != "3" {
		t.Fatal("未遵守成员剩余额度")
	}
	runs, _ := Runs(context.Background(), c.Store)
	if runs[0].Status != "waiting" || runs[0].Remaining != 197 {
		t.Fatal("把成员额度耗尽误报为免费额度用完")
	}
	*now = now.Add(time.Hour)
	remaining = 197
	api.onQuestions = func(url.Values) ([]byte, error) { return nil, &HTTPError{Status: 429, RetryAfter: 45 * time.Minute} }
	if err := c.Tick(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	s, _ := LoadSettings(context.Background(), c.Store)
	deadline, _ := time.Parse(time.RFC3339, s.NextAttempt)
	if !deadline.Equal(now.Add(45 * time.Minute)) {
		t.Fatal("未遵守 Retry-After", s.NextAttempt)
	}
	before := len(api.calls)
	if err := c.Tick(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(api.calls) != before {
		t.Fatal("人工续跑绕过退避")
	}
}

func TestUnknownPageReconcilesAndContinuesOtherRange(t *testing.T) {
	c, api, now := fixture(t)
	first := true
	api.onQuestions = func(params url.Values) ([]byte, error) {
		if first {
			first = false
			api.quota.Used += 5
			api.quota.Remaining -= 5
			return nil, &HTTPError{Status: 500}
		}
		return api.page(params, intValue(params, "limit")), nil
	}
	if err := c.Tick(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if len(api.calls) != 1 {
		t.Fatal("没有退避")
	}
	failedScope := api.calls[0].Encode()
	*now = now.Add(30 * time.Minute)
	if err := c.Tick(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	runs, _ := Runs(context.Background(), c.Store)
	if runs[0].Status != "complete" || runs[0].UnknownPages != 1 || runs[0].Fetched != 195 || runs[0].Used != 200 {
		t.Fatalf("结果未知页被重复计算或阻断其他范围: %+v", runs)
	}
	for _, call := range api.calls[1:] {
		if call.Encode() == failedScope {
			t.Fatal("重复请求了结果未知页")
		}
	}
}

func TestQuotaUnavailableKeepsPendingAndNoNewBillableCall(t *testing.T) {
	c, api, now := fixture(t)
	api.onQuestions = func(url.Values) ([]byte, error) {
		api.onQuota = func() (Quota, error) { return Quota{}, errors.New("测试暂时不可用") }
		return nil, errors.New("测试超时")
	}
	if err := c.Tick(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Hour)
	if err := c.Tick(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if len(api.calls) != 1 || sqlCount(t, c, "SELECT count(*) FROM collection_requests WHERE state='pending'") != 1 {
		t.Fatal("额度不可核对时发出了新计费请求")
	}
}

func TestSavedPageReplayAtomicAndContentDedup(t *testing.T) {
	c, api, _ := fixture(t)
	ctx := context.Background()
	if err := c.recordQuota(ctx, api.quota); err != nil {
		t.Fatal(err)
	}
	scopes, err := c.scopes(ctx, api.quota.Date, []int{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.begin(ctx, api.quota.Date, scopes[0], api.quota, 10)
	if err != nil {
		t.Fatal(err)
	}
	raw := api.page(scopes[0].Parameters(10), 10)
	if err := c.saveRaw(r, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.DB.Exec("CREATE TRIGGER test_abort BEFORE INSERT ON source_identities BEGIN SELECT RAISE(ABORT,'测试事务中断'); END"); err != nil {
		t.Fatal(err)
	}
	if err := c.Replay(ctx); err == nil {
		t.Fatal("预期事务失败")
	}
	if sqlCount(t, c, "SELECT count(*) FROM source_questions") != 0 || sqlCount(t, c, "SELECT fetched FROM collection_runs") != 0 || sqlCount(t, c, "SELECT count(*) FROM collection_cursors") != 0 {
		t.Fatal("请求来源、统计、游标没有共同回滚")
	}
	if _, err := c.Store.DB.Exec("DROP TRIGGER test_abort"); err != nil {
		t.Fatal(err)
	}
	if err := c.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	if sqlCount(t, c, "SELECT count(*) FROM source_questions") != 10 || sqlCount(t, c, "SELECT fetched FROM collection_runs") != 10 || len(api.calls) != 0 {
		t.Fatal("重放产生重复统计或再次计费")
	}
	second, err := c.begin(ctx, api.quota.Date, scopes[0], api.quota, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.saveRaw(second, raw); err != nil {
		t.Fatal(err)
	}
	if err := c.Replay(ctx); err != nil {
		t.Fatal(err)
	}
	if sqlCount(t, c, "SELECT count(*) FROM source_questions") != 10 || sqlCount(t, c, "SELECT id_duplicates FROM collection_runs") != 10 {
		t.Fatal("再次获取的重复来源没有过滤")
	}
}

func TestQuotaDayChangesWithoutBorrowing(t *testing.T) {
	c, api, _ := fixture(t)
	ctx := context.Background()
	checks := 0
	api.onQuota = func() (Quota, error) {
		checks++
		q := api.quota
		if checks >= 2 {
			q.Date = "2026-11-05"
		}
		return q, nil
	}
	if err := c.Tick(ctx, false); err != nil {
		t.Fatal(err)
	}
	if len(api.calls) != 0 {
		t.Fatal("用新额度补旧日")
	}
	var status string
	if err := c.Store.DB.QueryRow("SELECT status FROM collection_runs WHERE quota_date='2026-11-04'").Scan(&status); err != nil || status != "date_changed" {
		t.Fatal("旧日未明确结束", status, err)
	}
}

func TestBeijingScheduleAndNoConcurrentRun(t *testing.T) {
	before := time.Date(2026, 11, 3, 21, 59, 0, 0, time.UTC)
	after := before.Add(time.Minute)
	if Due(before, "06:00") || !Due(after, "06:00") || NextSchedule(after, "06:00").Sub(after) != 24*time.Hour {
		t.Fatal("调度使用了主机时区")
	}
	c, api, _ := fixture(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	api.onQuota = func() (Quota, error) {
		close(entered)
		<-release
		q := api.quota
		q.Used = 200
		q.Remaining = 0
		return q, nil
	}
	go func() { done <- c.Tick(context.Background(), false) }()
	<-entered
	if err := c.Tick(context.Background(), false); !errors.Is(err, ErrBusy) {
		t.Fatal("允许并发采集", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
