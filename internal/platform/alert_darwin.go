//go:build darwin

package platform

import "os/exec"

// playAlert 播放 macOS 自带的 Glass 提示音。
//
// 用 `afplay` 而不是 NSBeep，是因为 afplay 是系统自带命令行工具、不用 cgo；
// 失败就算了（比如静音、或者用户删了系统音效）。
func PlayAlert() {
	_ = exec.Command("afplay", "/System/Library/Sounds/Glass.aiff").Start()
}
