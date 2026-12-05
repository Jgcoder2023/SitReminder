package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"sitreminder/internal/update"
)

// 自更新服务的几个时间预算。
// 检查要快（用户在设置页点一下就得有反应），下载可以慢（国内网络抖动很正常），
// 但都必须有上限，否则一个卡死的连接会让「检查更新」按钮永远转圈。
const (
	updateCheckTimeout    = 20 * time.Second
	updateDownloadTimeout = 30 * time.Minute
	// 启动后静默检查的延迟：等界面渲染完、用户第一眼看到的是计时器而不是“正在检查更新”。
	updateStartupCheckDelay = 25 * time.Second
)

// UpdateService 是「自更新」对前端暴露的唯一入口。
//
// 它自己不实现任何更新逻辑——真正的 provider（Gitee）、下载、校验、替换、
// 重启都在 internal/update 和 Wails 的 updater 里；这里只做三件事：
// 加超时、把结果转成前端能渲染的快照、以及把“发现新版本”提示出来。
type UpdateService struct {
	app *application.App
	ui  *ui
	mgr *update.Manager
}

func newUpdateService(mgr *update.Manager) *UpdateService {
	return &UpdateService{mgr: mgr}
}

func (s *UpdateService) attach(app *application.App, u *ui) {
	s.app = app
	s.ui = u
}

// GetUpdateInfo 返回当前快照。前端打开设置页时先调它，避免页面上先空一下。
func (s *UpdateService) GetUpdateInfo() update.Info {
	return s.mgr.Info()
}

// CheckUpdate 手动检查一次（设置页的「检查更新」按钮）。
func (s *UpdateService) CheckUpdate() (update.Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
	defer cancel()

	info, err := s.mgr.Check(ctx)
	if err != nil {
		slog.Warn("检查更新失败", "error", err)
	}
	return info, nil // 错误已经写进 info.Error，前端统一按 info 渲染
}

// DownloadUpdate 下载并准备新版本；进度通过 sitreminder:update 事件推送。
func (s *UpdateService) DownloadUpdate() (update.Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), updateDownloadTimeout)
	defer cancel()

	info, err := s.mgr.Download(ctx)
	if err != nil {
		slog.Warn("下载更新失败", "error", err)
	}
	return info, nil
}

// RestartToUpdate 关掉自己，由 helper 进程完成 exe 替换并重新启动。
// 成功的话这个调用不会返回（进程退出）；返回 error 说明连 helper 都没起来。
//
// helper 起不来的情况是真实存在的：Windows 上如果本进程被放进一个不允许
// “脱离作业对象”的 Job（某些终端、IDE、启动器会这么做），系统会直接拒绝。
// 这时候我们退一步：把已下载校验过的安装包拷到 exe 旁边，让用户手动覆盖，
// 总比“下载了一整包却什么也没发生”要好。
func (s *UpdateService) RestartToUpdate() error {
	if s.ui != nil {
		s.ui.hideAll() // 先把遮罩/提醒框收掉，避免 helper 替换时窗口还挂在屏幕上
	}
	slog.Info("准备重启并安装更新")

	err := s.mgr.Restart(context.Background())
	if err == nil {
		return nil
	}
	slog.Warn("启动替换进程失败", "error", err)

	if fallback, copyErr := s.stageFallbackCopy(); copyErr == nil && fallback != "" {
		msg := fmt.Sprintf("系统不允许自动替换（%v）。更新包已放到：%s —— 关闭本程序后用它覆盖同目录的 exe 即可完成更新", err, fallback)
		s.mgr.Fail(msg)
		return fmt.Errorf("%s", msg)
	}
	if isJobRestriction(err) {
		msg := "当前进程运行在受限的作业对象里（常见于从终端、IDE 或某些启动器启动），系统不允许它拉起替换进程。请退出后从资源管理器重新打开本程序，再试一次"
		s.mgr.Fail(msg)
		return fmt.Errorf("%s", msg)
	}
	s.mgr.Fail(err.Error())
	return err
}

// stageFallbackCopy 把暂存目录里的安装包复制到 exe 旁边，返回可执行文件路径。
// 复制而不是直接改名，是为了不动下载目录里的原件，便于用户重试。
func (s *UpdateService) stageFallbackCopy() (string, error) {
	staged, ok := s.mgr.StagedFile()
	if !ok {
		return "", fmt.Errorf("没有可用的暂存文件")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dst := filepath.Join(filepath.Dir(exe), "sitreminder-update.exe")
	if err := copyFile(staged, dst); err != nil {
		return "", err
	}
	slog.Info("已把更新包复制到程序旁边，等待用户手动覆盖", "path", dst)
	return dst, nil
}

// copyFile 逐块复制，避免一次性把几十 MB 读进内存。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

// isJobRestriction 判断失败原因是不是“作业对象不允许脱离”。
func isJobRestriction(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "break away") || strings.Contains(msg, "job")
}

// runStartupCheck 在启动一段时间后静默查一次，有新版本就弹一条黄色提示。
// 只查不装：安装是用户的事，静默替换程序会让用户莫名其妙。
func (s *UpdateService) runStartupCheck() {
	// 先清掉历史上没装成功留下的暂存目录：它们就躺在 exe 旁边，
	// 一次失败可能留下几十 MB，堆几次用户就会发现目录越来越胖。
	cleanStaleStaging()

	time.Sleep(updateStartupCheckDelay)

	ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
	defer cancel()

	info, err := s.mgr.Check(ctx)
	if err != nil {
		// 启动检查失败不打扰用户（常见于断网/公司代理），设置页里手动检查才提示。
		slog.Debug("启动时检查更新失败", "error", err)
		return
	}
	if info.State != update.StateAvailable {
		return
	}

	msg := fmt.Sprintf("发现新版本 %s：打开「设置 → 软件更新」即可升级", info.LatestVersion)
	slog.Info("发现新版本", "latest", info.LatestVersion, "current", update.Version)
	if s.app != nil {
		// EventNotice 定义在 timer_service.go，前端已经订阅了它，复用它就能直接弹黄条。
		s.app.Event.Emit(EventNotice, msg)
	}
}

// cleanStaleStaging 删除 exe 旁边遗留的 wails-update-* 目录。
//
// Wails 的 updater 每次下载都会新建一个这样的目录；如果安装阶段失败
// （例如被作业对象拦住、权限不足、用户点了取消），目录不会被回收。
// 这里只删「超过 10 分钟没动过」的，避免误删另一个实例正在用的暂存目录。
func cleanStaleStaging() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-10 * time.Minute)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "wails-update-") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		target := filepath.Join(dir, entry.Name())
		if err := os.RemoveAll(target); err != nil {
			slog.Debug("清理旧的更新暂存目录失败", "path", target, "error", err)
			continue
		}
		slog.Info("已清理旧的更新暂存目录", "path", target)
	}
}
