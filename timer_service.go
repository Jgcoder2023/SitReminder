package main

import (
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"sitreminder/internal/autostart"
	"sitreminder/internal/config"
	"sitreminder/internal/platform"
	"sitreminder/internal/timer"
)

// 前后端约定的事件名。
const (
	// EventSnapshot 每次状态有变化就广播一次，所有窗口都监听它。
	EventSnapshot = "sitreminder:snapshot"
	// EventNotice 是一条给用户看的临时提示（黄条），比如「设置已生效但没能保存」。
	EventNotice = "sitreminder:notice"
)

// tickInterval 是状态机的推进频率。
//
// 100ms 而不是 1s：秒数边界会落在任意时刻，如果每秒只推进一次，
// 用户看到的倒计时最多会慢将近 1 秒，进度环也会一跳一跳的。
const tickInterval = 100 * time.Millisecond

// Snapshot 是发给前端的完整状态。
//
// 前端不做任何计算，拿到什么就渲染什么——这样「后端是唯一真相源」，
// 多块屏幕、多个窗口看到的永远是同一个数字。
type Snapshot struct {
	Phase             string `json:"phase"`
	Remaining         int    `json:"remaining"`
	Total             int    `json:"total"`
	WorkSeconds       int    `json:"workSeconds"`
	RestSeconds       int    `json:"restSeconds"`
	TransitionSeconds int    `json:"transitionSeconds"`
	Round             int    `json:"round"`
	RestCount         int    `json:"restCount"`
	Running           bool   `json:"running"`
	SoundEnabled      bool   `json:"soundEnabled"`
	EmergencyEscape   bool   `json:"emergencyEscape"`
	// DevMode 为 true 表示编译时 RunMode == "dev"，设置里的数字按秒算。
	DevMode bool `json:"devMode"`
	// TrayAvailable 托盘图标能不能用；为 false 时界面会提示，并且关窗=退出。
	TrayAvailable bool `json:"trayAvailable"`
	// LaunchAtLogin 系统里真实的自启动状态（不是配置文件里的一厢情愿）。
	LaunchAtLogin bool `json:"launchAtLogin"`
	// AutostartMechanism 见 internal/autostart 的 MechanismXxx。
	AutostartMechanism string `json:"autostartMechanism"`
	// Elevated 当前是否以管理员权限运行。
	Elevated bool `json:"elevated"`
}

// SettingsDTO 是前端保存设置时提交的结构。
type SettingsDTO struct {
	WorkMinutes       int  `json:"workMinutes"`
	RestMinutes       int  `json:"restMinutes"`
	TransitionMinutes int  `json:"transitionMinutes"`
	SoundEnabled      bool `json:"soundEnabled"`
	EmergencyEscape   bool `json:"emergencyEscape"`
	LaunchAtLogin     bool `json:"launchAtLogin"`
}

// TimerService 是暴露给前端（以及托盘菜单）的唯一入口。
//
// 它自己不存计时状态——状态都在 engine 里；它负责的是：
// 把 engine 的事件翻译成窗口动作、把状态广播出去、把设置落盘。
type TimerService struct {
	app    *application.App
	ui     *ui
	engine *timer.Engine

	// unit 是「设置里的 1 代表多久」：正式版是 1 分钟，dev 模式是 1 秒。
	unit    time.Duration
	devMode bool

	mu      sync.RWMutex
	cfg     config.Config
	last    Snapshot
	hasLast bool

	trayAvailable bool
	elevated      bool
	autostart     autostart.Info
}

func newTimerService(cfg config.Config, unit time.Duration) *TimerService {
	if unit <= 0 {
		unit = time.Minute
	}
	return &TimerService{
		engine:  timer.New(settingsFromConfig(cfg, unit)),
		unit:    unit,
		devMode: unit == time.Second,
		cfg:     cfg,
	}
}

// attach 由 main 在窗口系统就绪后调用。
func (s *TimerService) attach(app *application.App, u *ui) {
	s.app = app
	s.ui = u
}

// settingsFromConfig 把分钟配置换算成 engine 用的时长。
func settingsFromConfig(cfg config.Config, unit time.Duration) timer.Settings {
	return timer.Settings{
		Work:       time.Duration(cfg.WorkMinutes) * unit,
		Rest:       time.Duration(cfg.RestMinutes) * unit,
		Transition: time.Duration(cfg.TransitionMinutes) * unit,
	}
}

// startup 是 main 里 app.Run() 之前的最后一站。
func (s *TimerService) startup() {
	s.trayAvailable = platform.TrayAvailable()
	s.elevated = platform.IsElevated()
	// 启动时顺便修一次过期的自启动路径（程序被挪过位置时很常见）。
	s.refreshAutostart(true)

	s.ui.showMain()

	if s.cfg.AutoStart {
		s.engine.Start()
		s.publish()
	}
}

