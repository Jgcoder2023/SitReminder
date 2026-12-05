package main

import (
	_ "embed"
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// trayIcon 是打包进二进制的托盘图标（绿色圆底 + 白色椅子）。
//
// 用内嵌而不是运行时读文件：绿色版只有一个 exe，拖到哪儿都能用。
// 源文件是 assets/tray.png，重生成方式见 README 的「图标」一节。
//
//go:embed assets/tray.png
var trayIcon []byte

// setupTray 创建系统托盘。
//
// 两个必须注意的点：
//  1. 必须在 app.Run() 之前调用。v3 会把托盘挂到主循环的「待执行队列」里，
//     等 Run() 起来后再真正创建；反过来就永远没机会执行。
//  2. 菜单刻意只留两项（主界面 / 退出程序）——托盘是常驻入口，不是控制面板，
//     开始/停止这些操作回主界面做更清楚。
func setupTray(app *application.App, svc *TimerService) *application.SystemTray {
	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("久坐提醒 · SitReminder")
	// 左键单击托盘图标 = 回到主界面（Windows 上还会切换窗口显隐）。
	tray.OnClick(func() { svc.TrayShow() })

	menu := application.NewMenu()
	menu.Add("主界面").OnClick(func(*application.Context) {
		svc.TrayShow()
	})
	menu.Add("退出程序").OnClick(func(*application.Context) {
		svc.QuitApp()
	})
	tray.SetMenu(menu)

	tray.Show()

	slog.Info("已创建系统托盘", "tooltip", "久坐提醒 · SitReminder", "menu", "主界面 / 退出程序")
	return tray
}
