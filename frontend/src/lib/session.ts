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

/** 后端广播状态变化时用的事件名，与 timer_service.go 里的 EventSnapshot 一致。 */
const EVENT_SNAPSHOT = "sitreminder:snapshot"
/** 后端发临时提示（黄条）用的事件名。 */
const EVENT_NOTICE = "sitreminder:notice"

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

  // 先拉一次当前状态，避免首帧空白。
  try {
    const snapshot = await GetState()
    Object.assign(state, snapshot)
  } catch (err) {
    console.error("读取初始状态失败", err)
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
