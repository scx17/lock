package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"quizlock.local/server/internal/clientupdate"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/offline"
	"quizlock.local/server/internal/offlinehttp"
)

var version = "dev"

type command struct {
	ReleaseID   string                 `json:"releaseId"`
	LicenseCode string                 `json:"licenseCode"`
	NewPassword string                 `json:"newPassword"`
	Settings    *offline.SettingsInput `json:"settings"`
	Op          string                 `json:"op"`
	Token       string                 `json:"token"`
	CycleID     string                 `json:"cycleId"`
	Password    string                 `json:"password"`
	DeliveryID  string                 `json:"deliveryId"`
}
type response struct {
	Settings   *offline.SettingsView `json:"settings,omitempty"`
	OK         bool                  `json:"ok"`
	Error      string                `json:"error,omitempty"`
	Authorized bool                  `json:"authorized"`
	Status     *offline.Status       `json:"status,omitempty"`
}

func run() error {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("QuizLock Client " + version)
		return nil
	}
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "verify-package" {
		checkFlags := flag.NewFlagSet("verify-package", flag.ContinueOnError)
		filename := checkFlags.String("package", "", "待校验的客户端安装包")
		if err := checkFlags.Parse(args[1:]); err != nil {
			return err
		}
		if *filename == "" || checkFlags.NArg() != 0 {
			return errors.New("请指定唯一的客户端安装包")
		}
		if err := clientupdate.ValidateArchive(*filename, version); err != nil {
			return err
		}
		fmt.Println("客户端安装包校验通过：" + version)
		return nil
	}
	configure := len(args) > 0 && args[0] == "configure"
	installUpdate := len(args) > 0 && args[0] == "update-install"
	if configure || installUpdate {
		args = args[1:]
	}
	base := os.Getenv("ProgramData")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	flags := flag.NewFlagSet("quizlock-client", flag.ContinueOnError)
	directory := flags.String("data-dir", filepath.Join(base, "QuizLock", "client"), "客户端私有数据目录")
	installRoot := flags.String("install-root", "", "更新目标程序目录")
	check := flags.Bool("check", false, "只检查本地配置，不启动锁屏")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("存在无法识别的参数")
	}
	if installUpdate {
		return clientupdate.InstallSystem(context.Background(), *directory, *installRoot, license.DefaultVerifier().PublicKey)
	}
	clock, err := offline.NewSystemClock()
	if err != nil {
		return err
	}
	engine, err := offline.Open(*directory, clock)
	if err != nil {
		return err
	}
	defer engine.Close()
	engine.SetVersion(version)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if configure {
		var input offline.Configuration
		decoder := json.NewDecoder(os.Stdin)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			return errors.New("客户端配置格式无效")
		}
		if err := engine.Configure(ctx, input); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]bool{"ok": true})
	}
	if *check {
		status, err := engine.Status(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(status)
	}
	if err := engine.Start(ctx); err != nil {
		return err
	}
	handler, err := offlinehttp.Handler(engine)
	if err != nil {
		return err
	}
	listener, listenErr := offlinehttp.Listen(engine)
	server := offlinehttp.Server(handler)
	if listenErr != nil {
		engine.RuntimeError(ctx, errors.New("本地答题端口不可用，管理密码恢复仍然可用"))
	} else {
		go server.Serve(listener)
		defer server.Close()
	}
	var group sync.WaitGroup
	group.Add(3)
	go func() { defer group.Done(); engine.RunNetwork(ctx, version) }()
	go func() { defer group.Done(); engine.RunUpdates(ctx) }()
	go func() {
		defer group.Done()
		if listenErr != nil {
			<-ctx.Done()
			return
		}
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			engine.RuntimeError(ctx, engine.Tick(ctx))
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 64<<10)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var cmd command
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.DisallowUnknownFields()
		result := response{}
		if err := decoder.Decode(&cmd); err != nil {
			result.Error = "控制命令格式无效"
		} else {
			switch cmd.Op {
			case "enable":
				err := engine.Enable(ctx)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "checkUpdate":
				engine.WakeUpdateCheck()
				result.OK = true
			case "requestUpdate":
				err := engine.RequestUpdate(ctx, cmd.Password, cmd.ReleaseID)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "beginUpdate":
				err := engine.BeginUpdate(ctx)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "updateLaunchFailed":
				engine.UpdateLaunchFailed(ctx)
				result.OK = true
			case "activate":
				err := engine.Activate(ctx, cmd.LicenseCode)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "settings":
				value, err := engine.Settings(ctx)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				} else {
					result.Settings = &value
				}
			case "saveSettings":
				if cmd.Settings == nil {
					result.Error = "缺少本机设置"
					break
				}
				err := engine.SaveSettings(ctx, cmd.Password, *cmd.Settings)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "changePassword":
				err := engine.ChangePassword(ctx, cmd.Password, cmd.NewPassword)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "status":
				status, err := engine.Status(ctx)
				if err != nil {
					result.Error = err.Error()
				} else {
					result.OK = true
					result.Status = &status
				}
			case "authorize":
				result.OK = true
				result.Authorized = engine.Authorized(cmd.Token)
			case "password":
				authorized, err := engine.Password(ctx, cmd.Password)
				result.Authorized = authorized
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "started":
				err := engine.Started(ctx, cmd.CycleID)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "restored":
				err := engine.Restored(ctx, cmd.CycleID)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			case "displayed":
				err := engine.Displayed(ctx, cmd.DeliveryID)
				result.OK = err == nil
				if err != nil {
					result.Error = err.Error()
				}
			default:
				result.Error = "不支持的控制命令"
			}
		}
		if err := encoder.Encode(result); err != nil {
			break
		}
	}
	cancel()
	group.Wait()
	return scanner.Err()
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}
