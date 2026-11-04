package collector

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"quizlock.local/server/internal/storage"
)

var ErrBusy = errors.New("采集任务正在运行")

type Collector struct {
	Store     *storage.Store
	API       API
	Logger    *slog.Logger
	Now       func() time.Time
	PageDelay time.Duration
	mu        sync.Mutex
	wake      chan struct{}
}

func New(store *storage.Store, api API, logger *slog.Logger) *Collector {
	return &Collector{Store: store, API: api, Logger: logger, Now: time.Now, PageDelay: time.Second, wake: make(chan struct{}, 1)}
}

func (c *Collector) retry(ctx context.Context, date, reason string, delay time.Duration) error {
	if delay <= 0 {
		delay = 30 * time.Minute
	}
	next := c.Now().Add(delay).UTC().Format(time.RFC3339)
	_, err := c.Store.DB.ExecContext(ctx, "UPDATE collection_settings SET next_attempt=?,last_error=? WHERE id=1", next, reason)
	if err != nil {
		return err
	}
	_, err = c.Store.DB.ExecContext(ctx, "UPDATE collection_runs SET status='waiting',reason=?,updated_at=? WHERE ((?<>'' AND quota_date=?) OR (?='' AND status IN ('running','waiting'))) AND status<>'complete'", reason, c.Now().UTC().Format(time.RFC3339), date, date, date)
	return err
}

func retryAfter(err error) time.Duration {
	var apiError *HTTPError
	if errors.As(err, &apiError) && apiError.RetryAfter > 0 {
		return apiError.RetryAfter
	}
	return 30 * time.Minute
}

func (c *Collector) recordQuota(ctx context.Context, q Quota) error {
	now := c.Now().UTC().Format(time.RFC3339)
	_, err := c.Store.DB.ExecContext(ctx, `INSERT INTO collection_runs(quota_date,status,used,remaining,member_remaining,started_at,updated_at) VALUES(?,'running',?,?,?,?,?) ON CONFLICT(quota_date) DO UPDATE SET used=excluded.used,remaining=excluded.remaining,member_remaining=excluded.member_remaining,updated_at=excluded.updated_at`, q.Date, q.Used, q.Remaining, q.MemberRemaining, now, now)
	if err != nil {
		return err
	}
	_, err = c.Store.DB.ExecContext(ctx, "UPDATE collection_runs SET status='date_changed',reason='题源返回的额度日已改变；旧日剩余额度不借用新日补取',updated_at=? WHERE quota_date<>? AND status IN ('running','waiting')", now, q.Date)
	return err
}

func (c *Collector) finish(ctx context.Context, date string) error {
	if _, err := c.Store.DB.ExecContext(ctx, "UPDATE collection_runs SET status='complete',reason='',updated_at=? WHERE quota_date=?", c.Now().UTC().Format(time.RFC3339), date); err != nil {
		return err
	}
	_, err := c.Store.DB.ExecContext(ctx, "UPDATE collection_settings SET last_error='',next_attempt=? WHERE id=1", NextSchedule(c.Now(), c.schedule(ctx)).UTC().Format(time.RFC3339))
	return err
}

func (c *Collector) schedule(ctx context.Context) string {
	s, err := LoadSettings(ctx, c.Store)
	if err != nil {
		return "06:00"
	}
	return s.Schedule
}

