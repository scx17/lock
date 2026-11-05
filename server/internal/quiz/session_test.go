package quiz_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/model"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/testfixture"
)

func TestFourKindsAndExplicitNormalization(t *testing.T) {
	for _, test := range []struct {
		name  string
		q     model.Question
		input quiz.AnswerInput
		pass  bool
	}{
		{"single", model.Question{Kind: "single_choice", Answer: model.Answer{ChoiceIDs: []string{"A"}}}, quiz.AnswerInput{ChoiceIDs: []string{"A"}}, true},
		{"multiple order", model.Question{Kind: "multiple_choice", Answer: model.Answer{ChoiceIDs: []string{"A", "C"}}}, quiz.AnswerInput{ChoiceIDs: []string{"C", "A"}}, true},
		{"multiple subset", model.Question{Kind: "multiple_choice", Answer: model.Answer{ChoiceIDs: []string{"A", "C"}}}, quiz.AnswerInput{ChoiceIDs: []string{"A"}}, false},
		{"duplicate", model.Question{Kind: "multiple_choice", Answer: model.Answer{ChoiceIDs: []string{"A"}}}, quiz.AnswerInput{ChoiceIDs: []string{"A", "A"}}, false},
		{"judgment", model.Question{Kind: "true_false", Answer: model.Answer{ChoiceIDs: []string{"T"}}}, quiz.AnswerInput{ChoiceIDs: []string{"T"}}, true},
		{"explicit width case", model.Question{Kind: "short_text", Answer: model.Answer{Blanks: [][]string{{"ABC"}, {"5 cm", "5厘米"}}, IgnoreCase: true, NormalizeWidth: true}}, quiz.AnswerInput{Blanks: []string{" ＡｂＣ ", "5厘米"}}, true},
		{"no case guess", model.Question{Kind: "short_text", Answer: model.Answer{Blanks: [][]string{{"ABC"}}}}, quiz.AnswerInput{Blanks: []string{"abc"}}, false},
		{"no width guess", model.Question{Kind: "short_text", Answer: model.Answer{Blanks: [][]string{{"ABC"}}}}, quiz.AnswerInput{Blanks: []string{"ＡＢＣ"}}, false},
		{"no unit guess", model.Question{Kind: "short_text", Answer: model.Answer{Blanks: [][]string{{"5 cm"}}}}, quiz.AnswerInput{Blanks: []string{"5"}}, false},
		{"ordered blanks", model.Question{Kind: "short_text", Answer: model.Answer{Blanks: [][]string{{"left"}, {"right"}}}}, quiz.AnswerInput{Blanks: []string{"right", "left"}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := quiz.Judge(test.q, test.input); got != test.pass {
				t.Fatalf("判题=%v,期望=%v", got, test.pass)
			}
		})
	}
}

func TestImmutableSessionWrongReplacementAndIdempotency(t *testing.T) {
	store := testfixture.Questions(t)
	ctx := context.Background()
	ds := device.Service{Store: store}
	now := time.Now()
	invite, err := ds.Invite(ctx, "测试设备", now)
	if err != nil {
		t.Fatal(err)
	}
	registration, err := ds.Register(ctx, invite.Code, now)
	if err != nil {
		t.Fatal(err)
	}
	id := registration.Device.ID
	if _, err := store.DB.Exec("UPDATE devices SET actual_mode='enabled',desired_mode='enabled',suspension_id='',password_ready=1,received_version=1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	s := quiz.Service{Store: store}
	session, err := s.Create(ctx, id, "cycle-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.Create(ctx, id, "cycle-1", 1)
	if err != nil || duplicate.ID != session.ID || duplicate.PlayURL != session.PlayURL {
		t.Fatal("周期重复创建", err)
	}
	if _, err := s.Create(ctx, id, "cycle-forged", 1); !errors.Is(err, quiz.ErrConflict) {
		t.Fatalf("未阻止并行周期: %v", err)
	}
	token := strings.TrimPrefix(session.PlayURL, "/play/")
	current, err := s.Current(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	wrong := quiz.AnswerInput{RequestID: "wrong", AssignmentID: current.AssignmentID, ChoiceIDs: []string{"X"}}
	next, err := s.Answer(ctx, token, wrong)
	if err != nil || next.Question.ID == current.Question.ID || next.Passed {
		t.Fatalf("答错未换题: %+v %v", next, err)
	}
	replay, err := s.Answer(ctx, token, wrong)
	if err != nil || replay.AssignmentID != next.AssignmentID {
		t.Fatal("重复答错多次换题", err)
	}
	wrong.ChoiceIDs = []string{"A"}
	if _, err := s.Answer(ctx, token, wrong); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("幂等请求接受不同内容", err)
	}
	wrong.RequestID = "old-assignment"
	if _, err := s.Answer(ctx, token, wrong); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("旧分配被接受", err)
	}
	if _, err := s.Complete(ctx, id, session.ID); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("未通过会话可伪造恢复", err)
	}
	var answerRaw string
	if err := store.DB.QueryRow("SELECT answer_json FROM questions WHERE id=?", next.Question.ID).Scan(&answerRaw); err != nil {
		t.Fatal(err)
	}
	var answer model.Answer
	json.Unmarshal([]byte(answerRaw), &answer)
	if _, err := store.DB.Exec("UPDATE questions SET answer_json='{}',status='withdrawn'"); err != nil {
		t.Fatal(err)
	}
	input := quiz.AnswerInput{RequestID: "pass", AssignmentID: next.AssignmentID, ChoiceIDs: answer.ChoiceIDs}
	for _, blank := range answer.Blanks {
		input.Blanks = append(input.Blanks, blank[0])
	}
	passed, err := s.Answer(ctx, token, input)
	if err != nil || !passed.Passed {
		t.Fatal("后台编辑改变当前答案快照", err)
	}
	passed2, err := s.Answer(ctx, token, input)
	if err != nil || !passed2.Passed {
		t.Fatal("通过提交不幂等", err)
	}
	if _, err := s.Get(ctx, "other-device", session.ID); !errors.Is(err, quiz.ErrNotFound) {
		t.Fatal("跨设备会话读取成功", err)
	}
	if _, err := s.Complete(ctx, id, session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Complete(ctx, id, session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Current(ctx, token); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("结束后令牌仍可答题", err)
	}
}
