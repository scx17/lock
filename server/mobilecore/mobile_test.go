package mobilecore

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/starter"
)

type testClock struct{ tick atomic.Int64 }

func (c *testClock) NowMillis() int64   { return 1794096000000 + c.tick.Load()/1000000 }
func (c *testClock) UptimeNanos() int64 { return c.tick.Load() }
func (c *testClock) BootID() string     { return "mobile-fixture" }

func callNative(t *testing.T, r *Runtime, op string, fields map[string]any) map[string]any {
	t.Helper()
	if fields == nil {
		fields = map[string]any{}
	}
	fields["op"] = op
	raw, _ := json.Marshal(fields)
	var reply map[string]any
	if err := json.Unmarshal([]byte(r.Call(string(raw))), &reply); err != nil {
		t.Fatal(err)
	}
	if reply["ok"] != true {
		t.Fatal(op, reply["error"])
	}
	return reply
}

func TestMobileUsesWindowsOfflineHTTPAndRewardStateMachine(t *testing.T) {
	clock := new(testClock)
	r, err := NewRuntime(t.TempDir(), strings.Repeat("a", 64), "mobile-test", "", clock)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	r.engine.LicenseVerifier = license.Verifier{PublicKey: pub}
	code, err := license.Sign(license.Claims{Version: 1, LicenseID: "mobile-test", ProductID: license.ProductID, MachineID: strings.Repeat("a", 64), Term: "perpetual", IssuedAt: time.UnixMilli(clock.NowMillis()), StartsAt: time.UnixMilli(clock.NowMillis())}, key)
	if err != nil {
		t.Fatal(err)
	}
	callNative(t, r, "configure", map[string]any{"configuration": map[string]any{"password": "123456"}})
	callNative(t, r, "activate", map[string]any{"licenseCode": code})
	callNative(t, r, "enable", nil)
	callNative(t, r, "tick", nil)
	clock.tick.Add(int64(300 * time.Second))
	reply := callNative(t, r, "tick", nil)
	status := reply["status"].(map[string]any)
	token := status["token"].(string)
	cycle := status["cycleId"].(string)
	callNative(t, r, "ready", map[string]any{"cycleId": cycle})
	request, _ := http.NewRequest("GET", r.endpoint+"/api/quiz/current", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var view quiz.View
	err = json.NewDecoder(response.Body).Decode(&view)
	response.Body.Close()
	if err != nil || view.Question == nil || response.StatusCode != 200 {
		t.Fatal(view, err)
	}
	fixtures, _ := starter.Questions()
	answer := quiz.AnswerInput{RequestID: "pass-mobile", AssignmentID: view.AssignmentID}
	for _, q := range fixtures {
		if q.ID == view.Question.ID {
			answer.ChoiceIDs = q.Answer.ChoiceIDs
			for _, blank := range q.Answer.Blanks {
				answer.Blanks = append(answer.Blanks, blank[0])
			}
		}
	}
	clock.tick.Add(int64(30 * time.Second))
	callNative(t, r, "tick", nil)
	raw, _ := json.Marshal(answer)
	request, _ = http.NewRequest("POST", r.endpoint+"/api/quiz/answers", bytes.NewReader(raw))
	request.Header.Set("Authorization", "Bearer "+token)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var passed quiz.View
	err = json.NewDecoder(response.Body).Decode(&passed)
	response.Body.Close()
	if err != nil || !passed.Passed {
		t.Fatal(passed, err)
	}
	callNative(t, r, "restored", map[string]any{"cycleId": cycle})
	reply = callNative(t, r, "tick", nil)
	if got := reply["status"].(map[string]any)["intervalSeconds"]; got != float64(600) {
		t.Fatal("没有使用共用的一次性奖励", got)
	}
	if callNative(t, r, "verifyPassword", map[string]any{"password": "654321"})["authorized"] != false {
		t.Fatal("错误密码被接受")
	}
	if callNative(t, r, "password", map[string]any{"password": "123456"})["authorized"] != true {
		t.Fatal("正确密码未停用")
	}
}
