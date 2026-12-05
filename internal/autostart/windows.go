//go:build windows

package autostart

import (
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const (
	// appName 同时用作注册表值名和计划任务名，改它要同时改清理脚本。
	appName = "SitReminder"

	runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`

	// compatLayersPath 是「兼容性 → 以管理员身份运行」记录在注册表里的位置。
	// 勾上这个选项后，即使是 Run 键拉起的进程也会提权。
	compatLayersPath = `Software\Microsoft\Windows NT\CurrentVersion\AppCompatFlags\Layers`
)

func supported() bool { return true }

// State 查询当前的登记状态，优先级：计划任务 > Run 键。
func State() (Info, error) {
	exe, err := ExePath()
	if err != nil {
		return Info{}, err
	}
	info := Info{ExePath: exe}

	if taskExists() {
		info.Enabled = true
		info.Mechanism = MechanismTask
		info.ElevatedOnLogin = true
		// 任务能读出来就比对路径；读不出来（被策略锁了等）就先当作匹配，
		// 避免把能用的配置误判成坏掉。
		if target, err := taskExecutable(); err == nil {
			info.PathMatches = samePath(target, exe)
		} else {
			info.PathMatches = true
		}
		return info, nil
	}

	value, ok, err := runValue()
	if err != nil {
		return info, err
	}
	info.Enabled = ok
	if ok {
		info.Mechanism = MechanismRegistry
		info.PathMatches = samePath(unquote(value), exe)
		info.ElevatedOnLogin = hasCompatRunAsAdmin(exe)
	}
	return info, nil
}

// Enable 打开自启动。
//
// elevated 为 true（当前进程是管理员）时优先建计划任务：这样登录后拉起的
// 实例自带管理员权限，托盘图标才能正常注册。建任务失败（被组策略禁、非管理员
// 会话等）就退回注册表——功能仍然可用，只是登录后是普通权限。
func Enable(elevated bool) error {
	exe, err := ExePath()
	if err != nil {
		return err
	}

	if elevated {
		if err := createTask(exe); err == nil {
			// 计划任务已经能在登录时拉起，注册表那份必须删掉，否则会启动两份。
			_ = removeRunValue()
			return nil
		} else {
			slog.Warn("创建计划任务失败，回退到注册表 Run 键", "error", err)
		}
	}

	return setRunValue(exe)
}

// Disable 关闭自启动：两种登记都清掉，避免漏网。
func Disable() error {
	if err := deleteTask(); err != nil {
		slog.Warn("删除计划任务失败", "error", err)
	}
	return removeRunValue()
}

// --- 计划任务 ---

// taskCommand 执行 schtasks，并隐藏控制台窗口。
//
// 我们是 windowsgui 程序，如果不用 CREATE_NO_WINDOW，每次调用都会闪一个黑框。
func taskCommand(args ...string) (string, error) {
	cmd := exec.Command("schtasks.exe", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func createTask(exe string) error {
	out, err := taskCommand(
		"/Create",
		"/TN", appName,
		"/TR", exe,
		"/SC", "ONLOGON",
		// /RL HIGHEST 让任务以最高权限运行；/IT 允许交互（不需要存密码）。
		"/RL", "HIGHEST",
		"/IT",
		"/F",
	)
	if err != nil {
		return fmt.Errorf("schtasks /Create 失败: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func deleteTask() error {
	out, err := taskCommand("/Delete", "/TN", appName, "/F")
	if err != nil {
		if strings.Contains(out, "找不到") || strings.Contains(strings.ToLower(out), "cannot find") {
			return nil // 本来就没有，算成功
		}
		return fmt.Errorf("schtasks /Delete 失败: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func taskExists() bool {
	_, err := taskCommand("/Query", "/TN", appName)
	return err == nil
}

// taskExecutable 从任务 XML 里读出 <Command>，也就是它要启动的那个 exe。
//
// 用 XML 输出而不是 /FO LIST：列表的字段名是本地化的，英文/中文系统对不上。
func taskExecutable() (string, error) {
	out, err := taskCommand("/Query", "/TN", appName, "/XML")
	if err != nil {
		return "", err
	}
	command := xmlTag(out, "Command")
	if command == "" {
		return "", fmt.Errorf("任务 XML 里没有 Command")
	}
	return command, nil
}

// xmlTag 取出 <tag>...</tag> 之间的内容（够用即可，不为它引入 XML 解析）。
func xmlTag(xml, tag string) string {
	open := "<" + tag + ">"
	close := "</" + tag + ">"
	start := strings.Index(xml, open)
	if start < 0 {
		return ""
	}
	start += len(open)
	end := strings.Index(xml[start:], close)
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(xml[start : start+end])
}

// --- 注册表 Run 键 ---

func runValue() (string, bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return "", false, nil
		}
		return "", false, err
	}
	defer key.Close()

	value, _, err := key.GetStringValue(appName)
	if err != nil {
		if err == registry.ErrNotExist {
			return "", false, nil
		}
		return "", false, err
	}
	return value, true, nil
}

func setRunValue(exe string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开 Run 键失败: %w", err)
	}
	defer key.Close()

	if err := key.SetStringValue(appName, quotePath(exe)); err != nil {
		return fmt.Errorf("写入 Run 键失败: %w", err)
	}
	return nil
}

func removeRunValue() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	defer key.Close()

	if err := key.DeleteValue(appName); err != nil && err != registry.ErrNotExist {
		return fmt.Errorf("删除 Run 键失败: %w", err)
	}
	return nil
}

// hasCompatRunAsAdmin 判断用户有没有给这个 exe 勾「以管理员身份运行」。
func hasCompatRunAsAdmin(exe string) bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, compatLayersPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()

	value, _, err := key.GetStringValue(exe)
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToUpper(value), "RUNASADMIN")
}

// quotePath 给路径加引号，避免 C:\Program Files\... 被当成两个参数。
func quotePath(path string) string {
	if strings.HasPrefix(path, `"`) {
		return path
	}
	return `"` + path + `"`
}

// unquote 去掉引号。
func unquote(value string) string {
	return strings.Trim(strings.TrimSpace(value), `"`)
}

// samePath 忽略大小写比较路径（Windows 路径不区分大小写）。
func samePath(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
