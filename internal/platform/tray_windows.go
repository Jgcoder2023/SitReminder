//go:build windows

package platform

import (
	"fmt"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// 令牌与进程访问权限。
const (
	processQueryLimitedInformation = 0x1000
	tokenQuery                     = 0x0008
	// tokenIntegrityLevel 是 GetTokenInformation 的「完整性级别」信息类。
	tokenIntegrityLevel = 25

	// 完整性级别数值（SID 的最后一段：S-1-16-<数值>）。
	levelLow    = 0x1000
	levelMedium = 0x2000
	levelHigh   = 0x3000
	levelSystem = 0x4000
)

var (
	modkernel32 = syscall.NewLazyDLL("kernel32.dll")
	moduser32   = syscall.NewLazyDLL("user32.dll")
	modadvapi32 = syscall.NewLazyDLL("advapi32.dll")

	procFindWindow            = moduser32.NewProc("FindWindowW")
	procGetWindowThreadProc   = moduser32.NewProc("GetWindowThreadProcessId")
	procOpenProcess           = modkernel32.NewProc("OpenProcess")
	procGetCurrentProcess     = modkernel32.NewProc("GetCurrentProcess")
	procOpenProcessToken      = modadvapi32.NewProc("OpenProcessToken")
	procGetTokenInformation   = modadvapi32.NewProc("GetTokenInformation")
	procConvertSidToStringSid = modadvapi32.NewProc("ConvertSidToStringSidW")
	procLocalFree             = modkernel32.NewProc("LocalFree")
)

// IsElevated 报告当前进程是否以管理员权限（高完整性）运行。
//
// 自启动要用到它：管理员身份才能创建「登录即高权限」的计划任务。
func IsElevated() bool {
	level, err := selfIntegrity()
	if err != nil {
		return false
	}
	return level >= levelHigh
}

// TrayAvailable 预判系统托盘图标能不能注册成功。
//
// 背景：Shell_NotifyIcon 实质是给任务栏窗口发消息，而 Windows 的 UIPI 禁止
// 低完整性进程给高完整性进程发消息。所以当资源管理器以管理员权限运行时，
// 普通权限的我们注册托盘一定会失败，而且 API 只返回 FALSE，没有任何提示。
// 提前算出来，才能给用户一个能看懂的说明，而不是「图标神秘消失」。
//
// 探测失败时返回 true：宁可少一次误报，也不要在正常机器上弹提示。
func TrayAvailable() bool {
	own, err := selfIntegrity()
	if err != nil {
		return true
	}
	explorer, err := explorerIntegrity()
	if err != nil {
		return true
	}
	return explorer <= own
}

// ExplorerElevatedNotice 在「托盘必然注册不上」时返回一段给用户看的说明；
// 一切正常时返回空字符串。
func ExplorerElevatedNotice() string {
	own, err := selfIntegrity()
	if err != nil {
		return ""
	}
	explorer, err := explorerIntegrity()
	if err != nil {
		return ""
	}
	if explorer <= own {
		return ""
	}

	return fmt.Sprintf(
		"系统托盘图标无法显示：本程序的完整性级别是「%s」，资源管理器（explorer.exe）是「%s」。\n\n"+
			"Windows 的 UIPI 会拦下注册托盘图标所需的消息，所以图标注册失败，而且不会报任何错。\n\n"+
			"如果资源管理器是以管理员权限运行的：用普通权限重启它——任务管理器 → 文件 → 运行新任务 → "+
			"输入 explorer.exe（不要勾选「以管理员权限创建此任务」）。\n\n"+
			"如果是本程序运行在受限环境里：正常双击启动本程序，或者右键选择「以管理员身份运行」。",
		describeLevel(own), describeLevel(explorer),
	)
}

// selfIntegrity 返回当前进程的完整性级别。
func selfIntegrity() (uint32, error) {
	process, _, _ := procGetCurrentProcess.Call()
	return processIntegrity(syscall.Handle(process))
}

// explorerIntegrity 返回任务栏所属进程（explorer.exe）的完整性级别。
func explorerIntegrity() (uint32, error) {
	classPtr, err := syscall.UTF16PtrFromString("Shell_TrayWnd")
	if err != nil {
		return 0, err
	}
	hwnd, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(classPtr)), 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("找不到任务栏窗口 Shell_TrayWnd")
	}

	var pid uint32
	procGetWindowThreadProc.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return 0, fmt.Errorf("取不到任务栏进程 ID")
	}

	// 只查询信息即可，不需要 PROCESS_QUERY_INFORMATION 那种大权限。
	process, _, lastErr := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if process == 0 {
		return 0, lastErr
	}
	defer syscall.CloseHandle(syscall.Handle(process))

	return processIntegrity(syscall.Handle(process))
}

// processIntegrity 读取一个进程令牌的完整性级别。
func processIntegrity(process syscall.Handle) (uint32, error) {
	var token syscall.Handle
	r1, _, lastErr := procOpenProcessToken.Call(
		uintptr(process), tokenQuery, uintptr(unsafe.Pointer(&token)),
	)
	if r1 == 0 {
		return 0, lastErr
	}
	defer syscall.CloseHandle(token)

	var size uint32
	procGetTokenInformation.Call(uintptr(token), tokenIntegrityLevel, 0, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return 0, syscall.EINVAL
	}

	buf := make([]byte, size)
	r1, _, lastErr = procGetTokenInformation.Call(
		uintptr(token), tokenIntegrityLevel,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(&size)),
	)
	if r1 == 0 {
		return 0, lastErr
	}

	// TOKEN_MANDATORY_LABEL 的第一段是指向 SID 的指针，真正的级别在
	// SID 的最后一段（例如 S-1-16-8192 里的 8192）。转成字符串再解析，
	// 比手工按偏移去读 SID 内部字段稳得多。
	sid := *(*uintptr)(unsafe.Pointer(&buf[0]))
	var sidStr *uint16
	r1, _, lastErr = procConvertSidToStringSid.Call(sid, uintptr(unsafe.Pointer(&sidStr)))
	if r1 == 0 {
		return 0, lastErr
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(sidStr)))

	return parseIntegritySID(utf16ToString(sidStr))
}

// parseIntegritySID 从 S-1-16-<级别> 里取出最后一段。
func parseIntegritySID(sid string) (uint32, error) {
	i := strings.LastIndexByte(sid, '-')
	if i < 0 {
		return 0, fmt.Errorf("无法解析完整性 SID: %s", sid)
	}
	v, err := strconv.ParseUint(sid[i+1:], 10, 32)
	if err != nil {
		return 0, fmt.Errorf("无法解析完整性 SID %s: %w", sid, err)
	}
	return uint32(v), nil
}

// describeLevel 把级别数值翻译成人能看懂的说明。
func describeLevel(level uint32) string {
	switch {
	case level >= levelSystem:
		return "系统"
	case level >= levelHigh:
		return "高（管理员）"
	case level >= levelMedium:
		return "中（普通程序）"
	case level >= levelLow:
		return "低（沙箱）"
	default:
		return "未受信任"
	}
}

// utf16ToString 把以 0 结尾的 UTF-16 字符串转成 Go 字符串。
func utf16ToString(p *uint16) string {
	if p == nil {
		return ""
	}
	var buf []uint16
	for ptr := unsafe.Pointer(p); ; ptr = unsafe.Add(ptr, 2) {
		c := *(*uint16)(ptr)
		if c == 0 {
			break
		}
		buf = append(buf, c)
	}
	return syscall.UTF16ToString(buf)
}
