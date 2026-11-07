package offline

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
)

var testLicensePublic, testLicensePrivate, _ = ed25519.GenerateKey(rand.Reader)

func activateTest(t *testing.T, e *Engine) {
	t.Helper()
	e.LicenseVerifier = license.Verifier{PublicKey: testLicensePublic}
	code, err := license.Sign(license.Claims{Version: 1, LicenseID: "offline-test", ProductID: license.ProductID, MachineID: e.machineID, Term: "perpetual", IssuedAt: e.Clock.Now(), StartsAt: e.Clock.Now()}, testLicensePrivate)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Activate(context.Background(), code); err != nil {
		t.Fatal(err)
	}
}

type testClock struct {
	mu   sync.Mutex
	now  time.Time
	tick int64
	boot string
}

func newClock() *testClock {
	return &testClock{now: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC), boot: "test-boot"}
}
func (c *testClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *testClock) Reading() (string, int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.boot, c.tick, nil
}
func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.tick += int64(d)
	c.mu.Unlock()
}
func openTest(t *testing.T) (*Engine, *testClock) {
	t.Helper()
	clock := newClock()
	engine, err := Open(t.TempDir(), clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { engine.Close() })
	if err := engine.Configure(context.Background(), Configuration{Password: "test-only-password-4421"}); err != nil {
		t.Fatal(err)
	}
	activateTest(t, engine)
	return engine, clock
}
func status(t *testing.T, e *Engine) Status {
	t.Helper()
	s, err := e.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func correctAnswer(t *testing.T, e *Engine, request string) quiz.AnswerInput {
	t.Helper()
	pool, err := readPool(context.Background(), e.DB, e.state.CycleID)
	if err != nil {
		t.Fatal(err)
	}
	answer := pool[e.state.Index].Question.Answer
	input := quiz.AnswerInput{RequestID: request, AssignmentID: e.state.AssignmentID, ChoiceIDs: answer.ChoiceIDs}
	for _, blank := range answer.Blanks {
		input.Blanks = append(input.Blanks, blank[0])
	}
	return input
}
func TestFirstRunOfflineDefaultCycleAndAnswers(t *testing.T) {
	e, c := openTest(t)
	ctx := context.Background()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	initial := status(t, e)
	if initial.IntervalSeconds != 300 || initial.RemainingSeconds != 300 || initial.QuestionCount != 8 || initial.Phase != "Counting" || initial.Connected {
		t.Fatalf("首次离线默认值错误: %+v", initial)
	}
	pool, err := readPool(ctx, e.DB, initial.CycleID)
	if err != nil || len(pool) != 8 {
		t.Fatal("默认未使用全题库", err)
	}
	c.advance(299 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, e).Phase != "Counting" {
		t.Fatal("未到五分钟即锁屏")
	}
	c.advance(time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	locked := status(t, e)
	if locked.Phase != "StartingQuiz" || locked.LockOnly || locked.Token == "" {
		t.Fatal("五分钟未进入答题", locked)
	}
	first, err := e.Current(ctx, locked.Token)
	if err != nil || first.Question == nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(first)
	if strings.Contains(string(raw), `"answer"`) {
		t.Fatal("浏览器获取标准答案")
	}
	c.advance(30 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, e).Phase != "StartingQuiz" || e.Authorized(locked.Token) {
		t.Fatal("未答对却因倒计时解锁")
	}
	wrong := quiz.AnswerInput{RequestID: "wrong", AssignmentID: first.AssignmentID, ChoiceIDs: []string{"X"}}
	next, err := e.Answer(ctx, locked.Token, wrong)
	if err != nil || next.Question == nil || next.Question.ID == first.Question.ID || next.HoldSeconds == nil || *next.HoldSeconds != 30 {
		t.Fatal("离线答错未换题或未重新计时", err)
	}
	replay, err := e.Answer(ctx, locked.Token, wrong)
	if err != nil || replay.AssignmentID != next.AssignmentID || status(t, e).PendingAnswers != 1 {
		t.Fatal("离线重试重复计数", err)
	}
	passed, err := e.Answer(ctx, locked.Token, correctAnswer(t, e, "pass"))
	if err != nil || passed.Passed || !passed.Correct || passed.HoldSeconds == nil || *passed.HoldSeconds != 30 || e.Authorized(locked.Token) {
		t.Fatal("答对后不应立即解锁", err)
	}
	c.advance(29 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if e.Authorized(locked.Token) || status(t, e).Phase == "Restoring" {
		t.Fatal("未满 30 秒就解锁")
	}
	c.advance(time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, e).Phase != "Restoring" || !e.Authorized(locked.Token) {
		t.Fatal("答对满 30 秒未解锁")
	}
	if err := e.Restored(ctx, locked.CycleID); err != nil {
		t.Fatal(err)
	}
	if e.Authorized(locked.Token) {
		t.Fatal("旧周期授权被复用")
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	fresh := status(t, e)
	if fresh.CycleID == initial.CycleID || fresh.RemainingSeconds != 300 {
		t.Fatal("恢复后未从零计时", fresh)
	}
	if _, err := e.Current(ctx, locked.Token); !errors.Is(err, quiz.ErrNotFound) {
		t.Fatal("旧答题令牌仍有效", err)
	}
}

func TestRestLockPausesQuizCountdown(t *testing.T) {
	e, c := openTest(t)
	ctx := context.Background()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	c.advance(100 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, e).Phase != "Counting" || status(t, e).RemainingSeconds != 200 {
		t.Fatal("出题间隔被休息改掉")
	}
	e.state.RestElapsed = int64(restInterval) - int64(50*time.Second)
	c.advance(50 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	resting := status(t, e)
	view, err := e.Current(ctx, resting.Token)
	if err != nil || resting.Phase != "StartingQuiz" || !view.LockOnly || view.Question != nil || view.HoldSeconds == nil || *view.HoldSeconds != int(restDuration/time.Second) {
		t.Fatal("半小时未进入无题休息", resting, view, err)
	}
	if resting.RemainingSeconds != 150 {
		t.Fatal("休息改了出题剩余时间", resting.RemainingSeconds)
	}
	if _, err := e.Answer(ctx, resting.Token, quiz.AnswerInput{RequestID: "rest", AssignmentID: "rest", ChoiceIDs: []string{"A"}}); !errors.Is(err, license.ErrRequired) {
		t.Fatal("休息锁屏接受了答题", err)
	}
	c.advance(restDuration - time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if e.Authorized(resting.Token) {
		t.Fatal("未满 10 分钟就解锁")
	}
	c.advance(time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if !e.Authorized(resting.Token) || !status(t, e).RestoreAuthorized {
		t.Fatal("休息满 10 分钟未解锁")
	}
	if err := e.Restored(ctx, resting.CycleID); err != nil {
		t.Fatal(err)
	}
	resumed := status(t, e)
	if resumed.Phase != "Counting" || resumed.CycleID != resting.CycleID || resumed.RemainingSeconds != 150 || resumed.LockOnly {
		t.Fatal("休息结束没有回到原来的出题倒计时", resumed)
	}
	c.advance(150 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	quizLock := status(t, e)
	question, err := e.Current(ctx, quizLock.Token)
	if err != nil || quizLock.Phase != "StartingQuiz" || quizLock.LockOnly || question.Question == nil {
		t.Fatal("休息后没有按原间隔出题", quizLock, question, err)
	}
}

func TestQuizStillStartsWhenRestIsAlsoDue(t *testing.T) {
	e, c := openTest(t)
	ctx := context.Background()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	c.advance(299 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	e.state.RestElapsed = int64(restInterval) - int64(time.Second)
	c.advance(time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	locked := status(t, e)
	first, err := e.Current(ctx, locked.Token)
	if err != nil || locked.LockOnly || first.Question == nil || first.HoldSeconds == nil || *first.HoldSeconds != 30 {
		t.Fatal("出题和休息同时到期时没有先出题", locked, first, err)
	}
	if _, err := e.Answer(ctx, locked.Token, correctAnswer(t, e, "pass")); err != nil {
		t.Fatal(err)
	}
	c.advance(answerHold)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Restored(ctx, locked.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	resting := status(t, e)
	view, err := e.Current(ctx, resting.Token)
	if err != nil || !view.LockOnly || view.Question != nil || resting.RemainingSeconds != 300 {
		t.Fatal("答完后没有接着休息，或新的出题倒计时被消耗", resting, view, err)
	}
	ok, err := e.Password(ctx, "test-only-password-4421")
	if err != nil || !ok || status(t, e).Mode != "suspended" || !status(t, e).RestoreAuthorized {
		t.Fatal("休息中的管理密码没有解锁", err)
	}
}

func TestOfflinePasswordSuspensionAndRestartPreserveProgress(t *testing.T) {
	e, c := openTest(t)
	ctx := context.Background()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	c.advance(121 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	var path string
	if err := e.DB.QueryRow("PRAGMA database_list").Scan(new(int), new(string), &path); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	c.advance(2 * time.Hour)
	directory := strings.TrimSuffix(path, "client.sqlite3")
	again, err := Open(directory, c)
	if err == nil {
		again.LicenseVerifier = license.Verifier{PublicKey: testLicensePublic}
	}
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if err := again.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, again).RemainingSeconds != 179 {
		t.Fatal("进程重启重置整个间隔")
	}
	correct, err := again.Password(ctx, "test-only-password-4421")
	if err != nil || !correct {
		t.Fatal(err)
	}
	current := status(t, again)
	if current.Mode != "suspended" || !current.RestoreAuthorized {
		t.Fatal("密码未持久停用", current)
	}
	if err := again.Restored(ctx, current.CycleID); err != nil {
		t.Fatal(err)
	}
	c.advance(24 * time.Hour)
	if err := again.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if s := status(t, again); s.Mode != "suspended" || s.Phase != "Exempt" {
		t.Fatal("断网或时间经过重新启用", s)
	}
}

func TestSleepWallClockAndRebootDoNotResetCycle(t *testing.T) {
	e, c := openTest(t)
	ctx := context.Background()
	e.Tick(ctx)
	c.advance(120 * time.Second)
	e.Tick(ctx)
	c.mu.Lock()
	c.now = c.now.Add(8 * time.Hour)
	c.mu.Unlock()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, e).RemainingSeconds != 180 {
		t.Fatal("睡眠或改时被累计为运行")
	}
	c.mu.Lock()
	c.boot = "new-boot"
	c.tick = 0
	c.mu.Unlock()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, e).RemainingSeconds != 180 {
		t.Fatal("重启丢失检查点")
	}
	c.advance(180 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, e).Phase != "StartingQuiz" || status(t, e).LockOnly {
		t.Fatal("恢复检查点后未按剩余时间出题")
	}
}
