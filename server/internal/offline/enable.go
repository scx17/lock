package offline

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"quizlock.local/server/internal/device"
)

func (e *Engine) Enable(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.passwordHash) == 0 {
		return errors.New("请先配置管理密码")
	}
	if e.state.Mode == "enabled" {
		return nil
	}
	if e.state.Phase == "Restoring" || e.state.CycleID != "" {
		return errors.New("正在恢复答题桌面，请稍后再启用")
	}
	if e.state.Update.State == "installing" {
		return errors.New("正在安装更新，请完成后再启用")
	}
	return e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		s.Mode, s.SuspensionID, s.Phase = "enabled", "", "NotReady"
		s.EventSequence++
		s.Events = append(s.Events, device.Event{EventID: uuid.NewString(), Sequence: s.EventSequence, Kind: "local_enable", ControlRevision: s.ControlRevision})
		return nil
	})
}
