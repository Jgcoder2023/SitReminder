//go:build !windows && !darwin && !linux

package autostart

import "fmt"

// errUnsupported 表示当前平台没有实现开机自启。
var errUnsupported = fmt.Errorf("当前平台不支持开机自启")

func supported() bool { return false }

// State 在没有自启动机制的平台上返回「未启用」。
func State() (Info, error) {
	exe, err := ExePath()
	if err != nil {
		return Info{}, err
	}
	return Info{ExePath: exe}, nil
}

// Enable 恒返回错误，让界面上能明确提示「这个平台不支持」。
func Enable(elevated bool) error { return errUnsupported }

// Disable 没有东西可删，直接成功。
func Disable() error { return nil }
