//go:build linux

package platform

import "os/exec"

// playAlert 播放 Linux 桌面环境的提示音。
//
// 同一个声音在两套体系里各有一个播放器，按顺序试：
//   - PulseAudio / PipeWire：paplay 播放 freedesktop 的 complete.oga；
//   - libcanberra：canberra-gtk-play -i complete。
//
// 都没有（比如极简 WM）就静默放弃。
func PlayAlert() {
	if err := exec.Command("paplay", "/usr/share/sounds/freedesktop/stereo/complete.oga").Start(); err == nil {
		return
	}
	_ = exec.Command("canberra-gtk-play", "-i", "complete").Start()
}
