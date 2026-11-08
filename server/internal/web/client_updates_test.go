package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type unreadUpload struct{ reads int }

func (r *unreadUpload) Read([]byte) (int, error) {
	r.reads++
	return 0, http.ErrBodyReadAfterClose
}

func TestUploadWithoutCSRFHeaderIsRejectedBeforeBodyParsing(t *testing.T) {
	for _, path := range []string{"/api/admin/client-updates", "/api/admin/android-updates"} {
		t.Run(path, func(t *testing.T) {
			body := &unreadUpload{}
			r := httptest.NewRequest(http.MethodPost, path, body)
			r.Header.Set("Content-Type", "multipart/form-data; boundary=test")
			rw := httptest.NewRecorder()
			called := false
			w := &Web{}
			w.headers(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })).ServeHTTP(rw, r)
			if rw.Code != http.StatusForbidden || body.reads != 0 || called {
				t.Fatal("缺少上传防伪请求头时读取了大文件正文", rw.Code, body.reads, called)
			}
		})
	}
}
