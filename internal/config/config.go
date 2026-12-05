// Package config 负责用户配置的读取与保存。
//
// 设计上有两个刻意的选择：
//
//  1. 配置目录是「探测出来的」，不是写死的。WebView2 崩过一次 8000FFFF，
//     最后查明是数据目录写不进去；配置文件同样会遇到这种问题（只读目录、
//     受限账户、沙箱、磁盘满）。所以这里会先探一遍候选目录，挑第一个真正
//     能写文件的，而不是等用户点了「保存」才报错。
//
//  2. 保存是原子的：先写 .tmp 再 rename。断电或崩溃时要么是旧文件、要么是
//     新文件，不会留下半截 JSON。
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// EnvConfigDir 可以强制指定配置目录，排障时很有用。
const EnvConfigDir = "SITREMMINDER_CONFIG_DIR"

// 各项时长的合法范围（分钟）。
//
// 下限都从 1 开始（过渡时间允许 0，表示「不弹提示框，工作结束直接休息」）；
// 上限只是为了防止手滑输入一个离谱的数字把界面撑坏。
const (
	MinWorkMinutes       = 1
	MaxWorkMinutes       = 240
	MinRestMinutes       = 1
	MaxRestMinutes       = 120
	MinTransitionMinutes = 0
	MaxTransitionMinutes = 60
)

// Config 是落盘的配置。
//
// json tag 全是 camelCase，因为这文件也会被前端/排障的人直接看。
type Config struct {
	// WorkMinutes 一次工作多久（分钟）。
	WorkMinutes int `json:"workMinutes"`
	// RestMinutes 强制休息多久（分钟）。
	RestMinutes int `json:"restMinutes"`
	// TransitionMinutes 提醒后留给用户收尾的时间（分钟），0 表示提醒即休息。
	TransitionMinutes int `json:"transitionMinutes"`
	// SoundEnabled 到点是否播放系统提示音。
	SoundEnabled bool `json:"soundEnabled"`
	// EmergencyEscape 是否允许在休息遮罩上「提前结束休息」（也控制 Esc 键）。
	EmergencyEscape bool `json:"emergencyEscape"`
	// AutoStart 启动程序后是否自动开始第一轮工作。
	AutoStart bool `json:"autoStart"`
	// LaunchAtLogin 用户希望「开机自启」是开还是关。
	//
	// 它只是意愿的备份：真正生效的是操作系统里的自启动项（Windows 的注册表
	// Run 键或计划任务、macOS 的 LaunchAgent、Linux 的 .desktop），
	// 所以界面上的开关一律以系统真实状态为准，见 internal/autostart。
	LaunchAtLogin bool `json:"launchAtLogin"`
}

// Default 返回一份开箱即用的配置：工作 45 分钟 / 休息 5 分钟 / 过渡 5 分钟。
func Default() Config {
	return Config{
		WorkMinutes:       45,
		RestMinutes:       5,
		TransitionMinutes: 5,
		SoundEnabled:      true,
		EmergencyEscape:   true,
		AutoStart:         false,
		LaunchAtLogin:     false,
	}
}

// Normalize 把越界的值夹回合法范围，避免旧版本或手改的配置文件把界面撑坏。
func (c *Config) Normalize() {
	c.WorkMinutes = clamp(c.WorkMinutes, MinWorkMinutes, MaxWorkMinutes, Default().WorkMinutes)
	c.RestMinutes = clamp(c.RestMinutes, MinRestMinutes, MaxRestMinutes, Default().RestMinutes)
	c.TransitionMinutes = clamp(c.TransitionMinutes, MinTransitionMinutes, MaxTransitionMinutes, Default().TransitionMinutes)
}

// clamp 把 v 夹到 [min,max]，v 本身不合法（比如 0 表示「字段缺失」）时回退到 fallback。
func clamp(v, min, max, fallback int) int {
	if v < min || v > max {
		// 0 常见于「字段不存在」反序列化出来的零值，直接给默认值更友好。
		if v <= 0 && fallback >= min && fallback <= max {
			return fallback
		}
		if v < min {
			return min
		}
		return max
	}
	return v
}

