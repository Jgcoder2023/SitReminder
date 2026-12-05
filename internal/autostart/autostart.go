// Package autostart 管理「开机自启」在各平台上的落地方式。
//
// 三个平台机制完全不同，但对上层的接口是一样的：
//
//	State()  (Info, error)          // 系统里现在的真实状态
//	Enable(elevated bool) error     // 打开自启
//	Disable() error                 // 关闭自启
//
// 为什么不让界面直接相信 config.json 里的开关：用户可能在任务管理器、
// 系统设置或别的工具里把自启关掉了，也可能程序被挪了位置导致登记项指向
// 一个不存在的路径。所以界面永远显示 State() 的结果，而不是配置文件里的值。
package autostart

import (
	"os"
	"path/filepath"
)

// 自启动机制。
const (
	// MechanismRegistry 是 Windows 的注册表 Run 键（HKCU，仅当前用户）。
	MechanismRegistry = "registry"
	// MechanismTask 是 Windows 的计划任务（登录时以最高权限运行）。
	MechanismTask = "task"
	// MechanismLaunchAgent 是 macOS 的 LaunchAgent plist。
	MechanismLaunchAgent = "launchagent"
	// MechanismXDGAutostart 是 Linux 的 XDG autostart .desktop 文件。
	MechanismXDGAutostart = "xdg-autostart"
)

// Info 是自启动登记项的现状。
type Info struct {
	// Enabled 现在是不是已经登记了自启动。
	Enabled bool `json:"enabled"`
	// Mechanism 用的是哪种机制，见上面的 MechanismXxx 常量；未启用时为空。
	Mechanism string `json:"mechanism"`
	// ElevatedOnLogin 登录后启动的这个实例是否带管理员权限。
	//
	// Windows 上有意义：计划任务（/RL HIGHEST）为 true，注册表 Run 键通常为 false
	// （除非用户给 exe 勾了「以管理员身份运行」）。它直接决定托盘图标能不能显示。
	ElevatedOnLogin bool `json:"elevatedOnLogin"`
	// ExePath 是「现在这个可执行文件」的路径。
	ExePath string `json:"exePath"`
	// PathMatches 登记项里指向的路径是否就是 ExePath。
	//
	// 为 false 说明程序被挪过位置（比如从下载目录挪到 Program Files），
	// 登录时会拉起一个不存在的路径，界面上应该提示重新设置。
	PathMatches bool `json:"pathMatches"`
}

// ExePath 返回当前可执行文件的绝对路径，并尽量解开软链接。
//
// 为什么要 EvalSymlinks：Linux/macOS 上很多启动方式给的是 /usr/bin/xxx 这种
// 符号链接；把一个指向临时目录的链接写进自启项，重装后就失效了。
func ExePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}
