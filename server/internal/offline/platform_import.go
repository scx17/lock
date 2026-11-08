package offline

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/quiz"
)

const androidPasswordPrefix = "legacy-android-pbkdf2:"

// AndroidImport 只描述已交付0.2.4版本的一次性导入，不作为新的运行时状态格式。
type AndroidImport struct {
	Network
	PasswordHash                       string
	DeviceID, DeviceToken, LicenseCode string
	Mode, SuspensionID                 string
	ControlRevision, LocalSequence     int64
	Policy, CyclePolicy                quiz.Policy
	CycleID                            string
	Elapsed                            int64
	Events                             []device.Event
	Receipts                           []device.Receipt
}

func (e *Engine) ImportAndroid(ctx context.Context, input AndroidImport) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var marker string
	err := e.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='android_state_import_v1'").Scan(&marker)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if len(e.passwordHash) != 0 || e.state.DeviceToken != "" || e.state.CycleID != "" {
		return errors.New("已有共用引擎状态，不能重复覆盖")
	}
	parts := strings.Split(input.PasswordHash, ".")
	if len(parts) != 2 {
		return errors.New("旧版密码摘要格式无效")
	}
	salt, a := base64.StdEncoding.DecodeString(parts[0])
	digest, b := base64.StdEncoding.DecodeString(parts[1])
	if a != nil || b != nil || len(salt) != 16 || len(digest) != 32 || (input.Mode != "enabled" && input.Mode != "suspended") || (input.Mode == "suspended" && input.SuspensionID == "") {
		return errors.New("旧版恢复材料不完整")
	}
	if input.Policy.IntervalSeconds < 30 || input.Policy.IntervalSeconds > 86400 {
		return errors.New("旧版策略间隔无效")
	}
	boot, tick, err := e.Clock.Reading()
	if err != nil {
		return err
	}
	hash := []byte(androidPasswordPrefix + input.PasswordHash)
	err = e.persist(ctx, func(tx *sql.Tx, s *localState) error {
		s.Mode, s.SuspensionID = input.Mode, input.SuspensionID
		s.DeviceID, s.DeviceToken, s.LicenseCode = input.DeviceID, input.DeviceToken, input.LicenseCode
		s.ControlRevision, s.EventSequence = input.ControlRevision, input.LocalSequence
		s.Events, s.Receipts = input.Events, input.Receipts
		s.PendingPolicy, s.Policy = input.Policy, input.Policy
		s.Boot, s.Tick, s.CleanStop = boot, tick, true
		s.Phase = "Exempt"
		if input.Mode == "enabled" {
			s.Phase = "NotReady"
			if input.CycleID != "" {
				if input.CyclePolicy.IntervalSeconds < 30 || input.CyclePolicy.IntervalSeconds > 86400 {
					return errors.New("旧版当前周期无效")
				}
				s.PendingPolicy = input.CyclePolicy
				if err := e.beginCycle(ctx, tx, s); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "UPDATE cycles SET id=? WHERE id=?", input.CycleID, s.CycleID); err != nil {
					return err
				}
				s.CycleID, s.Elapsed = input.CycleID, max(0, input.Elapsed)
				s.PendingPolicy = input.Policy
			}
		}
		network, _ := json.Marshal(input.Network)
		for key, value := range map[string]string{"password_hash": string(hash), "network": string(network), "android_state_import_v1": "1"} {
			if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		e.passwordHash, e.network = hash, input.Network
	}
	return err
}

// ConnectionInfo 仅供同进程原生适配层使用，答题 HTTP 页面不暴露设备凭据。
func (e *Engine) ConnectionInfo() (Network, string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.network, e.state.DeviceID, e.state.DeviceToken
}

func (e *Engine) VerifyPassword(ctx context.Context, password string) (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.checkPasswordLocked(ctx, password)
}
