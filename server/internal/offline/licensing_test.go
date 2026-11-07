package offline

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/testfixture"
)

func TestUnlicensedLocksWithoutQuestionsAndPasswordRemainsAvailable(t *testing.T) {
	ctx := context.Background()
	clock := newClock()
	e, err := Open(t.TempDir(), clock)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Configure(ctx, Configuration{Password: "test-only-password-4421"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	clock.advance(300 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	s := status(t, e)
	view, err := e.Current(ctx, s.Token)
	if err != nil || !s.LockOnly || !view.LockOnly || view.Question != nil || view.Passed {
		t.Fatal("未授权设备出题或错误通过", view, err)
	}
	if _, err := e.Answer(ctx, s.Token, quiz.AnswerInput{RequestID: "fake", AssignmentID: "fake", ChoiceIDs: []string{"A"}}); !errors.Is(err, license.ErrRequired) {
		t.Fatal("未授权仍接受答案", err)
	}
	clock.advance(restDuration)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if e.Authorized(s.Token) || status(t, e).Phase == "Restoring" || status(t, e).RestoreAuthorized {
		t.Fatal("未授权锁屏被休息计时解开")
	}
	var count int
	if err := e.DB.QueryRow("SELECT count(*) FROM pending_answers").Scan(&count); err != nil || count != 0 {
		t.Fatal("无题锁屏产生作答统计", count, err)
	}
	if ok, err := e.Password(ctx, "test-only-password-4421"); err != nil || !ok {
		t.Fatal("未授权密码解锁被拒绝", err)
	}
	if !status(t, e).RestoreAuthorized {
		t.Fatal("未授权密码没有产生恢复授权")
	}
	if err := e.Restored(ctx, s.CycleID); err != nil {
		t.Fatal(err)
	}
	activateTest(t, e)
	if s := status(t, e); s.Mode != "suspended" || s.Phase != "Exempt" || !s.License.Authorized {
		t.Fatal("激活改变了持续停用状态", s)
	}
}

func TestLocalSettingsRangeAndPasswordChangeDoNotUnlock(t *testing.T) {
	ctx := context.Background()
	e, clock := openTest(t)
	store := testfixture.Questions(t)
	delta, err := catalog.Changes(ctx, store, catalog.Cursor{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	base, _, _ := e.Cursor(ctx)
	delta.Requested = base
	if err := e.ApplyDelta(ctx, delta); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	clock.advance(120 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	before := status(t, e)
	input := SettingsInput{UseLocal: true, Policy: quiz.Policy{IntervalSeconds: 600, QuestionScopes: []quiz.Scope{{Grades: []int{2}, SubjectIDs: []int{2}, Semesters: []string{"upper"}, LessonRange: &quiz.LessonRange{FromLessonID: 110, ToLessonID: 101}}}}}
	if err := e.SaveSettings(ctx, "wrong", input); err == nil {
		t.Fatal("错误密码修改了设置")
	}
	if err := e.SaveSettings(ctx, "test-only-password-4421", input); err != nil {
		t.Fatal(err)
	}
	after := status(t, e)
	if after.CycleID != before.CycleID || after.RemainingSeconds != before.RemainingSeconds || after.RestoreAuthorized || after.Mode != "enabled" || after.IntervalSeconds != 300 {
		t.Fatal("设置中断当前周期", before, after)
	}
	settings, err := e.Settings(ctx)
	if err != nil || !settings.UseLocal || len(settings.Policy.QuestionScopes[0].LessonIDs) != 3 || settings.Policy.QuestionScopes[0].LessonIDs[0] != 110 {
		t.Fatal("课次范围没有按目录位置解析", settings, err)
	}
	invalid := input
	invalid.Policy.QuestionScopes = []quiz.Scope{{LessonRange: &quiz.LessonRange{FromLessonID: 101, ToLessonID: 110}}}
	if err := e.SaveSettings(ctx, "test-only-password-4421", invalid); err == nil {
		t.Fatal("接受逆序课次")
	}
	if err := e.ChangePassword(ctx, "wrong", "changed-password-4421"); err == nil {
		t.Fatal("错误旧密码被接受")
	}
	if err := e.ChangePassword(ctx, "test-only-password-4421", "changed-password-4421"); err != nil {
		t.Fatal(err)
	}
	if after := status(t, e); after.CycleID != before.CycleID || after.Mode != "enabled" || after.RestoreAuthorized {
		t.Fatal("改密码导致解锁或停用", after)
	}
	if ok, _ := e.Password(ctx, "test-only-password-4421"); ok {
		t.Fatal("旧密码仍然可用")
	}
	if ok, err := e.Password(ctx, "changed-password-4421"); !ok || err != nil {
		t.Fatal("新密码不能解锁", err)
	}
}

func TestOnlineTimeOffsetSurvivesDisconnectAndRestart(t *testing.T) {
	ctx := context.Background()
	clock := newClock()
	directory := filepath.Join(t.TempDir(), "client")
	e, err := Open(directory, clock)
	if err != nil {
		t.Fatal(err)
	}
	activateTest(t, e)
	serverTime := clock.Now().Add(10 * time.Minute).Format(time.RFC3339Nano)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-device-token" {
			t.Error("校时未使用设备身份")
		}
		json.NewEncoder(w).Encode(device.SyncResult{ServerTime: serverTime, Policy: quiz.Policy{IntervalSeconds: 300, PolicyVersion: 1}})
	}))
	defer server.Close()
	e.network = Network{ServerURL: server.URL}
	e.state.DeviceID, e.state.DeviceToken = "test-device", "test-device-token"
	if err := e.Heartbeat(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	if e.state.TimeOffset != int64(10*time.Minute) {
		t.Fatal("正偏移不正确", e.state.TimeOffset)
	}
	serverTime = "invalid"
	if err := e.Heartbeat(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	if e.state.TimeOffset != int64(10*time.Minute) {
		t.Fatal("无效服务器时间覆盖校准")
	}
	serverTime = clock.Now().Add(-3 * time.Minute).Format(time.RFC3339Nano)
	if err := e.Heartbeat(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	if e.state.TimeOffset != int64(-3*time.Minute) {
		t.Fatal("负偏移不正确")
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(directory, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.state.TimeOffset != int64(-3*time.Minute) || again.state.CalibratedAt.IsZero() {
		t.Fatal("重启丢失校准偏移")
	}
}
