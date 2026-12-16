package web

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"

	"quizlock.local/server/internal/clientupdate"
	"quizlock.local/server/internal/collector"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/model"
)

//go:embed templates/*.html static/*
var resources embed.FS

func templates() (*template.Template, error) {
	return template.New("pages").Funcs(template.FuncMap{
		"updateName":  clientupdate.StateLabel,
		"licenseTerm": license.TermLabel,
		"licenseState": func(state string) string {
			return map[string]string{"valid": "有效", "expiring": "即将到期", "expired": "已到期", "not_started": "尚未生效", "unlicensed": "未授权", "invalid": "授权码无效", "wrong_machine": "机器码不匹配"}[state]
		},
		"licenseTime": func(at time.Time) string {
			return at.In(time.FixedZone("北京时间", 8*60*60)).Format("2006-01-02 15:04:05")
		},
		"licenseEnd": func(at *time.Time) string {
			if at == nil {
				return "永久"
			}
			return at.In(time.FixedZone("北京时间", 8*60*60)).Format("2006-01-02 15:04:05")
		},
		"hasString": func(values []string, value string) bool { return slices.Contains(values, value) },
		"grades":    func() []int { return []int{2, 3, 4, 5, 6} },
		"kinds":     func() []string { return []string{"single_choice", "multiple_choice", "true_false", "short_text"} },
		"kindName":  model.KindName,
		"phaseName": func(value string) string {
			return map[string]string{"NotReady": "待就绪", "Counting": "计时中", "StartingQuiz": "正在锁屏", "Locked": "答题中", "Password": "管理密码验证", "Restoring": "正在恢复", "Exempt": "已停用", "Recovering": "正在恢复本轮"}[value]
		},
		"syncName": func(value string) string {
			return map[string]string{"offline": "离线缓存", "syncing": "增量更新中", "up_to_date": "已同步", "error": "更新待重试", "license_required": "未授权，暂停更新"}[value]
		},
		"modeName": func(value string) string {
			return map[string]string{"suspended": "本次已停用", "enabled": "已启用", "unknown": "尚未同步"}[value]
		},
		"operationName": func(value string) string {
			return map[string]string{"suspend": "永久解锁", "enable": "重新启用"}[value]
		},
		"deliveryName": func(value string) string {
			return map[string]string{"pending": "待投递", "delivered": "已下发，待展示回执", "displayed": "已展示", "expired": "已过期", "executed": "已执行", "conflict": "状态冲突，需重新操作", "superseded": "已被较新操作替代"}[value]
		},
		"policyState": func(d device.Device) string {
			if d.Client != nil && d.Client.SettingsSource == "local" {
				return "使用本机设置"
			}
			if d.AppliedVersion == d.PolicyVersion {
				return "已生效"
			}
			if d.ReceivedVersion == d.PolicyVersion {
				return "已接收，下一周期生效"
			}
			return "待同步"
		},
		"deviceName": func(devices []device.Device, id string) string {
			for _, d := range devices {
				if d.ID == id {
					return d.Name
				}
			}
			return "未知设备"
		},
		"lessonLabel": func(books []model.Book, lesson model.Lesson) string {
			for _, book := range books {
				if book.ID == lesson.BookID {
					semester := "上册"
					if book.Semester == "lower" {
						semester = "下册"
					}
					return fmt.Sprintf("%d年级 %s %s · %s · %d. %s", book.Grade, model.SubjectName(book.SubjectID), semester, book.Edition, lesson.Position, lesson.Name)
				}
			}
			return lesson.Name
		},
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
