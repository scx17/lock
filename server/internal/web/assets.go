package web

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"

	"quizlock.local/server/internal/collector"
	"quizlock.local/server/internal/model"
)

//go:embed templates/*.html static/*
var resources embed.FS

func templates() (*template.Template, error) {
	return template.New("pages").Funcs(template.FuncMap{
		"collectionStatus": collector.StatusName,
		"hasInt":           func(values []int, id int) bool { return slices.Contains(values, id) },
		"subjectChoices": func() []struct {
			ID   int
			Name string
		} {
			return []struct {
				ID   int
				Name string
			}{{1, "语文"}, {2, "数学"}, {3, "英语"}, {10, "科学"}, {11, "道德与法治"}}
		},
		"beijing": func(value string) string {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return value
			}
			zone, _ := time.LoadLocation("Asia/Shanghai")
			return parsed.In(zone).Format("2006-01-02 15:04")
		},
		"subject": model.SubjectName,
		"kind":    model.KindName,
		"semester": func(value string) string {
			if value == "upper" {
				return "上册"
			}
			if value == "lower" {
				return "下册"
			}
			return "册次待核准"
		},
		"hasID": func(values []int64, id int64) bool { return slices.Contains(values, id) },
		"optionsText": func(options []model.Option) string {
			lines := make([]string, 0, len(options))
			for _, option := range options {
				lines = append(lines, option.ID+" | "+option.Text)
			}
			return strings.Join(lines, "\n")
		},
		"answerText": func(question model.Question) string {
			if question.Kind != "short_text" {
				return strings.Join(question.Answer.ChoiceIDs, ",")
			}
			lines := make([]string, 0, len(question.Answer.Blanks))
			for _, blank := range question.Answer.Blanks {
				lines = append(lines, strings.Join(blank, " | "))
			}
			return strings.Join(lines, "\n")
		},
	}).ParseFS(resources, "templates/*.html")
}

func staticHandler() http.Handler {
	sub, _ := fs.Sub(resources, "static")
	return http.FileServer(http.FS(sub))
}
