package collector

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestClientRejectsRedirectAndSanitizesErrors(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(key, []byte("qsk_test_fixture_only"), 0600); err != nil {
		t.Fatal(err)
	}
	leaked := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "qsk_test_fixture_only" {
			t.Error("未携带 Key")
		}
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	c := NewClient(key)
	c.BaseURL = redirect.URL
	if _, err := c.Quota(context.Background()); err == nil || err.Error() != "题源返回 HTTP 302" {
		t.Fatal("重定向处理不符合约定", err)
	}
	if leaked {
		t.Fatal("重定向泄露凭据")
	}
}

func TestClientValidatesQuotaAndHonorsRetryAfter(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key.txt")
	os.WriteFile(key, []byte("qsk_test_fixture_only"), 0600)
	status := 200
	body := `{"plan":"free","date":"2026-11-04","daily_limit":200}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "123")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	c := NewClient(key)
	c.BaseURL = server.URL
	if _, err := c.Quota(context.Background()); err == nil {
		t.Fatal("缺字段被当作零剩余额度")
	}
	status = 429
	_, err := c.Questions(context.Background(), nil)
	apiErr, ok := err.(*HTTPError)
	if !ok || apiErr.RetryAfter != 123*time.Second {
		t.Fatal("Retry-After 未解析", err)
	}
	status = 200
	body = `{"plan":"pro","date":"2026-11-04","daily_limit":200,"used":0,"remaining":200}`
	if _, err := c.Quota(context.Background()); err == nil {
		t.Fatal("免费目标误用了付费计划")
	}
}
