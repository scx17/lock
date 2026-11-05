package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/quiz"
)

type mistakePageData struct {
	Devices    []device.Device
	Statistics quiz.Statistics
	Previous   string
	Next       string
}

func (w *Web) statisticsRoutes(admin *http.ServeMux) {
	admin.Handle("GET /mistakes", w.auth(http.HandlerFunc(w.mistakes)))
	admin.Handle("GET /api/admin/mistakes", w.auth(http.HandlerFunc(w.mistakesAPI)))
}

func (w *Web) answerStatistics(r *http.Request) (quiz.Statistics, error) {
	page := 1
	if value := r.URL.Query().Get("page"); value != "" {
		var err error
		page, err = strconv.Atoi(value)
		if err != nil {
			return quiz.Statistics{}, errors.New("页码需为正整数")
		}
	}
	service := quiz.Service{Store: w.Store}
	return service.Statistics(r.Context(), r.URL.Query().Get("deviceId"), page)
}

func (w *Web) mistakesAPI(rw http.ResponseWriter, r *http.Request) {
	value, err := w.answerStatistics(r)
	w.apiResult(rw, value, err)
}

func (w *Web) mistakes(rw http.ResponseWriter, r *http.Request) {
	statistics, err := w.answerStatistics(r)
	if err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	devices := device.Service{Store: w.Store}
	items, err := devices.List(r.Context())
	if err != nil {
		w.serverError(rw, err)
		return
	}
	data := mistakePageData{Devices: items, Statistics: statistics}
	pageURL := func(page int) string {
		values := url.Values{"page": {strconv.Itoa(page)}}
		if statistics.DeviceID != "" {
			values.Set("deviceId", statistics.DeviceID)
		}
		return "/mistakes?" + values.Encode()
	}
	if statistics.Page > 1 {
		data.Previous = pageURL(statistics.Page - 1)
	}
	if statistics.Page*statistics.PageSize < statistics.Total {
		data.Next = pageURL(statistics.Page + 1)
	}
	w.render(rw, r, "mistakes", pageData{Title: "错题统计", Nav: "mistakes", Data: data})
}
