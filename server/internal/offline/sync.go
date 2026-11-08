package offline

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/reminder"
)

func (e *Engine) request(ctx context.Context, method, path string, body, output any, token string) error {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(e.network.ServerURL, "/")+path, bytes.NewReader(raw))
	if err != nil {
		return errors.New("服务器地址无效")
	}
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("无法连接服务器，将继续使用本地题库")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("服务器返回 HTTP %d", response.StatusCode)
	}
	raw, err = io.ReadAll(io.LimitReader(response.Body, (32<<20)+1))
	if err != nil || len(raw) > 32<<20 {
		return errors.New("服务器响应不完整或过大")
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return errors.New("服务器响应格式无效")
	}
	return nil
}
func (e *Engine) credentials() (string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state.DeviceID, e.state.DeviceToken
}
func (e *Engine) syncError(ctx context.Context, kind string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	text := ""
	if err != nil {
		r := []rune(err.Error())
		text = string(r[:min(400, len(r))])
	}
	_ = e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		switch kind {
		case "connection":
			s.ConnectionError = text
		case "catalog":
			s.CatalogError = text
		case "upload":
			s.UploadError = text
		case "runtime":
			s.RuntimeError = text
		}
		return nil
	})
}

func (e *Engine) RuntimeError(ctx context.Context, err error) {
	e.mu.Lock()
	previous := e.state.RuntimeError
	e.mu.Unlock()
	message := ""
	if err != nil {
		message = err.Error()
	}
	if message == previous {
		return
	}
	e.syncError(ctx, "runtime", err)
}

