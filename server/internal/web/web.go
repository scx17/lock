package web

import (
	"encoding/json"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/csrf"
	"github.com/gorilla/sessions"
	"quizlock.local/server/internal/androidupdate"
	"quizlock.local/server/internal/clientupdate"
	"quizlock.local/server/internal/collector"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/questions"
	"quizlock.local/server/internal/storage"
)

type Web struct {
	Collector *collector.Collector
	Licenses  *license.Service
	Store     *storage.Store
	Logger    *slog.Logger
	pages     *template.Template
	cookies   *sessions.CookieStore
	csrfKey   []byte
	secure    bool
	failures  map[string]loginFailure
	failureMu sync.Mutex
}

type loginFailure struct {
	Count int
	Until time.Time
}

type pageData struct {
	Title    string
	Nav      string
	CSRF     template.HTML
	Error    string
	Username string
	Notice   string
	Data     any
}

func New(store *storage.Store, logger *slog.Logger, secure bool) (*Web, error) {
	pages, err := templates()
	if err != nil {
		return nil, err
	}
	auth, err := store.Secret("cookie_auth_key", 64)
	if err != nil {
		return nil, err
	}
	encrypt, err := store.Secret("cookie_encrypt_key", 32)
	if err != nil {
		return nil, err
	}
	csrfKey, err := store.Secret("csrf_key", 32)
	if err != nil {
		return nil, err
	}
	cookies := sessions.NewCookieStore(auth, encrypt)
	cookies.Options = &sessions.Options{Path: "/", MaxAge: 12 * 60 * 60, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode}
	licensing, err := license.NewService(store, "")
	if err != nil {
		return nil, err
	}
	return &Web{Store: store, Licenses: licensing, Logger: logger, pages: pages, cookies: cookies, csrfKey: csrfKey, secure: secure, failures: map[string]loginFailure{}}, nil
}

func (w *Web) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(rw http.ResponseWriter, r *http.Request) {
		if err := w.Store.DB.PingContext(r.Context()); err != nil {
			writeJSON(rw, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		writeJSON(rw, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.Handle("GET /static/", http.StripPrefix("/static/", staticHandler()))
	admin := http.NewServeMux()
	admin.HandleFunc("GET /setup", w.setup)
	admin.HandleFunc("POST /setup", w.setup)
	admin.HandleFunc("GET /login", w.login)
	admin.HandleFunc("POST /login", w.login)
	admin.Handle("POST /logout", w.auth(http.HandlerFunc(w.logout)))
	admin.Handle("GET /{$}", w.auth(http.HandlerFunc(w.dashboard)))
	w.questionRoutes(admin)
	w.collectionRoutes(admin)
	w.deviceRoutes(mux, admin)
	w.statisticsRoutes(admin)
	w.licenseRoutes(admin)
	w.clientUpdateRoutes(mux, admin)
	guard := csrf.Protect(w.csrfKey, csrf.Secure(w.secure), csrf.HttpOnly(true), csrf.SameSite(csrf.SameSiteLaxMode), csrf.ErrorHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.Logger.Warn("表单来源或防伪校验失败", "path", r.URL.Path, "reason", csrf.FailureReason(r))
		http.Error(rw, "页面校验已过期，请刷新后重试", http.StatusForbidden)
	})))(admin)
	mux.Handle("/", http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !w.secure {
			r = csrf.PlaintextHTTPRequest(r)
		}
		guard.ServeHTTP(rw, r)
	}))
	return w.headers(mux)
}

func (w *Web) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			limit := int64(2 << 20)
			if r.Method == http.MethodPost && r.URL.Path == "/api/admin/client-updates" {
				limit = clientupdate.MaxPackageSize + (1 << 20)
			}
			if r.Method == http.MethodPost && r.URL.Path == "/api/admin/android-updates" {
				limit = androidupdate.MaxPackageSize + (1 << 20)
			}
			r.Body = http.MaxBytesReader(rw, r.Body, limit)
		}
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		rw.Header().Set("Referrer-Policy", "same-origin")
		rw.Header().Set("X-Frame-Options", "DENY")
		rw.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		rw.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost && (r.URL.Path == "/api/admin/client-updates" || r.URL.Path == "/api/admin/android-updates") && r.Header.Get("X-CSRF-Token") == "" {
			http.Error(rw, "页面校验已过期，请刷新后重试", http.StatusForbidden)
			return
		}
		next.ServeHTTP(rw, r)
	})
}

