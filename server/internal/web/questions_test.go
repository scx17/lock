package web

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"quizlock.local/server/internal/importer"
	"quizlock.local/server/internal/storage"
)

func TestSeedManagementPagesAndCatalogForms(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := importer.ImportBatch(context.Background(), store, filepath.Join("..", "..", "..", "data", "question-bank", "2026-11-04-batch01")); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateAdministrator("parent", "test-only-password-4421"); err != nil {
		t.Fatal(err)
	}
	server := testWebsite(t, store)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	token := tokenFromPage(t, client, server.URL+"/login")
	response, err := client.PostForm(server.URL+"/login", url.Values{"gorilla.csrf.Token": {token}, "username": {"parent"}, "password": {"test-only-password-4421"}})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("登录失败: %d", response.StatusCode)
	}
	for _, page := range []string{"/", "/questions", "/questions?view=questions", "/sources/1", "/catalog?book=1", "/imports"} {
		response, err = client.Get(server.URL + page)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil || response.StatusCode != http.StatusOK || !strings.Contains(string(body), "</html>") {
			t.Fatalf("页面渲染失败: %s, %d, %v", page, response.StatusCode, readErr)
		}
	}
	token = tokenFromPage(t, client, server.URL+"/catalog?book=1")
	response, err = client.PostForm(server.URL+"/catalog/quota", url.Values{"gorilla.csrf.Token": {token}, "bookId": {"1"}, "baseline": {"10"}, "lessonCap": {"50"}, "bookCap": {"1500"}})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther || strings.Contains(response.Header.Get("Location"), "error=") {
		t.Fatal("容量表单提交失败")
	}
}
