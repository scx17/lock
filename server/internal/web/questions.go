package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/questions"
)

type sourceList struct {
	Sources   []model.Source
	Questions []model.Question
	Total     int
	Page      int
	Previous  int
	Next      int
	Subject   int
	View      string
}

type editorData struct {
	Question  model.Question
	Source    model.Source
	Books     []model.Book
	Lessons   []model.Lesson
	Conflicts []questions.Conflict
}

type catalogData struct {
	Books    []model.Book
	Selected model.Book
	Lessons  []model.Lesson
	Quota    model.Quota
	Grades   []int
}

func (w *Web) questionRoutes(mux *http.ServeMux) {
	mux.Handle("POST /sources/{id}/release", w.auth(http.HandlerFunc(w.releaseSource)))
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET /questions":                w.questionList,
		"GET /sources/{id}":             w.sourceEditor,
		"GET /questions/{id}":           w.questionEditor,
		"POST /questions":               w.saveQuestion,
		"POST /questions/{id}":          w.saveQuestion,
		"POST /questions/{id}/withdraw": w.withdrawQuestion,
		"GET /catalog":                  w.catalog,
		"POST /catalog/book":            w.saveBook,
		"POST /catalog/lesson":          w.saveLesson,
		"POST /catalog/quota":           w.saveQuota,
	} {
		mux.Handle(pattern, w.auth(handler))
	}
}

func number(value string) int64 { result, _ := strconv.ParseInt(value, 10, 64); return result }

func (w *Web) serverError(rw http.ResponseWriter, err error) {
	w.Logger.Error("处理请求失败", "error", err)
	http.Error(rw, "暂时无法完成操作，请查看服务端状态后重试", http.StatusInternalServerError)
}

func (w *Web) questionList(rw http.ResponseWriter, r *http.Request) {
	service := questions.Service{Store: w.Store}
	page := int(number(r.URL.Query().Get("page")))
	if page < 1 {
		page = 1
	}
	subject := int(number(r.URL.Query().Get("subject")))
	data := sourceList{Page: page, Subject: subject, View: r.URL.Query().Get("view")}
	var err error
	if data.View == "questions" {
		data.Questions, err = service.Questions(r.Context(), r.URL.Query().Get("status"))
	} else {
		data.View = "sources"
		data.Sources, data.Total, err = service.Sources(r.Context(), subject, 30, (page-1)*30)
		if page > 1 {
			data.Previous = page - 1
		}
		if page*30 < data.Total {
			data.Next = page + 1
		}
	}
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "questions", pageData{Title: "题库与审核", Nav: "questions", Notice: r.URL.Query().Get("notice"), Data: data})
}

func (w *Web) loadEditor(r *http.Request, question model.Question) (editorData, error) {
	service := questions.Service{Store: w.Store}
	source, err := service.Source(r.Context(), question.SourceID)
	if err != nil {
		return editorData{}, err
	}
	books, err := service.Books(r.Context())
	if err != nil {
		return editorData{}, err
	}
	matching := books[:0]
	for _, book := range books {
		if book.SubjectID == source.SubjectID {
			matching = append(matching, book)
		}
	}
	books = matching
	lessons, err := service.Lessons(r.Context(), 0)
	if err != nil {
		return editorData{}, err
	}
	conflicts, err := service.Conflicts(r.Context(), source.ID)
	return editorData{Question: question, Source: source, Books: books, Lessons: lessons, Conflicts: conflicts}, err
}

