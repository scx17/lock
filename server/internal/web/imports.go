package web

import (
	"net/http"
	"net/url"

	"quizlock.local/server/internal/collector"
	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/questions"
)

type importData struct {
	Settings  collector.Settings
	Runs      []collector.Run
	Requests  []collector.Request
	Date      string
	Available bool
	Stats     model.Stats
}

func (w *Web) collectionRoutes(mux *http.ServeMux) {
	mux.Handle("GET /imports", w.auth(http.HandlerFunc(w.imports)))
	mux.Handle("POST /imports/settings", w.auth(http.HandlerFunc(w.importSettings)))
	mux.Handle("POST /imports/resume", w.auth(http.HandlerFunc(w.importResume)))
}

func (w *Web) imports(rw http.ResponseWriter, r *http.Request) {
	s, err := collector.LoadSettings(r.Context(), w.Store)
	if err != nil {
		w.serverError(rw, err)
		return
	}
	runs, err := collector.Runs(r.Context(), w.Store)
	if err != nil {
		w.serverError(rw, err)
		return
	}
	date := r.URL.Query().Get("date")
	if date == "" && len(runs) > 0 {
		date = runs[0].Date
	}
	requests := []collector.Request{}
	if date != "" {
		requests, err = collector.Requests(r.Context(), w.Store.DB, date, false)
		if err != nil {
			w.serverError(rw, err)
			return
		}
	}
	stats, err := (&questions.Service{Store: w.Store}).Stats(r.Context())
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "imports", pageData{Title: "每日采集", Nav: "imports", Notice: r.URL.Query().Get("notice"), Data: importData{Settings: s, Runs: runs, Requests: requests, Date: date, Available: w.Collector != nil, Stats: stats}})
}

func (w *Web) importSettings(rw http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "表单格式无效", http.StatusBadRequest)
		return
	}
	s := collector.Settings{Enabled: r.FormValue("enabled") == "1", Schedule: r.FormValue("schedule")}
	for _, id := range r.Form["subjects"] {
		s.Subjects = append(s.Subjects, int(number(id)))
	}
	if err := collector.SaveSettings(r.Context(), w.Store, s); err != nil {
		http.Redirect(rw, r, "/imports?notice="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(rw, r, "/imports?notice="+url.QueryEscape("采集设置已保存，时间使用北京时间；退避中的任务保留原续跑时间"), http.StatusSeeOther)
}

func (w *Web) importResume(rw http.ResponseWriter, r *http.Request) {
	if w.Collector == nil {
		http.Error(rw, "本实例通过启动参数关闭了采集任务", http.StatusConflict)
		return
	}
	// 后台只有一个长期工作循环，页面操作只请求下一次检查，不创建新任务。
	w.Collector.Wake()
	http.Redirect(rw, r, "/imports?notice="+url.QueryEscape("已请求检查当日进度；仍遵守免费额度、启停设置和退避时间"), http.StatusSeeOther)
}
