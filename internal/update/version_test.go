package update

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// 版本号散落在三个地方，任何一个忘了改都会导致「更新明明发了却检测不到」或
// 「exe 属性里是旧版本」这类很难查的问题。这个测试把它们绑在一起：
// 只要有一处不一致，`go test ./internal/update` 就会失败，发版前一定会被看见。
//
//  1. internal/update/version.go 的 Version —— 程序运行时用的版本（比对 Gitee 标签、界面显示）
//  2. build/config.yml 的 info.version —— 打包工具链（安装包、macOS bundle）用的版本
//  3. build/windows/info.json 的 ProductVersion —— 写进 exe 文件属性的版本
func TestVersionIsConsistent(t *testing.T) {
	if _, ok := ParseSemver(Version); !ok {
		t.Fatalf("version.go 里的 Version = %q 不是合法版本号", Version)
	}

	repoRoot := filepath.Join("..", "..")

	// 2) build/config.yml
	configYML, err := os.ReadFile(filepath.Join(repoRoot, "build", "config.yml"))
	if err != nil {
		t.Fatalf("读取 build/config.yml 失败: %v", err)
	}
	if got := readYAMLVersion(string(configYML)); got != Version {
		t.Errorf("版本不一致：internal/update/version.go = %q，build/config.yml = %q", Version, got)
	}

	// 3) build/windows/info.json
	infoJSON, err := os.ReadFile(filepath.Join(repoRoot, "build", "windows", "info.json"))
	if err != nil {
		t.Fatalf("读取 build/windows/info.json 失败: %v", err)
	}
	var info struct {
		Fixed struct {
			FileVersion string `json:"file_version"`
		} `json:"fixed"`
		Info map[string]struct {
			ProductVersion string `json:"ProductVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(infoJSON, &info); err != nil {
		t.Fatalf("解析 build/windows/info.json 失败: %v", err)
	}
	if !strings.HasPrefix(info.Fixed.FileVersion, Version) {
		t.Errorf("版本不一致：version.go = %q，build/windows/info.json file_version = %q", Version, info.Fixed.FileVersion)
	}
	for lang, entry := range info.Info {
		if !strings.HasPrefix(entry.ProductVersion, Version) {
			t.Errorf("版本不一致：version.go = %q，build/windows/info.json info[%s].ProductVersion = %q", Version, lang, entry.ProductVersion)
		}
	}
}

// readYAMLVersion 从 config.yml 里取出 info 段的 version。
//
// 这里不引 YAML 依赖，只做「找到 version: 那一行」——配置文件是我们自己控制的，
// 结构稳定，没必要为一行解析拖进来一个库。
func readYAMLVersion(content string) string {
	re := regexp.MustCompile(`(?m)^\s*version:\s*["']?([0-9]+\.[0-9]+\.[0-9]+[^"'\r\n]*)["']?`)
	m := re.FindStringSubmatch(content)
	if len(m) < 2 {
		return ""
	}
	// 模板里可能还有注释掉的示例版本号（例如 "#   version: 0.0.1"），
	// 正则要求行首不是 '#'，所以不会匹配到注释行。
	return strings.TrimSpace(m[1])
}
