package offlinehttp

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/offline"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/web"
)

func Listen(e *offline.Engine) (net.Listener, error) {
	var port string
	err := e.DB.QueryRow("SELECT value FROM settings WHERE key='http_port'").Scan(&port)
	if err != nil {
		port = "0"
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return nil, err
	}
	actual := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if _, err := e.DB.Exec("INSERT INTO settings(key,value) VALUES('http_port',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", actual); err != nil {
		listener.Close()
		return nil, err
	}
	e.SetAddress("http://" + listener.Addr().String())
	return listener, nil
}
func Handler(e *offline.Engine) (http.Handler, error) {
	pages, err := web.ClientPlayTemplate()
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	write := func(rw http.ResponseWriter, value any, err error) {
		rw.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, license.ErrRequired) {
				status = 403
			}
			if errors.Is(err, quiz.ErrConflict) {
				status = 409
			}
			if errors.Is(err, quiz.ErrNotFound) {
				status = 404
			}
			rw.WriteHeader(status)
			json.NewEncoder(rw).Encode(map[string]string{"error": err.Error()})
			return
		}
		json.NewEncoder(rw).Encode(value)
	}
	token := func(r *http.Request) string {
		value := r.Header.Get("Authorization")
		if !strings.HasPrefix(value, "Bearer ") {
			return ""
		}
		return strings.TrimPrefix(value, "Bearer ")
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", web.ClientStaticHandler()))
	mux.HandleFunc("GET /healthz", func(rw http.ResponseWriter, r *http.Request) { write(rw, map[string]string{"status": "ok"}, nil) })
	mux.HandleFunc("GET /api/client/info", func(rw http.ResponseWriter, r *http.Request) {
		s, err := e.Status(r.Context())
		if err != nil {
			write(rw, nil, err)
			return
		}
		write(rw, struct {
			LicenseState    string `json:"licenseState"`
			LicenseLabel    string `json:"licenseLabel"`
			Connected       bool   `json:"connected"`
			QuestionCount   int    `json:"questionCount"`
			IntervalSeconds int    `json:"intervalSeconds"`
		}{s.License.State, s.License.Label, s.Connected, s.QuestionCount, s.IntervalSeconds}, nil)
	})
	mux.HandleFunc("GET /api/quiz/current", func(rw http.ResponseWriter, r *http.Request) {
		view, err := e.Current(r.Context(), token(r))
		write(rw, view, err)
	})
	mux.HandleFunc("POST /api/quiz/answers", func(rw http.ResponseWriter, r *http.Request) {
		var input quiz.AnswerInput
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			write(rw, nil, errors.New("答题字段或格式无效"))
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			write(rw, nil, errors.New("请求只能包含一份答案"))
			return
		}
		view, err := e.Answer(r.Context(), token(r), input)
		write(rw, view, err)
	})
	mux.HandleFunc("POST /api/quiz/continue", func(rw http.ResponseWriter, r *http.Request) {
		view, err := e.Continue(r.Context(), token(r))
		write(rw, view, err)
	})
	mux.HandleFunc("GET /play/{token}", func(rw http.ResponseWriter, r *http.Request) {
		if _, err := e.Current(r.Context(), r.PathValue("token")); err != nil {
			http.Error(rw, "本轮已结束，请等待客户端恢复", 410)
			return
		}
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		data := struct {
			Data struct {
				Token   string
				Offline bool
			}
		}{}
		data.Data.Token, data.Data.Offline = r.PathValue("token"), true
		if err := pages.ExecuteTemplate(rw, "play", data); err != nil {
			return
		}
	})
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || host != "127.0.0.1" {
			http.Error(rw, "只允许本机访问", 403)
			return
		}
		rw.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; style-src-attr 'unsafe-inline'; img-src 'self' data:; font-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		rw.Header().Set("X-Frame-Options", "DENY")
		rw.Header().Set("Referrer-Policy", "no-referrer")
		rw.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(rw, r.Body, 2<<20)
		mux.ServeHTTP(rw, r)
	}), nil
}

func Server(handler http.Handler) *http.Server {
	return &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second}
}