// Tick 在启动、定时检查及人工续跑时共用。人工续跑也遵守退避时间。
func (c *Collector) Tick(ctx context.Context, manual bool) error {
	if !c.mu.TryLock() {
		return ErrBusy
	}
	defer c.mu.Unlock()
	if err := c.Replay(ctx); err != nil {
		return err
	}
	settings, err := LoadSettings(ctx, c.Store)
	if err != nil {
		return err
	}
	if !settings.Enabled || (!manual && !Due(c.Now(), settings.Schedule)) {
		return nil
	}
	if deadline, err := time.Parse(time.RFC3339, settings.NextAttempt); err == nil && c.Now().Before(deadline) {
		return nil
	}
	quota, err := c.API.Quota(ctx)
	if err != nil {
		return c.retry(ctx, "", err.Error(), retryAfter(err))
	}
	if err := quota.Validate(); err != nil {
		return c.retry(ctx, "", err.Error(), 0)
	}
	if err := c.recordQuota(ctx, quota); err != nil {
		return err
	}
	if err := c.reconcile(ctx, quota); err != nil {
		return err
	}
	date := quota.Date
	var status string
	if err := c.Store.DB.QueryRowContext(ctx, "SELECT status FROM collection_runs WHERE quota_date=?", date).Scan(&status); err != nil {
		return err
	}
	if quota.Remaining == 0 {
		return c.finish(ctx, date)
	}
	if status == "complete" {
		return c.retry(ctx, date, "当天已完成；额度记录发生变化，不再自动重新采集", 0)
	}
	if _, err := c.Store.DB.ExecContext(ctx, "UPDATE collection_runs SET status='running',reason='' WHERE quota_date=?", date); err != nil {
		return err
	}
	// 空目录也会产生未扣额的请求，上限用于避免异常目录导致单次无限循环。
	for attempt := 0; attempt < 500; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		settings, err = LoadSettings(ctx, c.Store)
		if err != nil {
			return err
		}
		if !settings.Enabled {
			return c.retry(ctx, date, "已暂停自动采集，保留当日进度", 0)
		}
		if quota.Available() == 0 {
			reason := "达到每日 200 条免费目标，题源仍报告剩余额度，需核对账户限制"
			if quota.MemberRemaining != nil && *quota.MemberRemaining == 0 {
				reason = "成员剩余额度为零，免费总额度尚未用完"
			}
			return c.retry(ctx, date, reason, 0)
		}
		scopes, err := c.scopes(ctx, date, settings.Subjects)
		if err != nil {
			return err
		}
		if len(scopes) == 0 {
			return c.retry(ctx, date, "所有已配置的二至六年级范围已空或隔离；当日额度尚未用完", 0)
		}
		scope := scopes[0]
		// 每个计费请求前重新读取额度，包含其他客户端及成员额度消耗。
		quota, err = c.API.Quota(ctx)
		if err != nil {
			return c.retry(ctx, date, err.Error(), retryAfter(err))
		}
		if err := quota.Validate(); err != nil {
			return c.retry(ctx, date, err.Error(), 0)
		}
		if err := c.recordQuota(ctx, quota); err != nil {
			return err
		}
		if quota.Date != date {
			return nil
		}
		if quota.Remaining == 0 {
			return c.finish(ctx, date)
		}
		if quota.Available() == 0 {
			continue
		}
		limit := min(100, scope.Wanted, quota.Available())
		request, err := c.begin(ctx, date, scope, quota, limit)
		if err != nil {
			return err
		}
		raw, requestErr := c.API.Questions(ctx, scope.Parameters(limit))
		if requestErr == nil {
			if err := c.saveRaw(request, raw); err != nil {
				_ = c.retry(ctx, date, "响应存盘失败；停止取题，待核对额度与磁盘", 0)
				return err
			}
			if err := c.importSaved(ctx, request, raw); err != nil {
				return err
			}
		} else {
			var apiError *HTTPError
			if errors.As(requestErr, &apiError) && apiError.Status >= 400 && apiError.Status < 500 {
				if _, err := c.Store.DB.ExecContext(ctx, "UPDATE collection_requests SET state='failed',error=?,updated_at=? WHERE id=?", requestErr.Error(), c.Now().UTC().Format(time.RFC3339), request.ID); err != nil {
					return err
				}
				return c.retry(ctx, date, requestErr.Error(), retryAfter(requestErr))
			}
		}
		quota, err = c.API.Quota(ctx)
		if err != nil {
			return c.retry(ctx, date, "取题后额度核对失败；暂停新的取题，已落盘响应保留", retryAfter(err))
		}
		if err := quota.Validate(); err != nil {
			return c.retry(ctx, date, err.Error(), 0)
		}
		if err := c.recordQuota(ctx, quota); err != nil {
			return err
		}
		if err := c.reconcile(ctx, quota); err != nil {
			return err
		}
		if quota.Date != date {
			return nil
		}
		if quota.Remaining == 0 {
			return c.finish(ctx, date)
		}
		if requestErr != nil {
			return c.retry(ctx, date, "请求结果不明，已核对额度并隔离该范围；退避后继续其他范围", retryAfter(requestErr))
		}
		if c.PageDelay > 0 {
			timer := time.NewTimer(c.PageDelay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			}
		}
	}
	return c.retry(ctx, date, "单次范围检查达到 500 页；保留进度，退避后继续", 0)
}

func (c *Collector) Run(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	manual := false
	for {
		if err := c.Tick(ctx, manual); err != nil && !errors.Is(err, context.Canceled) {
			c.Logger.Error("每日采集暂停", "error", err)
		}
		manual = false
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-c.wake:
			manual = true
		}
	}
}

func (c *Collector) Wake() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}