// run 是 100ms 的推进循环，由 main 用 goroutine 启动。
func (s *TimerService) run() {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	for range ticker.C {
		for _, ev := range s.engine.Step() {
			s.handle(ev)
		}
		s.publish()
	}
}

// handle 把状态机事件翻译成界面动作。
func (s *TimerService) handle(ev timer.Event) {
	switch ev.Kind {
	case timer.EventWorkFinished:
		slog.Info("工作时间结束，弹出提醒")
		s.ui.showPrompt()
		s.playAlert()

	case timer.EventRestStarted:
		slog.Info("休息开始，铺设遮罩")
		s.ui.hidePrompt()
		s.ui.showOverlays()
		s.playAlert()

	case timer.EventRestFinished:
		slog.Info("休息结束，等待用户选择")
		s.playAlert()
	}
}

// playAlert 按用户的设置播放提示音。
func (s *TimerService) playAlert() {
	s.mu.RLock()
	enabled := s.cfg.SoundEnabled
	s.mu.RUnlock()

	if enabled {
		platform.PlayAlert()
	}
}

// publish 广播状态，但只在真的变了的时候广播。
//
// 100ms 一次的 tick 会产生大量「剩余秒数没变」的重复状态；
// 不去重的话，每个窗口每秒要收十次事件，白烧 CPU。
func (s *TimerService) publish() {
	snap := s.snapshot()

	s.mu.Lock()
	if s.hasLast && s.last == snap {
		s.mu.Unlock()
		return
	}
	s.last = snap
	s.hasLast = true
	s.mu.Unlock()

	s.app.Event.Emit(EventSnapshot, snap)
}

// notice 给界面发一条临时提示（主界面底部黄条）。
func (s *TimerService) notice(message string) {
	s.app.Event.Emit(EventNotice, message)
}

// snapshot 组装当前状态。
func (s *TimerService) snapshot() Snapshot {
	st := s.engine.State()

	s.mu.RLock()
	cfg := s.cfg
	tray := s.trayAvailable
	level := s.elevated
	auto := s.autostart
	s.mu.RUnlock()

	return Snapshot{
		Phase:              st.Phase,
		Remaining:          st.Remaining,
		Total:              st.Total,
		WorkSeconds:        st.WorkSeconds,
		RestSeconds:        st.RestSeconds,
		TransitionSeconds:  st.TransitionSeconds,
		Round:              st.Round,
		RestCount:          st.RestCount,
		Running:            st.Phase != timer.PhaseIdle,
		SoundEnabled:       cfg.SoundEnabled,
		EmergencyEscape:    cfg.EmergencyEscape,
		DevMode:            s.devMode,
		TrayAvailable:      tray,
		LaunchAtLogin:      auto.Enabled,
		AutostartMechanism: auto.Mechanism,
		Elevated:           level,
	}
}

// refreshAutostart 回读系统的真实自启动状态。
//
// repair 为 true 时，如果登记项指向的路径已经不是当前 exe（程序被挪过），
// 就顺手改写成新路径——否则用户下次登录会拉起一个不存在的文件。
func (s *TimerService) refreshAutostart(repair bool) {
	info, err := autostart.State()
	if err != nil {
		slog.Warn("读取自启动状态失败", "error", err)
	}

	if repair && info.Enabled && !info.PathMatches {
		slog.Info("自启动登记指向的路径已过期，正在修复", "exe", info.ExePath)
		if err := autostart.Enable(s.elevated); err == nil {
			if refreshed, err := autostart.State(); err == nil {
				info = refreshed
			}
		}
	}

	s.mu.Lock()
	s.autostart = info
	// 让配置文件里的「用户意愿」跟上系统现实。
	s.cfg.LaunchAtLogin = info.Enabled
	cfg := s.cfg
	s.mu.Unlock()

	if err := config.Save(cfg); err != nil {
		slog.Debug("同步自启动状态到配置文件失败", "error", err)
	}
}

// --- 暴露给前端的方法（会自动生成 TypeScript 绑定）---

// GetState 返回当前状态，前端启动时先拉一次。
func (s *TimerService) GetState() Snapshot {
	return s.snapshot()
}

// Start 开始一轮工作。
func (s *TimerService) Start() Snapshot {
	s.engine.Start()
	s.publish()
	return s.snapshot()
}

// Stop 停止并回到空闲。
func (s *TimerService) Stop() Snapshot {
	s.engine.Stop()
	s.ui.hideOverlays()
	s.ui.hidePrompt()
	s.publish()
	return s.snapshot()
}

// Acknowledge 提示框上的「我知道了」：收掉提示框，过渡继续倒数。
func (s *TimerService) Acknowledge() Snapshot {
	s.engine.Acknowledge()
	s.ui.hidePrompt()
	s.publish()
	return s.snapshot()
}

// RestNow 立即休息（提示框或主界面上的「立即休息」）。
func (s *TimerService) RestNow() Snapshot {
	s.engine.RestNow()
	s.ui.hidePrompt()
	s.ui.showOverlays()
	s.publish()
	return s.snapshot()
}

