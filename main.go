// SitReminder 是一款跨平台的久坐提醒小应用。
//
// 节奏是这样的：工作倒计时结束 → 弹提示（可以给一段过渡时间收尾）→
// 过渡结束强制进入休息（每块屏幕铺一层遮罩）→ 休息结束由用户决定继续工作还是再歇一会儿。
package main

import (
	"embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"sitreminder/internal/config"
	"sitreminder/internal/platform"
	"sitreminder/internal/update"
)

//go:embed all:frontend/dist
var assets embed.FS

// 当前运行模式。
//
//   - "dev"：设置里的数字按**秒**计算（45 就是 45 秒），界面上会显示「测试模式」，
//     方便在几秒内跑完「工作 → 过渡 → 休息」整条链路；
//   - "pro"（或任何其它值）：按**分钟**计算，正常使用。
//
// 为什么用常量而不是环境变量：这是个编译期决定，不能因为用户机器上多了一个
// 环境变量就把 45 分钟变成 45 秒。发布前把它改成 "pro" 即可。
const RunMode = "pro"

func main() {
	// 1. 日志。
	//
	// 必须把 logger 传给 application.Options：Wails 生产构建在 Logger 为 nil 时
	// 会把日志丢进 io.Discard，托盘注册失败这类只打 WARN 的问题就彻底看不见了。
	logLevel := slog.LevelInfo
	if os.Getenv("SITREMMINDER_DEBUG") != "" {
		logLevel = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel}))
	slog.SetDefault(logger)

	// 2. 配置。
	cfg, err := config.Load()
	if err != nil {
		slog.Warn("配置文件读取失败，使用默认配置", "error", err)
	}
	if dir, dirErr := config.Dir(); dirErr != nil {
		slog.Warn("配置目录不可用，设置将只保存在内存中", "error", dirErr, "path", dir)
	} else {
		slog.Info("配置目录", "path", dir)
	}

	// 3. 时间单位。见 RunMode 的说明。
	timeUnit := time.Minute
	if RunMode == "dev" {
		timeUnit = time.Second
		slog.Warn("测试模式（RunMode=dev）：设置里的数字按秒计算，例如 45 表示 45 秒")
	}

	svc := newTimerService(cfg, timeUnit)

	// 3.5 自更新。
	//
	// 更新源是 Gitee（国内访问稳定），owner/repo 写在 internal/update/version.go 里；
	// SITREMMINDER_UPDATE_API 可以临时指向镜像或本地假服务，方便调试与端到端测试；
	// 仓库是私有的才需要 SITREMMINDER_UPDATE_TOKEN（Gitee 私人令牌，只需读权限）。
	updateManager := update.NewManager(update.NewGitee("", "", os.Getenv("SITREMMINDER_UPDATE_TOKEN"), os.Getenv("SITREMMINDER_UPDATE_API")))
	updateSvc := newUpdateService(updateManager)

	// 4. 创建应用。
	app := application.New(application.Options{
		Name:        "SitReminder",
		Description: "久坐提醒：工作与休息倒计时，到点强制站起来休息",
		Logger:      logger,
		Services: []application.Service{
			application.NewService(svc),
			application.NewService(updateSvc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		// 单实例：再双击一次 exe 只是把已有实例叫到前台，不会跑出第二个计时器。
		// 它同时是「托盘图标不可用」时的救命入口——关窗后还能靠双击 exe 找回来。
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "io.github.sitreminder",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				svc.TrayShow()
			},
		},
		Windows: application.WindowsOptions{
			// 关掉最后一个窗口不退出：点✕只是收进托盘。
			DisableQuitOnLastWindowClosed: true,
			// WebView2 的数据目录必须真的可写，否则会在「环境创建成功」之后
			// 报 0x8000FFFF，错误信息里完全看不出是权限问题。
			WebviewUserDataPath:   webviewDataDir(),
			WebviewBrowserPath:    webviewBrowserPath(),
			AdditionalBrowserArgs: chromiumArgs(),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Linux: application.LinuxOptions{
			DisableQuitOnLastWindowClosed: true,
		},
	})

	// 5. 窗口与托盘（都必须在 Run() 之前准备好）。
	u := newUI(app)
	svc.attach(app, u)
	updateSvc.attach(app, u)
	if err := updateManager.Attach(app); err != nil {
		// 更新器初始化失败不影响主功能：只记日志，设置页里会显示“更新不可用”。
		slog.Warn("更新器初始化失败", "error", err)
	}
	setupTray(app, svc)
	svc.startup()

	// 6. 计时循环 + 托盘自检 + 启动时静默检查更新。
	go svc.run()
	go traySelfCheck(svc)
	go updateSvc.runStartupCheck()

	// 7. 进入主循环。
	if err := app.Run(); err != nil {
		// windowsgui 子系统没有控制台，不弹框用户只会看到程序闪一下。
		platform.FatalDialog("SitReminder 无法启动", startupErrorMessage(err))
		os.Exit(1)
	}
}

