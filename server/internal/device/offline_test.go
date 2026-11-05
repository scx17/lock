package device_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/testfixture"
)

func TestOfflineAttemptsAreOrderedVersionedAndAtomic(t *testing.T) {
	ctx := context.Background()
	store := testfixture.Questions(t)
	service := device.Service{Store: store}
	register := func(name string) string {
		t.Helper()
		invite, err := service.Invite(ctx, name, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		value, err := service.Register(ctx, invite.Code, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return value.Device.ID
	}
	a, b := register("离线设备 A"), register("离线设备 B")
	delta, err := catalog.Changes(ctx, store, catalog.Cursor{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	q := delta.Items[0]
	first := device.OfflineAttempt{EventID: "event-1", Sequence: 1, CycleID: "cycle-1", QuestionID: q.QuestionID, Epoch: delta.Epoch, Revision: q.Revision, QuestionDigest: q.Question.Core.Digest(), Input: quiz.AnswerInput{RequestID: "request-1", AssignmentID: "assignment-1", ChoiceIDs: []string{"X"}}, AnsweredAt: time.Now().UTC()}
	second := first
	second.EventID, second.Sequence, second.Input.RequestID = "event-2", 2, "request-2"
	second.Input.ChoiceIDs = []string{"A"}
	assertCount := func(id string, attempts, wrong int) {
		t.Helper()
		value, err := (&quiz.Service{Store: store}).Statistics(ctx, id, 1)
		if err != nil || value.Summary.Attempts != attempts || value.Summary.WrongAnswers != wrong {
			t.Fatal("补报计数错误", value, err)
		}
	}
	if _, err := service.UploadAttempts(ctx, a, []device.OfflineAttempt{second}); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("接受乱序补报", err)
	}
	invalid := second
	invalid.QuestionDigest = "unknown-version"
	if _, err := service.UploadAttempts(ctx, a, []device.OfflineAttempt{first, invalid}); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("接受未知题目版本", err)
	}
	assertCount(a, 0, 0)
	for i := 0; i < 2; i++ {
		receipts, err := service.UploadAttempts(ctx, a, []device.OfflineAttempt{first})
		if err != nil || len(receipts) != 1 || receipts[0].Correct {
			t.Fatal("重复补报结果不一致", receipts, err)
		}
	}
	assertCount(a, 1, 1)
	conflicting := first
	conflicting.Input.ChoiceIDs = []string{"A"}
	if _, err := service.UploadAttempts(ctx, a, []device.OfflineAttempt{conflicting}); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("接受同标识不同内容", err)
	}
	if _, err := store.DB.ExecContext(ctx, "UPDATE questions SET answer_json=? WHERE id=?", `{"choiceIds":["B"]}`, q.QuestionID); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Changes(ctx, store, delta.Cursor, 0); err != nil {
		t.Fatal(err)
	}
	receipts, err := service.UploadAttempts(ctx, a, []device.OfflineAttempt{first, second})
	if err != nil || len(receipts) != 2 || !receipts[1].Correct {
		t.Fatal("未按离线时的不可变版本判题", receipts, err)
	}
	assertCount(a, 2, 1)
	if _, err := service.UploadAttempts(ctx, b, []device.OfflineAttempt{first}); err != nil {
		t.Fatal("设备之间混用补报去重标识", err)
	}
	assertCount(b, 1, 1)
	assertCount(a, 2, 1)
}
