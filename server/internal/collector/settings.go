package collector

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
	_ "time/tzdata"

	"quizlock.local/server/internal/storage"
)

var shanghai, _ = time.LoadLocation("Asia/Shanghai")

type Settings struct {
	Enabled     bool
	Schedule    string
	Subjects    []int
	NextAttempt string
	LastError   string
}

func LoadSettings(ctx context.Context, store *storage.Store) (Settings, error) {
	var s Settings
	var raw string
	err := store.DB.QueryRowContext(ctx, "SELECT enabled,schedule,subjects_json,next_attempt,last_error FROM collection_settings WHERE id=1").Scan(&s.Enabled, &s.Schedule, &raw, &s.NextAttempt, &s.LastError)
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal([]byte(raw), &s.Subjects)
}

func SaveSettings(ctx context.Context, store *storage.Store, s Settings) error {
	parsed, err := time.Parse("15:04", s.Schedule)
	if err != nil || parsed.Format("15:04") != s.Schedule {
		return errors.New("采集时间必须为 HH:MM，使用北京时间")
	}
	slices.Sort(s.Subjects)
	s.Subjects = slices.Compact(s.Subjects)
	if len(s.Subjects) == 0 {
		return errors.New("至少选择一个采集科目")
	}
	for _, id := range s.Subjects {
		if !slices.Contains([]int{1, 2, 3, 10, 11}, id) {
			return errors.New("采集科目无效")
		}
	}
	raw, _ := json.Marshal(s.Subjects)
	_, err = store.DB.ExecContext(ctx, "UPDATE collection_settings SET enabled=?,schedule=?,subjects_json=? WHERE id=1", s.Enabled, s.Schedule, string(raw))
	return err
}

func Due(now time.Time, schedule string) bool { return now.In(shanghai).Format("15:04") >= schedule }

func NextSchedule(now time.Time, schedule string) time.Time {
	parsed, _ := time.Parse("15:04", schedule)
	local := now.In(shanghai)
	next := time.Date(local.Year(), local.Month(), local.Day(), parsed.Hour(), parsed.Minute(), 0, 0, shanghai)
	if !next.After(local) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

type Run struct {
	Date                                                                                  string
	Status                                                                                string
	Used, Remaining                                                                       int
	MemberRemaining                                                                       *int
	Fetched, Inserted, IDDuplicates, ContentDuplicates, Conflicts, Reserved, UnknownPages int
	Reason, StartedAt, UpdatedAt                                                          string
}

type Request struct {
	ID, Date, ScopeKey, GroupKey, State                                                     string
	Scope                                                                                   Scope
	Before                                                                                  Quota
	Offset, Limit, Returned, Inserted, IDDuplicates, ContentDuplicates, Conflicts, Reserved int
	Digest, Error, CreatedAt, UpdatedAt                                                     string
}

func Runs(ctx context.Context, store *storage.Store) ([]Run, error) {
	rows, err := store.DB.QueryContext(ctx, `SELECT quota_date,status,used,remaining,member_remaining,fetched,inserted,id_duplicates,content_duplicates,conflicts,reserved,unknown_pages,reason,started_at,updated_at FROM collection_runs ORDER BY quota_date DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := []Run{}
	for rows.Next() {
		var r Run
		if err := rows.Scan(&r.Date, &r.Status, &r.Used, &r.Remaining, &r.MemberRemaining, &r.Fetched, &r.Inserted, &r.IDDuplicates, &r.ContentDuplicates, &r.Conflicts, &r.Reserved, &r.UnknownPages, &r.Reason, &r.StartedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

func StatusName(status string) string {
	switch status {
	case "running":
		return "采集中"
	case "complete":
		return "免费额度已用完"
	case "waiting":
		return "未完成，等待续跑"
	case "date_changed":
		return "额度日已变更，旧日未完成"
	case "pending":
		return "请求结果待确认"
	case "imported":
		return "已保存并入库"
	case "unknown":
		return "响应遗失，已隔离"
	case "invalid":
		return "响应已保存，需检查结构"
	case "failed":
		return "接口拒绝请求"
	default:
		return status
	}
}
