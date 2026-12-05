//go:build windows

package platform

import "syscall"

// PlayAlert 播放系统默认提示音。
//
// MessageBeep(0xFFFFFFFF) 走的是「系统 Asterisk」声音，也就是控制面板里
// 「声音 → 默认提示音」那一项；用户在系统里静音/改声音，这里会自动跟随，
// 比自己打包一个 wav 更礼貌。失败就静静地算了，提醒本身不依赖声音。
func PlayAlert() {
	const mbAsterisk = 0xFFFFFFFF
	procMessageBeep := syscall.NewLazyDLL("user32.dll").NewProc("MessageBeep")
	_, _, _ = procMessageBeep.Call(mbAsterisk)
}
