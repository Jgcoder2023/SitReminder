// Package update 负责 SitReminder 的「自我更新」：向 Gitee 的发行版（Releases）
// 问一句「有没有新版本」，把安装包下下来，然后交给 Wails v3 自带的 updater
// 去校验、替换正在运行的可执行文件并重启。
//
// 分工刻意划得很清楚：
//   - 本包只管「去哪儿找、找哪一个、怎么下」——也就是 updater.Provider；
//   - 校验（摘要/签名）、落盘、进程替换、重启这些容易出错的事全部交给
//     github.com/wailsapp/wails/v3/pkg/updater，不自己造轮子。
//
// 之所以不用官方的 github provider，是国内直连 GitHub 太慢：Gitee 的
// OpenAPI（https://gitee.com/api/v5）与 GitHub 的字段几乎同构，但请求地址、
// 下载域名都不同，所以这里单独实现一个 Gitee provider。
package update