func (w *Web) sourceEditor(rw http.ResponseWriter, r *http.Request) {
	service := questions.Service{Store: w.Store}
	source, err := service.Source(r.Context(), number(r.PathValue("id")))
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	question := model.Question{SourceID: source.ID, SubjectID: source.SubjectID, Prompt: source.Prompt, Options: source.Options, Kind: "short_text", Answer: model.Answer{NormalizeWidth: true}}
	if source.Kind == "单选题" {
		question.Kind = "single_choice"
		question.Answer.ChoiceIDs = []string{source.AnswerText}
	} else if source.Kind == "判断题" {
		question.Kind = "true_false"
		question.Options = []model.Option{{ID: "T", Text: "正确"}, {ID: "F", Text: "错误"}}
		switch source.AnswerText {
		case "√", "正确", "对":
			question.Answer.ChoiceIDs = []string{"T"}
		case "×", "错误", "错":
			question.Answer.ChoiceIDs = []string{"F"}
		}
	}
	data, err := w.loadEditor(r, question)
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "question-edit", pageData{Title: "整理来源题目", Nav: "questions", Data: data})
}

func (w *Web) questionEditor(rw http.ResponseWriter, r *http.Request) {
	service := questions.Service{Store: w.Store}
	question, err := service.Question(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	data, err := w.loadEditor(r, question)
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "question-edit", pageData{Title: "编辑规范小题", Nav: "questions", Notice: r.URL.Query().Get("notice"), Data: data})
}

func (w *Web) saveQuestion(rw http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "表单无效", http.StatusBadRequest)
		return
	}
	question := model.Question{ID: r.PathValue("id"), SourceID: number(r.FormValue("sourceId")), SubjectID: int(number(r.FormValue("subjectId"))), Kind: r.FormValue("kind"), Prompt: r.FormValue("prompt"), Reviewed: r.FormValue("reviewed") == "1"}
	for _, line := range strings.Split(strings.ReplaceAll(r.FormValue("options"), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 2)
		if len(parts) == 2 {
			question.Options = append(question.Options, model.Option{ID: strings.TrimSpace(parts[0]), Text: strings.TrimSpace(parts[1])})
		}
	}
	question.Answer.IgnoreCase = r.FormValue("ignoreCase") == "1"
	question.Answer.NormalizeWidth = r.FormValue("normalizeWidth") == "1"
	if question.Kind == "short_text" {
		for _, line := range strings.Split(strings.ReplaceAll(r.FormValue("answer"), "\r\n", "\n"), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			alternatives := strings.Split(line, "|")
			for index := range alternatives {
				alternatives[index] = strings.TrimSpace(alternatives[index])
			}
			question.Answer.Blanks = append(question.Answer.Blanks, alternatives)
		}
	} else {
		for _, id := range strings.Split(strings.ReplaceAll(r.FormValue("answer"), "，", ","), ",") {
			if id = strings.TrimSpace(id); id != "" {
				question.Answer.ChoiceIDs = append(question.Answer.ChoiceIDs, id)
			}
		}
	}
	for _, value := range r.Form["lessonIds"] {
		if id := number(value); id > 0 {
			question.LessonIDs = append(question.LessonIDs, id)
		}
	}
	service := questions.Service{Store: w.Store}
	id, err := service.SaveQuestion(r.Context(), question, r.FormValue("action") == "publish")
	if err != nil {
		data, loadErr := w.loadEditor(r, question)
		if loadErr != nil {
			w.serverError(rw, loadErr)
			return
		}
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		rw.WriteHeader(http.StatusUnprocessableEntity)
		w.render(rw, r, "question-edit", pageData{Title: "检查题目设置", Nav: "questions", Error: err.Error(), Data: data})
		return
	}
	notice := "已保存草稿，未发布题不会用于解锁"
	if r.FormValue("action") == "publish" {
		notice = "已审核并发布"
	}
	http.Redirect(rw, r, "/questions/"+id+"?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}

func (w *Web) withdrawQuestion(rw http.ResponseWriter, r *http.Request) {
	service := questions.Service{Store: w.Store}
	if err := service.Withdraw(r.Context(), r.PathValue("id")); err != nil {
		w.serverError(rw, err)
		return
	}
	http.Redirect(rw, r, "/questions?view=questions&notice="+url.QueryEscape("已撤回，释放可用池容量"), http.StatusSeeOther)
}

func (w *Web) releaseSource(rw http.ResponseWriter, r *http.Request) {
	service := questions.Service{Store: w.Store}
	if err := service.ReleaseSource(r.Context(), number(r.PathValue("id"))); err != nil {
		w.serverError(rw, err)
		return
	}
	http.Redirect(rw, r, "/sources/"+r.PathValue("id"), http.StatusSeeOther)
}

func (w *Web) catalogPage(r *http.Request) (catalogData, error) {
	service := questions.Service{Store: w.Store}
	books, err := service.Books(r.Context())
	if err != nil {
		return catalogData{}, err
	}
	data := catalogData{Books: books, Grades: []int{2, 3, 4, 5, 6}}
	selected := number(r.URL.Query().Get("book"))
	if selected == 0 && len(books) > 0 {
		selected = books[0].ID
	}
	for _, book := range books {
		if book.ID == selected {
			data.Selected = book
			break
		}
	}
	if data.Selected.ID != 0 {
		data.Lessons, err = service.Lessons(r.Context(), data.Selected.ID)
		if err != nil {
			return data, err
		}
	}
	data.Quota, err = service.Quota(r.Context())
	return data, err
}

func (w *Web) catalog(rw http.ResponseWriter, r *http.Request) {
	data, err := w.catalogPage(r)
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "catalog", pageData{Title: "课程覆盖", Nav: "catalog", Notice: r.URL.Query().Get("notice"), Error: r.URL.Query().Get("error"), Data: data})
}