// traySelfCheck 在启动 2.5 秒后检查「托盘图标到底能不能注册」。
//
// 为什么不能只依赖 Wails 的日志：生产构建默认把日志丢掉；而且「注册失败」
// 和「被收进溢出面板」在日志上都表现为没有图标，用户很难分清。
// 这里直接比对自身与任务栏的完整性级别，判断出 UIPI 会拦，给出可执行的建议。
func traySelfCheck(svc *TimerService) {
	time.Sleep(2500 * time.Millisecond)

	message := platform.ExplorerElevatedNotice()
	if message == "" {
		return
	}

	slog.Warn("系统托盘不可用：进程完整性级别低于任务栏（UIPI 拒绝注册托盘图标）")

	if platform.ConfirmDialog("SitReminder · 托盘图标不可用", message+"\n\n要现在以管理员权限重新启动本程序吗？") {
		if err := platform.RelaunchElevated(); err != nil {
			slog.Error("以管理员权限重新启动失败", "error", err)
			platform.FatalDialog("无法以管理员权限重启", err.Error())
			return
		}
		// 新实例已经起来了，自己退出，避免两个计时器同时跑。
		svc.QuitApp()
	}
}

// webviewDataDir 选一个真正可写的 WebView2 数据目录。
//
// 背景：WebView2 要在数据目录里放 Cookie、缓存、渲染进程的临时文件；
// 目录建不出来或写不进去时，它先报「Environment created successfully」，
// 紧接着报 controller 创建失败 0x8000FFFF，很容易被误判成“运行时坏了”。
//
// 候选顺序：显式指定 → 用户缓存目录 → 用户配置目录 → 程序目录 → 临时目录。
func webviewDataDir() string {
	type candidate struct {
		path  string
		label string
	}
	var candidates []candidate

	if v := os.Getenv("SITREMMINDER_DATA_DIR"); v != "" {
		candidates = append(candidates, candidate{v, "SITREMMINDER_DATA_DIR"})
	}
	if base, err := os.UserCacheDir(); err == nil {
		candidates = append(candidates, candidate{filepath.Join(base, "SitReminder", "WebView2"), "用户缓存目录"})
	}
	if base, err := os.UserConfigDir(); err == nil {
		candidates = append(candidates, candidate{filepath.Join(base, "SitReminder", "WebView2"), "用户配置目录"})
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, candidate{filepath.Join(filepath.Dir(exe), "webview2-data"), "程序目录"})
	}
	candidates = append(candidates, candidate{filepath.Join(os.TempDir(), "SitReminder-WebView2"), "临时目录"})

	for _, c := range candidates {
		if ensureWritableDir(c.path) {
			slog.Info("WebView2 数据目录", "path", c.path)
			return c.path
		}
		slog.Warn("目录不可写，换下一个候选", "path", c.path, "reason", c.label)
	}

	slog.Warn("没有可写的 WebView2 数据目录，交给运行时自己决定")
	return ""
}

// ensureWritableDir 判断目录是否真的能写文件。
//
// 只检查权限位不够：只读挂载、受控文件夹访问、安全软件都可能让「看起来可写」
// 的目录写失败，所以这里真的写一个探针文件再删掉。
func ensureWritableDir(dir string) bool {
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

// chromiumArgs 解析调试用的额外 Chromium 参数。
//
// 例：SITREMMINDER_CHROMIUM_ARGS="--enable-logging --v=1 --log-file=D:\wv2.log"
// 注意 Wails 用的是自己的 WebView2 loader，WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS
// 这个环境变量对它无效，必须走这里。
func chromiumArgs() []string {
	raw := os.Getenv("SITREMMINDER_CHROMIUM_ARGS")
	if raw == "" {
		return nil
	}
	args := strings.Fields(raw)
	slog.Info("使用自定义 Chromium 参数", "args", args)
	return args
}

// webviewBrowserPath 允许指定另一个 WebView2 运行时目录（排障用）。
func webviewBrowserPath() string {
	return os.Getenv("SITREMMINDER_BROWSER_PATH")
}

// startupErrorMessage 把启动失败翻译成一段用户能照着做的说明。
func startupErrorMessage(err error) string {
	return fmt.Sprintf(
		"程序启动失败：%v\n\n"+
			"如果提示与 WebView2 有关，请依次检查：\n"+
			"1. 退出安全软件（如火绒、360）后重试；\n"+
			"2. 修复「Microsoft Edge WebView2 Runtime」，并删除缓存目录后重试：\n"+
			"   %%LocalAppData%%\\SitReminder\\WebView2\n"+
			"3. 在另一台机器上运行，确认不是本机环境的问题。",
		err,
	)
}
