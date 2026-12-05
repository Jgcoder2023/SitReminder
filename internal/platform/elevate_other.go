//go:build !windows

package platform

import "fmt"

// RelaunchElevated 在非 Windows 平台上没有等价操作。
//
// macOS 可以用 osascript 请求管理员权限、Linux 可以用 pkexec，
// 但两者的权限模型和 Windows 的完整性级别不是一回事，这里先不支持。
func RelaunchElevated() error {
	return fmt.Errorf("当前平台不支持提权重启")
}
