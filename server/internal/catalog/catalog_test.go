package catalog_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/testfixture"
)

func checkChain(t *testing.T, previous catalog.Cursor, delta catalog.Delta) {
	t.Helper()
	if delta.Reset {
		previous = catalog.Cursor{Epoch: delta.Epoch}
	}
	for _, item := range delta.Items {
		raw := []byte("null")
		if !item.Deleted {
			var err error
			raw, err = json.Marshal(item.Question)
			if err != nil {
				t.Fatal(err)
			}
		}
		if item.Revision <= previous.Revision || catalog.Digest(raw) != item.ContentDigest || catalog.Chain(previous.Digest, item) != item.ChainDigest {
			t.Fatal("增量顺序、内容或链摘要不一致", item.Revision)
		}
		previous = catalog.Cursor{Epoch: delta.Epoch, Revision: item.Revision, Digest: item.ChainDigest}
	}
	if previous != delta.Cursor {
		t.Fatal("响应游标与增量不一致", previous, delta.Cursor)
	}
}

func TestPaginationKeepsSnapshotAndSubsequentChanges(t *testing.T) {
	ctx := context.Background()
	store := testfixture.Questions(t)
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := 0; i < 195; i++ {
		id := fmt.Sprintf("page-%03d", i)
		if _, err := tx.ExecContext(ctx, `INSERT INTO questions SELECT ?,source_id,subject_id,kind,prompt,options_json,answer_json,?,status,active,reviewed,updated_at FROM questions WHERE id='fixture-0'`, id, id); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO question_lessons VALUES(?,110,1)", id); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	first, err := catalog.Changes(ctx, store, catalog.Cursor{}, 0)
	if err != nil || !first.Reset || first.Complete || len(first.Items) != 100 || first.Through != 205 {
		t.Fatal("首段分页错误", first, err)
	}
	checkChain(t, catalog.Cursor{}, first)
	if _, err := store.DB.ExecContext(ctx, "UPDATE questions SET prompt='分页期间修改的新题干' WHERE id='page-194'"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.ExecContext(ctx, "UPDATE questions SET status='withdrawn' WHERE id='fixture-0'"); err != nil {
		t.Fatal(err)
	}
	cursor := first.Cursor
	count := len(first.Items)
	for {
		delta, err := catalog.Changes(ctx, store, cursor, first.Through)
		if err != nil || delta.Reset || delta.Requested != cursor || delta.Through != first.Through {
			t.Fatal("分页边界改变", delta, err)
		}
		checkChain(t, cursor, delta)
		for _, item := range delta.Items {
			if item.Deleted || item.Question.Prompt == "分页期间修改的新题干" {
				t.Fatal("分页中混入快照之后的变化")
			}
		}
		count += len(delta.Items)
		cursor = delta.Cursor
		if delta.Complete {
			break
		}
	}
	if count != 205 {
		t.Fatal("分页遗漏或重复", count)
	}
	delta, err := catalog.Changes(ctx, store, cursor, 0)
	if err != nil || delta.Reset || !delta.Complete || len(delta.Items) != 2 || delta.Through != 207 {
		t.Fatal("后续修改与撤回丢失", delta, err)
	}
	checkChain(t, cursor, delta)
	if delta.Items[0].QuestionID != "page-194" || delta.Items[0].Question.Prompt != "分页期间修改的新题干" || !delta.Items[1].Deleted || delta.Items[1].QuestionID != "fixture-0" {
		t.Fatal("后续增量内容错误", delta.Items)
	}
	current := delta.Cursor
	empty, err := catalog.Changes(ctx, store, current, 0)
	if err != nil || empty.Reset || !empty.Complete || len(empty.Items) != 0 || empty.Cursor != current {
		t.Fatal("无更新时重复生成增量", empty, err)
	}
	for _, invalid := range []catalog.Cursor{{Epoch: "other"}, {Epoch: current.Epoch, Revision: current.Revision, Digest: "wrong"}, {Epoch: current.Epoch, Revision: current.Revision + 1}, {Epoch: current.Epoch, Digest: "wrong"}} {
		reset, err := catalog.Changes(ctx, store, invalid, 0)
		if err != nil || !reset.Reset || reset.Requested != invalid || len(reset.Items) != 100 || reset.Epoch != current.Epoch {
			t.Fatal("失配游标未重置", reset, err)
		}
	}
	if _, err := catalog.Changes(ctx, store, catalog.Cursor{Revision: -1}, 0); err == nil {
		t.Fatal("接受负游标")
	}
	if _, err := catalog.Changes(ctx, store, current, current.Revision+1); !errors.Is(err, quiz.ErrConflict) {
		t.Fatal("接受超出快照的分页", err)
	}
}

func TestUnreviewedOrUnverifiedContentIsWithdrawnFromCatalog(t *testing.T) {
	ctx := context.Background()
	store := testfixture.Questions(t)
	initial, err := catalog.Changes(ctx, store, catalog.Cursor{}, 0)
	if err != nil || len(initial.Items) != 10 {
		t.Fatal(initial, err)
	}
	for _, query := range []string{
		"UPDATE questions SET status='draft' WHERE id='fixture-0'",
		"UPDATE questions SET active=0 WHERE id='fixture-1'",
		"UPDATE questions SET reviewed=0 WHERE id='fixture-2'",
		"UPDATE question_lessons SET verified=0 WHERE question_id='fixture-3'",
		"UPDATE textbooks SET verified=0 WHERE id=2",
		"UPDATE lessons SET verified=0 WHERE id=301",
	} {
		if _, err := store.DB.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	delta, err := catalog.Changes(ctx, store, initial.Cursor, 0)
	if err != nil || len(delta.Items) != 6 || delta.Reset || !delta.Complete {
		t.Fatal("审核状态改变未从客户端库撤回", delta, err)
	}
	checkChain(t, initial.Cursor, delta)
	for _, item := range delta.Items {
		if !item.Deleted || item.Question != nil {
			t.Fatal("失去发布条件的题仍在客户端库", item)
		}
	}
}
