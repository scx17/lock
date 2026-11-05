package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/csrf"
	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/questions"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/reminder"
)

func decodeJSON(r *http.Request, value any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return errors.New("JSON 字段或格式无效")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("请求必须只包含一个 JSON 对象")
	}
	return nil
}
func (w *Web) apiResult(rw http.ResponseWriter, value any, err error) {
	if err == nil {
		writeJSON(rw, http.StatusOK, value)
		return
	}
	status := http.StatusBadRequest
	if errors.Is(err, license.ErrRequired) {
		writeJSON(rw, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "license_required"})
		return
	}
	if errors.Is(err, quiz.ErrNotFound) {
		status = http.StatusNotFound
	} else if errors.Is(err, quiz.ErrConflict) || errors.Is(err, quiz.ErrPool) || errors.Is(err, license.ErrConflict) {
		status = http.StatusConflict
	} else if errors.Is(err, license.ErrIssuerUnavailable) {
		status = http.StatusServiceUnavailable
	}
	writeJSON(rw, status, map[string]string{"error": err.Error()})
}
func bearer(r *http.Request) string {
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(value, "Bearer ")
}
func (w *Web) deviceAuth(next func(http.ResponseWriter, *http.Request, device.Device)) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		s := device.Service{Store: w.Store}
		d, err := s.Authenticate(r.Context(), bearer(r))
		if err != nil {
			writeJSON(rw, http.StatusUnauthorized, map[string]string{"error": "设备凭据无效"})
			return
		}
		next(rw, r, d)
	})
}
func (w *Web) deviceRoutes(public, admin *http.ServeMux) {
	public.Handle("GET /api/device/catalog", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, d device.Device) {
		if err := license.RequireDevice(r.Context(), w.Store.DB, d.ID, time.Now()); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		query := r.URL.Query()
		revision, through := int64(0), int64(0)
		var err error
		if query.Get("revision") != "" {
			revision, err = strconv.ParseInt(query.Get("revision"), 10, 64)
		}
		if err == nil && query.Get("through") != "" {
			through, err = strconv.ParseInt(query.Get("through"), 10, 64)
		}
		if err != nil {
			w.apiResult(rw, nil, errors.New("题库游标无效"))
			return
		}
		value, err := catalog.Changes(r.Context(), w.Store, catalog.Cursor{Epoch: query.Get("epoch"), Revision: revision, Digest: query.Get("digest")}, through)
		w.apiResult(rw, value, err)
	}))
	public.Handle("POST /api/device/attempts", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, d device.Device) {
		var input struct {
			Items []device.OfflineAttempt `json:"items"`
		}
		if err := decodeJSON(r, &input); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		service := device.Service{Store: w.Store}
		value, err := service.UploadAttempts(r.Context(), d.ID, input.Items)
		w.apiResult(rw, value, err)
	}))
	public.HandleFunc("POST /api/device/register", func(rw http.ResponseWriter, r *http.Request) {
		var input struct {
			Code string `json:"code"`
		}
		if err := decodeJSON(r, &input); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		s := device.Service{Store: w.Store}
		value, err := s.Register(r.Context(), input.Code, time.Now())
		w.apiResult(rw, value, err)
	})
	public.Handle("POST /api/device/sync", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, d device.Device) {
		var input device.SyncInput
		if err := decodeJSON(r, &input); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		s := device.Service{Store: w.Store, LicenseVerifier: &w.Licenses.Verifier}
		value, err := s.Sync(r.Context(), d.ID, input, time.Now())
		w.apiResult(rw, value, err)
	}))
	public.Handle("POST /api/device/lock-sessions", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, d device.Device) {
		if err := license.RequireDevice(r.Context(), w.Store.DB, d.ID, time.Now()); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		var input struct {
			CycleID       string `json:"cycleId"`
			PolicyVersion int64  `json:"policyVersion"`
		}
		if err := decodeJSON(r, &input); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		s := quiz.Service{Store: w.Store}
		value, err := s.Create(r.Context(), d.ID, input.CycleID, input.PolicyVersion)
		w.apiResult(rw, value, err)
	}))
	public.Handle("GET /api/device/lock-sessions/{id}", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, d device.Device) {
		s := quiz.Service{Store: w.Store}
		value, err := s.Get(r.Context(), d.ID, r.PathValue("id"))
		w.apiResult(rw, value, err)
	}))
	public.Handle("POST /api/device/lock-sessions/{id}/complete", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, d device.Device) {
		var input struct {
			Reason string `json:"reason"`
		}
		if err := decodeJSON(r, &input); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		s := quiz.Service{Store: w.Store}
		session, err := s.Get(r.Context(), d.ID, r.PathValue("id"))
		if err == nil && !((input.Reason == "passed" && session.Passed) || (input.Reason == "suspended" && session.State == "cancelled")) {
			err = quiz.ErrConflict
		}
		if err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		value, err := s.Complete(r.Context(), d.ID, session.ID)
		w.apiResult(rw, value, err)
	}))
	public.HandleFunc("GET /api/quiz/current", func(rw http.ResponseWriter, r *http.Request) {
		s := quiz.Service{Store: w.Store}
		value, err := s.Current(r.Context(), bearer(r))
		w.apiResult(rw, value, err)
	})
	public.HandleFunc("POST /api/quiz/answers", func(rw http.ResponseWriter, r *http.Request) {
		var input quiz.AnswerInput
		if err := decodeJSON(r, &input); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		s := quiz.Service{Store: w.Store}
		value, err := s.Answer(r.Context(), bearer(r), input)
		w.apiResult(rw, value, err)
	})
	public.HandleFunc("GET /play/{token}", w.play)
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET /devices": w.deviceList, "POST /devices/invitations": w.inviteDevice, "GET /devices/{id}": w.deviceEditor, "POST /devices/{id}/policy": w.saveDevicePolicy, "POST /devices/{id}/commands": w.deviceCommand,
		"GET /reminders": w.reminderList, "POST /reminders": w.createReminder,
		"GET /api/admin/devices": w.devicesAPI, "POST /api/admin/devices/invitations": w.inviteAPI,
		"POST /api/admin/devices/{id}/policy/preview": w.previewAPI, "PUT /api/admin/devices/{id}/policy": w.policyAPI, "POST /api/admin/devices/{id}/commands": w.commandAPI,
		"GET /api/admin/reminders": w.remindersAPI, "POST /api/admin/reminders": w.reminderAPI,
	} {
		admin.Handle(pattern, w.auth(handler))
	}
}

