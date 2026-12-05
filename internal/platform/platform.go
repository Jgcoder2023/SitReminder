// Package platform 收拢所有「和操作系统打交道」的代码：窗口材质、提示音、
// 原生对话框、托盘可用性探测、提权重启。
//
// 拆成多个文件的原因：
//   - 平台常量全部来自 Wails 共享的 application 包，所以 platform.go 不需要构建标签；
//   - 具体实现（MessageBeep、afplay、launchctl、注册表）各有各的平台，用文件名后缀区分。
//
// 调用方只需要记住三个函数：Decorate（窗口材质）、TrayAvailable（托盘能不能用）、
// RelaunchElevated（以管理员身份重启自己）。
package platform

import "github.com/wailsapp/wails/v3/pkg/application"

// 窗口材质。空字符串表示不启用（纯色窗口）。
//
// 注意：这是「尽量做」的能力——
//   - Windows 只有 11 22621+ 才有 Acrylic/Mica；
//   - macOS 要让 webview 真正透明，编译时必须带 -tags private_mac_apis（否则上不了 App Store）；
//   - Linux 没有统一的模糊协议，只能退化成半透明窗口。
const (
	MaterialNone    = ""
	MaterialAcrylic = "acrylic"
	MaterialMica    = "mica"
)

// 窗口层级。休息遮罩要盖住全屏应用，提示框只要浮在普通窗口之上。
const (
	LevelNormal      = ""
	LevelFloating    = "floating"
	LevelScreenSaver = "screenSaver"
)

// Options 描述一个窗口在各平台上想要的样子。
type Options struct {
	// Material 见上面的 MaterialXxx 常量。
	Material string
	// Level 见上面的 LevelXxx 常量。
	Level string
	// AllSpaces 只对 macOS 有意义：切桌面/进全屏时窗口是否跟着走。
	AllSpaces bool
	// HideFromTaskbar 只对 Windows 有意义：避免遮罩在任务栏里留下一排按钮。
	HideFromTaskbar bool
}

// Decorate 把跨平台的期望翻译成 Wails 的各平台字段。
//
// 官方 issue 里提过「窗口材质只能在创建时设置」，运行时没有 setter，
// 所以这里必须在 NewWithOptions 之前调用。
func Decorate(opts *application.WebviewWindowOptions, o Options) {
	if o.HideFromTaskbar {
		opts.Windows.HiddenOnTaskbar = true
	}

	// 只有真的要磨砂时才切半透明背景：Solid 的渲染路径最快也最稳。
	if o.Material != MaterialNone {
		opts.BackgroundType = application.BackgroundTypeTranslucent

		switch o.Material {
		case MaterialAcrylic:
			opts.Windows.BackdropType = application.Acrylic // Win11 22621+
		case MaterialMica:
			opts.Windows.BackdropType = application.Mica
		}

		// macOS：让 NSWindow 变半透明。webview 本身仍然不透明，
		// 必须再带 -tags private_mac_apis 编译才能透出后面的桌面。
		opts.Mac.Backdrop = application.MacBackdropTranslucent

		// Linux：没有统一模糊，只能整窗半透明（Wayland 下连定位都不保证）。
		opts.Linux.WindowIsTranslucent = true
	}

	switch o.Level {
	case LevelFloating:
		opts.Mac.WindowLevel = application.MacWindowLevelFloating
	case LevelScreenSaver:
		// 比普通窗口高，能盖住全屏应用；不会真的锁屏。
		opts.Mac.WindowLevel = application.MacWindowLevelScreenSaver
	}

	if o.AllSpaces {
		opts.Mac.CollectionBehavior = application.MacWindowCollectionBehaviorCanJoinAllSpaces |
			application.MacWindowCollectionBehaviorFullScreenAuxiliary
	}
}