// 配置目录只在第一次使用时探测，之后缓存下来。
var (
	dirOnce sync.Once
	dirPath string
	dirErr  error
)

// Dir 返回配置目录（已确保可写）。
//
// 探测顺序见 configCandidates；如果全都不行，返回第一个候选目录并带上错误，
// 界面上的「保存」仍然会让设置立即生效，只是关掉程序后会丢。
func Dir() (string, error) {
	dirOnce.Do(func() {
		dirPath, dirErr = pickDir()
	})
	return dirPath, dirErr
}

// configCandidates 是候选配置目录，按优先级从高到低。
func configCandidates() []string {
	var out []string

	// 1. 显式指定。排障时 `set SITREMMINDER_CONFIG_DIR=D:\cache\sitreminder`。
	if v := os.Getenv(EnvConfigDir); v != "" {
		out = append(out, v)
	}

	// 2. 系统的用户配置目录：Windows 是 %AppData%，macOS 是 ~/Library/Application Support。
	if base, err := os.UserConfigDir(); err == nil {
		out = append(out, filepath.Join(base, "SitReminder"))
	}

	// 3. 程序自己所在目录。绿色版、便携放 U 盘时最合适。
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(exe), "sitreminder-data"))
	}

	// 4. 临时目录兜底，至少本次运行能保存。
	out = append(out, filepath.Join(os.TempDir(), "SitReminder-data"))

	return out
}

// pickDir 返回第一个真正可写的候选目录。
func pickDir() (string, error) {
	candidates := configCandidates()
	for _, dir := range candidates {
		if EnsureWritable(dir) {
			return dir, nil
		}
	}
	return candidates[0], fmt.Errorf("配置目录不可写: %s", candidates[0])
}

// EnsureWritable 探测 dir 能否真正写文件（不只是有权限创建目录）。
//
// 会真的写一个探针文件再删掉——只检查权限位是不够的，受控文件夹访问、
// 安全软件、只读挂载都可能让「看起来有权限」的目录写失败。
func EnsureWritable(dir string) bool {
	if dir == "" {
		return false
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	probe := filepath.Join(dir, ".write-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return false
	}
	_ = os.Remove(probe)
	return true
}

// Path 返回配置文件的完整路径。
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// legacyPath 是旧版本的固定位置。
//
// 配置目录回退到别处时，这里读一次，免得用户觉得「设置被还原了」。
func legacyPath() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "SitReminder", "config.json")
}

// Load 读取配置。
//
// 文件不存在时返回默认配置 + nil（第一次运行不是错误）。
// 文件损坏时返回默认配置 + error，让上层提示「配置读不出来，已用默认值」。
func Load() (Config, error) {
	cfg := Default()

	path, err := Path()
	if err != nil {
		// 配置目录不可写：尝试从旧位置读，读不到就用默认值。
		if legacy := legacyPath(); legacy != "" {
			if err := readInto(legacy, &cfg); err == nil {
				return cfg, nil
			}
		}
		return cfg, err
	}

	if err := readInto(path, &cfg); err != nil {
		if os.IsNotExist(err) {
			// 首选位置没有文件，再看看旧位置有没有。
			if legacy := legacyPath(); legacy != "" && legacy != path {
				if legacyErr := readInto(legacy, &cfg); legacyErr == nil {
					cfg.Normalize()
					return cfg, nil
				}
			}
			return cfg, nil
		}
		return cfg, err
	}

	cfg.Normalize()
	return cfg, nil
}

// readInto 读取 path 并覆盖到 cfg 上。
func readInto(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return fmt.Errorf("配置文件 %s 解析失败: %w", path, err)
	}
	return nil
}

// Save 原子地写入配置。
func Save(cfg Config) error {
	path, err := Path()
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}
	data = append(data, '\n')

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("写入临时配置文件失败 (%s): %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		// rename 失败时把临时文件清掉，避免下次留下垃圾。
		_ = os.Remove(tmp)
		return fmt.Errorf("替换配置文件失败 (%s): %w", path, err)
	}
	return nil
}
