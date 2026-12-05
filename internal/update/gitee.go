package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// 默认的 Gitee OpenAPI 前缀。国内直连 https://gitee.com 一般很稳，
// 需要换镜像/自建服务时用 WithAPIBase 或环境变量覆盖即可。
const defaultGiteeAPI = "https://gitee.com/api/v5"

// checksumAssetNames 是「摘要文件」的候选名。发布时把 sha256sum 输出一起传上去，
// 更新器就能校验下载到的字节是否完整；没有这个文件也能更新，只是少一层保护。
var checksumAssetNames = []string{"sha256sums.txt", "SHA256SUMS", "sha256sum.txt", "checksums.txt"}

// Gitee 实现 updater.Provider：从 Gitee 的「发行版（Releases）」里找新版本，
// 再把安装包以流的方式交给 updater 写入暂存文件。
//
// 只做这一件事是有意为之——摘要校验、落盘、替换正在运行的程序、重启，
// 全部由 Wails 的 updater 负责（见 pkg/updater）。
type Gitee struct {
	Owner string
	Repo  string

	// Token 是 Gitee 的私人令牌，只有仓库是私有的、或者匿名接口被限流时才需要。
	// 公开仓库留空即可。
	Token string

	// APIBase 允许替换接口前缀（镜像、测试用的本地服务）。
	APIBase string

	// HTTP 是请求用的客户端；为 nil 时使用一个带超时的默认客户端。
	HTTP *http.Client

	// onProgress 由 Manager 注入：下载过程中回调已写入/总字节数。
	onProgress func(written, total int64)

	mu       sync.Mutex
	lastSeen *updater.Release // 上一次 Check 返回的发行版，Download 时用来取下载地址
}

// NewGitee 构造 provider。owner/repo 为空时用 version.go 里的默认值。
func NewGitee(owner, repo, token, apiBase string) *Gitee {
	if owner == "" {
		owner = RepoOwner
	}
	if repo == "" {
		repo = RepoName
	}
	if apiBase == "" {
		apiBase = defaultGiteeAPI
	}
	return &Gitee{Owner: owner, Repo: repo, Token: token, APIBase: strings.TrimRight(apiBase, "/")}
}

// Name 会出现在更新事件与日志里。
func (g *Gitee) Name() string { return "gitee" }

// giteeRelease 是 Gitee「获取仓库 Releases 列表」返回的单个元素中我们用得到的字段。
// 字段名与 OpenAPI 一致（snake_case）。
type giteeRelease struct {
	ID         int64        `json:"id"`
	TagName    string       `json:"tag_name"`
	Name       string       `json:"name"`
	Body       string       `json:"body"`
	Prerelease bool         `json:"prerelease"`
	CreatedAt  time.Time    `json:"created_at"`
	Assets     []giteeAsset `json:"assets"`
}

type giteeAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func (g *Gitee) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (g *Gitee) apiBase() string {
	if g.APIBase == "" {
		return defaultGiteeAPI
	}
	return strings.TrimRight(g.APIBase, "/")
}