func (e *Engine) Heartbeat(ctx context.Context, version string) error {
	if e.network.ServerURL == "" {
		return nil
	}
	_, token := e.credentials()
	if token == "" {
		if e.network.RegistrationCode == "" {
			return errors.New("尚未配置设备登记凭据，离线功能保持可用")
		}
		var registered device.Registration
		if err := e.request(ctx, "POST", "/api/device/register", map[string]string{"code": e.network.RegistrationCode}, &registered, ""); err != nil {
			return err
		}
		if registered.Token == "" || registered.Device.ID == "" {
			return errors.New("服务器未返回独立设备身份")
		}
		e.mu.Lock()
		err := e.persist(ctx, func(_ *sql.Tx, s *localState) error {
			s.DeviceID, s.DeviceToken = registered.Device.ID, registered.Token
			return nil
		})
		e.mu.Unlock()
		if err != nil {
			return err
		}
		token = registered.Token
	}
	input, err := e.syncInput(ctx, version)
	if err != nil {
		return err
	}
	var result device.SyncResult
	if err := e.request(ctx, "POST", "/api/device/sync", input, &result, token); err != nil {
		return err
	}
	received := e.Clock.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.persist(ctx, func(tx *sql.Tx, s *localState) error {
		if serverTime, err := time.Parse(time.RFC3339Nano, result.ServerTime); err == nil && !serverTime.IsZero() {
			s.TimeOffset = int64(serverTime.Sub(received))
			s.CalibratedAt = serverTime.UTC()
		}
		acknowledged := map[string]bool{}
		for _, id := range result.AcknowledgedEvents {
			acknowledged[id] = true
		}
		s.Events = slices.DeleteFunc(s.Events, func(event device.Event) bool { return acknowledged[event.EventID] })
		s.Receipts = slices.DeleteFunc(s.Receipts, func(receipt device.Receipt) bool {
			return slices.ContainsFunc(input.Receipts, func(sent device.Receipt) bool { return sent.OperationID == receipt.OperationID })
		})
		s.ReminderReceipts = slices.DeleteFunc(s.ReminderReceipts, func(receipt reminder.Receipt) bool {
			return slices.ContainsFunc(input.ReminderReceipts, func(sent reminder.Receipt) bool { return sent.DeliveryID == receipt.DeliveryID })
		})
		if result.Policy.PolicyVersion > s.PendingPolicy.PolicyVersion {
			s.PendingPolicy = result.Policy
		}
		if c := result.Command; c != nil {
			status := "executed"
			if c.Revision > s.ControlRevision {
				if c.Kind == "suspend" {
					suspend(s, c.SuspensionID)
					s.ControlRevision = c.Revision
				} else if c.Kind == "enable" {
					if c.ExpectedSuspensionID != s.SuspensionID {
						status = "conflict"
					} else {
						s.Mode, s.SuspensionID = "enabled", ""
						s.ControlRevision = c.Revision
						if s.Phase == "Exempt" {
							s.Phase = "NotReady"
						}
					}
				} else {
					return errors.New("未知的设备控制操作")
				}
			}
			if !slices.ContainsFunc(s.Receipts, func(r device.Receipt) bool { return r.OperationID == c.OperationID }) {
				s.Receipts = append(s.Receipts, device.Receipt{OperationID: c.OperationID, Revision: c.Revision, Status: status})
			}
		}
		for _, message := range result.Reminders {
			var shown string
			err := tx.QueryRowContext(ctx, "SELECT displayed_at FROM displayed_reminders WHERE id=?", message.DeliveryID).Scan(&shown)
			if err == nil {
				at, _ := time.Parse(time.RFC3339Nano, shown)
				if !slices.ContainsFunc(s.ReminderReceipts, func(r reminder.Receipt) bool { return r.DeliveryID == message.DeliveryID }) {
					s.ReminderReceipts = append(s.ReminderReceipts, reminder.Receipt{DeliveryID: message.DeliveryID, DisplayedAt: at})
				}
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if !slices.ContainsFunc(s.Reminders, func(r reminder.Message) bool { return r.DeliveryID == message.DeliveryID }) {
				s.Reminders = append(s.Reminders, message)
			}
		}
		s.LastHeartbeat = e.Clock.Now()
		s.ConnectionError = ""
		return nil
	})
}

func (e *Engine) Download(ctx context.Context) error {
	e.mu.Lock()
	allowed := e.licenseInfoLocked(e.state).Authorized
	e.mu.Unlock()
	if !allowed {
		return nil
	}
	_, token := e.credentials()
	if token == "" || e.network.ServerURL == "" {
		return nil
	}
	cursor, through, err := e.Cursor(ctx)
	if err != nil {
		return err
	}
	query := url.Values{"epoch": {cursor.Epoch}, "revision": {strconv.FormatInt(cursor.Revision, 10)}, "digest": {cursor.Digest}, "through": {strconv.FormatInt(through, 10)}}
	var delta catalog.Delta
	if err := e.request(ctx, "GET", "/api/device/catalog?"+query.Encode(), nil, &delta, token); err != nil {
		return err
	}
	return e.ApplyDelta(ctx, delta)
}

func (e *Engine) Upload(ctx context.Context) error {
	_, token := e.credentials()
	if token == "" || e.network.ServerURL == "" {
		return nil
	}
	e.mu.Lock()
	rows, err := e.DB.QueryContext(ctx, "SELECT json FROM pending_answers ORDER BY sequence LIMIT 50")
	if err != nil {
		e.mu.Unlock()
		return err
	}
	items := []device.OfflineAttempt{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			e.mu.Unlock()
			return err
		}
		var item device.OfflineAttempt
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			rows.Close()
			e.mu.Unlock()
			return err
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	e.mu.Unlock()
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	var receipts []device.AttemptReceipt
	if err := e.request(ctx, "POST", "/api/device/attempts", struct {
		Items []device.OfflineAttempt `json:"items"`
	}{items}, &receipts, token); err != nil {
		return err
	}
	if len(receipts) != len(items) {
		return errors.New("作答补报回执不完整")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.persist(ctx, func(tx *sql.Tx, s *localState) error {
		for i, receipt := range receipts {
			if receipt.EventID != items[i].EventID {
				return errors.New("作答回执身份不一致")
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM pending_answers WHERE event_id=?", receipt.EventID); err != nil {
				return err
			}
		}
		s.UploadError = ""
		return nil
	})
}

func (e *Engine) TriggerSync() {
	select {
	case e.networkWake <- struct{}{}:
	default:
	}
}

func (e *Engine) RunNetwork(ctx context.Context, version string) {
	for {
		network, _, _ := e.ConnectionInfo()
		if network.ServerURL != "" {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-e.networkWake:
		}
	}
	var group sync.WaitGroup
	for _, job := range []struct {
		kind     string
		run      func(context.Context) error
		interval time.Duration
	}{{"connection", func(ctx context.Context) error { return e.Heartbeat(ctx, version) }, 5 * time.Second}, {"catalog", e.Download, 2 * time.Second}, {"upload", e.Upload, 5 * time.Second}} {
		group.Add(1)
		go func() {
			defer group.Done()
			var wake <-chan struct{}
			if job.kind == "connection" {
				wake = e.networkWake
			}
			for {
				err := job.run(ctx)
				if ctx.Err() != nil {
					return
				}
				e.syncError(ctx, job.kind, err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(job.interval):
				case <-wake:
				}
			}
		}()
	}
	group.Wait()
}
