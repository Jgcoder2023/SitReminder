package update

// Version 是当前运行的程序版本，也是自更新比较的基准。
//
// 发版时**必须**把它和下面两处一起改（`go test ./internal/update` 会检查一致性）：
//
//   - build/config.yml 的 info.version（打包工具链用）
//   - build/windows/info.json 的 file_version / ProductVersion（exe 文件属性）
//
// 只改一处会出现「装了新包但程序还认为自己是旧版，于是反复提示更新」的怪现象。
// 用 var 而不是 const，是为了以后可以用
//
//	-ldflags "-X sitreminder/internal/update.Version=1.2.3"
//
// 在构建脚本里注入，避免多处手改。
var Version = "0.2.0"

// RepoOwner / RepoName 是 Gitee 上的仓库位置，对应
// https://gitee.com/gongji/SitReminder —— 发行版和安装包都放在那里。
const (
	RepoOwner = "gongji"
	RepoName  = "SitReminder"
)
