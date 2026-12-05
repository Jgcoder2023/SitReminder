//go:build linux

package autostart

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const desktopName = "sitreminder.desktop"

func supported() bool { return true }

// desktopPath 返回 .desktop 的完整路径。
//
// 遵循 XDG 规范：优先 $XDG_CONFIG_HOME/autostart，否则 ~/.config/autostart。
func desktopPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "autostart", desktopName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "autostart", desktopName), nil
}

// State 检查 .desktop 是否存在，以及 Exec 行是不是指向当前 exe。
func State() (Info, error) {
	exe, err := ExePath()
	if err != nil {
		return Info{}, err
	}
	info := Info{ExePath: exe}

	path, err := desktopPath()
	if err != nil {
		return info, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return info, nil
		}
		return info, err
	}

	content := string(data)
	info.Enabled = true
	info.Mechanism = MechanismXDGAutostart
	info.PathMatches = strings.Contains(content, exe)
	return info, nil
}

// Enable 写 .desktop 文件。
//
// Linux 上没有统一的「登录后以管理员权限运行」概念，elevated 被忽略。
func Enable(elevated bool) error {
	exe, err := ExePath()
	if err != nil {
		return err
	}
	path, err := desktopPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建 autostart 目录失败: %w", err)
	}

	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=SitReminder
Comment=久坐提醒：工作与休息倒计时
Exec=%s
Terminal=false
NoDisplay=false
X-GNOME-Autostart-enabled=true
`, quoteDesktopExec(exe))

	if err := os.WriteFile(path, []byte(entry), 0o644); err != nil {
		return fmt.Errorf("写入 .desktop 失败: %w", err)
	}
	return nil
}

// Disable 删除 .desktop 文件。
func Disable() error {
	path, err := desktopPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("删除 .desktop 失败: %w", err)
	}
	return nil
}

// quoteDesktopExec 按 Desktop Entry 规范给路径加引号并转义。
//
// 规范要求：含空格或特殊字符的路径用双引号包起来，内部的 " ` $ \ 前面加反斜杠。
func quoteDesktopExec(path string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`)
	return `"` + replacer.Replace(path) + `"`
}
