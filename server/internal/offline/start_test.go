package offline

import (
	"context"
	"testing"
	"time"

	"quizlock.local/server/internal/license"
)

func TestStartResumesPreviousSuspensionAfterRestart(t *testing.T) {
	e, clock := openTest(t)
	ctx := context.Background()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	previous := status(t, e)
	if ok, err := e.Password(ctx, "test-only-password-4421"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := e.Restored(ctx, previous.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(e.directory, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.LicenseVerifier = license.Verifier{PublicKey: testLicensePublic}
	if s := status(t, reopened); s.Mode != "suspended" {
		t.Fatal("只读取数据库不应启动守护", s)
	}
	if err := reopened.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	started := status(t, reopened)
	if started.Mode != "enabled" || started.Phase != "Counting" || started.RemainingSeconds != 300 || started.CycleID == previous.CycleID || !started.License.Authorized {
		t.Fatal("重启没有恢复守护或丢失授权", started)
	}
	events := reopened.state.Events
	if len(events) != 2 || events[0].Kind != "password_suspend" || events[1].Kind != "local_enable" || events[1].Sequence <= events[0].Sequence || reopened.state.SuspensionID != "" {
		t.Fatal("启动没有按顺序补报重新启用", events)
	}
	clock.advance(300 * time.Second)
	if err := reopened.Tick(ctx); err != nil || status(t, reopened).Phase != "StartingQuiz" {
		t.Fatal("重新运行后五分钟未出题", err)
	}
}

func TestStartKeepsRestoreAuthorizationUntilDesktopRestored(t *testing.T) {
	e, clock := openTest(t)
	ctx := context.Background()
	e.Tick(ctx)
	clock.advance(300 * time.Second)
	e.Tick(ctx)
	locked := status(t, e)
	if ok, err := e.Password(ctx, "test-only-password-4421"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	e.Close()
	reopened, err := Open(e.directory, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.LicenseVerifier = license.Verifier{PublicKey: testLicensePublic}
	if err := reopened.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if s := status(t, reopened); s.Mode != "enabled" || s.Phase != "Restoring" || s.CycleID != locked.CycleID || !reopened.Authorized(locked.Token) {
		t.Fatal("重新运行破坏了原答题桌面的恢复授权", s)
	}
	if err := reopened.Restored(ctx, locked.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if s := status(t, reopened); s.Mode != "enabled" || s.Phase != "Counting" || s.RemainingSeconds != 300 || s.CycleID == locked.CycleID || reopened.Authorized(locked.Token) {
		t.Fatal("桌面恢复后没有开始新周期", s)
	}
}

func TestStartKeepsEnabledCycleRewardsAndIsIdempotent(t *testing.T) {
	e, clock := openTest(t)
	ctx := context.Background()
	e.Tick(ctx)
	e.state.QuizBonus, e.state.NextQuizBonus, e.state.RestBonus = 300, 600, 900
	clock.advance(120 * time.Second)
	e.Tick(ctx)
	before := status(t, e)
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if s := status(t, e); s.CycleID != before.CycleID || s.RemainingSeconds != before.RemainingSeconds || e.state.QuizBonus != 300 || e.state.NextQuizBonus != 600 || e.state.RestBonus != 900 || len(e.state.Events) != 0 {
		t.Fatal("启动重置了已启用周期、奖励或重复产生事件", s)
	}
}

func TestStartBeforePasswordSetupDoesNotBeginGuard(t *testing.T) {
	e, err := Open(t.TempDir(), newClock())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := status(t, e); s.Phase != "NotReady" || s.PasswordReady || s.CycleID != "" || len(e.state.Events) != 0 {
		t.Fatal("未配置恢复密码就开始锁屏", s)
	}
}
