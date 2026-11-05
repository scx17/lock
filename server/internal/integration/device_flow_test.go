package integration_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/reminder"
	"quizlock.local/server/internal/testfixture"
	"quizlock.local/server/internal/web"
)

func TestTwoDevicesPolicyQuizControlAndReminders(t *testing.T) {
	store := testfixture.Questions(t)
	if err := store.CreateAdministrator("parent", "test-only-password-4421"); err != nil {
		t.Fatal(err)
	}
	website, err := web.New(store, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	website.Licenses.Verifier = license.Verifier{PublicKey: publicKey}
	website.Licenses.PrivateKey = privateKey
	server := httptest.NewServer(website.Handler())
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	admin := &http.Client{Jar: jar, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := admin.Get(server.URL + "/login")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	token := regexp.MustCompile(`name="gorilla.csrf.Token" value="([^"]+)"`).FindSubmatch(body)
	if len(token) != 2 {
		t.Fatal("缺少 CSRF 字段")
	}
	csrf := string(token[1])
	response, err = admin.PostForm(server.URL+"/login", url.Values{"gorilla.csrf.Token": {csrf}, "username": {"parent"}, "password": {"test-only-password-4421"}})
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 303 {
		t.Fatal("登录失败", response.StatusCode)
	}
	call := func(client *http.Client, method, path, bearer string, input, output any, expected int) []byte {
		t.Helper()
		var raw []byte
		if input != nil {
			raw, err = json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
		}
		request, err := http.NewRequest(method, server.URL+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		if client == admin {
			request.Header.Set("X-CSRF-Token", csrf)
		}
		if bearer != "" {
			request.Header.Set("Authorization", "Bearer "+bearer)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		content, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != expected {
			t.Fatalf("%s %s 返回 %d，预期 %d: %s", method, path, response.StatusCode, expected, content)
		}
		if output != nil {
			if err := json.Unmarshal(content, output); err != nil {
				t.Fatal(err)
			}
		}
		return content
	}
	register := func(name string) device.Registration {
		var invite device.Invitation
		call(admin, "POST", "/api/admin/devices/invitations", "", map[string]string{"name": name}, &invite, 200)
		var result device.Registration
		call(http.DefaultClient, "POST", "/api/device/register", "", map[string]string{"code": invite.Code}, &result, 200)
		call(http.DefaultClient, "POST", "/api/device/register", "", map[string]string{"code": invite.Code}, nil, 400)
		return result
	}
	a, b := register("设备 A"), register("设备 B")
	call(http.DefaultClient, "GET", "/api/admin/licenses", a.Token, nil, nil, 401)
	call(http.DefaultClient, "GET", "/api/device/catalog", a.Token, nil, nil, 403)
	call(http.DefaultClient, "POST", "/api/device/lock-sessions", a.Token, map[string]any{"cycleId": "unlicensed", "policyVersion": 1}, nil, 403)
	call(http.DefaultClient, "GET", "/api/admin/devices", a.Token, nil, nil, 401)
	call(http.DefaultClient, "POST", "/api/device/sync", a.Token, map[string]any{"deviceId": b.Device.ID, "mode": "suspended"}, nil, 400)
	policies := []quiz.Policy{
		{IntervalSeconds: 300, PolicyVersion: 1, QuestionScopes: []quiz.Scope{{LessonRange: &quiz.LessonRange{FromLessonID: 110, ToLessonID: 105}}}},
		{IntervalSeconds: 600, PolicyVersion: 1, QuestionScopes: []quiz.Scope{{Grades: []int{3}}, {SubjectIDs: []int{1}}}},
	}
	for i, r := range []device.Registration{a, b} {
		var preview quiz.Preview
		call(admin, "POST", "/api/admin/devices/"+r.Device.ID+"/policy/preview", "", policies[i], &preview, 200)
		if !preview.Ready {
			t.Fatal("测试题池未就绪")
		}
		var saved quiz.Preview
		call(admin, "PUT", "/api/admin/devices/"+r.Device.ID+"/policy", "", policies[i], &saved, 200)
		if saved.Count != preview.Count {
			t.Fatal("预览与保存解析不同")
		}
	}
	inputs := []device.SyncInput{}
	for i, r := range []device.Registration{a, b} {
		in := device.SyncInput{Mode: "suspended", SuspensionID: r.Device.SuspensionID, PasswordReady: true, ReceivedVersion: 2, Phase: "Exempt"}
		machine := license.MachineHash(r.Device.ID)
		var grant license.Issued
		call(admin, "POST", "/api/admin/licenses", "", license.IssueInput{OperationID: "grant-" + r.Device.ID, MachineID: machine, Term: "perpetual"}, &grant, 200)
		in.License = &license.Report{MachineID: machine, Code: grant.Code}
		var synced device.SyncResult
		call(http.DefaultClient, "POST", "/api/device/sync", r.Token, in, &synced, 200)
		if synced.Policy.IntervalSeconds != policies[i].IntervalSeconds {
			t.Fatal("设备间隔串用")
		}
		var command device.Command
		call(admin, "POST", "/api/admin/devices/"+r.Device.ID+"/commands", "", device.CommandInput{OperationID: "enable", Kind: "enable", SuspensionID: in.SuspensionID}, &command, 200)
		call(http.DefaultClient, "POST", "/api/device/sync", r.Token, in, &synced, 200)
		if synced.Device.ActualMode != "suspended" || synced.Command == nil {
			t.Fatal("待执行显示为已完成")
		}
		in.Mode, in.SuspensionID, in.ExecutedRevision, in.AppliedVersion, in.Phase = "enabled", "", command.Revision, 2, "Counting"
		in.Receipts = []device.Receipt{{OperationID: command.OperationID, Revision: command.Revision, Status: "executed"}}
		call(http.DefaultClient, "POST", "/api/device/sync", r.Token, in, &synced, 200)
		in.Receipts = nil
		inputs = append(inputs, in)
	}
	var sa, sb quiz.Session
	call(http.DefaultClient, "POST", "/api/device/lock-sessions", a.Token, map[string]any{"cycleId": "A-1", "policyVersion": 2}, &sa, 200)
	call(http.DefaultClient, "POST", "/api/device/lock-sessions", b.Token, map[string]any{"cycleId": "B-1", "policyVersion": 2}, &sb, 200)
	call(http.DefaultClient, "GET", "/api/device/lock-sessions/"+sa.ID, b.Token, nil, nil, 404)
	playToken := strings.TrimPrefix(sa.PlayURL, "/play/")
	call(http.DefaultClient, "GET", "/api/admin/devices", playToken, nil, nil, 401)
	call(http.DefaultClient, "GET", "/api/device/lock-sessions/"+sa.ID, playToken, nil, nil, 401)
	call(http.DefaultClient, "GET", "/api/admin/mistakes", playToken, nil, nil, 401)
	call(http.DefaultClient, "GET", "/api/admin/mistakes", a.Token, nil, nil, 401)
	call(http.DefaultClient, "GET", "/api/device/catalog", playToken, nil, nil, 401)
	call(http.DefaultClient, "GET", "/api/device/catalog", "", nil, nil, 401)
	call(admin, "GET", "/api/device/catalog", "", nil, nil, 401)
	call(http.DefaultClient, "GET", "/api/device/catalog?revision=bad", a.Token, nil, nil, 400)
	call(http.DefaultClient, "GET", "/api/device/catalog?revision=-1", a.Token, nil, nil, 400)
	privateBank := call(http.DefaultClient, "GET", "/api/device/catalog", a.Token, nil, nil, 200)
	if !bytes.Contains(privateBank, []byte(`"answer"`)) {
		t.Fatal("私有客户端题库没有离线判题所需答案")
	}
	call(http.DefaultClient, "POST", "/api/device/attempts", playToken, map[string]any{"items": []any{}}, nil, 401)
	call(admin, "POST", "/api/device/attempts", "", map[string]any{"items": []any{}}, nil, 401)
	call(http.DefaultClient, "POST", "/api/device/attempts", a.Token, map[string]any{"items": []any{}, "deviceId": b.Device.ID}, nil, 400)
	call(http.DefaultClient, "POST", "/api/device/attempts", a.Token, map[string]any{"items": []any{}}, nil, 200)
	var current quiz.View
	raw := call(http.DefaultClient, "GET", "/api/quiz/current", playToken, nil, &current, 200)
	for _, private := range []string{`"answer"`, `"sourceId"`, `"fingerprint"`, `"reviewed"`, `"pool"`, `"weight"`, `"wrongAnswers"`, `"reviewLevel"`} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatal("公开题目泄露私有字段", private)
		}
	}
	call(http.DefaultClient, "POST", "/api/quiz/answers", playToken, map[string]any{"passed": true, "requestId": "fake", "assignmentId": current.AssignmentID}, nil, 400)
	call(http.DefaultClient, "POST", "/api/device/lock-sessions/"+sa.ID+"/complete", a.Token, map[string]string{"reason": "passed"}, nil, 409)
	wrong := quiz.AnswerInput{RequestID: "wrong", AssignmentID: current.AssignmentID, ChoiceIDs: []string{"X"}}
	var next, replay quiz.View
	call(http.DefaultClient, "POST", "/api/quiz/answers", playToken, wrong, &next, 200)
	call(http.DefaultClient, "POST", "/api/quiz/answers", playToken, wrong, &replay, 200)
	if next.AssignmentID != replay.AssignmentID || next.Question.ID == current.Question.ID {
		t.Fatal("换题与幂等错误")
	}
	var statistics quiz.Statistics
	call(admin, "GET", "/api/admin/mistakes?deviceId="+a.Device.ID, "", nil, &statistics, 200)
	if statistics.Summary.Attempts != 1 || statistics.Summary.WrongAnswers != 1 || len(statistics.Items) != 1 || statistics.Items[0].QuestionID != current.Question.ID || statistics.Items[0].Weight != 3 {
		t.Fatalf("HTTP 错题统计不正确或重复计数: %+v", statistics)
	}
	call(admin, "GET", "/api/admin/mistakes?deviceId="+b.Device.ID, "", nil, &statistics, 200)
	if statistics.Summary.Attempts != 0 || len(statistics.Items) != 0 {
		t.Fatal("设备错题统计串用")
	}
	call(admin, "GET", "/api/admin/mistakes?deviceId=missing", "", nil, nil, 404)
	call(admin, "GET", "/api/admin/mistakes?page=bad", "", nil, nil, 400)
	call(admin, "GET", "/api/admin/mistakes?page=0", "", nil, nil, 400)
	call(admin, "GET", "/mistakes?deviceId=missing", "", nil, nil, 404)
	policies[0].PolicyVersion = 2
	policies[0].IntervalSeconds = 900
	call(admin, "PUT", "/api/admin/devices/"+a.Device.ID+"/policy", "", policies[0], nil, 200)
	call(http.DefaultClient, "GET", "/api/quiz/current", playToken, nil, &current, 200)
	if current.AssignmentID != next.AssignmentID {
		t.Fatal("普通策略更新替换当前题")
	}
	correct := quiz.AnswerInput{RequestID: "correct", AssignmentID: current.AssignmentID}
	switch current.Question.Kind {
	case "single_choice":
		correct.ChoiceIDs = []string{"A"}
	case "multiple_choice":
		correct.ChoiceIDs = []string{"C", "A"}
	case "true_false":
		correct.ChoiceIDs = []string{"T"}
	case "short_text":
		correct.Blanks = []string{"5厘米", "abc"}
	}
	call(http.DefaultClient, "POST", "/api/quiz/answers", playToken, correct, &current, 200)
	if !current.Passed {
		t.Fatal("明确正确答案未通过")
	}
	call(admin, "GET", "/api/admin/mistakes", "", nil, &statistics, 200)
	if statistics.Summary.Attempts != 2 || statistics.Summary.WrongAnswers != 1 || statistics.Summary.WrongRate != 50 {
		t.Fatal("正确答案未加入总作答数", statistics)
	}
	var passed quiz.Session
	call(http.DefaultClient, "GET", "/api/device/lock-sessions/"+sa.ID, a.Token, nil, &passed, 200)
	if !passed.Passed {
		t.Fatal("设备未查询到真实通过")
	}
	call(http.DefaultClient, "POST", "/api/device/lock-sessions/"+sa.ID+"/complete", a.Token, map[string]string{"reason": "passed"}, nil, 200)
	call(http.DefaultClient, "POST", "/api/device/lock-sessions/"+sa.ID+"/complete", a.Token, map[string]string{"reason": "passed"}, nil, 200)
	call(http.DefaultClient, "GET", "/api/quiz/current", playToken, nil, nil, 409)
	var suspend device.Command
	call(admin, "POST", "/api/admin/devices/"+b.Device.ID+"/commands", "", device.CommandInput{OperationID: "permanent", Kind: "suspend", ControlRevision: 1}, &suspend, 200)
	inputs[1].Mode, inputs[1].SuspensionID, inputs[1].ExecutedRevision, inputs[1].Phase = "suspended", suspend.SuspensionID, suspend.Revision, "Exempt"
	inputs[1].Receipts = []device.Receipt{{OperationID: suspend.OperationID, Revision: suspend.Revision, Status: "executed"}}
	call(http.DefaultClient, "POST", "/api/device/sync", b.Token, inputs[1], nil, 200)
	inputs[1].Receipts = nil
	call(http.DefaultClient, "GET", "/api/quiz/current", strings.TrimPrefix(sb.PlayURL, "/play/"), nil, nil, 409)
	call(admin, "POST", "/api/admin/reminders", "", map[string]any{"content": "测试提醒 <script>不会执行</script>", "deviceIds": []string{a.Device.ID, b.Device.ID}}, nil, 200)
	var syncA, syncB device.SyncResult
	call(http.DefaultClient, "POST", "/api/device/sync", a.Token, inputs[0], &syncA, 200)
	call(http.DefaultClient, "POST", "/api/device/sync", b.Token, inputs[1], &syncB, 200)
	if len(syncA.Reminders) != 1 || len(syncB.Reminders) != 1 || syncA.Reminders[0].DeliveryID == syncB.Reminders[0].DeliveryID {
		t.Fatal("提醒未按设备独立投递")
	}
	inputs[0].ReminderReceipts = []reminder.Receipt{{DeliveryID: syncA.Reminders[0].DeliveryID, DisplayedAt: time.Now().UTC()}}
	call(http.DefaultClient, "POST", "/api/device/sync", a.Token, inputs[0], &syncA, 200)
	if len(syncA.Reminders) != 0 || syncA.Device.ActualMode != "enabled" || syncA.Device.CycleID != inputs[0].CycleID {
		t.Fatal("提醒改变锁屏或重复展示")
	}
	for _, path := range []string{"/devices", "/devices/" + a.Device.ID, "/reminders", "/mistakes", "/mistakes?deviceId=" + a.Device.ID} {
		response, err := admin.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != 200 || !bytes.Contains(body, []byte("</html>")) {
			t.Fatalf("页面无法渲染 %s: %s", path, body)
		}
		if strings.HasPrefix(path, "/mistakes") && bytes.Contains(body, []byte("<script>window.fixtureInjected")) {
			t.Fatal("错题题干未转义")
		}
	}
}
