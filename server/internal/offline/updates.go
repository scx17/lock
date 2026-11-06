package offline

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"quizlock.local/server/internal/clientupdate"
)

type updateState struct {
	CheckError string                 `json:"checkError,omitempty"`
	Release    *clientupdate.Manifest `json:"release,omitempty"`
	ApprovedID string                 `json:"approvedId,omitempty"`
	StartedAt  time.Time              `json:"startedAt"`
	clientupdate.Progress
}

type UpdateView struct {
	CheckError     string                 `json:"checkError,omitempty"`
	CurrentVersion string                 `json:"currentVersion"`
	Release        *clientupdate.Manifest `json:"release,omitempty"`
	clientupdate.Progress
}

func (e *Engine) SetVersion(version string) { e.mu.Lock(); e.version = version; e.mu.Unlock() }

func (e *Engine) updateViewLocked() UpdateView {
	value := UpdateView{CurrentVersion: e.version, Release: e.state.Update.Release, Progress: e.state.Update.Progress, CheckError: e.state.Update.CheckError}
	if value.State == "" {
		value.State = "idle"
	}
	return value
}

func (e *Engine) WakeUpdateCheck() {
	select {
	case e.updateWake <- struct{}{}:
	default:
	}
}

func (e *Engine) RequestUpdate(ctx context.Context, password, releaseID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	correct, err := e.checkPasswordLocked(ctx, password)
	if err != nil {
		return err
	}
	if !correct {
		return errors.New("管理密码错误")
	}
	u := e.state.Update
	if u.Release == nil || u.Release.ID != releaseID || !clientupdate.Newer(u.Release.Version, e.version) {
		return errors.New("可用版本已改变，请重新检查更新")
	}
	if u.State == "installing" || u.State == "downloading" || u.State == "ready" {
		return nil
	}
	err = e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		s.Update.ApprovedID, s.Update.State, s.Update.Error = releaseID, "downloading", ""
		return nil
	})
	if err == nil {
		e.WakeUpdateCheck()
	}
	return err
}

func (e *Engine) updateError(ctx context.Context, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_ = e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		s.Update.State, s.Update.ApprovedID = "error", ""
		s.Update.Error = string([]rune(err.Error())[:min(400, len([]rune(err.Error())))])
		return nil
	})
}

func (e *Engine) UpdateLaunchFailed(ctx context.Context) {
	e.updateError(ctx, errors.New("无法启动更新器，原客户端继续运行，请稍后重试"))
}

func (e *Engine) CheckUpdate(ctx context.Context) error {
	_, token := e.credentials()
	if e.network.ServerURL == "" {
		return errors.New("尚未配置服务器，仍可离线使用当前版本")
	}
	if token == "" {
		return errors.New("设备尚未完成服务器登记，稍后自动重试")
	}
	var response struct {
		Release *clientupdate.Manifest `json:"release"`
	}
	if err := e.request(ctx, "GET", "/api/device/client-update", nil, &response, token); err != nil {
		return err
	}
	if response.Release != nil {
		if err := clientupdate.Verify(*response.Release, e.LicenseVerifier.PublicKey); err != nil {
			return err
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state.Update.State == "installing" {
		return nil
	}
	return e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		m := response.Release
		if m == nil || !clientupdate.Newer(m.Version, e.version) {
			if s.Update.State != "succeeded" {
				s.Update = updateState{Progress: clientupdate.Progress{State: "idle"}}
			}
			return nil
		}
		if s.Update.Release == nil || s.Update.Release.ID != m.ID {
			s.Update = updateState{Release: m, Progress: clientupdate.Progress{State: "available", TargetVersion: m.Version}}
		}
		return nil
	})
}

