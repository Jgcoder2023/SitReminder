package main

import (
	"fmt"
	"log/slog"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"sitreminder/internal/platform"
)

// 窗口名。Wails 用名字管理窗口，同一个名字只能有一个；遮罩按屏幕 ID 拼出唯一名字。
const (
	windowMain    = "main"
	windowPrompt  = "prompt"
	windowOverlay = "overlay"
)

// ui 负责所有窗口的创建与显隐。
//
// 窗口都是懒创建的：没开始休息就不该存在遮罩窗口，没到点就不该存在提示窗口。
// 这样冷启动的内存占用和任务栏观感都更好，也避免「看不见的窗口」被误当成 bug。
type ui struct {
	app *application.App

	mu       sync.Mutex
	mainWin  *application.WebviewWindow
	prompt   *application.WebviewWindow
	overlays map[string]*application.WebviewWindow // key 是屏幕 ID
}

func newUI(app *application.App) *ui {
	return &ui{
		app:      app,
		overlays: map[string]*application.WebviewWindow{},
	}
}

// showMain 显示主窗口（没有就创建）。
func (u *ui) showMain() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.showMainLocked()
}

// showMainLocked 逻辑同 showMain，调用方需持锁。
func (u *ui) showMainLocked() {
	if u.mainWin == nil {
		u.createMainLocked()
	}
	u.mainWin.Show()
	u.mainWin.Focus()
}

// hideMain 把主窗口收起来（点✕或托盘「隐藏」时）。
func (u *ui) hideMain() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.mainWin != nil {
		u.mainWin.Hide()
	}
}

// createMainLocked 创建主窗口。
//
// 几个参数是特意选的：
//   - Frameless：标题栏自己画，配色才能和内容一致；
//   - BackgroundTypeSolid + 深色底：避免窗口刚显示时闪一下白底；
//   - InvisibleTitleBarHeight：macOS 上把红绿灯按钮收进可拖拽区的高度里。
func (u *ui) createMainLocked() {
	w := u.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             windowMain,
		Title:            "久坐提醒",
		Width:            420,
		Height:           620,
		MinWidth:         380,
		MinHeight:        520,
		Frameless:        true,
		BackgroundType:   application.BackgroundTypeSolid,
		BackgroundColour: application.NewRGB(20, 21, 26),
		URL:              "/#/main",
		Mac: application.MacWindow{
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 32,
		},
	})

	// 关闭按钮 = 隐藏到托盘，计时继续（需求：关窗不退出）。
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		w.Hide()
		e.Cancel()
	})

	u.mainWin = w
}

// showPrompt 弹出「该休息了」提示窗口。
func (u *ui) showPrompt() {
	u.mu.Lock()
	defer u.mu.Unlock()

	if u.prompt == nil {
		u.createPromptLocked()
	}
	u.prompt.Show()
	u.prompt.Focus()
}

// hidePrompt 收起提示窗口（点「立即休息」或「我知道了」之后）。
func (u *ui) hidePrompt() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.prompt != nil {
		u.prompt.Hide()
	}
}

// createPromptLocked 创建提示窗口：无边框、置顶、屏幕居中、磨砂底。
func (u *ui) createPromptLocked() {
	opts := application.WebviewWindowOptions{
		Name:            windowPrompt,
		Title:           "该休息了",
		Width:           520,
		Height:          340,
		Frameless:       true,
		DisableResize:   true,
		AlwaysOnTop:     true,
		InitialPosition: application.WindowCentered,
		URL:             "/#/prompt",
	}
	// 磨砂 + 浮在普通窗口之上，但不需要盖住全屏应用。
	platform.Decorate(&opts, platform.Options{
		Material: platform.MaterialAcrylic,
		Level:    platform.LevelFloating,
	})

	w := u.app.Window.NewWithOptions(opts)
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		w.Hide()
		e.Cancel()
	})
	u.prompt = w
}