type scopeForm struct {
	Index   int
	Scope   quiz.Scope
	Books   []model.Book
	Lessons []model.Lesson
}
type deviceEditorData struct {
	Device      device.Device
	Policy      quiz.Policy
	Scopes      []scopeForm
	Preview     quiz.Preview
	Commands    []device.Command
	OperationID string
}
type deviceListData struct {
	Devices    []device.Device
	Invitation *device.Invitation
}

func (w *Web) deviceList(rw http.ResponseWriter, r *http.Request) {
	s := device.Service{Store: w.Store}
	devices, err := s.List(r.Context())
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "devices", pageData{Title: "设备管理", Nav: "devices", Data: deviceListData{Devices: devices}})
}
func (w *Web) inviteDevice(rw http.ResponseWriter, r *http.Request) {
	s := device.Service{Store: w.Store}
	value, err := s.Invite(r.Context(), r.FormValue("name"), time.Now())
	if err != nil {
		w.renderDeviceError(rw, r, err)
		return
	}
	devices, err := s.List(r.Context())
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "devices", pageData{Title: "设备登记", Nav: "devices", Data: deviceListData{Devices: devices, Invitation: &value}})
}
func (w *Web) renderDeviceError(rw http.ResponseWriter, r *http.Request, err error) {
	rw.WriteHeader(http.StatusBadRequest)
	s := device.Service{Store: w.Store}
	devices, loadErr := s.List(r.Context())
	if loadErr != nil {
		w.serverError(rw, loadErr)
		return
	}
	w.render(rw, r, "devices", pageData{Title: "设备管理", Nav: "devices", Error: err.Error(), Data: deviceListData{Devices: devices}})
}
func (w *Web) deviceEditor(rw http.ResponseWriter, r *http.Request) {
	s := device.Service{Store: w.Store}
	d, err := s.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	p, err := quiz.PolicyAt(r.Context(), w.Store.DB, d.ID, d.PolicyVersion)
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.renderDeviceEditor(rw, r, d, p, "")
}
func (w *Web) renderDeviceEditor(rw http.ResponseWriter, r *http.Request, d device.Device, p quiz.Policy, message string) {
	s := questions.Service{Store: w.Store}
	books, err := s.Books(r.Context())
	if err != nil {
		w.serverError(rw, err)
		return
	}
	lessons, err := s.Lessons(r.Context(), 0)
	if err != nil {
		w.serverError(rw, err)
		return
	}
	validBooks := []model.Book{}
	validLessons := []model.Lesson{}
	ids := map[int64]bool{}
	for _, b := range books {
		if b.Verified {
			validBooks = append(validBooks, b)
			ids[b.ID] = true
		}
	}
	for _, l := range lessons {
		if l.Verified && l.IsCourse && ids[l.BookID] {
			validLessons = append(validLessons, l)
		}
	}
	data := deviceEditorData{Device: d, Policy: p, OperationID: uuid.NewString()}
	pool, poolErr := quiz.Pool(r.Context(), w.Store.DB, p)
	if poolErr != nil && message == "" {
		message = poolErr.Error()
	}
	data.Preview = quiz.Preview{Count: len(pool), Ready: poolErr == nil && len(pool) >= 2, Kinds: map[string]int{}, Questions: []quiz.PublicQuestion{}}
	for _, q := range pool {
		data.Preview.Kinds[q.Kind]++
	}
	if len(p.QuestionScopes) == 0 {
		p.QuestionScopes = []quiz.Scope{{}}
	}
	for i, scope := range p.QuestionScopes {
		data.Scopes = append(data.Scopes, scopeForm{Index: i, Scope: scope, Books: validBooks, Lessons: validLessons})
	}
	ds := device.Service{Store: w.Store}
	data.Commands, err = ds.Commands(r.Context(), d.ID)
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "device-edit", pageData{Title: d.Name, Nav: "devices", Error: message, Notice: r.URL.Query().Get("notice"), Data: data})
}
func formInts(values []string) ([]int, error) {
	result := []int{}
	for _, value := range values {
		if value == "" {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return nil, errors.New("筛选条件包含无效数字")
		}
		result = append(result, n)
	}
	return result, nil
}
func formIDs(values []string) ([]int64, error) {
	result := []int64{}
	for _, value := range values {
		if value == "" {
			continue
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n <= 0 {
			return nil, errors.New("教材或课次 ID 无效")
		}
		result = append(result, n)
	}
	return result, nil
}
func parsePolicyForm(r *http.Request) (quiz.Policy, error) {
	if err := r.ParseForm(); err != nil {
		return quiz.Policy{}, err
	}
	var p quiz.Policy
	var err error
	p.IntervalSeconds, err = strconv.Atoi(r.FormValue("intervalSeconds"))
	if err != nil {
		return p, errors.New("间隔无效")
	}
	p.PolicyVersion, err = strconv.ParseInt(r.FormValue("policyVersion"), 10, 64)
	if err != nil {
		return p, errors.New("策略版本无效")
	}
	count, err := strconv.Atoi(r.FormValue("scopeCount"))
	if err != nil || count < 1 || count > 20 {
		return p, errors.New("选题范围需为 1～20 组")
	}
	for i := 0; i < count; i++ {
		suffix := "_" + strconv.Itoa(i)
		scope := quiz.Scope{}
		scope.Grades, err = formInts(r.Form["grades"+suffix])
		if err != nil {
			return p, err
		}
		scope.SubjectIDs, err = formInts(r.Form["subjectIds"+suffix])
		if err != nil {
			return p, err
		}
		scope.TextbookIDs, err = formIDs(r.Form["textbookIds"+suffix])
		if err != nil {
			return p, err
		}
		for _, v := range r.Form["semesters"+suffix] {
			if v != "" {
				scope.Semesters = append(scope.Semesters, v)
			}
		}
		for _, v := range r.Form["kinds"+suffix] {
			if v != "" {
				scope.Kinds = append(scope.Kinds, v)
			}
		}
		mode := r.FormValue("lessonMode" + suffix)
		if mode != "none" {
			if mode != "single" && mode != "range" {
				return p, errors.New("未知课次模式")
			}
			from, err := strconv.ParseInt(r.FormValue("fromLessonId"+suffix), 10, 64)
			if err != nil || from <= 0 {
				return p, errors.New("请选择起始课次")
			}
			to := from
			if mode == "range" {
				to, err = strconv.ParseInt(r.FormValue("toLessonId"+suffix), 10, 64)
				if err != nil || to <= 0 {
					return p, errors.New("请选择结束课次")
				}
			}
			scope.LessonRange = &quiz.LessonRange{FromLessonID: from, ToLessonID: to}
		}
		p.QuestionScopes = append(p.QuestionScopes, scope)
	}
	return p, nil
}
func (w *Web) saveDevicePolicy(rw http.ResponseWriter, r *http.Request) {
	s := device.Service{Store: w.Store}
	d, err := s.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	p, err := parsePolicyForm(r)
	if err != nil {
		stored, loadErr := quiz.PolicyAt(r.Context(), w.Store.DB, d.ID, d.PolicyVersion)
		if loadErr != nil {
			w.serverError(rw, loadErr)
			return
		}
		w.renderDeviceEditor(rw, r, d, stored, err.Error())
		return
	}
	if r.FormValue("action") == "preview" {
		value, err := quiz.PreviewPolicy(r.Context(), w.Store.DB, p)
		if err != nil {
			w.renderDeviceEditor(rw, r, d, p, err.Error())
			return
		}
		w.renderDeviceEditor(rw, r, d, value.Policy, "")
		return
	}
	_, err = s.SavePolicy(r.Context(), d.ID, p)
	if err != nil {
		w.renderDeviceEditor(rw, r, d, p, err.Error())
		return
	}
	http.Redirect(rw, r, "/devices/"+d.ID+"?notice="+url.QueryEscape("策略已保存，下个周期生效；停用状态保持"), http.StatusSeeOther)
}
func (w *Web) deviceCommand(rw http.ResponseWriter, r *http.Request) {
	s := device.Service{Store: w.Store}
	revision, err := strconv.ParseInt(r.FormValue("controlRevision"), 10, 64)
	if err == nil {
		_, err = s.Command(r.Context(), r.PathValue("id"), device.CommandInput{OperationID: r.FormValue("operationId"), Kind: r.FormValue("kind"), ControlRevision: revision, SuspensionID: r.FormValue("suspensionId")})
	}
	if err != nil {
		w.renderDeviceError(rw, r, err)
		return
	}
	http.Redirect(rw, r, "/devices/"+r.PathValue("id")+"?notice="+url.QueryEscape("操作已排队，设备回执后才会显示执行完成"), http.StatusSeeOther)
}
func (w *Web) devicesAPI(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("X-CSRF-Token", csrf.Token(r))
	s := device.Service{Store: w.Store}
	value, err := s.List(r.Context())
	w.apiResult(rw, value, err)
}
func (w *Web) inviteAPI(rw http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &input); err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	s := device.Service{Store: w.Store}
	value, err := s.Invite(r.Context(), input.Name, time.Now())
	w.apiResult(rw, value, err)
}
func (w *Web) previewAPI(rw http.ResponseWriter, r *http.Request) {
	s := device.Service{Store: w.Store}
	if _, err := s.Get(r.Context(), r.PathValue("id")); err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	var p quiz.Policy
	if err := decodeJSON(r, &p); err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	value, err := quiz.PreviewPolicy(r.Context(), w.Store.DB, p)
	w.apiResult(rw, value, err)
}
func (w *Web) policyAPI(rw http.ResponseWriter, r *http.Request) {
	var p quiz.Policy
	if err := decodeJSON(r, &p); err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	s := device.Service{Store: w.Store}
	value, err := s.SavePolicy(r.Context(), r.PathValue("id"), p)
	w.apiResult(rw, value, err)
}
func (w *Web) commandAPI(rw http.ResponseWriter, r *http.Request) {
	var input device.CommandInput
	if err := decodeJSON(r, &input); err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	s := device.Service{Store: w.Store}
	value, err := s.Command(r.Context(), r.PathValue("id"), input)
	w.apiResult(rw, value, err)
}

