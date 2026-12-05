//go:build !windows && !darwin && !linux

package platform

// playAlert 在没有提示音实现的平台上什么都不做。
//
// 这个文件存在的意义只是让 platform 包在任意平台都能编译通过；
// 真要支持新平台时，复制一份 alert_linux.go 改成那种平台的播放方式即可。
func PlayAlert() {}
