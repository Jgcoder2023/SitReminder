package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// newFakeGitee 起一个假 Gitee，返回 provider 与「关闭」句柄。
// fetch 收到路径（如 "/repos/gongji/SitReminder/releases"）后决定返回什么。
func newFakeGitee(t *testing.T, fetch func(w http.ResponseWriter, r *http.Request)) *Gitee {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(fetch))
	t.Cleanup(srv.Close)
	return NewGitee("gongji", "SitReminder", "", srv.URL)
}

func TestCheckFindsNewerRelease(t *testing.T) {
	exeData := []byte("fake-exe-payload")
	sum := sha256.Sum256(exeData)
	sums := fmt.Sprintf("%s  SitReminder.exe\n", hex.EncodeToString(sum[:]))

	g := newFakeGitee(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/gongji/SitReminder/releases":
			if r.URL.Query().Get("per_page") != "20" {
				t.Errorf("期望带上 per_page=20，实际 %q", r.URL.RawQuery)
			}
			fmt.Fprint(w, `[
              {"id": 1, "tag_name": "v0.1.0", "name": "旧版", "body": "old", "prerelease": false,
               "assets": [{"name": "SitReminder.exe", "size": 16, "browser_download_url": "`+r.Host+`/dl/SitReminder.exe"}]},
              {"id": 2, "tag_name": "v0.2.0", "name": "新版", "body": "修了几个问题", "prerelease": false,
               "assets": [{"name": "sha256sums.txt", "size": 80, "browser_download_url": "http://`+r.Host+`/dl/sums"},
                          {"name": "SitReminder.exe", "size": 16, "browser_download_url": "http://`+r.Host+`/dl/SitReminder.exe"}]}
            ]`)
		case "/dl/sums":
			fmt.Fprint(w, sums)
		default:
			http.NotFound(w, r)
		}
	})

	rel, err := g.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.1.0", Platform: "windows", Arch: "amd64"})
	if err != nil {
		t.Fatalf("Check 出错: %v", err)
	}
	if rel == nil {
		t.Fatal("应当发现 v0.2.0，却返回了 nil")
	}
	if rel.Version != "0.2.0" {
		t.Errorf("版本应为 0.2.0，实际 %q", rel.Version)
	}
	if rel.Artifact.Filename != "SitReminder.exe" {
		t.Errorf("应选 exe 而不是摘要文件，实际 %q", rel.Artifact.Filename)
	}
	if rel.Artifact.Filetype != "exe" {
		t.Errorf("文件类型应为 exe，实际 %q", rel.Artifact.Filetype)
	}
	if rel.Notes != "修了几个问题" {
		t.Errorf("发行说明没带上，实际 %q", rel.Notes)
	}
	if rel.Verification == nil {
		t.Fatal("应当从 sha256sums.txt 里读到摘要")
	}
	if rel.Verification.DigestAlgo != "sha256" {
		t.Errorf("摘要算法应为 sha256，实际 %q", rel.Verification.DigestAlgo)
	}
	if !bytes.Equal(rel.Verification.Digest, sum[:]) {
		t.Errorf("摘要不匹配：%x vs %x", rel.Verification.Digest, sum[:])
	}
}

func TestCheckNoUpdateWhenCurrentIsNewest(t *testing.T) {
	g := newFakeGitee(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":1,"tag_name":"v0.1.0","prerelease":false,
          "assets":[{"name":"SitReminder.exe","size":1,"browser_download_url":"http://x/y.exe"}]}]`)
	})
	rel, err := g.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.1.0", Platform: "windows", Arch: "amd64"})
	if err != nil {
		t.Fatalf("Check 出错: %v", err)
	}
	if rel != nil {
		t.Errorf("同版本不应返回更新，实际 %+v", rel)
	}
}

func TestCheckSkipsPrerelease(t *testing.T) {
	g := newFakeGitee(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[
          {"id":1,"tag_name":"v0.1.0","prerelease":false,"assets":[{"name":"SitReminder.exe","size":1,"browser_download_url":"http://x/1.exe"}]},
          {"id":2,"tag_name":"v0.3.0-beta.1","prerelease":true,"assets":[{"name":"SitReminder.exe","size":1,"browser_download_url":"http://x/2.exe"}]}
        ]`)
	})
	rel, err := g.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.1.0", Platform: "windows", Arch: "amd64"})
	if err != nil {
		t.Fatalf("Check 出错: %v", err)
	}
	if rel != nil {
		t.Errorf("预发布版不该被自动更新选中，实际 %+v", rel)
	}
}

