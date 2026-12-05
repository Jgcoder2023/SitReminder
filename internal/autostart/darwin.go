//go:build darwin

package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// label 是 LaunchAgent 的唯一标识，习惯上用反向域名。
const label = "io.github.sitreminder"

func supported() bool { return true }

// plistPath 返回 ~/Library/LaunchAgents/io.github.sitreminder.plist。
//
// 放在用户目录而不是 /Library/LaunchAgents，是为了不需要管理员权限就能注册。
func plistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist"), nil
}

// State 检查 plist 是否存在，以及里面登记的程序路径是不是当前这个 exe。
func State() (Info, error) {
	exe, err := ExePath()
	if err != nil {
		return Info{}, err
	}
	info := Info{ExePath: exe}

	path, err := plistPath()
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

	info.Enabled = true
	info.Mechanism = MechanismLaunchAgent
	// plist 里的程序路径写成 <string>/path/to/exe</string>，直接找它即可。
	info.PathMatches = strings.Contains(string(data), "<string>"+exe+"</string>")
	return info, nil
}

// Enable 写 plist 并让 launchd 立刻加载。
//
// macOS 上不存在 Windows 那种「登录后是否带管理员权限」的区别，elevated 参数被忽略。
func Enable(elevated bool) error {
	exe, err := ExePath()
	if err != nil {
		return err
	}
	path, err := plistPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建 LaunchAgents 目录失败: %w", err)
	}

	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<false/>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`, label, exe)

	if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
		return fmt.Errorf("写入 LaunchAgent 失败: %w", err)
	}
	reload(path)
	return nil
}

// Disable 卸载并删除 plist。
func Disable() error {
	path, err := plistPath()
	if err != nil {
		return err
	}
	bootout(path)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("删除 LaunchAgent 失败: %w", err)
	}
	return nil
}

// reload 让 launchd 重新读取 plist；失败不影响自启动本身（下次登录照样生效）。
func reload(path string) {
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	// 先尝试卸载旧的，失败（比如本来就没加载）忽略。
	_ = exec.Command("launchctl", "bootout", domain+"/"+label).Run()
	_ = exec.Command("launchctl", "bootstrap", domain, path).Run()
}

// bootout 卸载 LaunchAgent。
func bootout(path string) {
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	_ = exec.Command("launchctl", "bootout", domain+"/"+label).Run()
	// 有的系统只认老式写法，再来一次。
	_ = exec.Command("launchctl", "unload", path).Run()
}