func (e *Engine) downloadUpdate(ctx context.Context) error {
	e.mu.Lock()
	u, version := e.state.Update, e.version
	e.mu.Unlock()
	if u.Release == nil || u.ApprovedID != u.Release.ID || u.State != "downloading" {
		return nil
	}
	m := *u.Release
	if err := clientupdate.Verify(m, e.LicenseVerifier.PublicKey); err != nil || !clientupdate.Newer(m.Version, version) {
		return errors.New("更新清单无效或版本过低")
	}
	_, token := e.credentials()
	request, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(e.network.ServerURL, "/")+"/api/device/client-update/"+m.ID+"/package", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("下载中断，原客户端继续运行，请联网后重试")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || (response.ContentLength >= 0 && response.ContentLength != m.Size) {
		return errors.New("更新包已撤回或服务器响应无效，请重新检查更新")
	}
	directory := filepath.Join(e.directory, "updates")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, "download-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	hash := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, m.Size+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || size != m.Size || hex.EncodeToString(hash.Sum(nil)) != m.SHA256 {
		return errors.New("下载不完整或SHA-256不匹配，原客户端继续运行")
	}
	if err := clientupdate.ValidateArchive(file.Name(), m.Version); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state.Update.ApprovedID != m.ID || e.state.Update.State != "downloading" {
		return errors.New("更新请求已经改变")
	}
	if err := os.Rename(file.Name(), filepath.Join(directory, "package.zip")); err != nil {
		return err
	}
	if err := clientupdate.WriteJSON(filepath.Join(directory, "plan.json"), clientupdate.Plan{Release: m, CurrentVersion: version}); err != nil {
		return err
	}
	return e.persist(ctx, func(_ *sql.Tx, s *localState) error { s.Update.State = "ready"; return nil })
}

func (e *Engine) BeginUpdate(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	u := e.state.Update
	if u.State != "ready" || u.Release == nil || u.ApprovedID != u.Release.ID || (e.state.Phase != "Counting" && e.state.Phase != "Exempt" && e.state.Phase != "NotReady") {
		return errors.New("尚未准备好更新，或答题桌面尚未恢复")
	}
	if err := os.Remove(filepath.Join(e.directory, "updates", "result.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法清理上次更新结果")
	}
	return e.persist(ctx, func(_ *sql.Tx, s *localState) error {
		s.Update.State, s.Update.StartedAt = "installing", e.Clock.Now()
		return nil
	})
}

func (e *Engine) reconcileUpdateLocked(ctx context.Context) error {
	if e.state.Update.State != "installing" || e.state.Update.Release == nil {
		return nil
	}
	var result clientupdate.Result
	err := clientupdate.ReadJSON(filepath.Join(e.directory, "updates", "result.json"), &result)
	if err == nil && result.ID == e.state.Update.Release.ID {
		return e.persist(ctx, func(_ *sql.Tx, s *localState) error {
			s.Update.ApprovedID = ""
			s.Update.State, s.Update.Error = "error", result.Error
			if result.Success && result.Version == e.version {
				s.Update.State, s.Update.Error = "succeeded", ""
			}
			return nil
		})
	}
	if e.Clock.Now().Sub(e.state.Update.StartedAt) > 15*time.Minute {
		return e.persist(ctx, func(_ *sql.Tx, s *localState) error {
			s.Update.State, s.Update.ApprovedID, s.Update.Error = "error", "", "更新器未返回结果，请检查服务和更新日志后重试"
			return nil
		})
	}
	return nil
}

func (e *Engine) RunUpdates(ctx context.Context) {
	for {
		checkErr := e.CheckUpdate(ctx)
		if ctx.Err() != nil {
			return
		}
		e.mu.Lock()
		message := ""
		if checkErr != nil {
			runes := []rune(checkErr.Error())
			message = string(runes[:min(400, len(runes))])
		}
		if e.state.Update.CheckError != message {
			_ = e.persist(ctx, func(_ *sql.Tx, s *localState) error { s.Update.CheckError = message; return nil })
		}
		requested := e.state.Update.State == "downloading"
		e.mu.Unlock()
		if requested {
			err := checkErr
			if err == nil {
				err = e.downloadUpdate(ctx)
			}
			if err != nil && ctx.Err() == nil {
				e.updateError(ctx, err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-e.updateWake:
		case <-time.After(time.Minute):
		}
	}
}
