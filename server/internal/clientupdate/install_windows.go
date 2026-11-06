package clientupdate

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

type windowsService struct {
	service *mgr.Service
	root    string
	data    string
}

func (s windowsService) Stop(ctx context.Context) error {
	status, err := s.service.Query()
	if err != nil {
		return err
	}
	if status.State != svc.Stopped && status.State != svc.StopPending {
		if _, err := s.service.Control(svc.Stop); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(60 * time.Second)
	for status.State != svc.Stopped {
		if ctx.Err() != nil || time.Now().After(deadline) {
			return errors.New("等待客户端服务停止超时")
		}
		time.Sleep(200 * time.Millisecond)
		status, err = s.service.Query()
		if err != nil {
			return err
		}
	}
	return stopInstalledProcesses(s.root)
}

func (s windowsService) Start(context.Context) error { return s.service.Start() }

func (s windowsService) Healthy(ctx context.Context, version string) error {
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		status, err := s.service.Query()
		var health Health
		if err == nil && status.State == svc.Running && ReadJSON(filepath.Join(s.data, "updates", "health.json"), &health) == nil && health.Version == version && health.PID > 0 && uint32(health.PID) == status.ProcessId {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("客户端服务未返回正确版本的健康回执")
}

func stopInstalledProcesses(root string) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		handle, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, entry.ProcessID)
		if openErr != nil {
			continue
		}
		buffer := make([]uint16, 32768)
		size := uint32(len(buffer))
		queryErr := windows.QueryFullProcessImageName(handle, 0, &buffer[0], &size)
		if queryErr == nil && strings.HasPrefix(strings.ToLower(windows.UTF16ToString(buffer[:size])), strings.ToLower(root+string(filepath.Separator))) {
			if err := windows.TerminateProcess(handle, 0); err != nil {
				windows.CloseHandle(handle)
				return errors.New("无法关闭客户端程序，已保留原版本")
			}
			_, _ = windows.WaitForSingleObject(handle, 10000)
		}
		windows.CloseHandle(handle)
	}
	if err != windows.ERROR_NO_MORE_FILES {
		return err
	}
	return nil
}

func InstallSystem(ctx context.Context, directory, root string, key ed25519.PublicKey) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("更新器必须由系统服务或Windows管理员运行")
	}
	expectedRoot := filepath.Join(os.Getenv("ProgramFiles"), "QuizLock")
	expectedData := filepath.Join(os.Getenv("ProgramData"), "QuizLock", "client")
	absRoot, err := filepath.Abs(root)
	if err != nil || !strings.EqualFold(absRoot, expectedRoot) {
		return errors.New("更新器只允许替换标准QuizLock安装目录")
	}
	absData, err := filepath.Abs(directory)
	if err != nil || !strings.EqualFold(absData, expectedData) {
		return errors.New("更新器只允许使用标准QuizLock私有数据目录")
	}
	if err := noLinks(absData); err != nil {
		return err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService("QuizLock")
	if err != nil {
		return err
	}
	defer service.Close()
	err = Install(ctx, absData, absRoot, key, windowsService{service: service, root: absRoot, data: absData})
	if log, logErr := os.OpenFile(filepath.Join(absData, "updates", "install.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600); logErr == nil {
		message := "更新完成"
		if err != nil {
			message = err.Error()
		}
		fmt.Fprintln(log, time.Now().UTC().Format(time.RFC3339), message)
		log.Close()
	}
	return err
}
