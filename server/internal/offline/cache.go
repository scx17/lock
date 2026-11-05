package offline

import (
	"context"
	"encoding/json"
	"errors"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/questions"
	"quizlock.local/server/internal/quiz"
)

func cacheCursor(ctx context.Context, db quiz.Reader) (catalog.Cursor, int64, error) {
	var cursor, stage string
	var through int64
	err := db.QueryRowContext(ctx, "SELECT cursor,stage,through FROM cache_meta WHERE id=1").Scan(&cursor, &stage, &through)
	if err != nil {
		return catalog.Cursor{}, 0, err
	}
	if stage != "" {
		cursor = stage
	}
	var result catalog.Cursor
	err = json.Unmarshal([]byte(cursor), &result)
	return result, through, err
}
func (e *Engine) Cursor(ctx context.Context) (catalog.Cursor, int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return cacheCursor(ctx, e.DB)
}

// ApplyDelta 在分段更新全部校验完成前保留原题库，断电后可以从暂存游标继续。
func (e *Engine) ApplyDelta(ctx context.Context, delta catalog.Delta) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	base, through, err := cacheCursor(ctx, tx)
	if err != nil {
		return err
	}
	var stage string
	if err := tx.QueryRowContext(ctx, "SELECT stage FROM cache_meta WHERE id=1").Scan(&stage); err != nil {
		return err
	}
	if delta.Cursor == base && ((delta.Complete && stage == "" && delta.Through == delta.Revision) || (!delta.Complete && stage != "" && delta.Through == through)) {
		return nil
	}
	if delta.Requested != base {
		return errors.New("题库响应不属于当前请求")
	}
	if len(delta.Items) == 0 && !delta.Complete {
		return errors.New("题库分页没有前进")
	}
	if delta.Reset {
		base = catalog.Cursor{Epoch: delta.Epoch}
		through = delta.Through
		if _, err := tx.ExecContext(ctx, "DELETE FROM cache_stage"); err != nil {
			return err
		}
	} else if delta.Epoch != base.Epoch {
		return errors.New("题库实例已改变，需要重新同步")
	}
	if !delta.Reset && len(delta.Items) == 0 && delta.Complete && delta.Revision == base.Revision && delta.Digest == base.Digest && stage == "" {
		return nil
	}
	if stage == "" && !delta.Reset {
		if _, err := tx.ExecContext(ctx, "DELETE FROM cache_stage"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO cache_stage SELECT * FROM cache"); err != nil {
			return err
		}
		through = delta.Through
	}
	if delta.Through != through || delta.Revision > through {
		return errors.New("题库分页边界不一致")
	}
	for _, change := range delta.Items {
		if change.Revision <= base.Revision || change.Revision > through || change.QuestionID == "" {
			return errors.New("题库增量顺序无效")
		}
		payload := []byte("null")
		if !change.Deleted {
			if change.Question == nil || change.Question.ID != change.QuestionID {
				return errors.New("题库题目身份无效")
			}
			q := change.Question.Core.Model()
			q.SourceID = 1
			if err := questions.ValidateQuestion(&q); err != nil {
				return err
			}
			payload, err = json.Marshal(change.Question)
			if err != nil {
				return err
			}
		}
		if catalog.Digest(payload) != change.ContentDigest || catalog.Chain(base.Digest, change) != change.ChainDigest {
			return errors.New("题库增量摘要不一致")
		}
		if change.Deleted {
			if change.Question != nil {
				return errors.New("删除事件不应携带题面")
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM cache_stage WHERE id=?", change.QuestionID); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, "INSERT INTO cache_stage(id,json,revision) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET json=excluded.json,revision=excluded.revision", change.QuestionID, string(payload), change.Revision); err != nil {
				return err
			}
		}
		base = catalog.Cursor{Epoch: delta.Epoch, Revision: change.Revision, Digest: change.ChainDigest}
	}
	if base.Revision != delta.Revision || base.Digest != delta.Digest || delta.Complete != (base.Revision == through) {
		return errors.New("题库游标未覆盖完整响应")
	}
	raw, _ := json.Marshal(base)
	if delta.Complete {
		var activeJSON string
		if err := tx.QueryRowContext(ctx, "SELECT cursor FROM cache_meta WHERE id=1").Scan(&activeJSON); err != nil {
			return err
		}
		var active catalog.Cursor
		if err := json.Unmarshal([]byte(activeJSON), &active); err != nil {
			return err
		}
		if active.Epoch != base.Epoch {
			if _, err := tx.ExecContext(ctx, "DELETE FROM cached_lessons"); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM cached_books"); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM cache"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO cache SELECT * FROM cache_stage"); err != nil {
			return err
		}
		if err := refreshChoices(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM cache_stage"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE cache_meta SET cursor=?,stage='',through=0 WHERE id=1", string(raw)); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, "UPDATE cache_meta SET stage=?,through=? WHERE id=1", string(raw), through); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func cachedPool(ctx context.Context, db quiz.Reader, p quiz.Policy) ([]CachedQuestion, error) {
	var raw string
	if err := db.QueryRowContext(ctx, "SELECT cursor FROM cache_meta WHERE id=1").Scan(&raw); err != nil {
		return nil, err
	}
	var cursor catalog.Cursor
	if err := json.Unmarshal([]byte(raw), &cursor); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, "SELECT json,revision FROM cache ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CachedQuestion{}
	for rows.Next() {
		var raw string
		var item CachedQuestion
		if err := rows.Scan(&raw, &item.Revision); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.Question); err != nil {
			return nil, err
		}
		item.Epoch = cursor.Epoch
		match, err := catalog.Matches(item.Question, p)
		if err != nil {
			return nil, err
		}
		if match {
			result = append(result, item)
		}
	}
	return result, rows.Err()
}

func readPool(ctx context.Context, db quiz.Reader, id string) ([]CachedQuestion, error) {
	var raw string
	if err := db.QueryRowContext(ctx, "SELECT pool FROM cycles WHERE id=?", id).Scan(&raw); err != nil {
		return nil, err
	}
	var items []CachedQuestion
	err := json.Unmarshal([]byte(raw), &items)
	return items, err
}
func pick(ctx context.Context, db quiz.Reader, pool []CachedQuestion, exclude int) (int, error) {
	rows, err := db.QueryContext(ctx, "SELECT question_id,level FROM stats WHERE level>0")
	if err != nil {
		return 0, err
	}
	levels := map[string]int{}
	for rows.Next() {
		var id string
		var level int
		if err := rows.Scan(&id, &level); err != nil {
			rows.Close()
			return 0, err
		}
		levels[id] = level
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	weights := make([]int, len(pool))
	for i, q := range pool {
		if i != exclude {
			weights[i] = quiz.ReviewWeight(levels[q.Question.ID])
		}
	}
	return quiz.DrawWeightedIndex(weights)
}