// ContinueWork 休息结束后开始下一轮。
func (s *TimerService) ContinueWork() Snapshot {
	s.engine.FinishRest()
	s.ui.hideOverlays()
	s.publish()
	return s.snapshot()
}

// FinishRest 结束休息。
//
// resting 阶段（用户点「提前结束休息」或按 Esc）受「允许提前结束休息」开关约束；
// restDone 阶段（休息自然结束）总是允许。
func (s *TimerService) FinishRest() Snapshot {
	s.mu.RLock()
	escape := s.cfg.EmergencyEscape
	s.mu.RUnlock()

	if !escape && s.engine.State().Phase == timer.PhaseResting {
		// 开关关掉了：忽略这次请求（按钮本来也不该显示，这里是双保险）。
		return s.snapshot()
	}

	s.engine.FinishRest()
	s.ui.hideOverlays()
	s.publish()
	return s.snapshot()
}

// ExtendRest 在休息结束后「继续休息 N 分钟」。
func (s *TimerService) ExtendRest(minutes int) Snapshot {
	if minutes < 1 {
		minutes = 1
	}
	if minutes > 120 {
		minutes = 120
	}

	if s.engine.ExtendRest(time.Duration(minutes) * s.unit) {
		s.ui.showOverlays()
		s.publish()
	}
	return s.snapshot()
}

// GetSettings 返回设置面板要显示的值。
//
// 注意 LaunchAtLogin 取的是系统真实状态，而不是配置文件里记的愿望。
func (s *TimerService) GetSettings() SettingsDTO {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return SettingsDTO{
		WorkMinutes:       s.cfg.WorkMinutes,
		RestMinutes:       s.cfg.RestMinutes,
		TransitionMinutes: s.cfg.TransitionMinutes,
		SoundEnabled:      s.cfg.SoundEnabled,
		EmergencyEscape:   s.cfg.EmergencyEscape,
		LaunchAtLogin:     s.autostart.Enabled,
	}
}

// SaveSettings 保存设置。
//
// 语义是「设置总是立即生效，落盘尽力而为」：即使配置文件写不进去
// （只读目录、沙箱、磁盘满），计时也用新参数跑，只是关掉后会丢，
// 这种情况用黄条告诉用户，而不是让整个保存操作失败。
func (s *TimerService) SaveSettings(in SettingsDTO) (Snapshot, error) {
	cfg := config.Config{
		WorkMinutes:       in.WorkMinutes,
		RestMinutes:       in.RestMinutes,
		TransitionMinutes: in.TransitionMinutes,
		SoundEnabled:      in.SoundEnabled,
		EmergencyEscape:   in.EmergencyEscape,
		LaunchAtLogin:     in.LaunchAtLogin,
	}
	cfg.Normalize()

	// 开机自启要不要动系统，只在开关真的变了时才做。
	s.mu.RLock()
	currentAuto := s.autostart.Enabled
	elevated := s.elevated
	s.mu.RUnlock()

	if in.LaunchAtLogin != currentAuto {
		var err error
		if in.LaunchAtLogin {
			err = autostart.Enable(elevated)
		} else {
			err = autostart.Disable()
		}
		if err != nil {
			slog.Warn("设置开机自启失败", "launchAtLogin", in.LaunchAtLogin, "error", err)
			s.notice(fmt.Sprintf("开机自启没设置成功：%v", err))
		}
	}
	// 不管上面的操作成没成功，都回读一次系统真实状态——
	// 组策略、安全软件、任务计划程序都可能把它改回去。
	s.refreshAutostart(false)

	s.mu.Lock()
	s.cfg = cfg
	s.cfg.LaunchAtLogin = s.autostart.Enabled
	saved := s.cfg
	s.mu.Unlock()

	// 先让新设置生效（正在跑的倒计时不会被改，见 timer.SetSettings）。
	s.engine.SetSettings(settingsFromConfig(saved, s.unit))
	s.publish()

	if err := config.Save(saved); err != nil {
		slog.Warn("保存配置失败", "error", err)
		s.notice(fmt.Sprintf("设置已生效，但无法保存到配置文件（关闭后可能丢失）：%v", err))
	}
	return s.snapshot(), nil
}

// HideToTray 隐藏主窗口，计时继续。
func (s *TimerService) HideToTray() {
	s.ui.hideMain()
}

// TrayShow 从托盘回到主界面。
func (s *TimerService) TrayShow() {
	if s.ui != nil {
		s.ui.showMain()
	}
}

// TrayToggle 让托盘图标变成主界面的开关。
func (s *TimerService) TrayToggle() Snapshot {
	s.ui.showMain()
	return s.snapshot()
}

// QuitApp 真正退出程序（托盘「退出程序」）。
func (s *TimerService) QuitApp() {
	slog.Info("用户请求退出应用")
	if s.ui != nil {
		s.ui.hideAll()
	}
	s.app.Quit()
}
