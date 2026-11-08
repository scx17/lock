package offline

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestEnableAfterPasswordStopStartsFreshCycleAndPersists(t *testing.T) {
	e, clock := openTest(t)
	ctx := context.Background()
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	previous := status(t, e)
	if valid, err := e.Password(ctx, "test-only-password-4421"); err != nil || !valid {
		t.Fatal(valid, err)
	}
	if err := e.Enable(ctx); err == nil {
		t.Fatal("桌面尚未恢复即启用")
	}
	if !e.Authorized(e.state.Token) {
		t.Fatal("过早启用破坏了桌面恢复授权")
	}
	if err := e.Restored(ctx, previous.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := e.Enable(ctx); err != nil {
		t.Fatal("无密码本机启用失败", err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	started := status(t, e)
	if started.Mode != "enabled" || started.Phase != "Counting" || started.CycleID == previous.CycleID || started.RemainingSeconds != 300 {
		t.Fatal(started)
	}
	if len(e.state.Events) != 2 || e.state.Events[0].Kind != "password_suspend" || e.state.Events[1].Kind != "local_enable" || e.state.Events[1].Sequence <= e.state.Events[0].Sequence {
		t.Fatal("启停补报顺序错误", e.state.Events)
	}
	clock.advance(time.Minute)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Enable(ctx); err != nil {
		t.Fatal(err)
	}
	if current := status(t, e); current.CycleID != started.CycleID || current.RemainingSeconds != 240 || len(e.state.Events) != 2 {
		t.Fatal("重复启用重置了周期", current)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(e.directory, clock)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if current := status(t, reopened); current.Mode != "enabled" || current.CycleID != started.CycleID || current.RemainingSeconds != 240 || len(reopened.state.Events) != 2 {
		t.Fatal("重启没有保留启用和周期", current)
	}
}

func TestEnableCannotResetLockedCycle(t *testing.T) {
	e, clock := openTest(t)
	ctx := context.Background()
	e.Tick(ctx)
	clock.advance(300 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	locked := status(t, e)
	if err := e.Started(ctx, locked.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := e.Enable(ctx); err != nil {
		t.Fatal(err)
	}
	if current := status(t, e); current.Phase != "Locked" || current.CycleID != locked.CycleID || current.RestoreAuthorized || len(e.state.Events) != 0 {
		t.Fatal("启用绕过了当前锁屏", current)
	}
}

func TestEnableRejectsMissingPasswordAndInstallingUpdate(t *testing.T) {
	ctx := context.Background()
	e, err := Open(t.TempDir(), newClock())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err := e.Enable(ctx); err == nil {
		t.Fatal("未配置恢复密码也能启用")
	}
	if err := e.Configure(ctx, Configuration{Password: "test-password-123"}); err != nil {
		t.Fatal(err)
	}
	if valid, err := e.Password(ctx, "test-password-123"); err != nil || !valid {
		t.Fatal(valid, err)
	}
	e.state.Update.State = "installing"
	before, _ := json.Marshal(e.state)
	if err := e.Enable(ctx); err == nil {
		t.Fatal("安装中改变了启停状态")
	}
	after, _ := json.Marshal(e.state)
	if string(before) != string(after) {
		t.Fatal("拒绝启用仍改变了状态")
	}
}
