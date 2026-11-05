package offline

import (
	"encoding/hex"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var unbiased = kernel.NewProc("QueryUnbiasedInterruptTime")
var systemInfo = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtQuerySystemInformation")

func unbiasedTime() (int64, error) {
	var value uint64
	ok, _, err := unbiased.Call(uintptr(unsafe.Pointer(&value)))
	if ok == 0 {
		return 0, fmt.Errorf("读取排除睡眠的系统计时失败：%w", err)
	}
	return int64(value) * 100, nil
}
func bootID() (string, error) {
	var data [64]byte
	var returned uint32
	status, _, _ := systemInfo.Call(90, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&returned)))
	if status == 0 {
		return hex.EncodeToString(data[:16]), nil
	}
	// 旧系统或受限进程无法读取启动 GUID 时，保留系统提供的启动时间作为标识。
	status, _, _ = systemInfo.Call(3, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&returned)))
	if status != 0 {
		return "", fmt.Errorf("读取系统启动标识失败：0x%x", status)
	}
	return hex.EncodeToString(data[:8]), nil
}
