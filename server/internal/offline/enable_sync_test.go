package offline

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/starter"
	"quizlock.local/server/internal/storage"
	"quizlock.local/server/internal/web"
)

func TestLocalAndStartupEnableUploadAfterOfflinePasswordStop(t *testing.T) {
	for _, startup := range []bool{false, true} {
		t.Run(map[bool]string{false: "manual", true: "startup"}[startup], func(t *testing.T) {
			testEnableUpload(t, startup)
		})
	}
}

func testEnableUpload(t *testing.T, startup bool) {
	ctx := context.Background()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := starter.Import(ctx, store); err != nil {
		t.Fatal(err)
	}
	website, err := web.New(store, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	if err != nil {
		t.Fatal(err)
	}
	website.Licenses.Verifier = license.Verifier{PublicKey: testLicensePublic}
	server := httptest.NewServer(website.Handler())
	defer server.Close()
	devices := device.Service{Store: store}
	invite, err := devices.Invite(ctx, "本机重新启动", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	e, clock := openTest(t)
	if err := e.Configure(ctx, Configuration{Network: Network{ServerURL: server.URL, RegistrationCode: invite.Code}}); err != nil {
		t.Fatal(err)
	}
	if err := e.Heartbeat(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	previous := status(t, e)
	if valid, err := e.Password(ctx, "test-only-password-4421"); err != nil || !valid {
		t.Fatal(valid, err)
	}
	if err := e.Restored(ctx, previous.CycleID); err != nil {
		t.Fatal(err)
	}
	if startup {
		directory := e.directory
		if err := e.Close(); err != nil {
			t.Fatal(err)
		}
		e, err = Open(directory, clock)
		if err != nil {
			t.Fatal(err)
		}
		defer e.Close()
		e.LicenseVerifier = license.Verifier{PublicKey: testLicensePublic}
		if err := e.Start(ctx); err != nil {
			t.Fatal(err)
		}
	} else if err := e.Enable(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	current := status(t, e)
	for range 2 {
		if err := e.Heartbeat(ctx, "test"); err != nil {
			t.Fatal("补报本机启用", err)
		}
	}
	reported, err := devices.Get(ctx, e.state.DeviceID)
	if err != nil || reported.ActualMode != "enabled" || reported.DesiredMode != "enabled" || reported.Phase != "Counting" || reported.CycleID != current.CycleID || reported.LocalSequence != 2 || len(e.state.Events) != 0 {
		t.Fatal("启停顺序或确认清理错误", reported, err)
	}
}
