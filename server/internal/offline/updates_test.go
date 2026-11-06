package offline

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"quizlock.local/server/internal/clientupdate"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/storage"
	"quizlock.local/server/internal/web"
)

func updatePackage(t *testing.T, version string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for _, name := range []string{"version.json", "Service/SafeExamBrowser.Service.exe", "Runtime/SafeExamBrowser.exe", "Agent/QuizLock.Agent.exe", "Engine/quizlock-client.exe", "install-client.ps1", "configure-client.ps1", "uninstall-client.ps1"} {
		file, err := archive.Create("QuizLock/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "version.json" {
			json.NewEncoder(file).Encode(clientupdate.PackageInfo{Version: version, Platform: clientupdate.Platform, PackageFormat: 1})
		} else {
			file.Write([]byte("不执行的更新测试夹具"))
		}
	}
	archive.Close()
	return buffer.Bytes()
}

func updateServer(t *testing.T) (*Engine, *testClock, clientupdate.Repository, *httptest.Server) {
	t.Helper()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	site, err := web.New(store, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	if err != nil {
		t.Fatal(err)
	}
	site.Licenses.Verifier = license.Verifier{PublicKey: testLicensePublic}
	site.Licenses.PrivateKey = testLicensePrivate
	server := httptest.NewServer(site.Handler())
	t.Cleanup(server.Close)
	e, clock := openTest(t)
	e.SetVersion("0.6.0")
	invite, err := (&device.Service{Store: store}).Invite(context.Background(), "更新客户端", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Configure(context.Background(), Configuration{Network: Network{ServerURL: server.URL, RegistrationCode: invite.Code}}); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.Heartbeat(context.Background(), "0.6.0"); err != nil {
		t.Fatal(err)
	}
	return e, clock, clientupdate.Repository{Store: store, PrivateKey: testLicensePrivate}, server
}

func TestUpdateDownloadRequiresPasswordAndWaitsForDesktop(t *testing.T) {
	ctx := context.Background()
	e, clock, repository, _ := updateServer(t)
	m, err := repository.Publish(ctx, "0.7.0", "测试更新", bytes.NewReader(updatePackage(t, "0.7.0")))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.CheckUpdate(ctx); err != nil || status(t, e).Update.State != "available" {
		t.Fatal(status(t, e).Update, err)
	}
	before := status(t, e)
	if e.RequestUpdate(ctx, "wrong", m.ID) == nil {
		t.Fatal("错误密码可以触发更新")
	}
	if e.RequestUpdate(ctx, "test-only-password-4421", "stale-release") == nil {
		t.Fatal("过期版本确认可以触发更新")
	}
	if err := e.RequestUpdate(ctx, "test-only-password-4421", m.ID); err != nil {
		t.Fatal(err)
	}
	after := status(t, e)
	if before.Mode != after.Mode || before.Phase != after.Phase || before.RemainingSeconds != after.RemainingSeconds || before.CycleID != after.CycleID {
		t.Fatal("确认更新改变了锁屏策略或计时", before, after)
	}
	clock.advance(300 * time.Second)
	e.Tick(ctx)
	if err := e.downloadUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	if e.BeginUpdate(ctx) == nil || status(t, e).Update.State != "ready" {
		t.Fatal("锁屏期间允许安装")
	}
	if ok, err := e.Password(ctx, "test-only-password-4421"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if e.BeginUpdate(ctx) == nil {
		t.Fatal("恢复桌面期间允许安装")
	}
	if err := e.Restored(ctx, e.state.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := e.BeginUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	clock.advance(time.Minute)
	e.Tick(ctx)
	if e.state.Mode != "suspended" || e.state.Update.State != "installing" {
		t.Fatal("安装期间改变了持续停用状态", e.state)
	}
	if err := clientupdate.WriteJSON(filepath.Join(e.directory, "updates", "result.json"), clientupdate.Result{ID: m.ID, Version: m.Version, Error: "模拟启动失败并回滚"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil || status(t, e).Update.State != "error" || status(t, e).Mode != "suspended" {
		t.Fatal(status(t, e), err)
	}
	if err := e.RequestUpdate(ctx, "test-only-password-4421", m.ID); err != nil {
		t.Fatal("失败后不能重试", err)
	}
	e.downloadUpdate(ctx)
	e.BeginUpdate(ctx)
	if _, err := os.Stat(filepath.Join(e.directory, "updates", "result.json")); !os.IsNotExist(err) {
		t.Fatal("重试没有清理上次结果", err)
	}
}

func TestUpdateAPIsAllowUnlicensedDevicesAndRejectAnonymous(t *testing.T) {
	ctx := context.Background()
	e, _, repository, server := updateServer(t)
	m, err := repository.Publish(ctx, "0.7.0", "无授权也可更新", bytes.NewReader(updatePackage(t, "0.7.0")))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/device/client-update", "/api/device/client-update/" + m.ID + "/package"} {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatal("匿名可以读取更新", path, response.StatusCode)
		}
	}
	e.mu.Lock()
	e.state.LicenseCode = ""
	e.mu.Unlock()
	if err := e.CheckUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.RequestUpdate(ctx, "test-only-password-4421", m.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.downloadUpdate(ctx); err != nil || status(t, e).Update.State != "ready" {
		t.Fatal("未授权无法更新", err)
	}
	if err := e.Heartbeat(ctx, "0.6.0"); err != nil {
		t.Fatal(err)
	}
	registered, err := (&device.Service{Store: repository.Store}).Get(ctx, e.state.DeviceID)
	if err != nil || registered.Client.Update == nil || registered.Client.Update.State != "ready" || registered.Client.Version != "0.6.0" {
		t.Fatal("后台没有显示真实版本与更新状态", registered, err)
	}
	if err := repository.Withdraw(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.CheckUpdate(ctx); err != nil || status(t, e).Update.State != "idle" {
		t.Fatal("撤回后仍保留待安装请求", err)
	}
}

func TestUpdateChecksOfflineAndTamperedSignaturePreserveCurrentCycle(t *testing.T) {
	ctx := context.Background()
	e, _, repository, server := updateServer(t)
	m, err := repository.Publish(ctx, "0.7.0", "断网保留原版本", bytes.NewReader(updatePackage(t, "0.7.0")))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.CheckUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	before := status(t, e)
	var raw string
	repository.Store.DB.QueryRow("SELECT manifest_json FROM client_releases WHERE id=?", m.ID).Scan(&raw)
	var altered clientupdate.Manifest
	json.Unmarshal([]byte(raw), &altered)
	altered.Version = "99.0.0"
	invalid, _ := json.Marshal(altered)
	repository.Store.DB.Exec("UPDATE client_releases SET manifest_json=? WHERE id=?", string(invalid), m.ID)
	if e.CheckUpdate(ctx) == nil || status(t, e).Update.Release.ID != m.ID || status(t, e).Update.Release.Version != "0.7.0" {
		t.Fatal("接受了被篡改的清单")
	}
	repository.Store.DB.Exec("UPDATE client_releases SET manifest_json=? WHERE id=?", raw, m.ID)
	server.Close()
	if e.CheckUpdate(ctx) == nil {
		t.Fatal("断网检查应返回错误")
	}
	after := status(t, e)
	if before.CycleID != after.CycleID || before.Mode != after.Mode || before.Phase != after.Phase || before.RemainingSeconds != after.RemainingSeconds || after.Update.CurrentVersion != "0.6.0" {
		t.Fatal("更新失败影响了原客户端", before, after)
	}
}

func TestDownloadedBytesMustMatchSignedDigest(t *testing.T) {
	ctx := context.Background()
	e, _, repository, _ := updateServer(t)
	raw := updatePackage(t, "0.7.0")
	m, err := repository.Publish(ctx, "0.7.0", "校验下载内容", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.CheckUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.RequestUpdate(ctx, "test-only-password-4421", m.ID); err != nil {
		t.Fatal(err)
	}
	raw[0] ^= 1
	badServer := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+e.state.DeviceToken {
			t.Error("下载没有携带设备凭据")
		}
		rw.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		rw.Write(raw)
	}))
	defer badServer.Close()
	e.network.ServerURL = badServer.URL
	before := status(t, e)
	if e.downloadUpdate(ctx) == nil {
		t.Fatal("接受了被篡改的下载内容")
	}
	if _, err := os.Stat(filepath.Join(e.directory, "updates", "plan.json")); !os.IsNotExist(err) {
		t.Fatal("篡改包生成了安装计划", err)
	}
	after := status(t, e)
	if before.CycleID != after.CycleID || before.Phase != after.Phase {
		t.Fatal("下载失败改变了原周期")
	}
}

func TestInstallingPausesWithoutResetAndConsumesResult(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "interrupted"}[timeout], func(t *testing.T) {
			ctx := context.Background()
			e, clock, repository, _ := updateServer(t)
			clock.advance(20 * time.Second)
			e.Tick(ctx)
			m, err := repository.Publish(ctx, "0.7.0", "安装阶段", bytes.NewReader(updatePackage(t, "0.7.0")))
			if err != nil {
				t.Fatal(err)
			}
			if err := e.CheckUpdate(ctx); err != nil {
				t.Fatal(err)
			}
			if err := e.RequestUpdate(ctx, "test-only-password-4421", m.ID); err != nil {
				t.Fatal(err)
			}
			if err := e.downloadUpdate(ctx); err != nil {
				t.Fatal(err)
			}
			before := status(t, e)
			if err := e.BeginUpdate(ctx); err != nil {
				t.Fatal(err)
			}
			clock.advance(10 * time.Second)
			if err := e.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			if after := status(t, e); after.RemainingSeconds != before.RemainingSeconds || after.CycleID != before.CycleID {
				t.Fatal("安装暂停清零或推进了原计时", before, after)
			}
			if timeout {
				clock.advance(16 * time.Minute)
			} else {
				e.SetVersion("0.7.0")
				if err := clientupdate.WriteJSON(filepath.Join(e.directory, "updates", "result.json"), clientupdate.Result{ID: m.ID, Version: m.Version, Success: true}); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			expected := "succeeded"
			if timeout {
				expected = "error"
			}
			if after := status(t, e); after.Update.State != expected || after.Mode != before.Mode || after.RemainingSeconds != before.RemainingSeconds {
				t.Fatal("安装结果或超时处理错误", after)
			}
		})
	}
}
