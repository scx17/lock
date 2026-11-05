package offlinehttp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/offline"
	"quizlock.local/server/internal/quiz"
)

type testClock struct{ elapsed time.Duration }

func (c *testClock) Now() time.Time { return time.Unix(1700000000, 0).Add(c.elapsed) }
func (c *testClock) Reading() (string, int64, error) {
	return "http-test-boot", int64(c.elapsed), nil
}

func TestLocalHTTPOnlyExposesPublicQuizAndRejectsControl(t *testing.T) {
	ctx := context.Background()
	clock := &testClock{}
	engine, err := offline.Open(t.TempDir(), clock)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	publicKey, privateKey, _ := ed25519.GenerateKey(rand.Reader)
	engine.LicenseVerifier = license.Verifier{PublicKey: publicKey}
	machine, err := license.MachineID()
	if err != nil {
		t.Fatal(err)
	}
	code, err := license.Sign(license.Claims{Version: 1, LicenseID: "http-test", ProductID: license.ProductID, MachineID: machine, Term: "perpetual", IssuedAt: clock.Now(), StartsAt: clock.Now()}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Activate(ctx, code); err != nil {
		t.Fatal(err)
	}
	if err := engine.Configure(ctx, offline.Configuration{Password: "http-test-password-4421"}); err != nil {
		t.Fatal(err)
	}
	engine.SetAddress("http://127.0.0.1:12345")
	if err := engine.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	clock.elapsed = 300 * time.Second
	if err := engine.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := engine.Status(ctx)
	if err != nil || state.Token == "" {
		t.Fatal("未建立到期周期", err)
	}
	handler, err := Handler(engine)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, token, body, host string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "http://127.0.0.1:12345"+path, strings.NewReader(body))
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		if host != "" {
			request.Host = host
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != expected {
			t.Fatalf("%s %s 返回%d，预期%d", method, path, response.Code, expected)
		}
		return response
	}
	info := call("GET", "/api/client/info", "", "", "", 200)
	var fields map[string]any
	if err := json.Unmarshal(info.Body.Bytes(), &fields); err != nil || len(fields) != 5 || fields["questionCount"] != float64(8) || fields["intervalSeconds"] != float64(300) {
		t.Fatal("公开状态包含私有字段或默认值错误", fields, err)
	}
	call("GET", "/api/quiz/current", "", "", "", 404)
	public := call("GET", "/api/quiz/current", state.Token, "", "", 200)
	for _, field := range []string{`"answer"`, `"token"`, `"password"`, `"pool"`, `"questionDigest"`, `"restoreAuthorized"`} {
		if strings.Contains(public.Body.String(), field) {
			t.Fatal("网页投影包含私有字段", field)
		}
	}
	var current quiz.View
	if err := json.Unmarshal(public.Body.Bytes(), &current); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"requestId": "fake-pass", "assignmentId": current.AssignmentID, "passed": true})
	call("POST", "/api/quiz/answers", state.Token, string(raw), "", 400)
	call("GET", "/api/quiz/current", state.Token, "", "untrusted.invalid:12345", 403)
	for _, path := range []string{"/api/client/password", "/api/client/configure", "/api/client/restored", "/api/device/sync", "/api/device/catalog"} {
		call("POST", path, state.Token, `{}`, "", 404)
	}
	after, err := engine.Status(ctx)
	if err != nil || after.RestoreAuthorized || after.CycleID != state.CycleID || after.Mode != "enabled" {
		t.Fatal("HTTP调用改变了本机授权或启停", after, err)
	}
}