// showOverlays 给每块屏幕铺一个休息遮罩。
//
// 用 WorkArea 而不是 Size：遮罩不该盖住任务栏，否则用户连点开始菜单都困难。
func (u *ui) showOverlays() {
	u.mu.Lock()
	defer u.mu.Unlock()

	screens := u.app.Screen.GetAll()
	alive := make(map[string]bool, len(screens))
	for _, sc := range screens {
		alive[sc.ID] = true
		if w, ok := u.overlays[sc.ID]; ok && w != nil {
			w.Show()
			continue
		}
		u.createOverlayLocked(sc)
	}

	// 屏幕被拔掉/切换后，旧遮罩要收走，否则会留在已经不存在的显示区域上。
	for id, w := range u.overlays {
		if !alive[id] {
			u.closeOverlayLocked(id, w)
		}
	}
}

// hideOverlays 收掉所有遮罩（休息结束或用「提前结束休息」）。
func (u *ui) hideOverlays() {
	u.mu.Lock()
	defer u.mu.Unlock()

	for id, w := range u.overlays {
		u.closeOverlayLocked(id, w)
	}
}

// createOverlayLocked 给一块屏幕创建遮罩窗口。
func (u *ui) createOverlayLocked(sc *application.Screen) {
	opts := application.WebviewWindowOptions{
		Name:  overlayName(sc.ID),
		Title: "休息一下",
		// 精确铺满这块屏的工作区：X/Y 是相对该屏 WorkArea 的偏移。
		Screen:          sc,
		InitialPosition: application.WindowXY,
		X:               0,
		Y:               0,
		Width:           sc.WorkArea.Width,
		Height:          sc.WorkArea.Height,
		Frameless:       true,
		DisableResize:   true,
		AlwaysOnTop:     true,
		URL:             "/#/overlay",
	}
	// 遮罩要尽量「盖住一切」：顶层材质 + screenSaver 级别 + 跟随所有桌面。
	platform.Decorate(&opts, platform.Options{
		Material:        platform.MaterialAcrylic,
		Level:           platform.LevelScreenSaver,
		AllSpaces:       true,
		HideFromTaskbar: true,
	})

	u.overlays[sc.ID] = u.app.Window.NewWithOptions(opts)
}

// closeOverlayLocked 关闭一块屏的遮罩。
//
// 这里有个坑：Wails 的 Close() 只是把 WindowClosing 事件排进队列，真正的
// 销毁发生在自动注册的监听器里，而那个监听器会先去 Windows 管理器里按 ID
// 找窗口——找不到就直接 return。所以**绝不能**在 Close() 之后立刻
// app.Window.RemoveByName()：那等于把销毁逻辑永远锁死在门外，
// 结果是网页没了、原生窗口还在（之前「主屏遮罩关不掉」就是这个原因）。
//
// 正确顺序：先 Hide 让消失立刻可见，再交给 Close 走正常的异步销毁。
func (u *ui) closeOverlayLocked(id string, w *application.WebviewWindow) {
	if w != nil {
		w.Hide()
		w.Close()
	}
	delete(u.overlays, id)
}

// hideAll 收起所有窗口，退出前调用。
func (u *ui) hideAll() {
	u.mu.Lock()
	defer u.mu.Unlock()

	if u.mainWin != nil {
		u.mainWin.Hide()
	}
	if u.prompt != nil {
		u.prompt.Hide()
	}
	for id, w := range u.overlays {
		u.closeOverlayLocked(id, w)
	}
}

// overlayName 生成遮罩窗口名，一个屏幕一个。
func overlayName(screenID string) string {
	return fmt.Sprintf("%s-%s", windowOverlay, screenID)
}

// debugWindows 打印当前窗口状态，排障用（只在 debug 日志级别下调用）。
func (u *ui) debugWindows() {
	u.mu.Lock()
	defer u.mu.Unlock()

	slog.Debug("窗口状态",
		"main", u.mainWin != nil,
		"prompt", u.prompt != nil,
		"overlays", len(u.overlays),
	)
}
