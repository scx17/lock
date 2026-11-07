package offline

import (
	"context"
	"testing"
	"time"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/testfixture"
)

func TestExpiryFinishesCurrentCycleThenLocksWithoutQuestions(t *testing.T) {
	ctx := context.Background()
	clock := newClock()
	e, err := Open(t.TempDir(), clock)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	e.LicenseVerifier = license.Verifier{PublicKey: testLicensePublic}
	if err := e.Configure(ctx, Configuration{Password: "test-only-password-4421"}); err != nil {
		t.Fatal(err)
	}
	end := clock.Now().Add(time.Second)
	code, err := license.Sign(license.Claims{Version: 1, LicenseID: "short-test", ProductID: license.ProductID, MachineID: e.machineID, Term: "month_1", IssuedAt: clock.Now(), StartsAt: clock.Now(), ExpiresAt: &end}, testLicensePrivate)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Activate(ctx, code); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	clock.advance(300 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	current := status(t, e)
	if current.License.Authorized || current.LockOnly {
		t.Fatal("当前周期未按快照收尾", current)
	}
	if _, err := e.Answer(ctx, current.Token, correctAnswer(t, e, "finish")); err != nil {
		t.Fatal(err)
	}
	clock.advance(30 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Restored(ctx, current.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if !status(t, e).LockOnly {
		t.Fatal("到期后仍创建出题周期")
	}
}

func TestWithdrawingEndpointQuestionsPreservesLocalLessonRange(t *testing.T) {
	ctx := context.Background()
	e, _ := openTest(t)
	store := testfixture.Questions(t)
	delta, err := catalog.Changes(ctx, store, catalog.Cursor{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	delta.Requested, _, _ = e.Cursor(ctx)
	if err := e.ApplyDelta(ctx, delta); err != nil {
		t.Fatal(err)
	}
	input := SettingsInput{UseLocal: true, Policy: quiz.Policy{IntervalSeconds: 600, QuestionScopes: []quiz.Scope{{LessonRange: &quiz.LessonRange{FromLessonID: 110, ToLessonID: 101}}}}}
	if err := e.SaveSettings(ctx, "test-only-password-4421", input); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("UPDATE questions SET status='withdrawn' WHERE id IN (SELECT question_id FROM question_lessons WHERE lesson_id=101)"); err != nil {
		t.Fatal(err)
	}
	cursor, _, _ := e.Cursor(ctx)
	delta, err = catalog.Changes(ctx, store, cursor, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ApplyDelta(ctx, delta); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal("撤回末课题目破坏了合法范围", err)
	}
	if s := status(t, e); s.IntervalSeconds != 600 || s.SettingsSource != "local" {
		t.Fatal(s)
	}
	if len(e.state.Policy.QuestionScopes[0].LessonIDs) != 3 {
		t.Fatal("已知课次端点丢失")
	}
}
