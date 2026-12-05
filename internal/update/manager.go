package update

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

// EventUpdate 是发给前端的「更新状态变了」事件名。
// 前端只需要盯这一个事件，不用去认 Wails updater 自己那一串事件名。
const EventUpdate = "sitreminder:update"

// State 是自更新流程所处的阶段，前端据此决定显示哪个按钮。
type State string

const (
	StateIdle        State = "idle"        // 还没检查过
	StateChecking    State = "checking"    // 正在问 Gitee
	StateUpToDate    State = "up-to-date"  // 已是最新
	StateAvailable   State = "available"   // 有新版本，等用户点「下载并安装」
	StateDownloading State = "downloading" // 正在下载
	StateReady       State = "ready"       // 下载校验完毕，等重启
	StateError       State = "error"       // 出错，看看 Error 字段
)

// Info 是「更新」这一块的完整快照，前端拿它渲染设置页里的那一节。
type Info struct {
	CurrentVersion string    `json:"currentVersion"`
	LatestVersion  string    `json:"latestVersion"`
	Notes          string    `json:"notes"`
	PublishedAt    time.Time `json:"publishedAt"`
	AssetName      string    `json:"assetName"`
	Size           int64     `json:"size"`
	Downloaded     int64     `json:"downloaded"`
	Percent        int       `json:"percent"`
	State          State     `json:"state"`
	Error          string    `json:"error"`
	CheckedAt      time.Time `json:"checkedAt"`
}

// Manager 把 Wails 的 updater 包成一个「有状态、可查询」的对象，
// 并负责把状态变化推给前端。
//
// 为什么还要包一层：updater 的状态机是给「自带更新窗口」用的，它只有
// Check/DownloadAndInstall/Restart 三个动作和一堆事件；而我们的界面在设置页里，
// 需要一个能随时读取的快照（Info），以及一个可以绑给 JS 的稳定入口。
type Manager struct {
	mu  sync.RWMutex
	app *application.App
	up  *updater.Updater
	// prov 保留引用是为了接它的下载进度回调（进度只在 provider 里拿得到）。
	prov *Gitee

	info     Info
	lastEmit time.Time
}

// NewManager 构造管理器；provider 里会注入进度回调。
func NewManager(prov *Gitee) *Manager {
	m := &Manager{prov: prov}
	m.info = Info{CurrentVersion: Version, State: StateIdle}
	if prov != nil {
		prov.onProgress = m.onProgress
	}
	return m
}

// Attach 在 application.New 之后调用：初始化 Wails updater 并接管事件。
//
// Window 用 updater.WindowNone：我们不要它那个内置更新窗口，
// 界面由设置页自己做（风格统一，也少一个要维护的窗口）。
func (m *Manager) Attach(app *application.App) error {
	if app == nil {
		return fmt.Errorf("应用实例为空")
	}
	m.app = app

	cfg := updater.Config{
		CurrentVersion: Version,
		Providers:      []updater.Provider{m.prov},
		Window:         updater.WindowNone,
	}
	if err := app.Updater.Init(cfg); err != nil {
		return fmt.Errorf("初始化更新器失败: %w", err)
	}
	m.up = app.Updater

	// 下面几个事件用来兜底同步状态：即使某条路径没走到我们的代码，
	// 也能从 updater 自己的事件里把「出错/已就绪」捡回来。
	app.Event.On(updater.EventError, func(e *application.CustomEvent) {
		// Wails 在 EventError 里发的是 updater.ErrorInfo 结构体（不是 JSON 字符串），
		// 所以这里用类型断言而不是反序列化；拿不到结构体时退回 e.Data 的字符串形式。
		var info updater.ErrorInfo
		switch v := e.Data.(type) {
		case updater.ErrorInfo:
			info = v
		case *updater.ErrorInfo:
			if v != nil {
				info = *v
			}
		default:
			info = updater.ErrorInfo{Message: fmt.Sprint(e.Data)}
		}
		slog.Warn("更新出错", "stage", info.Stage, "message", info.Message)
		m.update(func(i *Info) {
			i.State = StateError
			i.Error = friendlyError(info)
		})
	})
	app.Event.On(updater.EventUpdateReady, func(*application.CustomEvent) {
		m.update(func(i *Info) {
			i.State = StateReady
			i.Percent = 100
			i.Error = ""
		})
	})

	return nil
}

// Info 返回当前快照（值拷贝，前端/调用方改了也不会影响内部状态）。
func (m *Manager) Info() Info {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.info
}

// Check 问一次 Gitee 有没有新版本。返回最新快照。
func (m *Manager) Check(ctx context.Context) (Info, error) {
	if m.up == nil {
		return m.Info(), fmt.Errorf("更新器尚未初始化")
	}
	m.update(func(i *Info) {
		i.State = StateChecking
		i.Error = ""
	})

	rel, err := m.up.Check(ctx)
	if err != nil {
		m.update(func(i *Info) {
			i.State = StateError
			i.Error = friendlyError(updater.ErrorInfo{Stage: updater.StageCheck, Message: err.Error()})
			i.CheckedAt = time.Now()
		})
		return m.Info(), err
	}

	m.update(func(i *Info) {
		i.CheckedAt = time.Now()
		i.Error = ""
		if rel == nil {
			i.State = StateUpToDate
			return
		}
		i.State = StateAvailable
		i.LatestVersion = rel.Version
		i.Notes = rel.Notes
		i.PublishedAt = rel.PublishedAt
		i.AssetName = rel.Artifact.Filename
		i.Size = rel.Artifact.Size
		i.Downloaded = 0
		i.Percent = 0
	})
	return m.Info(), nil
}

