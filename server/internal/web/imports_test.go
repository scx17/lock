package web

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"testing"

	"quizlock.local/server/internal/collector"
	"quizlock.local/server/internal/storage"
)

func TestCollectionSettingsRequireLoginAndCSRF(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.CreateAdministrator("parent", "test-only-password-4421"); err != nil {
		t.Fatal(err)
	}
	server := testWebsite(t, store)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(server.URL + "/imports")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login" {
		t.Fatal("未登录可读取采集信息")
	}
	token := tokenFromPage(t, client, server.URL+"/login")
	response, err = client.PostForm(server.URL+"/login", url.Values{"gorilla.csrf.Token": {token}, "username": {"parent"}, "password": {"test-only-password-4421"}})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	response, err = client.PostForm(server.URL+"/imports/settings", url.Values{"enabled": {"1"}, "schedule": {"07:15"}, "subjects": {"2"}})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatal("配置写操作缺少 CSRF")
	}
	token = tokenFromPage(t, client, server.URL+"/imports")
	response, err = client.PostForm(server.URL+"/imports/settings", url.Values{"gorilla.csrf.Token": {token}, "enabled": {"1"}, "schedule": {"07:15"}, "subjects": {"2"}})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	s, err := collector.LoadSettings(context.Background(), store)
	if err != nil || s.Schedule != "07:15" || len(s.Subjects) != 1 || s.Subjects[0] != 2 {
		t.Fatal("采集设置没有持久化", s, err)
	}
}
