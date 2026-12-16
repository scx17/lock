package offline

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"quizlock.local/server/internal/device"
)

// Start 在客户端进程启动时恢复守护，已启用的周期和待恢复桌面保持原状。
func (e *Engine) Start(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.passwordHash) == 0 || e.state.Mode == "enabled" {
		return nil
	}
	return e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		enable(s)
		return nil
	})
}

func enable(s *localState) {
	s.Mode, s.SuspensionID = "enabled", ""
	if s.Phase == "Exempt" {
		s.Phase = "NotReady"
	}
	s.EventSequence++
	s.Events = append(s.Events, device.Event{EventID: uuid.NewString(), Sequence: s.EventSequence, Kind: "local_enable", ControlRevision: s.ControlRevision})
}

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
		enable(s)
		return nil
	})
}