// Download 下载并「安装」——这里的安装只是把新文件放到目标旁边，
// 真正把正在运行的 exe 换掉发生在 Restart 之后的 helper 进程里。
func (m *Manager) Download(ctx context.Context) (Info, error) {
	if m.up == nil {
		return m.Info(), fmt.Errorf("更新器尚未初始化")
	}
	m.update(func(i *Info) {
		i.State = StateDownloading
		i.Error = ""
		i.Downloaded = 0
		i.Percent = 0
	})

	if err := m.up.DownloadAndInstall(ctx); err != nil {
		m.update(func(i *Info) {
			i.State = StateError
			i.Error = friendlyError(updater.ErrorInfo{Stage: updater.StageDownload, Message: err.Error()})
		})
		return m.Info(), err
	}
	m.update(func(i *Info) {
		i.State = StateReady
		i.Percent = 100
	})
	return m.Info(), nil
}

// Restart 把已经下载好的文件交给 helper：本进程退出 → helper 替换 exe → 重新启动。
// 这个调用正常不会返回（进程会退出），返回 error 只可能是启动 helper 失败。
func (m *Manager) Restart(ctx context.Context) error {
	if m.up == nil {
		return fmt.Errorf("更新器尚未初始化")
	}
	return m.up.Restart(ctx)
}

// Fail 把「流程之外」的失败写进快照，让界面能显示出来。
//
// 典型场景：下载和校验都成功了，但可执行文件在启动替换进程时被系统拒绝。
// 这时候 updater 自己没有报错（它认为流程还在 ready），错误只有我们这一层知道。
func (m *Manager) Fail(message string) {
	m.update(func(i *Info) {
		i.State = StateError
		i.Error = message
	})
}

// StagedFile 返回已经下载并校验过的那个文件的路径（还没装上去）。
//
// 正常流程用不到它；只有在「替换进程起不来」时，我们的兜底逻辑才会把
// 这个文件拷到 exe 旁边，让用户手动覆盖。返回 ok=false 表示当前没有暂存文件。
func (m *Manager) StagedFile() (string, bool) {
	if m.up == nil {
		return "", false
	}
	path := m.up.DownloadedPath()
	if path == "" {
		return "", false
	}
	return path, true
}

// onProgress 由 provider 在下载线程里回调。
func (m *Manager) onProgress(written, total int64) {
	m.update(func(i *Info) {
		i.State = StateDownloading
		i.Downloaded = written
		if total > 0 {
			i.Size = total
			p := int(written * 100 / total)
			if p > 99 && written < total {
				p = 99 // 没写完之前不显示 100%，避免「100% 卡住」的错觉
			}
			if p < 0 {
				p = 0
			}
			i.Percent = p
		}
	})
}

// update 在锁内改快照，然后按节流把新快照推给前端。
func (m *Manager) update(fn func(*Info)) {
	m.mu.Lock()
	fn(&m.info)
	snapshot := m.info
	m.mu.Unlock()

	// 下载进度可能每秒来几十次，节流到 ~10 次/秒；
	// 状态变化（available/ready/error）不节流，保证即时反馈。
	now := time.Now()
	if snapshot.State == StateDownloading && now.Sub(m.lastEmit) < 100*time.Millisecond {
		return
	}
	m.lastEmit = now
	m.emit(snapshot)
}

func (m *Manager) emit(info Info) {
	if m.app == nil {
		return
	}
	m.app.Event.Emit(EventUpdate, info)
}

// friendlyError 把底层错误翻译成用户能看懂、且知道下一步做什么的话。
// 原样抛出 "Get https://...: dial tcp ..." 对普通用户没有任何帮助。
func friendlyError(e updater.ErrorInfo) string {
	msg := e.Message
	lower := strings.ToLower(msg)

	switch {
	case strings.Contains(lower, "no such host"), strings.Contains(lower, "dial tcp"),
		strings.Contains(lower, "timeout"), strings.Contains(lower, "connection refused"):
		return "连不上更新服务器，检查一下网络后再试（Gitee 在国内一般很快，可能是防火墙拦了）"
	case strings.Contains(lower, "401"), strings.Contains(lower, "403"), strings.Contains(lower, "token"):
		return "更新服务器拒绝了请求：仓库可能是私有的，需要配置 Gitee 访问令牌"
	case strings.Contains(lower, "staging dir"), strings.Contains(lower, "access is denied"):
		return "没有权限在程序所在目录写入更新文件：试试以管理员身份运行，或把程序放到可写的目录"
	case strings.Contains(lower, "status"), strings.Contains(lower, "404"):
		return "Gitee 上没有找到可用的发行版，可能还没发布安装包"
	}

	switch e.Stage {
	case updater.StageCheck:
		return "检查更新失败：" + msg
	case updater.StageDownload:
		return "下载更新包失败：" + msg
	case updater.StageVerify:
		return "更新包校验失败（文件可能损坏），请重试：" + msg
	case updater.StageInstall:
		return "安装更新失败：" + msg
	default:
		return "更新失败：" + msg
	}
}
