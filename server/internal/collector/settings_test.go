package collector

import (
	"context"
	"net/url"
	"testing"

	"quizlock.local/server/internal/storage"
)

func TestNoSourceIsIncompleteAndAlreadyUsedQuotaIsNotFetchedAgain(t *testing.T) {
	c, api, _ := fixture(t)
	ctx := context.Background()
	api.quota.Used = 180
	api.quota.Remaining = 20
	api.onQuestions = func(params url.Values) ([]byte, error) { return api.page(params, 0), nil }
	if err := c.Tick(ctx, false); err != nil {
		t.Fatal(err)
	}
	runs, _ := Runs(ctx, c.Store)
	if runs[0].Status != "waiting" || runs[0].Remaining != 20 || runs[0].Fetched != 0 {
		t.Fatal("空题源被误报成功", runs)
	}
	other, api2, _ := fixture(t)
	api2.quota.Used = 180
	api2.quota.Remaining = 20
	if err := other.Tick(ctx, false); err != nil {
		t.Fatal(err)
	}
	runs, _ = Runs(ctx, other.Store)
	if runs[0].Fetched != 20 || runs[0].Status != "complete" {
		t.Fatal("重复获取其他调用已经消耗的额度", runs)
	}
}

func TestCollectionSettingsValidationAndPersistence(t *testing.T) {
	c, _, _ := fixture(t)
	ctx := context.Background()
	for _, s := range []Settings{{Enabled: true, Schedule: "25:00", Subjects: []int{1}}, {Enabled: true, Schedule: "06:00"}, {Enabled: true, Schedule: "06:00", Subjects: []int{99}}} {
		if err := SaveSettings(ctx, c.Store, s); err == nil {
			t.Fatal("无效采集设置被保存", s)
		}
	}
	s := Settings{Enabled: false, Schedule: "07:10", Subjects: []int{2, 1, 2}}
	if err := SaveSettings(ctx, c.Store, s); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(c.Store.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	s, err = LoadSettings(ctx, reopened)
	if err != nil || s.Enabled || s.Schedule != "07:10" || len(s.Subjects) != 2 {
		t.Fatal("采集设置重启丢失", s, err)
	}
}
