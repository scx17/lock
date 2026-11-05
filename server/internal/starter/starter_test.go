package starter

import (
	"context"
	"testing"

	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/storage"
)

func TestReviewedStarterAndIdempotentImport(t *testing.T) {
	items, err := Questions()
	if err != nil || len(items) != 8 {
		t.Fatal(err)
	}
	inputs := []quiz.AnswerInput{{ChoiceIDs: []string{"B"}}, {ChoiceIDs: []string{"A"}}, {ChoiceIDs: []string{"B", "A"}}, {ChoiceIDs: []string{"A", "B"}}, {ChoiceIDs: []string{"T"}}, {ChoiceIDs: []string{"F"}}, {Blanks: []string{"36"}}, {Blanks: []string{"8", "8"}}}
	if 8+7 != 15 || 36-9 != 27 || 6+6 != 12 || 3*4 != 12 || 15-4 == 12 || 4*5 != 20 || 28-8 != 20 || 9+9 == 20 || 7*6 != 42 || 48/6 == 7 || 9*4 != 36 || 24/3 != 8 || 56/7 != 8 {
		t.Fatal("基础算术复核失败")
	}
	for i, q := range items {
		if !quiz.Judge(q.Core.Model(), inputs[i]) {
			t.Fatalf("起步题 %s 答案错误", q.ID)
		}
	}
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := Import(ctx, store); err != nil {
		t.Fatal(err)
	}
	if err := Import(ctx, store); err != nil {
		t.Fatal(err)
	}
	pool, err := quiz.Pool(ctx, store.DB, quiz.Policy{})
	if err != nil || len(pool) != 8 {
		t.Fatal("初始已审核题库不可用", len(pool), err)
	}
	if _, err := store.DB.Exec("UPDATE questions SET status='withdrawn' WHERE id=?", items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := Import(ctx, store); err != nil {
		t.Fatal(err)
	}
	pool, err = quiz.Pool(ctx, store.DB, quiz.Policy{})
	if err != nil || len(pool) != 7 {
		t.Fatal("启动时重新发布已撤回起步题", err)
	}
}
