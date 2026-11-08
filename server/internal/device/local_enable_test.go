package device_test

import (
	"context"
	"testing"
	"time"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/testfixture"
)

func TestLocalEnableIsOrderedAndIdempotent(t *testing.T) {
	store := testfixture.Questions(t)
	service := device.Service{Store: store}
	registered, input := register(t, &service, "本机启用")
	ctx, now := context.Background(), time.Now()
	input.Mode, input.SuspensionID, input.Phase = "enabled", "", "Counting"
	input.Events = []device.Event{{EventID: "local-start", Sequence: 1, Kind: "local_enable"}}
	result, err := service.Sync(ctx, registered.Device.ID, input, now)
	if err != nil || result.Device.ActualMode != "enabled" || result.Device.DesiredMode != "enabled" || result.Device.SuspensionID != "" {
		t.Fatal(result, err)
	}
	questions := quiz.Service{Store: store}
	session, err := questions.Create(ctx, registered.Device.ID, "started-cycle", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, registered.Device.ID, input, now); err != nil {
		t.Fatal(err)
	}
	if current, err := questions.Get(ctx, registered.Device.ID, session.ID); err != nil || current.State != "active" {
		t.Fatal("重复启用事件取消了当前题目", current, err)
	}
}

func TestOfflineSuspendAndEnableCancelOnlyPreviousSession(t *testing.T) {
	store := testfixture.Questions(t)
	service := device.Service{Store: store}
	registered, input := register(t, &service, "离线启停")
	ctx, now := context.Background(), time.Now()
	input.Mode, input.SuspensionID = "enabled", ""
	input.Events = []device.Event{{EventID: "start-1", Sequence: 1, Kind: "local_enable"}}
	if _, err := service.Sync(ctx, registered.Device.ID, input, now); err != nil {
		t.Fatal(err)
	}
	questions := quiz.Service{Store: store}
	previous, err := questions.Create(ctx, registered.Device.ID, "previous-cycle", 1)
	if err != nil {
		t.Fatal(err)
	}
	input.Events = []device.Event{
		{EventID: "stop-2", Sequence: 2, Kind: "password_suspend", SuspensionID: "offline-stop"},
		{EventID: "start-3", Sequence: 3, Kind: "local_enable"},
	}
	if _, err := service.Sync(ctx, registered.Device.ID, input, now); err != nil {
		t.Fatal(err)
	}
	if current, err := questions.Get(ctx, registered.Device.ID, previous.ID); err != nil || current.State != "cancelled" {
		t.Fatal("离线停用再启用没有取消旧题目", current, err)
	}
	next, err := questions.Create(ctx, registered.Device.ID, "next-cycle", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, registered.Device.ID, input, now); err != nil {
		t.Fatal(err)
	}
	if current, err := questions.Get(ctx, registered.Device.ID, next.ID); err != nil || current.State != "active" {
		t.Fatal("重放旧停用事件取消了新周期", current, err)
	}
}

func TestLocalEnableAfterExecutedRemoteStopWinsJointReceipt(t *testing.T) {
	store := testfixture.Questions(t)
	service := device.Service{Store: store}
	registered, input := register(t, &service, "远程停用后本机启用")
	ctx, now := context.Background(), time.Now()
	input.Mode, input.SuspensionID = "enabled", ""
	input.Events = []device.Event{{EventID: "first-start", Sequence: 1, Kind: "local_enable"}}
	if _, err := service.Sync(ctx, registered.Device.ID, input, now); err != nil {
		t.Fatal(err)
	}
	questions := quiz.Service{Store: store}
	previous, err := questions.Create(ctx, registered.Device.ID, "before-remote-stop", 1)
	if err != nil {
		t.Fatal(err)
	}
	command, err := service.Command(ctx, registered.Device.ID, device.CommandInput{OperationID: "stop-remote", Kind: "suspend"})
	if err != nil {
		t.Fatal(err)
	}
	input.Mode, input.SuspensionID, input.ExecutedRevision = "enabled", "", command.Revision
	input.Events = []device.Event{{EventID: "start-after-stop", Sequence: 2, Kind: "local_enable", ControlRevision: command.Revision}}
	input.Receipts = []device.Receipt{{OperationID: command.OperationID, Revision: command.Revision, Status: "executed"}}
	result, err := service.Sync(ctx, registered.Device.ID, input, now)
	if err != nil || result.Device.ActualMode != "enabled" || result.Device.DesiredMode != "enabled" || result.Device.ExecutedRevision != command.Revision {
		t.Fatal("旧停用回执覆盖较新的本机启用", result, err)
	}
	if current, err := questions.Get(ctx, registered.Device.ID, previous.ID); err != nil || current.State != "cancelled" {
		t.Fatal("联合回执保留了停用前的题目", current, err)
	}
	if _, err := questions.Create(ctx, registered.Device.ID, "after-local-start", 1); err != nil {
		t.Fatal(err)
	}
}

func TestNewerRemoteStopWinsEarlierLocalEnable(t *testing.T) {
	store := testfixture.Questions(t)
	service := device.Service{Store: store}
	registered, input := register(t, &service, "本机启用后远程停用")
	ctx, now := context.Background(), time.Now()
	command, err := service.Command(ctx, registered.Device.ID, device.CommandInput{OperationID: "new-remote-stop", Kind: "suspend"})
	if err != nil {
		t.Fatal(err)
	}
	input.Mode, input.SuspensionID, input.ExecutedRevision = "suspended", command.SuspensionID, command.Revision
	input.Events = []device.Event{{EventID: "earlier-start", Sequence: 1, Kind: "local_enable"}}
	input.Receipts = []device.Receipt{{OperationID: command.OperationID, Revision: command.Revision, Status: "executed"}}
	result, err := service.Sync(ctx, registered.Device.ID, input, now)
	if err != nil || result.Device.ActualMode != "suspended" || result.Device.DesiredMode != "suspended" || result.Device.SuspensionID != command.SuspensionID {
		t.Fatal("旧本机启用覆盖新远程停用", result, err)
	}
}

func TestLocalEnableRequiresRecoveryPasswordAndEmptySuspension(t *testing.T) {
	for _, test := range []struct {
		name       string
		ready      bool
		suspension string
	}{{"no-password", false, ""}, {"invalid-suspension", true, "bad"}} {
		t.Run(test.name, func(t *testing.T) {
			store := testfixture.Questions(t)
			service := device.Service{Store: store}
			registered, input := register(t, &service, "无效本机启用")
			input.PasswordReady = test.ready
			input.Events = []device.Event{{EventID: "invalid", Sequence: 1, Kind: "local_enable", SuspensionID: test.suspension}}
			if _, err := service.Sync(context.Background(), registered.Device.ID, input, time.Now()); err == nil {
				t.Fatal("接受了无效启用")
			}
			var count int
			if err := store.DB.QueryRow("SELECT count(*) FROM device_events WHERE device_id=?", registered.Device.ID).Scan(&count); err != nil || count != 0 {
				t.Fatal("无效启用留下事件记录", err)
			}
		})
	}
}
