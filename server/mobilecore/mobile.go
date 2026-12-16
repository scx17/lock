// Package mobilecore 是 Android 与后续 iOS 的原生适配边界，所有业务由 Windows 同一引擎执行。
package mobilecore

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/offline"
	"quizlock.local/server/internal/offlinehttp"
	"quizlock.local/server/internal/quiz"
)

// Clock 由平台提供排除深度睡眠的单调时钟和启动代次。
type Clock interface {
	NowMillis() int64
	UptimeNanos() int64
	BootID() string
}

type nativeClock struct{ clock Clock }

func (c nativeClock) Now() time.Time { return time.UnixMilli(c.clock.NowMillis()) }
func (c nativeClock) Reading() (string, int64, error) {
	return c.clock.BootID(), c.clock.UptimeNanos(), nil
}

type Runtime struct {
	engine   *offline.Engine
	cancel   context.CancelFunc
	server   *http.Server
	endpoint string
	close    sync.Once
	workers  sync.WaitGroup
}

type oldAndroid struct {
	Server          string      `json:"server"`
	Token           string      `json:"token"`
	DeviceID        string      `json:"deviceId"`
	PasswordHash    string      `json:"passwordHash"`
	LicenseCode     string      `json:"licenseCode"`
	Mode            string      `json:"mode"`
	SuspensionID    string      `json:"suspensionId"`
	ControlRevision int64       `json:"executedControlRevision"`
	Sequence        int64       `json:"localSequence"`
	Policy          quiz.Policy `json:"nextPolicy"`
	Cycle           *struct {
		ID       string `json:"id"`
		Interval int    `json:"intervalSeconds"`
		Version  int64  `json:"policyVersion"`
	} `json:"cycle"`
	Elapsed  int64            `json:"legacyElapsedNanos"`
	Events   []device.Event   `json:"events"`
	Receipts []device.Receipt `json:"receipts"`
}

func NewRuntime(directory, machineID, version, legacy string, clock Clock) (*Runtime, error) {
	if clock == nil {
		return nil, errors.New("缺少平台时钟")
	}
	engine, err := offline.OpenWithIdentity(directory, nativeClock{clock}, machineID)
	if err != nil {
		return nil, err
	}
	failed := true
	defer func() {
		if failed {
			engine.Close()
		}
	}()
	engine.SetVersion(version)
	if legacy != "" {
		var old oldAndroid
		if err := json.Unmarshal([]byte(legacy), &old); err != nil {
			return nil, errors.New("旧版状态无法解析")
		}
		if old.PasswordHash != "" {
			if old.Policy.IntervalSeconds == 0 {
				old.Policy = quiz.Policy{IntervalSeconds: 300, QuestionScopes: []quiz.Scope{{}}}
			}
			input := offline.AndroidImport{Network: offline.Network{ServerURL: old.Server}, PasswordHash: old.PasswordHash, DeviceID: old.DeviceID, DeviceToken: old.Token,
				LicenseCode: old.LicenseCode, Mode: old.Mode, SuspensionID: old.SuspensionID, ControlRevision: old.ControlRevision, LocalSequence: old.Sequence,
				Policy: old.Policy, Events: old.Events, Receipts: old.Receipts, Elapsed: old.Elapsed}
			if old.Cycle != nil {
				input.CycleID, input.CyclePolicy = old.Cycle.ID, old.Policy
				input.CyclePolicy.IntervalSeconds, input.CyclePolicy.PolicyVersion = old.Cycle.Interval, old.Cycle.Version
			}
			if err := engine.ImportAndroid(context.Background(), input); err != nil {
				return nil, err
			}
		}
	}
	if err := engine.Start(context.Background()); err != nil {
		return nil, err
	}
	handler, err := offlinehttp.Handler(engine)
	if err != nil {
		return nil, err
	}
	listener, err := offlinehttp.Listen(engine)
	if err != nil {
		return nil, err
	}
	server := offlinehttp.Server(handler)
	ctx, cancel := context.WithCancel(context.Background())
	runtime := &Runtime{engine: engine, cancel: cancel, server: server, endpoint: "http://" + listener.Addr().String()}
	runtime.workers.Add(2)
	go func() { defer runtime.workers.Done(); server.Serve(listener) }()
	go func() { defer runtime.workers.Done(); engine.RunNetwork(ctx, version) }()
	failed = false
	return runtime, nil
}

type command struct {
	Op            string                 `json:"op"`
	Password      string                 `json:"password"`
	NewPassword   string                 `json:"newPassword"`
	LicenseCode   string                 `json:"licenseCode"`
	CycleID       string                 `json:"cycleId"`
	DeliveryID    string                 `json:"deliveryId"`
	Configuration *offline.Configuration `json:"configuration"`
	Settings      *offline.SettingsInput `json:"settings"`
}

func (r *Runtime) Call(raw string) string {
	ctx := context.Background()
	result := map[string]any{}
	var cmd command
	var err error
	if len(raw) > 65536 || json.Unmarshal([]byte(raw), &cmd) != nil {
		err = errors.New("原生请求格式无效")
	} else {
		switch cmd.Op {
		case "status":
		case "tick":
			err = r.engine.Tick(ctx)
			r.engine.RuntimeError(ctx, err)
		case "enable":
			err = r.engine.Enable(ctx)
		case "password":
			result["authorized"], err = r.engine.Password(ctx, cmd.Password)
		case "verifyPassword":
			result["authorized"], err = r.engine.VerifyPassword(ctx, cmd.Password)
		case "changePassword":
			err = r.engine.ChangePassword(ctx, cmd.Password, cmd.NewPassword)
		case "activate":
			err = r.engine.Activate(ctx, cmd.LicenseCode)
		case "configure":
			if cmd.Configuration == nil {
				err = errors.New("缺少配置")
			} else {
				err = r.engine.Configure(ctx, *cmd.Configuration)
				r.engine.TriggerSync()
			}
		case "settings":
			result["settings"], err = r.engine.Settings(ctx)
		case "saveSettings":
			if cmd.Settings == nil {
				err = errors.New("缺少设置")
			} else {
				err = r.engine.SaveSettings(ctx, cmd.Password, *cmd.Settings)
			}
		case "ready":
			err = r.engine.Started(ctx, cmd.CycleID)
		case "restored":
			err = r.engine.Restored(ctx, cmd.CycleID)
		case "displayed":
			err = r.engine.Displayed(ctx, cmd.DeliveryID)
		case "sync":
			r.engine.TriggerSync()
		default:
			err = errors.New("不支持的原生操作")
		}
	}
	if err != nil {
		result["error"] = err.Error()
	}
	result["ok"] = err == nil
	status, statusErr := r.engine.Status(ctx)
	if statusErr == nil {
		result["status"] = status
	} else {
		result["ok"] = false
		result["error"] = statusErr.Error()
	}
	network, id, token := r.engine.ConnectionInfo()
	result["connection"] = map[string]string{"server": network.ServerURL, "deviceId": id, "token": token}
	result["endpoint"] = r.endpoint
	encoded, _ := json.Marshal(result)
	return string(encoded)
}

func (r *Runtime) Close() {
	r.close.Do(func() { r.cancel(); r.server.Close(); r.workers.Wait(); r.engine.Close() })
}
