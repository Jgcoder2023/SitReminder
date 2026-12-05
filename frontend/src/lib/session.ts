// 前端与后端之间的唯一一层胶水：
//  - 维护一份全局的 Snapshot（后端推什么就存什么，不做本地计时）；
//  - 把按钮点击转成对 TimerService 的调用；
//  - 管理「黄条提示」。
//
// 三个窗口是三个独立的 WebView，各自持有一份 state，但都从同一个后端事件流
// 更新，所以看到的数字永远一致。
import { reactive } from "vue"
import { Events } from "@wailsio/runtime"

import type { SettingsDTO, Snapshot } from "../../bindings/sitreminder/models"
import type { Info as UpdateInfo } from "../../bindings/sitreminder/internal/update/models"
import { State as UpdateState } from "../../bindings/sitreminder/internal/update/models"
import {
  Acknowledge,
  ContinueWork,
  ExtendRest,
  FinishRest,
  GetSettings,
  GetState,
  HideToTray,
  QuitApp,
  RestNow,
  SaveSettings,
  Start,
  Stop,
} from "../../bindings/sitreminder/timerservice"
import {
  CheckUpdate,
  DownloadUpdate,
  GetUpdateInfo,
  RestartToUpdate,
} from "../../bindings/sitreminder/updateservice"

/** 后端广播状态变化时用的事件名，与 timer_service.go 里的 EventSnapshot 一致。 */
const EVENT_SNAPSHOT = "sitreminder:snapshot"
/** 后端发临时提示（黄条）用的事件名。 */
const EVENT_NOTICE = "sitreminder:notice"
/** 后端广播自更新状态用的事件名，与 internal/update/manager.go 的 EventUpdate 一致。 */
const EVENT_UPDATE = "sitreminder:update"

/** 初始状态：字段与 Go 里的 Snapshot 一一对应。 */
const initialState = (): Snapshot => ({
  phase: "idle",
  remaining: 0,
  total: 0,
  workSeconds: 45 * 60,
  restSeconds: 5 * 60,
  transitionSeconds: 5 * 60,
  round: 1,
  restCount: 0,
  running: false,
  soundEnabled: true,
  emergencyEscape: true,
  devMode: false,
  trayAvailable: true,
  launchAtLogin: false,
  autostartMechanism: "",
  elevated: false,
})

/** 全局状态。视图直接读它，不需要再自己存一份。 */
export const state = reactive<Snapshot>(initialState())

/** 临时提示（例如「设置已生效，但无法保存到配置文件」）。 */
export const notice = reactive<{ text: string; at: number }>({ text: "", at: 0 })

/**
 * 自更新的状态快照。
 *
 * 它和计时的 state 分开：更新是低频、独立的一件事，混进 Snapshot 会让
 * 后端每 100ms 的状态去重逻辑白白多比较十来个字段。
 */
export const updateInfo = reactive<UpdateInfo>({
  currentVersion: "",
  latestVersion: "",
  notes: "",
  publishedAt: "",
  assetName: "",
  size: 0,
  downloaded: 0,
  percent: 0,
  state: UpdateState.StateIdle,
  error: "",
  checkedAt: "",
})

/** 有新版本可装时为 true，界面用它给「设置」齿轮加小红点。 */
export function hasUpdate(): boolean {
  return (
    updateInfo.state === UpdateState.StateAvailable ||
    updateInfo.state === UpdateState.StateDownloading ||
    updateInfo.state === UpdateState.StateReady
  )
}

let started = false

/**
 * 建立与后端的连接。
 *
 * 幂等：多个组件都调也只会注册一次监听。
 */
export async function connect(): Promise<void> {
  if (started) return
  started = true

  // 后端每 100ms 推进一次，但只在状态真的变化时才广播，所以这里不会被刷屏。
  Events.On(EVENT_SNAPSHOT, (event: { data: Snapshot }) => {
    Object.assign(state, event.data)
  })

  Events.On(EVENT_NOTICE, (event: { data: string }) => {
    notice.text = String(event.data ?? "")
    notice.at = Date.now()
  })

  // 自更新：后端每推一次完整快照，前端整块覆盖即可（字段少、变化低频）。
  Events.On(EVENT_UPDATE, (event: { data: UpdateInfo }) => {
    if (event.data) Object.assign(updateInfo, event.data)
  })

  // 先拉一次当前状态，避免首帧空白。
  try {
    const snapshot = await GetState()
    Object.assign(state, snapshot)
  } catch (err) {
    console.error("读取初始状态失败", err)
  }

  try {
    Object.assign(updateInfo, await GetUpdateInfo())
  } catch (err) {
    console.error("读取更新状态失败", err)
  }
}

/** 关闭黄条。 */
export function dismissNotice(): void {
  notice.text = ""
}

// --- 计时相关的动作 ---

export async function startWork(): Promise<void> {
  Object.assign(state, await Start())
}

export async function stopTimer(): Promise<void> {
  Object.assign(state, await Stop())
}

export async function acknowledge(): Promise<void> {
  Object.assign(state, await Acknowledge())
}

export async function restNow(): Promise<void> {
  Object.assign(state, await RestNow())
}

export async function continueWork(): Promise<void> {
  Object.assign(state, await ContinueWork())
}

export async function finishRest(): Promise<void> {
  Object.assign(state, await FinishRest())
}

export async function extendRest(minutes: number): Promise<void> {
  Object.assign(state, await ExtendRest(minutes))
}

// --- 设置 ---

export async function loadSettings(): Promise<SettingsDTO> {
  return await GetSettings()
}

/** 保存设置。失败时抛出异常，由调用方显示错误。 */
export async function saveSettings(input: SettingsDTO): Promise<void> {
  const snapshot = await SaveSettings(input)
  Object.assign(state, snapshot)
}

// --- 窗口 ---

export async function hideToTray(): Promise<void> {
  await HideToTray()
}

export async function quitApp(): Promise<void> {
  await QuitApp()
}

// --- 自更新 ---

/**
 * 手动检查一次更新。
 *
 * 后端把「网络失败」「没有发行版」这类结果都写进 info.error 里返回，
 * 所以这里不需要 try/catch 去区分错误类型，界面只认 state/error 两个字段。
 */
export async function checkUpdate(): Promise<void> {
  Object.assign(updateInfo, await CheckUpdate())
}

/** 下载更新包。进度由后端通过事件推过来，这里只管等最终结果。 */
export async function downloadUpdate(): Promise<void> {
  Object.assign(updateInfo, await DownloadUpdate())
}

/**
 * 重启并安装。
 *
 * 正常情况进程会在替换完成后退出并重新拉起，这个 Promise 永远不会 resolve；
 * 能走回来只说明 helper 没起来，把错误抛给调用方显示。
 */
export async function restartToUpdate(): Promise<void> {
  try {
    await RestartToUpdate()
  } catch (err) {
    // 后端已经把可读的原因写进快照（例如“更新包已放到 xxx，手动覆盖即可”），
    // 这里只兜底那些连后端都没来得及记录的情况。
    if (!updateInfo.error) {
      updateInfo.error = String((err as Error)?.message ?? err)
    }
    throw err
  }
}
