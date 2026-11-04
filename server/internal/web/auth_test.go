package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"quizlock.local/server/internal/storage"
)

func testWebsite(t *testing.T, store *storage.Store) *httptest.Server {
	t.Helper()
	website, err := New(store, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(website.Handler())
	t.Cleanup(server.Close)
	return server
}

func tokenFromPage(t *testing.T, client *http.Client, address string) string {
	t.Helper()
	response, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	match := regexp.MustCompile(`name="gorilla.csrf.Token" value="([^"]+)"`).FindSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("页面缺少防伪字段，状态 %d，正文 %s", response.StatusCode, body)
	}
	return string(match[1])
}

func TestSetupLoginRestartAndLogout(t *testing.T) {
	dir := t.TempDir()
	store, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	first := testWebsite(t, store)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	post := func(address string, fields url.Values, expected int) {
		t.Helper()
		response, err := client.PostForm(address, fields)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != expected {
			body, _ := io.ReadAll(response.Body)
			t.Fatalf("POST 返回 %d，预期 %d: %s", response.StatusCode, expected, body)
		}
	}
	token := tokenFromPage(t, client, first.URL+"/setup")
	post(first.URL+"/setup", url.Values{"gorilla.csrf.Token": {token}, "username": {"parent"}, "password": {"test-only-password-4421"}, "confirm": {"test-only-password-4421"}}, http.StatusSeeOther)
	token = tokenFromPage(t, client, first.URL+"/login")
	post(first.URL+"/login", url.Values{"gorilla.csrf.Token": {token}, "username": {"parent"}, "password": {"test-only-password-4421"}}, http.StatusSeeOther)
	response, err := client.Get(first.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("登录后无法访问: %d", response.StatusCode)
	}
	first.Close()
	store.Close()
	store, err = storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	second := testWebsite(t, store)
	response, err = client.Get(second.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("服务器重启后登录密钥未保留: %d", response.StatusCode)
	}
	token = tokenFromPage(t, client, second.URL+"/")
	post(second.URL+"/logout", url.Values{"gorilla.csrf.Token": {token}}, http.StatusSeeOther)
	response, err = client.Get(second.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("退出后仍可访问管理页: %d", response.StatusCode)
	}
}

func TestSetupAndDataBoundaries(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	website, err := New(store, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	if err != nil {
		t.Fatal(err)
	}
	handler := website.Handler()
	for _, item := range []struct{ host, remote string }{{"127.0.0.1:8765", "192.168.1.2:1234"}, {"evil.example:8765", "127.0.0.1:1234"}} {
		request := httptest.NewRequest(http.MethodGet, "http://"+item.host+"/setup", nil)
		request.RemoteAddr = item.remote
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("非本机初始化未被拒绝: %s %s %d", item.host, item.remote, response.Code)
		}
	}
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/setup", strings.NewReader("username=parent&password=password1234&confirm=password1234"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.RemoteAddr = "127.0.0.1:1234"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("无防伪令牌的初始化请求通过: %d", response.Code)
	}
	for _, path := range []string{"/static/schema.sql", "/static/quizlock.sqlite3", "/static/tizhuang-api-key.txt"} {
		request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound {
			t.Fatalf("私有路径被公开: %s %d", path, response.Code)
		}
	}
}
