package reminder_test

import (
	"context"
	"testing"
	"time"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/reminder"
	"quizlock.local/server/internal/testfixture"
)

func TestScheduledDeliveryDisplayAndExpiry(t *testing.T) {
	store := testfixture.Questions(t)
	ctx := context.Background()
	now := time.Now().UTC()
	ds := device.Service{Store: store}
	ids := []string{}
	for _, name := range []string{"A", "B"} {
		invite, err := ds.Invite(ctx, name, now)
		if err != nil {
			t.Fatal(err)
		}
		r, err := ds.Register(ctx, invite.Code, now)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, r.Device.ID)
	}
	s := reminder.Service{Store: store}
	send := now.Add(time.Hour)
	if _, err := s.Create(ctx, "测试提醒", ids, send, now); err != nil {
		t.Fatal(err)
	}
	sync := func(id string, receipts []reminder.Receipt, at time.Time) ([]reminder.Message, error) {
		tx, err := store.DB.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		result, err := reminder.Sync(ctx, tx, id, receipts, at)
		if err != nil {
			return nil, err
		}
		return result, tx.Commit()
	}
	if messages, err := sync(ids[0], nil, now); err != nil || len(messages) != 0 {
		t.Fatal("提前投递", err)
	}
	messages, err := sync(ids[0], nil, send)
	if err != nil || len(messages) != 1 || messages[0].State != "delivered" {
		t.Fatal("未按时投递", err)
	}
	delivery := messages[0].DeliveryID
	if _, err := sync(ids[1], []reminder.Receipt{{DeliveryID: delivery, DisplayedAt: send.Add(time.Second)}}, send.Add(time.Second)); err == nil {
		t.Fatal("跨设备展示回执被接受")
	}
	receipts := []reminder.Receipt{{DeliveryID: delivery, DisplayedAt: send.Add(time.Second)}}
	if messages, err := sync(ids[0], receipts, send.Add(2*time.Second)); err != nil || len(messages) != 0 {
		t.Fatal("展示后再次投递", err)
	}
	if _, err := sync(ids[0], receipts, send.Add(3*time.Second)); err != nil {
		t.Fatal("重复展示回执不幂等", err)
	}
	if messages, err := sync(ids[1], nil, send.Add(5*time.Minute)); err != nil || len(messages) != 0 {
		t.Fatal("过期后补投", err)
	}
	items, err := s.List(ctx, send.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, item := range items {
		states[item.DeviceID] = item.State
	}
	if states[ids[0]] != "displayed" || states[ids[1]] != "expired" {
		t.Fatalf("投递与展示状态错误: %+v", states)
	}
	if _, err := s.Create(ctx, "无效设备", []string{ids[0], "missing"}, time.Time{}, now); err == nil {
		t.Fatal("无效目标未原子回滚")
	}
}