// Check 拉取发行版列表，挑出「版本号最大且比当前版本新」的那一个。
//
// 返回 (nil, nil) 表示已是最新——updater 会据此进入 up-to-date 状态；
// 返回 error 表示这次没查成（网络、鉴权、解析），updater 会尝试下一个 provider。
func (g *Gitee) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases?page=1&per_page=20",
		g.apiBase(), url.PathEscape(g.Owner), url.PathEscape(g.Repo))
	if g.Token != "" {
		endpoint += "&access_token=" + url.QueryEscape(g.Token)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "SitReminder-Updater")

	resp, err := g.client().Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("访问 Gitee 失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		// 仓库还没有任何发行版时，有的接口实现会直接 404：当作「没有更新」。
		slog.Debug("Gitee 上没有找到发行版", "repo", g.Owner+"/"+g.Repo)
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("Gitee 返回 %s：%s", resp.Status, strings.TrimSpace(string(body)))
	}

	var releases []giteeRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases); err != nil {
		return nil, fmt.Errorf("解析 Gitee 响应失败: %w", err)
	}
	slog.Debug("拿到 Gitee 发行版", "count", len(releases))

	// 预发布版（prerelease）不参与自动更新：它们的 tag 往往还没定稿。
	best := pickLatest(releases)
	if best == nil {
		return nil, nil
	}
	if !Newer(best.TagName, req.CurrentVersion) {
		return nil, nil
	}

	asset := pickAsset(best.Assets, req.Platform, req.Arch)
	if asset == nil {
		return nil, fmt.Errorf("发行版 %s 里没有适合 %s/%s 的安装包", best.TagName, req.Platform, req.Arch)
	}

	version := Clean(best.TagName)
	rel := &updater.Release{
		Version:     version,
		Name:        best.Name,
		Notes:       strings.TrimSpace(best.Body),
		PublishedAt: best.CreatedAt,
		Artifact: updater.Artifact{
			Filename: asset.Name,
			Filetype: fileExt(asset.Name),
			Size:     asset.Size,
			Platform: req.Platform,
			Arch:     req.Arch,
		},
		Metadata: map[string]any{
			"downloadURL": asset.BrowserDownloadURL,
			"releaseID":   best.ID,
		},
	}

	// 可选：发行版里如果带了 sha256 清单，就把摘要塞进 Verification，
	// 让 updater 在下载后校验字节完整性（不是签名，但对「线路传输损坏」足够）。
	if digest, err := g.fetchDigest(ctx, best.Assets, asset.Name); err != nil {
		slog.Warn("读取发行版摘要失败，本次更新不做摘要校验", "error", err)
	} else if digest != nil {
		rel.Verification = &updater.Verification{DigestAlgo: "sha256", Digest: digest}
	}

	g.mu.Lock()
	g.lastSeen = rel
	g.mu.Unlock()
	return rel, nil
}

// Download 把安装包以流的方式写入 dst，并按约 5 次/秒的频率回调进度。
//
// updater 会在写入的同时计算摘要，所以这里只需要老老实实把字节拷过去。
func (g *Gitee) Download(ctx context.Context, rel *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	raw, _ := rel.Metadata["downloadURL"].(string)
	if raw == "" {
		return errors.New("发行版里缺少下载地址")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return fmt.Errorf("构造下载请求失败: %w", err)
	}
	req.Header.Set("User-Agent", "SitReminder-Updater")
	// 不压缩：进度条要的是真实字节数，gzip 会让 Content-Length 对不上。
	req.Header.Set("Accept-Encoding", "identity")

	resp, err := g.client().Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败：HTTP %s", resp.Status)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = rel.Artifact.Size
	}

	buf := make([]byte, 64<<10)
	var written int64
	lastReport := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := dst.Write(buf[:n]); err != nil {
				return fmt.Errorf("写入安装包失败: %w", err)
			}
			written += int64(n)
			// 节流：每 200ms 或每 1% 报一次，避免把事件总线刷爆。
			if time.Since(lastReport) > 200*time.Millisecond {
				lastReport = time.Now()
				onProgress(written, total)
				if g.onProgress != nil {
					g.onProgress(written, total)
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("读取安装包失败: %w", readErr)
		}
	}
	onProgress(written, total)
	if g.onProgress != nil {
		g.onProgress(written, total)
	}
	return nil
}

// pickLatest 返回版本号最大的非预发布发行版；一个都没有时返回 nil。
func pickLatest(releases []giteeRelease) *giteeRelease {
	var best *giteeRelease
	var bestVer Semver
	for i := range releases {
		rel := &releases[i]
		if rel.Prerelease {
			continue
		}
		ver, ok := ParseSemver(rel.TagName)
		if !ok {
			continue
		}
		if best == nil || Compare(ver, bestVer) > 0 {
			best, bestVer = rel, ver
		}
	}
	return best
}