func (w *Web) saveBook(rw http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "表单无效", http.StatusBadRequest)
		return
	}
	book := model.Book{ID: number(r.FormValue("id")), Grade: int(number(r.FormValue("grade"))), SubjectID: int(number(r.FormValue("subjectId"))), Semester: r.FormValue("semester"), Edition: r.FormValue("edition"), ProviderEditionID: number(r.FormValue("providerEditionId")), Verified: r.FormValue("verified") == "1"}
	service := questions.Service{Store: w.Store}
	id, err := service.SaveBook(r.Context(), book)
	w.catalogRedirect(rw, r, id, err)
}

func (w *Web) saveLesson(rw http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "表单无效", http.StatusBadRequest)
		return
	}
	lesson := model.Lesson{ID: number(r.FormValue("id")), BookID: number(r.FormValue("bookId")), ProviderChapterID: number(r.FormValue("providerChapterId")), Name: r.FormValue("name"), Position: int(number(r.FormValue("position"))), IsCourse: r.FormValue("isCourse") == "1", Verified: r.FormValue("verified") == "1"}
	service := questions.Service{Store: w.Store}
	_, err := service.SaveLesson(r.Context(), lesson)
	w.catalogRedirect(rw, r, lesson.BookID, err)
}

func (w *Web) saveQuota(rw http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "表单无效", http.StatusBadRequest)
		return
	}
	service := questions.Service{Store: w.Store}
	err := service.SaveQuota(r.Context(), model.Quota{Baseline: int(number(r.FormValue("baseline"))), LessonCap: int(number(r.FormValue("lessonCap"))), BookCap: int(number(r.FormValue("bookCap")))})
	w.catalogRedirect(rw, r, number(r.FormValue("bookId")), err)
}

func (w *Web) catalogRedirect(rw http.ResponseWriter, r *http.Request, bookID int64, err error) {
	values := url.Values{"book": {strconv.FormatInt(bookID, 10)}}
	if err != nil {
		if errors.Is(err, questions.ErrNotFound) {
			http.NotFound(rw, r)
			return
		}
		values.Set("error", err.Error())
	} else {
		values.Set("notice", "已保存课程设置；已有课程区间需按新目录重新确认")
	}
	http.Redirect(rw, r, "/catalog?"+values.Encode(), http.StatusSeeOther)
}
