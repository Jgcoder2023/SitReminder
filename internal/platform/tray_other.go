//go:build !windows

package platform

// TrayAvailable 在非 Windows 平台上总是返回 true。
//
// macOS 的 NSStatusItem、Linux 的 StatusNotifier 都没有 Windows 那种
// 「低完整性进程不能给任务栏发消息」的限制。
func TrayAvailable() bool { return true }

// IsElevated 在非 Windows 平台上没有「管理员身份」这个概念，返回 false。
func IsElevated() bool { return false }

// ExplorerElevatedNotice 在非 Windows 平台上永远不提示。
func ExplorerElevatedNotice() string { return "" }
