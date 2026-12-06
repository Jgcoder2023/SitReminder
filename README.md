# SitReminder · 久坐提醒

一个用 [Wails v3](https://v3.wails.io/) 写的跨平台久坐提醒小工具：按设定的工作时长倒计时，到点弹提醒，过渡时间一到就强制全屏进入休息。

| 主界面 | 到点提醒 | 休息遮罩 |
| --- | --- | --- |
| ![主界面](docs/main.png) | ![到点提醒](docs/prompt.png) | ![休息遮罩](docs/overlay.png) |

## 功能

1. **工作倒计时**：设置工作时长，点「开始专注」开始倒数，进度环实时显示还剩多少。
2. **到点提醒**：工作结束后弹窗提示「N 分钟工作时间已结束」，同时告诉你还有多久过渡时间。两个选择：
   - 「立即休息」：马上进入休息。
   - 「我知道了」：继续过渡倒计时，过渡结束**强制**进入休息（这一步没有取消按钮，也按 Esc 等于「我知道了」）。
3. **强制休息**：每块显示器铺一个全屏磨砂遮罩，显示休息倒计时和呼吸光点。
   - 可选「允许提前结束休息」：允许时遮罩底部有「提前结束休息」按钮，按 Esc 也行。
   - 休息结束后遮罩上出现「继续工作」和「继续休息 N 分钟」。
4. **继续下一轮**：点「继续工作」进入下一轮工作倒计时，轮次和已完成休息次数都会累加。

其它：

- 系统托盘：右键「主界面 / 退出程序」；左键直接唤回主界面。
- 单实例：重复启动只会把已有窗口叫回前台，不会跑出第二个计时器。
- 开机自启：设置里可开关（Windows 上管理员运行时写入登录计划任务，普通权限写入 `Run` 键）。
- 关闭窗口只是隐藏到托盘，计时不会中断；要真正退出请用托盘菜单。

> 第一次打开时如果发现托盘图标没出来，多半是**资源管理器以管理员权限运行**、而本程序是普通权限：Windows 的 UIPI 会拦下注册托盘图标的消息。程序启动 2.5 秒后会提示，可以直接点「是」以管理员权限重启；详见下面的排障章节。

## 运行与构建

```bash
# 开发（带前端热更新；如果不想自动打开，加 -n）
wails3 dev

# 打包当前平台的可执行文件
wails3 build
```

产物在 `bin/`。

### macOS：`wails3 build` 只生成裸可执行文件

在 macOS 上 `wails3 build` 只编译出 `bin/sitreminder`，**不会**生成 `.app`。裸 Mach-O 双击时 Finder 会用「终端」打开（就是那个黑框），启动台/聚焦也搜不到它——启动台只索引 `.app`。

要得到能双击、有图标、能被启动台索引的应用：

```bash
wails3 package                              # 生成 bin/sitreminder.app（内部会先 build）
cp -R bin/sitreminder.app /Applications/    # 放进「应用程序」后启动台即可搜到
```

> 如果 `.app` 打不开，先检查 `build/darwin/Info.plist` 里的 `CFBundleExecutable`：它必须等于 `Contents/MacOS/` 下的文件名（`sitreminder`）。若以 `.exe` 结尾，说明构建资源是在 Windows 上生成的（`build-assets` 在 Windows 上会自动补 `.exe`），在本机执行 `wails3 task common:update:build-assets` 重新生成即可。

### 测试模式（`RunMode = "dev"`）

`main.go` 顶部的 `RunMode` 决定设置里的数字是分钟还是秒：

```go
// 当前运行模式：dev 开发模式，pro 生产模式
const RunMode = "dev"
```

- `dev`：设置里的 45 表示 **45 秒**，界面上会出现「测试模式」小标签，改代码验证几秒钟就能跑完一整轮。
- `pro`：正常按分钟计时。日常用请改回 `pro` 再打包。

## 配置与数据

配置文件按平台放：

| 平台 | 默认位置 |
| --- | --- |
| Windows | `%AppData%\SitReminder\config.json` |
| macOS | `~/Library/Application Support/SitReminder/config.json` |
| Linux | `~/.config/SitReminder/config.json` |

如果这些目录不可写（受限账户、被安全软件拦截等），程序会自动退到**程序所在目录**下的 `sitreminder-data\config.json`，再退到系统临时目录，并在日志里打印实际位置：

```text
INFO 配置目录 path=E:\path\to\app\sitreminder-data
```

也可以用环境变量强制指定：

- `SITREMMINDER_CONFIG_DIR`：配置文件目录。
- `SITREMMINDER_DATA_DIR`：WebView2 用户数据目录（缓存、Cookie 等）。

设置保存失败不会让设置失效：开关和时长**会立即生效**，界面底部弹一条黄色提示说明「无法写入配置文件，关闭后可能丢失」。

## 图标

![图标](docs/icon.png)

设计母题很直白：**一把椅子 + 一圈计时环**——椅子是「久坐」，环是「倒计时」，环在正上方留一道缺口，代表这一圈还没走完。

- 应用图标：[`build/appicon.png`](build/appicon.png)（1024×1024，唯一母版）
- 托盘图标：[`assets/tray.png`](assets/tray.png)（64×64，深色任务栏上用绿底白椅子，浅色任务栏上也看得清）

换了 `appicon.png` 之后重新生成各平台图标，再打包：

```bash
cd build
wails3 generate icons -input appicon.png -macfilename darwin/icons.icns -windowsfilename windows/icon.ico
cd ..
wails3 package        # macOS：生成 .app；Windows 用 wails3 build
```

> `wails3 build` 会自动跑 `common:generate:icons`，但它是按时间戳判断「是否需要重建」的——直接覆盖 `appicon.png` 时如果文件时间没变，图标不会更新，手动跑一次上面的命令最稳。

> macOS 的图标只走 `build/darwin/icons.icns`。不要再用 Icon Composer 的 `.icon` 去生成 `build/darwin/Assets.car`：只要 `Info.plist` 里有 `CFBundleIconName`，系统就会优先用 `Assets.car`，它一旦不是用最新母版生成，图标就会变成旧的/灰色的模板图标（本项目踩过这个坑）。

## 代码结构

```text
main.go                     应用入口：装配 App / 窗口 / 托盘 / 单实例 / WebView2 目录兜底
timer_service.go            绑定给前端的方法 + 100ms 主循环 + 状态广播
ui.go                       窗口管理：主界面、提醒框、每屏一个休息遮罩
tray.go                     系统托盘（两项菜单）
internal/timer/             纯倒计时状态机（有单元测试，不依赖 Wails）
internal/config/            配置读写（含目录兜底与原子写）
internal/autostart/         开机自启（Windows 注册表/计划任务、macOS LaunchAgent、Linux XDG autostart）
internal/update/            自更新：Gitee Releases provider + 版本号比较 + 状态快照
update_service.go           绑定给前端的更新入口（检查/下载/重启），含超时与失败兜底
internal/platform/          平台差异：窗口材质、提示音、原生对话框、提权重启、托盘可用性检测
frontend/src/               Vue 3 界面：按 hash 分流到 #/main、#/prompt、#/overlay
```

两条贯穿全局的约定：

1. **后端是唯一真相源**。前端不自己计时，所有数字来自后端推送的 `Snapshot`，按钮只发命令。所以窗口隐藏/显示、多屏同时显示遮罩，都不会出现两边数字不一致。
2. **倒计时用绝对时刻**（`deadline = now + 时长`），不是每秒减一。系统睡眠/休眠唤醒后能正确补算，`internal/timer` 里有对应的单测（`TestSleepCatchUp`）。

## 平台差异

| 能力 | Windows | macOS | Linux |
| --- | --- | --- | --- |
| 遮罩磨砂 | Win11 22621+ 用 Acrylic；旧版退成纯深色 | 半透明需 `-tags private_mac_apis`，且上不了 Mac App Store | 没有统一模糊方案，退成半透明深色 |
| 强制休息 | 每屏一个置顶全屏窗口 | 同左（另加 `screenSaver` 窗口层级） | 同左；Wayland 下无法自行定位/置顶，建议只保证 X11 |
| 开机自启 | 管理员：登录计划任务；普通：`Run` 键 | `~/Library/LaunchAgents` | `~/.config/autostart` |

需要说明的是：这不是真锁屏。「强制休息」只是一个铺满每块屏幕、置顶、无边框的窗口，任务管理器或 `Alt+Tab` 仍然能绕开它——这是个提醒工具，不是管控工具。

Wails 不能跨平台交叉编译，macOS 版本要在 Mac 上构建。

## 自动更新

软件内置「应用内更新」，更新源是 **Gitee 的发行版（Releases）**，不是 GitHub——国内直连 Gitee 基本不用等。

### 机制

| 环节 | 由谁负责 |
| --- | --- |
| 列出可用版本、挑出最新的正式版、按平台/架构选附件 | `internal/update/gitee.go`（我们自己写的 provider） |
| 版本号比较（`v0.2.0` > `v0.1.0`，预发布 < 正式版） | `internal/update/semver.go` |
| 下载、流式 sha256 校验、解压、落盘 | Wails 的 `pkg/updater` |
| 替换正在运行的 exe 并重启 | Wails 的 helper 进程（同一个 exe 兼作 helper） |
| 进度/结果推给界面 | `internal/update/manager.go` 发 `sitreminder:update` 事件 |

几个刻意的取舍：

- **只认正式版**。发行版里勾了「预发布」的一律不参与自动更新，避免半成品被自动装给用户。
- **只查不装**。启动 25 秒后会静默查一次，有新版本只在右下角弹一条黄条，装不装由用户点。
- **优先选 `.exe`**。Windows 上 zip 也能更新，但少一层解压就少一个出错点；macOS 必须用 zip（`.app` 要打包）。
- **摘要校验**。发行版里同时上传 `sha256sums.txt`（`sha256sum` 的输出），下载后校验字节完整性；没传也不会拒绝更新，只是少一层保护。

### 发布一个新版本

1. 改版本号，两处要一致且**新版本必须更大**：
   - `internal/update/version.go` 的 `Version`
   - `build/config.yml` 里 `info.version`
2. `wails3 build`，产物在 `bin\sitreminder.exe`。
3. 算摘要并一起上传：

   ```powershell
   cd bin
   Rename-Item sitreminder.exe SitReminder.exe        # 附件名建议带平台，例如 SitReminder-windows-amd64.exe
   (Get-FileHash SitReminder.exe -Algorithm SHA256).Hash.ToLower() + "  SitReminder.exe" |
     Set-Content -Encoding ascii sha256sums.txt
   ```

4. 打开 <https://gitee.com/gongji/SitReminder/releases> → 新建发行版：
   - **标签**：`v0.2.0`（必须以 `v` 开头，且与第 1 步的版本号一致；程序按标签比版本）
   - **不要**勾「预发布」
   - 附件：`SitReminder.exe`（或 `SitReminder-windows-amd64.exe`）与 `sha256sums.txt`
5. 客户端「设置 → 软件更新 → 检查更新」即可看到。

如果仓库是私有的，需要给读权限的私人令牌：设置环境变量 `SITREMMINDER_UPDATE_TOKEN` 后启动即可（公开仓库留空）。

### 调试与验证

- `SITREMMINDER_UPDATE_API` 可以把接口前缀指到别处（镜像、本地假服务）。
- `cmd/fakerelease` 就是个本地假 Gitee，它把当前 exe 当成 `v9.9.9` 发布出去，用来端到端跑通「检查 → 下载 → 校验 → 重启」：

  ```powershell
  go run ./cmd/fakerelease -addr 127.0.0.1:18080 -file bin/sitreminder.exe
  $env:SITREMMINDER_UPDATE_API = "http://127.0.0.1:18080"
  .\bin\sitreminder.exe
  ```

- 替换成功后，旧 exe 会被改名成 `sitreminder.exe.old`，暂存目录 `wails-update-*` 会在下次启动时被清理。

### 更新失败时

| 现象 | 原因与处理 |
| --- | --- |
| 「连不上更新服务器」 | 断网/代理/防火墙拦了 Gitee；先用浏览器打开 releases 页确认能访问 |
| 「Gitee 上没有找到可用的发行版」 | 还没发布，或者只传了 `.txt`/摘要文件 |
| 「没有适合 windows/amd64 的安装包」 | 附件名里没有平台/架构关键字，或者只传了别的平台的包 |
| 「没有权限在程序所在目录写入」 | 程序装在 `Program Files` 之类只读目录；以管理员身份运行，或换个可写目录 |
| 「系统不允许自动替换」 | 进程被放进了不允许脱离的作业对象（从终端、IDE、某些启动器启动时会这样）。程序会把更新包复制成 `sitreminder-update.exe`，关掉程序后手动覆盖即可；从资源管理器双击启动则不会有这个问题 |

## 排障

### 启动时提示 WebView2 控制器创建失败（`8000FFFF`）

典型日志：

```text
[WebView2] Environment created successfully
[WebView2 Error] error creating controller with 8000ffff: Catastrophic failure
```

`8000FFFF` 是 `E_UNEXPECTED`，最常见的真实原因是 **WebView2 的用户数据目录建不出来或不可写**（程序放在只读目录、受限账户、被沙箱或安全软件拦了目录创建、磁盘满）。错误码完全看不出是权限问题。

程序现在会依次尝试这些目录，选第一个真正能写入的：

1. `SITREMMINDER_DATA_DIR`
2. `%LocalAppData%\SitReminder\WebView2`
3. `%AppData%\SitReminder\WebView2`
4. 程序所在目录的 `webview2-data`
5. `%TEMP%\SitReminder-WebView2`

启动日志里能看到最终选了哪个：

```text
INFO WebView2 数据目录 path=E:\...\webview2-data
```

如果全都不可写，可以手动指定一个可写目录再启动：

```powershell
set SITREMMINDER_DATA_DIR=D:\cache\sitreminder
.\sitreminder.exe
```

如果这之后仍然报错，问题就不在目录上，而是**进程权限或安全软件层面**：Chromium 的渲染进程/工具进程需要建立命名管道（mojo IPC），被拦时日志里会出现

```text
FATAL:mojo\public\cpp\platform\platform_channel.cc:187] Check failed: . : 拒绝访问。 (0x5)
```

这时按顺序试：① 退出安全软件或其「自启动拦截/HIPS」策略，或把本程序和 WebView2 运行时加白；② 修复/重装 WebView2 常青版运行时（[微软官方安装包](https://developer.microsoft.com/microsoft-edge/webview2/)）并删掉上面的数据目录；③ 换一台机器确认是不是本机环境问题。

调试用：

```powershell
set SITREMMINDER_CHROMIUM_ARGS=--remote-debugging-port=9222 --enable-logging --v=1 --log-file=D:\wv.log
```

`SITREMMINDER_BROWSER_PATH` 可以指定另一份 WebView2 运行时目录（必须是运行时目录结构，不是 Edge 浏览器目录）。

### 托盘图标不出现

先看日志有没有这一行：

```text
WARN initial systray add failed: ShellNotifyIcon NIM_ADD failed: <err>
```

- **有**：注册失败。最常见的原因是**资源管理器（explorer.exe）以管理员权限运行**——它处于「高」完整性级别，而本程序是「中」，Windows 的 UIPI 会拦下注册托盘图标所需的消息，而且 API 只返回 `FALSE + Access is denied`，界面上什么都不会提示。程序启动 2.5 秒后会弹窗说明，点「是」可以直接以管理员权限重启。
  - 也可以手动解决：用普通权限重启资源管理器（任务管理器 → 文件 → 运行新任务 → 输入 `explorer.exe`，**不要**勾选“以管理员权限创建此任务”），或者右键本程序选择“以管理员身份运行”。
  - 也可以在 exe 属性 → 兼容性里勾选“以管理员身份运行”，以后双击就是管理员权限。
- **没有**：图标注册成功，只是被收进了任务栏的 `^` 溢出面板。到 *设置 → 个性化 → 任务栏 → 其他系统托盘图标* 里把它设为“始终显示”。

托盘不可用时，「关闭窗口」会改成**确认后直接退出**（否则窗口一隐藏就再也找不回来了）。这时候想重新显示窗口：再双击一次 exe 即可（单实例会把已有窗口叫回前台）。

### 托盘菜单

| 菜单项 | 作用 |
| --- | --- |
| 主界面 | 显示并聚焦主窗口（被关到托盘后用它叫回来） |
| 退出程序 | 真正退出，计时一起停止 |

## License

见 [LICENSE](LICENSE)。
