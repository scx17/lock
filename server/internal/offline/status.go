package offline

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/clientupdate"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/reminder"
)

type Status struct {
	Update                UpdateView         `json:"update"`
	License               license.Info       `json:"license"`
	LockOnly              bool               `json:"lockOnly"`
	SettingsSource        string             `json:"settingsSource"`
	Mode                  string             `json:"mode"`
	Phase                 string             `json:"phase"`
	CycleID               string             `json:"cycleId"`
	PlayURL               string             `json:"playUrl,omitempty"`
	Token                 string             `json:"token,omitempty"`
	RestoreAuthorized     bool               `json:"restoreAuthorized"`
	IntervalSeconds       int                `json:"intervalSeconds"`
	RemainingSeconds      int64              `json:"remainingSeconds"`
	QuestionCount         int                `json:"questionCount"`
	PendingAnswers        int                `json:"pendingAnswers"`
	Connected             bool               `json:"connected"`
	PasswordReady         bool               `json:"passwordReady"`
	ReceivedPolicyVersion int64              `json:"receivedPolicyVersion"`
	AppliedPolicyVersion  int64              `json:"appliedPolicyVersion"`
	Reason                string             `json:"reason,omitempty"`
	HoldSeconds           int                `json:"holdSeconds,omitempty"`
	LastError             string             `json:"lastError"`
	Reminders             []reminder.Message `json:"reminders"`
}

func (e *Engine) SetAddress(address string) { e.mu.Lock(); e.address = address; e.mu.Unlock() }
func (e *Engine) Status(ctx context.Context) (Status, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.state
	since := e.Clock.Now().Sub(s.LastHeartbeat)
	result := Status{Mode: s.Mode, Phase: s.Phase, CycleID: s.CycleID, IntervalSeconds: int(intervalLimit(s) / time.Second), PasswordReady: len(e.passwordHash) > 0, Reminders: []reminder.Message{}, Connected: !s.LastHeartbeat.IsZero() && since >= 0 && since < 15*time.Second}
	result.License, result.LockOnly, result.SettingsSource = e.licenseInfoLocked(s), s.LockOnly, s.AppliedSource
	result.ReceivedPolicyVersion, result.AppliedPolicyVersion, result.Reason = s.PendingPolicy.PolicyVersion, s.Policy.PolicyVersion, s.Reason
	if s.Reason == "rest" {
		result.HoldSeconds = restSeconds(s)
	}
	result.Update = e.updateViewLocked()
	if result.License.State == "expired" && !s.LockOnly && s.CycleID != "" {
		result.License.Label += "（当前周期收尾）"
	}
	if result.SettingsSource == "" {
		result.SettingsSource = "server"
	}
	if err := e.DB.QueryRowContext(ctx, "SELECT count(*) FROM cache").Scan(&result.QuestionCount); err != nil {
		return result, err
	}
	if err := e.DB.QueryRowContext(ctx, "SELECT count(*) FROM pending_answers").Scan(&result.PendingAnswers); err != nil {
		return result, err
	}
	result.RemainingSeconds = max(0, int64(intervalLimit(s)/time.Second)-(s.Elapsed/int64(time.Second)))
	result.RestoreAuthorized = s.Phase == "Restoring" && (s.Reason == "passed" || s.Reason == "suspended" || s.Reason == "rested")
	if s.Phase == "StartingQuiz" || s.Phase == "Locked" {
		result.PlayURL = e.address + "/play/" + s.Token
	}
	if result.RestoreAuthorized || result.PlayURL != "" {
		result.Token = s.Token
	}
	for _, message := range s.Reminders {
		expires, err := time.Parse(time.RFC3339Nano, message.ExpiresAt)
		if err == nil && e.Clock.Now().Before(expires) {
			result.Reminders = append(result.Reminders, message)
		}
	}
	for _, message := range []string{s.RuntimeError, s.ConnectionError, s.CatalogError, s.UploadError} {
		if message != "" {
			result.LastError = message
			break
		}
	}
	return result, nil
}