type reminderPageData struct {
	Devices  []device.Device
	Messages []reminder.Message
}

func (w *Web) reminderList(rw http.ResponseWriter, r *http.Request) {
	ds := device.Service{Store: w.Store}
	devices, err := ds.List(r.Context())
	if err != nil {
		w.serverError(rw, err)
		return
	}
	s := reminder.Service{Store: w.Store}
	messages, err := s.List(r.Context(), time.Now())
	if err != nil {
		w.serverError(rw, err)
		return
	}
	w.render(rw, r, "reminders", pageData{Title: "提醒", Nav: "reminders", Notice: r.URL.Query().Get("notice"), Data: reminderPageData{Devices: devices, Messages: messages}})
}
func (w *Web) createReminder(rw http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	var at time.Time
	var err error
	if value := r.FormValue("sendAt"); value != "" {
		at, err = time.ParseInLocation("2006-01-02T15:04", value, time.FixedZone("北京时间", 8*60*60))
	}
	if err == nil {
		s := reminder.Service{Store: w.Store}
		_, err = s.Create(r.Context(), r.FormValue("content"), r.Form["deviceIds"], at, time.Now())
	}
	if err != nil {
		w.renderDeviceError(rw, r, err)
		return
	}
	http.Redirect(rw, r, "/reminders?notice="+url.QueryEscape("提醒已保存，展示状态以每台设备回执为准"), http.StatusSeeOther)
}
func (w *Web) remindersAPI(rw http.ResponseWriter, r *http.Request) {
	s := reminder.Service{Store: w.Store}
	value, err := s.List(r.Context(), time.Now())
	w.apiResult(rw, value, err)
}
func (w *Web) reminderAPI(rw http.ResponseWriter, r *http.Request) {
	var input struct {
		Content   string    `json:"content"`
		DeviceIDs []string  `json:"deviceIds"`
		SendAt    time.Time `json:"sendAt"`
	}
	if err := decodeJSON(r, &input); err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	s := reminder.Service{Store: w.Store}
	id, err := s.Create(r.Context(), input.Content, input.DeviceIDs, input.SendAt, time.Now())
	w.apiResult(rw, map[string]string{"id": id}, err)
}
func (w *Web) play(rw http.ResponseWriter, r *http.Request) {
	s := quiz.Service{Store: w.Store}
	if _, err := s.Current(r.Context(), r.PathValue("token")); err != nil {
		http.Error(rw, "本轮答题已结束或链接无效，请由设备恢复当前周期", http.StatusGone)
		return
	}
	rw.Header().Set("Referrer-Policy", "no-referrer")
	rw.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; style-src-attr 'unsafe-inline'; img-src 'self' data:; font-src 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.render(rw, r, "play", pageData{Title: "答题时间", Data: struct {
		Token   string
		Offline bool
	}{r.PathValue("token"), false}})
}
