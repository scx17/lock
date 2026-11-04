package collector

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"quizlock.local/server/internal/importer"
	"quizlock.local/server/internal/questions"
)

func (c *Collector) rawPath(id string) string {
	return filepath.Join(c.Store.DataDir, "collection", "responses", id+".json")
}

func (c *Collector) begin(ctx context.Context, date string, scope Scope, quota Quota, limit int) (Request, error) {
	id := uuid.NewString()
	now := c.Now().UTC().Format(time.RFC3339)
	rawScope, _ := json.Marshal(scope)
	rawQuota, _ := json.Marshal(quota)
	_, err := c.Store.DB.ExecContext(ctx, `INSERT INTO collection_requests(id,quota_date,scope_key,group_key,scope_json,quota_before_json,page_offset,page_limit,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, id, date, scope.Key, scope.Group, string(rawScope), string(rawQuota), scope.Offset, limit, now, now)
	return Request{ID: id, Date: date, ScopeKey: scope.Key, GroupKey: scope.Group, Scope: scope, Before: quota, Offset: scope.Offset, Limit: limit, State: "pending"}, err
}

func (c *Collector) saveRaw(request Request, raw []byte) error {
	name := c.rawPath(request.ID)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(name), ".response-*")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	_, writeErr := file.Write(raw)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temporary, name)
}

type questionPage struct {
	Items     []json.RawMessage `json:"items"`
	Count     *int              `json:"count"`
	Used      *int              `json:"quota_used_today"`
	Remaining *int              `json:"quota_remaining_today"`
}

func (c *Collector) importSaved(ctx context.Context, request Request, raw []byte) error {
	digest := importer.Digest(raw)
	if request.Digest != "" && request.Digest != digest {
		return errors.New("已保存题源响应的摘要不一致，停止重放")
	}
	var page questionPage
	if err := json.Unmarshal(raw, &page); err != nil {
		return c.invalid(ctx, request, digest, "题源成功响应不是有效 JSON，原文已保存")
	}
	if page.Count == nil || page.Used == nil || page.Remaining == nil || *page.Count != len(page.Items) || len(page.Items) > request.Limit || *page.Used < 0 || *page.Remaining < 0 {
		return c.invalid(ctx, request, digest, "题源返回题量或额度字段不符合约定，原文已保存")
	}
	items := make([]importer.RawQuestion, 0, len(page.Items))
	for _, rawQuestion := range page.Items {
		question, err := importer.DecodeQuestion(rawQuestion)
		grade, _ := importer.GradeAndSemester(question.GradeID)
		if err != nil || grade < 2 || grade > 6 || grade != request.Scope.Grade || question.SubjectID != request.Scope.SubjectID {
			return c.invalid(ctx, request, digest, "题目身份、年级或科目与请求范围不符，原文已保存")
		}
		items = append(items, question)
	}
	tx, err := c.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM collection_requests WHERE id=?", request.ID).Scan(&state); err != nil {
		return err
	}
	if state == "imported" {
		return nil
	}
	result, err := importer.ImportInTransaction(ctx, tx, items)
	if err != nil {
		return err
	}
	reserved := 0
	if request.Scope.LessonID > 0 {
		for _, question := range items {
			var sourceID int64
			if err := tx.QueryRowContext(ctx, "SELECT source_id FROM source_identities WHERE provider='tizhuang' AND provider_id=?", question.ID).Scan(&sourceID); err != nil {
				return err
			}
			ok, err := questions.ReserveInTransaction(ctx, tx, sourceID, request.Scope.LessonID)
			if err != nil {
				return err
			}
			if ok {
				reserved++
			}
		}
	}
	now := c.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `UPDATE collection_requests SET state='imported',returned=?,inserted=?,id_duplicates=?,content_duplicates=?,conflicts=?,reserved=?,raw_digest=?,updated_at=? WHERE id=?`, len(items), result.Inserted, result.IDDuplicates, result.ContentDuplicates, result.Conflicts, reserved, digest, now, request.ID); err != nil {
		return err
	}
	exhausted := ""
	if len(items) == 0 {
		exhausted = request.Date
	}
	if err := setCursor(ctx, tx, request.ScopeKey, request.Offset+len(items), exhausted); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE collection_runs SET fetched=fetched+?,inserted=inserted+?,id_duplicates=id_duplicates+?,content_duplicates=content_duplicates+?,conflicts=conflicts+?,reserved=reserved+?,updated_at=? WHERE quota_date=?`, len(items), result.Inserted, result.IDDuplicates, result.ContentDuplicates, result.Conflicts, reserved, now, request.Date)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func setCursor(ctx context.Context, tx *sql.Tx, key string, offset int, exhausted string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO collection_cursors(scope_key,offset,exhausted_day) VALUES(?,?,?) ON CONFLICT(scope_key) DO UPDATE SET offset=excluded.offset,exhausted_day=excluded.exhausted_day`, key, offset, exhausted)
	return err
}

func (c *Collector) invalid(ctx context.Context, request Request, digest, reason string) error {
	tx, err := c.Store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE collection_requests SET state='invalid',raw_digest=?,error=?,updated_at=? WHERE id=?", digest, reason, c.Now().UTC().Format(time.RFC3339), request.ID); err != nil {
		return err
	}
	if err := setCursor(ctx, tx, request.ScopeKey, request.Offset+request.Limit, request.Date); err != nil {
		return err
	}
	return tx.Commit()
}

func Requests(ctx context.Context, store interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, date string, onlyPending bool) ([]Request, error) {
	rows, err := store.QueryContext(ctx, `SELECT id,quota_date,scope_key,group_key,scope_json,quota_before_json,page_offset,page_limit,state,returned,inserted,id_duplicates,content_duplicates,conflicts,reserved,raw_digest,error,created_at,updated_at FROM collection_requests WHERE (?='' OR quota_date=?) AND (?=0 OR state='pending') ORDER BY created_at DESC,id DESC`, date, date, onlyPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	requests := []Request{}
	for rows.Next() {
		var r Request
		var scope, quota string
		if err := rows.Scan(&r.ID, &r.Date, &r.ScopeKey, &r.GroupKey, &scope, &quota, &r.Offset, &r.Limit, &r.State, &r.Returned, &r.Inserted, &r.IDDuplicates, &r.ContentDuplicates, &r.Conflicts, &r.Reserved, &r.Digest, &r.Error, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(scope), &r.Scope); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(quota), &r.Before); err != nil {
			return nil, err
		}
		requests = append(requests, r)
	}
	return requests, rows.Err()
}

// Replay 只重放已经落盘的响应，不发起取题请求。
func (c *Collector) Replay(ctx context.Context) error {
	requests, err := Requests(ctx, c.Store.DB, "", true)
	if err != nil {
		return err
	}
	for _, r := range requests {
		raw, err := os.ReadFile(c.rawPath(r.ID))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := c.importSaved(ctx, r, raw); err != nil {
			return err
		}
	}
	return nil
}

func (c *Collector) reconcile(ctx context.Context, quota Quota) error {
	requests, err := Requests(ctx, c.Store.DB, "", true)
	if err != nil {
		return err
	}
	for _, r := range requests {
		// 只要意图可能已经发往服务端，就不重复请求同一页。
		reason := fmt.Sprintf("请求无完整响应；核对额度日 %s，已用 %d，剩余 %d；该范围本日隔离，无法还原的题目不计为入库", quota.Date, quota.Used, quota.Remaining)
		tx, err := c.Store.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE collection_requests SET state='unknown',error=?,updated_at=? WHERE id=? AND state='pending'", reason, c.Now().UTC().Format(time.RFC3339), r.ID)
		if err == nil {
			err = setCursor(ctx, tx, r.ScopeKey, r.Offset+r.Limit, quota.Date)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE collection_runs SET unknown_pages=unknown_pages+1 WHERE quota_date=?", r.Date)
		}
		if err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
		if err != nil {
			return err
		}
	}
	return nil
}
