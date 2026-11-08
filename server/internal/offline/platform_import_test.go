package offline

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/pbkdf2"
	"quizlock.local/server/internal/quiz"
)

func oldAndroidHash(password string) string {
	salt := []byte("0123456789abcdef")
	return base64.StdEncoding.EncodeToString(salt) + "." + base64.StdEncoding.EncodeToString(pbkdf2.Key([]byte(password), salt, 210000, 32, sha256.New))
}

func TestAndroidImportPreservesSuspensionIdentityAndUpgradesPassword(t *testing.T) {
	ctx := context.Background()
	e, err := OpenWithIdentity(t.TempDir(), newClock(), strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	input := AndroidImport{Network: Network{ServerURL: "http://127.0.0.1:8765"}, Mode: "suspended", SuspensionID: "parent-stop", PasswordHash: oldAndroidHash("123456"), DeviceID: "device-kept", DeviceToken: strings.Repeat("b", 64), LocalSequence: 4, Policy: quiz.Policy{IntervalSeconds: 300}}
	if err := e.ImportAndroid(ctx, input); err != nil {
		t.Fatal(err)
	}
	if current := status(t, e); current.Mode != "suspended" || !current.PasswordReady || e.state.DeviceID != "device-kept" || e.state.EventSequence != 4 {
		t.Fatal(current)
	}
	if valid, err := e.VerifyPassword(ctx, "654321"); err != nil || valid {
		t.Fatal(valid, err)
	}
	if valid, err := e.VerifyPassword(ctx, "123456"); err != nil || !valid {
		t.Fatal(valid, err)
	}
	if bcrypt.CompareHashAndPassword(e.passwordHash, []byte("123456")) != nil || strings.HasPrefix(string(e.passwordHash), androidPasswordPrefix) {
		t.Fatal("没有升级为共用密码算法")
	}
	input.Mode = "enabled"
	if err := e.ImportAndroid(ctx, input); err != nil || e.state.Mode != "suspended" {
		t.Fatal("重复导入覆盖了持久状态", err)
	}
}

func TestAndroidImportPreservesCurrentDeadlineAndRollsBackInvalidState(t *testing.T) {
	ctx := context.Background()
	e, err := OpenWithIdentity(t.TempDir(), newClock(), strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	input := AndroidImport{Mode: "enabled", PasswordHash: oldAndroidHash("测试密码123"), Policy: quiz.Policy{IntervalSeconds: 600}, CyclePolicy: quiz.Policy{IntervalSeconds: 10}, CycleID: "old-cycle", Elapsed: 120 * 1000000000}
	if err := e.ImportAndroid(ctx, input); err == nil {
		t.Fatal("接受了无效当前周期")
	}
	if len(e.passwordHash) != 0 || e.state.CycleID != "" {
		t.Fatal("失败导入没有回滚")
	}
	input.CyclePolicy.IntervalSeconds = 300
	if err := e.ImportAndroid(ctx, input); err != nil {
		t.Fatal(err)
	}
	if current := status(t, e); current.CycleID != "old-cycle" || current.RemainingSeconds != 180 || e.state.PendingPolicy.IntervalSeconds != 600 {
		t.Fatal(current)
	}
	if valid, err := e.VerifyPassword(ctx, "测试密码123"); err != nil || !valid {
		t.Fatal("旧版中文密码无法恢复", err)
	}
}

func TestAndroidImportKeepsReleasedLongPasswordUntilChanged(t *testing.T) {
	e, err := OpenWithIdentity(t.TempDir(), newClock(), strings.Repeat("d", 64))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	password := strings.Repeat("x", 100)
	if err := e.ImportAndroid(context.Background(), AndroidImport{Mode: "suspended", SuspensionID: "stop", PasswordHash: oldAndroidHash(password), Policy: quiz.Policy{IntervalSeconds: 300}}); err != nil {
		t.Fatal(err)
	}
	if valid, err := e.VerifyPassword(context.Background(), password); err != nil || !valid {
		t.Fatal(valid, err)
	}
	if err := e.ChangePassword(context.Background(), password, "123456"); err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword(e.passwordHash, []byte("123456")) != nil {
		t.Fatal("更改密码后仍使用旧格式")
	}
}
