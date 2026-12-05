//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// shellExecuteInfo 对应 Win32 的 SHELLEXECUTEINFOW 结构体。
//
// 字段顺序必须和官方一致，cbSize 必须填对，否则 ShellExecuteExW 直接失败。
type shellExecuteInfo struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       uintptr
}

const (
	// seeMaskNoAsync 保证 ShellExecuteExW 返回时进程已经创建，便于判断失败。
	seeMaskNoAsync = 0x00000100
	swShowNormal   = 1
	// errorCancelled 是用户在 UAC 弹窗上点了「否」。
	errorCancelled = 1223
)

var procShellExecuteExW = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteExW")

// RelaunchElevated 用管理员权限重新启动当前程序。
//
// 走的是 shell 的 runas 动词，等价于右键「以管理员身份运行」——会弹 UAC。
// 调用方应当在成功后立刻退出自己，否则会出现两个实例（好在有单实例互斥兜底）。
func RelaunchElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法确定程序路径: %w", err)
	}

	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	dir, _ := syscall.UTF16PtrFromString(filepath.Dir(exe))

	info := &shellExecuteInfo{
		fMask:       seeMaskNoAsync,
		lpVerb:      verb,
		lpFile:      file,
		lpDirectory: dir,
		nShow:       swShowNormal,
	}
	// cbSize 用 Go 结构体大小算，平台位数不同也能对上。
	info.cbSize = uint32(unsafe.Sizeof(*info))

	ret, _, _ := procShellExecuteExW.Call(uintptr(unsafe.Pointer(info)))
	if ret == 0 {
		err := syscall.GetLastError()
		if errno, ok := err.(syscall.Errno); ok && errno == errorCancelled {
			return fmt.Errorf("已取消（未获得管理员权限）")
		}
		return fmt.Errorf("提权请求失败: %w", err)
	}
	return nil
}
