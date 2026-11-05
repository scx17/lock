package offline

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
	"quizlock.local/server/internal/license"
)

func (e *Engine) licenseInfoLocked(s localState) license.Info {
	info := e.LicenseVerifier.Inspect(s.LicenseCode, e.machineID, e.Clock.Now().Add(time.Duration(s.TimeOffset)))
	if e.machineID == "" {
		info.Label = "无法读取本机机器码"
	}
	if !s.CalibratedAt.IsZero() {
		at := s.CalibratedAt
		info.LastCalibratedAt = &at
	}
	return info
}

func (e *Engine) validateActivationLocked(code string) (string, error) {
	claims, err := e.LicenseVerifier.Verify(code)
	if err != nil {
		return "", err
	}
	info := license.Evaluate(claims, e.machineID, e.Clock.Now().Add(time.Duration(e.state.TimeOffset)))
	if !info.Authorized {
		return "", errors.New(info.Label)
	}
	if previous, err := e.LicenseVerifier.Verify(e.state.LicenseCode); err == nil && previous.MachineID == e.machineID {
		if previous.Term == "perpetual" && claims.Term != "perpetual" {
			return "", errors.New("已有永久授权，不能用限时码覆盖")
		}
		if previous.ExpiresAt != nil && claims.ExpiresAt != nil && claims.ExpiresAt.Before(*previous.ExpiresAt) {
			return "", errors.New("此授权码到期更早，已保留现有授权")
		}
	}
	return license.NormalizeCode(code), nil
}

func (e *Engine) Activate(ctx context.Context, code string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	code, err := e.validateActivationLocked(code)
	if err != nil {
		return err
	}
	return e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		s.LicenseCode = code
		return nil
	})
}

func (e *Engine) checkPasswordLocked(ctx context.Context, password string) (bool, error) {
	if len(password) > 72 || len(e.passwordHash) == 0 {
		return false, nil
	}
	if e.Clock.Now().Before(e.state.PasswordBlockedUntil) {
		return false, errors.New("密码尝试过多，请稍后重试")
	}
	correct := bcrypt.CompareHashAndPassword(e.passwordHash, []byte(password)) == nil
	err := e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		if correct {
			s.PasswordFailures, s.PasswordBlockedUntil = 0, time.Time{}
		} else {
			s.PasswordFailures++
			if s.PasswordFailures >= 5 {
				s.PasswordBlockedUntil, s.PasswordFailures = e.Clock.Now().Add(time.Minute), 0
			}
		}
		return nil
	})
	return correct, err
}

func (e *Engine) ChangePassword(ctx context.Context, oldPassword, newPassword string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	correct, err := e.checkPasswordLocked(ctx, oldPassword)
	if err != nil {
		return err
	}
	if !correct {
		return errors.New("管理密码错误")
	}
	if len(newPassword) < 10 || len(newPassword) > 72 {
		return errors.New("新密码长度需为10～72个UTF-8字节")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := e.persist(ctx, func(tx *sql.Tx, _ *localState) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES('password_hash',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(hash))
		return err
	}); err != nil {
		return err
	}
	e.passwordHash = hash
	return nil
}
