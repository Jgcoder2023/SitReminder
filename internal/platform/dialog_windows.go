//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

// MessageBoxW 的常用标志位。
const (
	mbOK           = 0x00000000
	mbYesNo        = 0x00000004
	mbIconError    = 0x00000010
	mbIconQuestion = 0x00000020
	mbTopMost      = 0x00040000
	// mbDefButton2 把默认按钮设成第二个（也就是「否」）。
	// 提权这类操作不该回车就默认同意，必须让用户明确点「是」。
	mbDefButton2 = 0x00000100
	// idYes 是 MessageBox 返回的「是」按钮含义。
	idYes = 6
)

var procMessageBoxW = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")

// messageBox 弹出原生对话框并返回被点击的按钮 ID。
//
// 为什么不用 Wails 的对话框：这些提示要出现在「Wails 已经跑起来之前」——
// 比如 WebView2 起不来、托盘注册失败——那时候 app 的消息循环可能还没转，
// 只能直接调 Win32。
func messageBox(title, message string, flags uint32) int {
	titlePtr, titleErr := syscall.UTF16PtrFromString(title)
	msgPtr, msgErr := syscall.UTF16PtrFromString(message)
	if titleErr != nil || msgErr != nil {
		return 0
	}
	ret, _, _ := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(msgPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		uintptr(flags),
	)
	return int(ret)
}

// FatalDialog 显示一个「只能点确定」的错误框。
//
// 用在 main 里 app.Run() 返回错误时：windowsgui 子系统没有控制台，
// 不弹框的话用户只会看到程序闪一下然后什么都没有。
func FatalDialog(title, message string) {
	messageBox(title, message, mbOK|mbIconError)
}

// ConfirmDialog 显示一个是/否确认框，默认按钮为「否」。
//
// 当前用于「托盘图标不可用，是否以管理员身份重新启动」。
func ConfirmDialog(title, message string) bool {
	return messageBox(title, message, mbYesNo|mbIconQuestion|mbTopMost|mbDefButton2) == idYes
}
