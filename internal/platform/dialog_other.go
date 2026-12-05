//go:build !windows

package platform

import (
	"fmt"
	"os"
)

// FatalDialog 在非 Windows 平台上退化成写 stderr。
//
// 从终端或 .app 包里的 Console 启动时日志是可见的；双击 .app 时看不到，
// 但 macOS/Linux 上至少不会像 windowsgui 那样完全静默。
func FatalDialog(title, message string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, message)
}

// ConfirmDialog 在非 Windows 平台上不支持，直接返回 false（视为「否」）。
func ConfirmDialog(title, message string) bool {
	return false
}