func (e *Engine) Displayed(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.persist(ctx, func(tx *sql.Tx, s *localState) error {
		var previous string
		err := tx.QueryRowContext(ctx, "SELECT displayed_at FROM displayed_reminders WHERE id=?", id).Scan(&previous)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		for i, message := range s.Reminders {
			if message.DeliveryID != id {
				continue
			}
			expires, err := time.Parse(time.RFC3339Nano, message.ExpiresAt)
			if err != nil || !e.Clock.Now().Before(expires) {
				return errors.New("提醒已过期")
			}
			now := e.Clock.Now().UTC()
			if _, err := tx.ExecContext(ctx, "INSERT INTO displayed_reminders(id,displayed_at) VALUES(?,?)", id, now.Format(time.RFC3339Nano)); err != nil {
				return err
			}
			s.ReminderReceipts = append(s.ReminderReceipts, reminder.Receipt{DeliveryID: id, DisplayedAt: now})
			s.Reminders = append(s.Reminders[:i], s.Reminders[i+1:]...)
			return nil
		}
		return errors.New("提醒不存在")
	})
}

func (e *Engine) syncInput(ctx context.Context, version string) (device.SyncInput, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.state
	var raw string
	var through int64
	if err := e.DB.QueryRowContext(ctx, "SELECT cursor,through FROM cache_meta WHERE id=1").Scan(&raw, &through); err != nil {
		return device.SyncInput{}, err
	}
	var cursor catalog.Cursor
	if err := json.Unmarshal([]byte(raw), &cursor); err != nil {
		return device.SyncInput{}, err
	}
	info := &device.ClientTelemetry{Version: version, Catalog: cursor, IntervalSeconds: s.Policy.IntervalSeconds, SyncState: "up_to_date"}
	info.Update = &clientupdate.Progress{State: e.updateViewLocked().State, TargetVersion: s.Update.TargetVersion, Error: s.Update.Error}
	if info.Update.Error == "" {
		info.Update.Error = s.Update.CheckError
	}
	info.SettingsSource = s.AppliedSource
	info.LockOnly = s.LockOnly
	if through > 0 || cursor.Epoch == "builtin" {
		info.SyncState = "syncing"
	}
	if s.CatalogError != "" {
		info.SyncState = "error"
		info.LastError = s.CatalogError
	}
	if s.UploadError != "" {
		info.LastError = s.UploadError
	}
	if s.RuntimeError != "" {
		info.LastError = s.RuntimeError
	}
	if !e.licenseInfoLocked(s).Authorized {
		info.SyncState = "license_required"
		info.LastError = "未授权或授权到期：仅锁屏，不出题；密码与后台解锁可用"
	}
	if err := e.DB.QueryRowContext(ctx, "SELECT count(*) FROM cache").Scan(&info.QuestionCount); err != nil {
		return device.SyncInput{}, err
	}
	if err := e.DB.QueryRowContext(ctx, "SELECT count(*) FROM pending_answers").Scan(&info.PendingAnswers); err != nil {
		return device.SyncInput{}, err
	}
	return device.SyncInput{License: &license.Report{MachineID: e.machineID, Code: s.LicenseCode}, Mode: s.Mode, SuspensionID: s.SuspensionID, ExecutedRevision: s.ControlRevision, ReceivedVersion: s.PendingPolicy.PolicyVersion, AppliedVersion: s.Policy.PolicyVersion, PasswordReady: len(e.passwordHash) > 0, CycleID: s.CycleID, Phase: s.Phase, Events: s.Events[:min(100, len(s.Events))], Receipts: s.Receipts[:min(100, len(s.Receipts))], ReminderReceipts: s.ReminderReceipts[:min(100, len(s.ReminderReceipts))], Client: info}, nil
}
