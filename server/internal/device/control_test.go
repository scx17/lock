package device_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/testfixture"
)

func register(t *testing.T, s *device.Service, name string) (device.Registration, device.SyncInput) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	invite, err := s.Invite(ctx, name, now)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Register(ctx, invite.Code, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Register(ctx, invite.Code, now); err == nil {
		t.Fatal("登记凭据重复使用")
	}
	in := device.SyncInput{Mode: "suspended", SuspensionID: r.Device.SuspensionID, ReceivedVersion: 1, PasswordReady: true, Phase: "Exempt"}
	if _, err := s.Sync(ctx, r.Device.ID, in, now); err != nil {
		t.Fatal(err)
	}
	return r, in
}
func TestRegistrationAndPolicyVersionsRemainIndependent(t *testing.T) {
	store := testfixture.Questions(t)
	s := device.Service{Store: store}
	ctx := context.Background()
	now := time.Now()
	expired, err := s.Invite(ctx, "过期设备", now.Add(-11*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Register(ctx, expired.Code, now); err == nil {
		t.Fatal("接受过期登记")
	}
	a, in := register(t, &s, "设备 A")
	b, _ := register(t, &s, "设备 B")
	if a.Token == b.Token {
		t.Fatal("设备未使用独立凭据")
	}
	authenticated, err := s.Authenticate(ctx, a.Token)
	if err != nil || authenticated.ID != a.Device.ID {
		t.Fatal("身份认证错误", err)
	}
	preview, err := s.SavePolicy(ctx, a.Device.ID, quiz.Policy{IntervalSeconds: 600, PolicyVersion: 1})
	if err != nil || preview.Policy.PolicyVersion != 2 {
		t.Fatal(err)
	}
	if _, err := s.SavePolicy(ctx, a.Device.ID, quiz.Policy{IntervalSeconds: 900, PolicyVersion: 1}); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("旧版本覆盖新策略", err)
	}
	result, err := s.Sync(ctx, a.Device.ID, in, now)
	if err != nil || result.Policy.IntervalSeconds != 600 || result.Device.ActualMode != "suspended" || result.Device.ControlRevision != 0 || result.Device.AppliedVersion != 0 {
		t.Fatalf("普通策略改变控制或生效状态: %+v %v", result, err)
	}
	other, err := s.Get(ctx, b.Device.ID)
	if err != nil || other.PolicyVersion != 1 {
		t.Fatal("设备策略串用", err)
	}
	if _, err := store.DB.Exec("UPDATE questions SET status='withdrawn'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Command(ctx, a.Device.ID, device.CommandInput{OperationID: "empty", Kind: "enable", SuspensionID: a.Device.SuspensionID}); err != nil {
		t.Fatal("无题设备不能启用无题锁屏", err)
	}
}

func TestForceSuspendIgnoresLicensePasswordAndStaleControlVersion(t *testing.T) {
	store := testfixture.Questions(t)
	s := device.Service{Store: store}
	ctx := context.Background()
	invite, err := s.Invite(ctx, "无条件解锁", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	registered, err := s.Register(ctx, invite.Code, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Command(ctx, registered.Device.ID, device.CommandInput{OperationID: "force-1", Kind: "suspend", ControlRevision: 999})
	if err != nil {
		t.Fatal("未授权且密码未知时不能解锁", err)
	}
	second, err := s.Command(ctx, registered.Device.ID, device.CommandInput{OperationID: "force-2", Kind: "suspend", ControlRevision: 0})
	if err != nil || second.Revision != first.Revision+1 {
		t.Fatal("旧页面版本阻止解锁", second, err)
	}
}

func TestLocalSuspensionSupersedesOldEnableAndDelayedEvents(t *testing.T) {
	store := testfixture.Questions(t)
	s := device.Service{Store: store}
	ctx := context.Background()
	now := time.Now()
	r, in := register(t, &s, "设备 A")
	id := r.Device.ID
	oldInput := device.CommandInput{OperationID: "old-enable", Kind: "enable", SuspensionID: in.SuspensionID}
	old, err := s.Command(ctx, id, oldInput)
	if err != nil {
		t.Fatal(err)
	}
	repeat, err := s.Command(ctx, id, oldInput)
	if err != nil || repeat.Revision != old.Revision {
		t.Fatal("控制请求不幂等", err)
	}
	in.SuspensionID = "offline-suspension"
	in.Events = []device.Event{{EventID: "event-1", Sequence: 1, Kind: "password_suspend", SuspensionID: in.SuspensionID}}
	result, err := s.Sync(ctx, id, in, now)
	if err != nil || result.Command != nil || result.Device.DesiredMode != "suspended" {
		t.Fatalf("旧启用覆盖新停用: %+v %v", result, err)
	}
	in.Events = nil
	in.Receipts = []device.Receipt{{OperationID: old.OperationID, Revision: old.Revision, Status: "conflict"}}
	if _, err := s.Sync(ctx, id, in, now); err != nil {
		t.Fatal(err)
	}
	next, err := s.Command(ctx, id, device.CommandInput{OperationID: "new-enable", Kind: "enable", ControlRevision: old.Revision, SuspensionID: in.SuspensionID})
	if err != nil {
		t.Fatal(err)
	}
	in.Mode, in.SuspensionID, in.ExecutedRevision, in.AppliedVersion, in.Phase = "enabled", "", next.Revision, 1, "Counting"
	in.Receipts = []device.Receipt{{OperationID: next.OperationID, Revision: next.Revision, Status: "executed"}}
	if _, err := s.Sync(ctx, id, in, now); err != nil {
		t.Fatal(err)
	}
	// 延迟到达的旧密码事件不覆盖已经明确执行的较新启用。
	in.Receipts = nil
	in.Events = []device.Event{{EventID: "delayed", Sequence: 2, Kind: "password_suspend", SuspensionID: "old-delayed", ControlRevision: 0}}
	result, err = s.Sync(ctx, id, in, now)
	if err != nil || result.Device.ActualMode != "enabled" {
		t.Fatalf("延迟事件覆盖新控制: %+v %v", result, err)
	}
	in.Mode, in.SuspensionID, in.Phase = "suspended", "fresh-suspension", "Exempt"
	in.Events = []device.Event{{EventID: "event-3", Sequence: 3, Kind: "password_suspend", SuspensionID: in.SuspensionID, ControlRevision: next.Revision}}
	result, err = s.Sync(ctx, id, in, now)
	if err != nil || result.Device.ActualMode != "suspended" {
		t.Fatal("新密码事件未停用", err)
	}
	result2, err := s.Sync(ctx, id, in, now)
	if err != nil || result2.Device.LocalSequence != result.Device.LocalSequence {
		t.Fatal("重复事件不幂等", err)
	}
}

func TestSupersededCommandReceiptAndRestoreAlignment(t *testing.T) {
	store := testfixture.Questions(t)
	s := device.Service{Store: store}
	ctx := context.Background()
	now := time.Now()
	r, in := register(t, &s, "设备 A")
	id := r.Device.ID
	first, err := s.Command(ctx, id, device.CommandInput{OperationID: "suspend-first", Kind: "suspend"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Command(ctx, id, device.CommandInput{OperationID: "enable-next", Kind: "enable", ControlRevision: first.Revision, SuspensionID: in.SuspensionID})
	if err != nil {
		t.Fatal(err)
	}
	in.SuspensionID = first.SuspensionID
	in.ExecutedRevision = first.Revision
	in.Receipts = []device.Receipt{{OperationID: first.OperationID, Revision: first.Revision, Status: "executed"}}
	result, err := s.Sync(ctx, id, in, now)
	if err != nil || result.Command != nil || result.Device.ActualMode != "suspended" {
		t.Fatalf("已执行的旧操作回执未对齐: %+v %v", result, err)
	}
	in.Receipts = nil
	in.ExecutedRevision = 50
	in.SuspensionID = "persisted-after-restore"
	result, err = s.Sync(ctx, id, in, now)
	if err != nil || result.Device.ControlRevision != 50 || result.Device.SuspensionID != in.SuspensionID {
		t.Fatal("恢复旧库后未对齐设备版本", err)
	}
	command, err := s.Command(ctx, id, device.CommandInput{OperationID: "after-restore", Kind: "suspend", ControlRevision: 50})
	if err != nil || command.Revision != 51 {
		t.Fatal("恢复后控制版本回退", err)
	}
}

func TestOfflineEnableReceiptCannotOverrideLaterPasswordEvent(t *testing.T) {
	store := testfixture.Questions(t)
	s := device.Service{Store: store}
	ctx, now := context.Background(), time.Now()
	r, input := register(t, &s, "离线设备")
	command, err := s.Command(ctx, r.Device.ID, device.CommandInput{OperationID: "enable-before-offline", Kind: "enable", SuspensionID: input.SuspensionID})
	if err != nil {
		t.Fatal(err)
	}
	input.ExecutedRevision = command.Revision
	input.SuspensionID = "password-after-enable"
	input.Events = []device.Event{{EventID: "password-offline", Sequence: 1, Kind: "password_suspend", SuspensionID: input.SuspensionID, ControlRevision: command.Revision}}
	input.Receipts = []device.Receipt{{OperationID: command.OperationID, Revision: command.Revision, Status: "executed"}}
	result, err := s.Sync(ctx, r.Device.ID, input, now)
	if err != nil || result.Device.ActualMode != "suspended" || result.Device.DesiredMode != "suspended" || result.Device.SuspensionID != input.SuspensionID || result.Device.ExecutedRevision != command.Revision {
		t.Fatalf("补报的旧启用回执覆盖较新密码停用: %+v %v", result, err)
	}
	if _, err := s.Sync(ctx, r.Device.ID, input, now); err != nil {
		t.Fatal("联合补报不幂等", err)
	}
}