func TestCheckEmptyInventory(t *testing.T) {
	// Gitee 上一个发行版都没有时返回空数组，应当被当作「已是最新」。
	g := newFakeGitee(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	rel, err := g.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.1.0", Platform: "windows", Arch: "amd64"})
	if err != nil || rel != nil {
		t.Fatalf("空仓库应返回 (nil,nil)，实际 rel=%v err=%v", rel, err)
	}
}

func TestCheckMissingAssetForPlatform(t *testing.T) {
	g := newFakeGitee(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":9,"tag_name":"v9.9.9","prerelease":false,
          "assets":[{"name":"SitReminder.dmg","size":1,"browser_download_url":"http://x/a.dmg"}]}]`)
	})
	if _, err := g.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.1.0", Platform: "windows", Arch: "amd64"}); err == nil {
		t.Fatal("Windows 上只给了 dmg，应当报错提示没有可用安装包")
	}
}

func TestDownloadStreamsAndReportsProgress(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789"), 5000) // 50KB
	var seenTotal int64

	g := newFakeGitee(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		w.Write(payload)
	})

	rel := &updater.Release{Metadata: map[string]any{"downloadURL": g.APIBase + "/dl/x.exe"}}
	var buf bytes.Buffer
	err := g.Download(context.Background(), rel, &buf, func(written, total int64) { seenTotal = total })
	if err != nil {
		t.Fatalf("Download 出错: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), payload) {
		t.Fatalf("下载内容不一致：%d vs %d 字节", buf.Len(), len(payload))
	}
	if seenTotal != int64(len(payload)) {
		t.Errorf("总大小应为 %d，实际 %d", len(payload), seenTotal)
	}
}

func TestDownloadStopsOnCancel(t *testing.T) {
	g := newFakeGitee(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		w.WriteHeader(http.StatusOK)
		// 慢速滴一点数据，让取消有机会生效。
		chunk := bytes.Repeat([]byte("x"), 1024)
		for i := 0; i < 1000; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rel := &updater.Release{Metadata: map[string]any{"downloadURL": g.APIBase + "/dl/x.exe"}}
	if err := g.Download(ctx, rel, io.Discard, func(int64, int64) {}); err == nil {
		t.Fatal("ctx 已取消时应当返回错误")
	}
}

func TestPickAssetChoosesByPlatform(t *testing.T) {
	assets := []giteeAsset{
		{Name: "sha256sums.txt", BrowserDownloadURL: "http://x/sums"},
		{Name: "SitReminder.exe", BrowserDownloadURL: "http://x/win.exe", Size: 10},
		{Name: "SitReminder.zip", BrowserDownloadURL: "http://x/win.zip", Size: 10},
		{Name: "SitReminder-macos.zip", BrowserDownloadURL: "http://x/mac.zip", Size: 10},
		{Name: "SitReminder-linux.tar.gz", BrowserDownloadURL: "http://x/linux.tgz", Size: 10},
		{Name: "SitReminder-arm64.exe", BrowserDownloadURL: "http://x/arm.exe", Size: 10},
	}

	if got := pickAsset(assets, "windows", "amd64"); got == nil || got.Name != "SitReminder.exe" {
		t.Errorf("windows/amd64 应选 SitReminder.exe，实际 %+v", got)
	}
	if got := pickAsset(assets, "windows", "arm64"); got == nil || got.Name != "SitReminder-arm64.exe" {
		t.Errorf("windows/arm64 应优先选 arm64 的 exe，实际 %+v", got)
	}
	if got := pickAsset(assets, "darwin", "arm64"); got == nil || got.Name != "SitReminder-macos.zip" {
		t.Errorf("darwin 应选 zip，实际 %+v", got)
	}
	if got := pickAsset(assets, "linux", "amd64"); got == nil || got.Name != "SitReminder-linux.tar.gz" {
		t.Errorf("linux 应选 tar.gz，实际 %+v", got)
	}
	if got := pickAsset([]giteeAsset{{Name: "sha256sums.txt", BrowserDownloadURL: "http://x/s"}}, "windows", "amd64"); got != nil {
		t.Errorf("只有摘要文件时不应选出安装包，实际 %+v", got)
	}
}