func (w *Web) render(rw http.ResponseWriter, r *http.Request, page string, data pageData) {
	data.CSRF = csrf.TemplateField(r)
	if data.Title == "" {
		data.Title = "答题锁屏管理"
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := w.pages.ExecuteTemplate(rw, page, data); err != nil {
		w.Logger.Error("页面渲染失败", "page", page, "error", err)
	}
}

func (w *Web) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		initialized, err := w.Store.Initialized()
		if err != nil {
			http.Error(rw, "数据库暂时不可用", http.StatusServiceUnavailable)
			return
		}
		if !initialized {
			http.Redirect(rw, r, "/setup", http.StatusSeeOther)
			return
		}
		session, err := w.cookies.Get(r, "quizlock-admin")
		if err != nil || session.Values["authenticated"] != true {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(rw, http.StatusUnauthorized, map[string]string{"error": "需要家长登录"})
			} else {
				http.Redirect(rw, r, "/login", http.StatusSeeOther)
			}
			return
		}
		next.ServeHTTP(rw, r)
	})
}

func (w *Web) setup(rw http.ResponseWriter, r *http.Request) {
	if !localSetupRequest(r) {
		http.Error(rw, "首次设置只允许通过 localhost 或回环地址在本机访问", http.StatusForbidden)
		return
	}
	initialized, err := w.Store.Initialized()
	if err != nil {
		http.Error(rw, "无法读取账号状态", http.StatusServiceUnavailable)
		return
	}
	if initialized {
		http.Redirect(rw, r, "/login", http.StatusSeeOther)
		return
	}
	data := pageData{Title: "创建家长账号"}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(rw, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(rw, "请求内容过大或格式错误", http.StatusBadRequest)
			return
		}
		data.Username = strings.TrimSpace(r.FormValue("username"))
		if r.FormValue("password") != r.FormValue("confirm") {
			data.Error = "两次密码输入不一致"
		} else if err := w.Store.CreateAdministrator(data.Username, r.FormValue("password")); err != nil {
			data.Error = err.Error()
		} else {
			http.Redirect(rw, r, "/login", http.StatusSeeOther)
			return
		}
	}
	w.render(rw, r, "setup", data)
}

func (w *Web) login(rw http.ResponseWriter, r *http.Request) {
	initialized, err := w.Store.Initialized()
	if err != nil || !initialized {
		http.Redirect(rw, r, "/setup", http.StatusSeeOther)
		return
	}
	data := pageData{Title: "家长登录"}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(rw, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(rw, "请求格式错误", http.StatusBadRequest)
			return
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		w.failureMu.Lock()
		failure := w.failures[ip]
		blocked := failure.Count >= 5 && time.Now().Before(failure.Until)
		w.failureMu.Unlock()
		if blocked {
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			rw.WriteHeader(http.StatusTooManyRequests)
			data.Error = "尝试次数过多，请稍后再试"
		} else if !w.Store.CheckAdministrator(r.FormValue("username"), r.FormValue("password")) {
			w.failureMu.Lock()
			if time.Now().After(failure.Until) {
				failure.Count = 0
			}
			failure.Count++
			failure.Until = time.Now().Add(time.Minute)
			w.failures[ip] = failure
			w.failureMu.Unlock()
			data.Error = "用户名或密码错误"
		} else {
			session, _ := w.cookies.New(r, "quizlock-admin")
			session.Values["authenticated"] = true
			if err := session.Save(r, rw); err != nil {
				http.Error(rw, "无法保存登录状态", http.StatusInternalServerError)
				return
			}
			w.failureMu.Lock()
			delete(w.failures, ip)
			w.failureMu.Unlock()
			http.Redirect(rw, r, "/", http.StatusSeeOther)
			return
		}
	}
	w.render(rw, r, "login", data)
}

func (w *Web) logout(rw http.ResponseWriter, r *http.Request) {
	session, _ := w.cookies.Get(r, "quizlock-admin")
	session.Options.MaxAge = -1
	session.Values = map[interface{}]interface{}{}
	if err := session.Save(r, rw); err != nil {
		http.Error(rw, "无法退出登录", http.StatusInternalServerError)
		return
	}
	http.Redirect(rw, r, "/login", http.StatusSeeOther)
}

func (w *Web) dashboard(rw http.ResponseWriter, r *http.Request) {
	service := questions.Service{Store: w.Store}
	stats, err := service.Stats(r.Context())
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "dashboard", pageData{Title: "学习总览", Nav: "dashboard", Data: stats})
}

func localSetupRequest(r *http.Request) bool {
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(remote).IsLoopback() {
		return false
	}
	host := r.Host
	if value, _, err := net.SplitHostPort(host); err == nil {
		host = value
	}
	return host == "localhost" || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

func writeJSON(rw http.ResponseWriter, status int, value any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(status)
	if err := json.NewEncoder(rw).Encode(value); err != nil {
		// 响应可能已经断开，不再向同一连接写入错误正文。
		return
	}
}