// pickAsset 从附件里挑出当前平台该下哪一个。
//
// 规则按「主程序优先」排：Windows 上优先 .exe（zip 也能被 updater 解开，
// 但多一层解压就多一个出错点），macOS 优先 .zip（.app 必须打包），
// Linux 优先 .tar.gz/.zip，最后才退回到「任意可执行文件」。
// 摘要文件、日志、签名文件永远不选。
func pickAsset(assets []giteeAsset, platform, arch string) *giteeAsset {
	type scored struct {
		asset *giteeAsset
		score int
	}
	var best *scored
	for i := range assets {
		a := &assets[i]
		name := strings.ToLower(a.Name)
		if a.BrowserDownloadURL == "" {
			continue
		}
		if isChecksumName(name) || strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ".sha256") {
			continue
		}

		score := 0
		switch platform {
		case "windows":
			switch {
			case strings.HasSuffix(name, ".exe"):
				score += 100
			case strings.HasSuffix(name, ".zip"):
				score += 40
			default:
				continue
			}
		case "darwin":
			switch {
			case strings.HasSuffix(name, ".zip"):
				score += 100
			case strings.HasSuffix(name, ".dmg"):
				score += 20 // updater 没法直接替换 .dmg 里的 .app，只能兜底
			default:
				continue
			}
		default: // linux 及其它
			switch {
			case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
				score += 100
			case strings.HasSuffix(name, ".zip"):
				score += 80
			case strings.HasSuffix(name, ".exe"), strings.HasSuffix(name, ".dmg"):
				continue
			default:
				score += 10 // 无扩展名的裸二进制
			}
		}

		// 名称里带平台/架构关键字的再加分，避免多平台产物选错。
		// 平台不只认 GOOS 的名字：发布时大家更常写 macos / win / linux。
		for _, alias := range platformAliases(platform) {
			if strings.Contains(name, alias) {
				score += 15
				break
			}
		}
		if arch != "" {
			for _, alias := range archAliases(arch) {
				if strings.Contains(name, alias) {
					score += 20
					break
				}
			}
		}
		// 明确写着别的架构/别的系统的，降权。
		if strings.Contains(name, "arm64") && !strings.Contains(name, arch) && arch != "arm64" {
			score -= 30
		}
		if len(assets) > 1 && a.Size == 0 {
			score -= 5 // 大小为 0 的多半是占位文件
		}

		if best == nil || score > best.score {
			best = &scored{asset: a, score: score}
		}
	}
	if best == nil || best.score <= 0 {
		return nil
	}
	return best.asset
}

// platformAliases 返回附件名里可能出现的平台写法。
// 发布时文件名很少写成 "darwin"，更常见的是 macos / win / linux。
func platformAliases(platform string) []string {
	switch platform {
	case "windows":
		return []string{"windows", "win64", "win32", "win"}
	case "darwin":
		return []string{"darwin", "macos", "mac", "osx"}
	case "linux":
		return []string{"linux", "ubuntu"}
	default:
		return []string{platform}
	}
}

func archAliases(arch string) []string {
	switch arch {
	case "amd64":
		return []string{"amd64", "x86_64", "x64", "win64"}
	case "arm64":
		return []string{"arm64", "aarch64"}
	case "386":
		return []string{"386", "x86", "win32", "i386"}
	default:
		return []string{arch}
	}
}

func isChecksumName(name string) bool {
	for _, candidate := range checksumAssetNames {
		if strings.EqualFold(name, strings.ToLower(candidate)) {
			return true
		}
	}
	return false
}

// fetchDigest 下载摘要清单并取出 fileName 对应的 sha256。
// 没有清单、清单里没有这个文件、或者格式不认识，都返回 (nil, nil)。
func (g *Gitee) fetchDigest(ctx context.Context, assets []giteeAsset, fileName string) ([]byte, error) {
	var sums *giteeAsset
	for i := range assets {
		if isChecksumName(strings.ToLower(assets[i].Name)) {
			sums = &assets[i]
			break
		}
	}
	if sums == nil {
		return nil, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sums.BrowserDownloadURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "SitReminder-Updater")
	resp, err := g.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载摘要清单失败：HTTP %s", resp.Status)
	}

	base := strings.ToLower(fileName)
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// 兼容 "abc123  file.exe" 与 "abc123 *file.exe" 两种写法。
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		digestHex := fields[0]
		listed := strings.TrimPrefix(strings.TrimPrefix(fields[len(fields)-1], "*"), "./")
		if !strings.EqualFold(listed, base) {
			continue
		}
		digest, err := hex.DecodeString(digestHex)
		if err != nil || len(digest) != sha256.Size {
			return nil, fmt.Errorf("摘要格式不正确: %q", line)
		}
		return digest, nil
	}
	return nil, nil
}

// fileExt 返回用于展示/判断的文件类型（"exe"、"zip"、"tar.gz"），
// updater 不解压 .exe，但会用它来决定是否当作压缩包处理。
func fileExt(name string) string {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".tar.gz") {
		return "tar.gz"
	}
	if i := strings.LastIndexByte(lower, '.'); i >= 0 {
		return lower[i+1:]
	}
	return ""
}

// defaultPlatform 只是让测试和默认值读起来清楚一点。
func defaultPlatform() string { return runtime.GOOS }
