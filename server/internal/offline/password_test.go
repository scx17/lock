package offline

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestConfigureSixDigitPasswordSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	clock := newClock()
	e, err := Open(directory, clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e != nil {
			e.Close()
		}
	})
	if err := e.Configure(ctx, Configuration{Password: "123456"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	clock.advance(23 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	before := status(t, e)
	for _, invalid := range []string{"12345", strings.Repeat("x", 73)} {
		if err := e.Configure(ctx, Configuration{Password: invalid}); err == nil {
			t.Fatal("接受了长度越界的配置密码")
		}
	}
	if err := e.Configure(ctx, Configuration{Password: "654321"}); err != nil {
		t.Fatal(err)
	}
	after := status(t, e)
	if after.CycleID != before.CycleID || after.Phase != before.Phase || after.Mode != before.Mode || after.RemainingSeconds != before.RemainingSeconds || after.RestoreAuthorized {
		t.Fatal("重设密码改变了当前周期或启停状态")
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	e, err = Open(directory, clock)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.Password(ctx, "123456"); err != nil || ok {
		t.Fatal("重启后旧密码仍然可用", err)
	}
	if ok, err := e.Password(ctx, "654321"); err != nil || !ok {
		t.Fatal("重启后六位密码无法解锁", err)
	}
}

func TestChangeToSixDigitPasswordKeepsCycle(t *testing.T) {
	ctx := context.Background()
	e, clock := openTest(t)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	clock.advance(23 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	before := status(t, e)
	if err := e.ChangePassword(ctx, "wrong-password", "654321"); err == nil {
		t.Fatal("错误旧密码被接受")
	}
	for _, invalid := range []string{"", "12345", strings.Repeat("x", 73)} {
		if err := e.ChangePassword(ctx, "test-only-password-4421", invalid); err == nil {
			t.Fatal("接受了长度越界的新密码")
		}
	}
	if err := e.ChangePassword(ctx, "test-only-password-4421", "654321"); err != nil {
		t.Fatal(err)
	}
	after := status(t, e)
	if after.CycleID != before.CycleID || after.Phase != before.Phase || after.Mode != before.Mode || after.RemainingSeconds != before.RemainingSeconds || after.RestoreAuthorized {
		t.Fatal("修改密码改变了当前周期或启停状态")
	}
	if ok, err := e.Password(ctx, "test-only-password-4421"); err != nil || ok {
		t.Fatal("修改后旧密码仍然可用", err)
	}
	if ok, err := e.Password(ctx, "654321"); err != nil || !ok {
		t.Fatal("修改后的六位密码无法解锁", err)
	}
}
