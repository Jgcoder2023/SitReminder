<script setup lang="ts">
// 主界面：一个大进度环 + 两个按钮 + 一行统计。
//
// 这一层刻意不存任何计时状态：所有数字来自 `state`（后端推送），
// 按钮只负责发命令。这样窗口被隐藏/显示、两块屏同时打开，都不会出现
// 「这边还在倒数、那边已经停了」的割裂感。
import { computed, onMounted, ref, watch } from "vue"
import ProgressRing from "./ProgressRing.vue"
import SettingsPanel from "./SettingsPanel.vue"
import TitleBar from "./TitleBar.vue"
import { formatClock, humanDuration, progressOf } from "../lib/format"
import {
  connect,
  continueWork,
  dismissNotice,
  hasUpdate,
  hideToTray,
  notice,
  quitApp,
  restNow,
  startWork,
  state,
  stopTimer,
} from "../lib/session"

const showSettings = ref(false)
const busy = ref(false)
const toastVisible = ref(false)

/** 休息相关阶段用蓝色系，和工作状态一眼区分。 */
const resting = computed(() => state.phase === "resting" || state.phase === "restDone")
const ringColor = computed(() => (resting.value ? "var(--rest)" : "var(--accent)"))

/** 空闲时进度环显示满圈（代表「一整轮还没开始」），其余按剩余比例。 */
const ringProgress = computed(() =>
  state.phase === "idle" ? 1 : progressOf(state.remaining, state.total),
)

const phaseLabel = computed(() => {
  switch (state.phase) {
    case "working":
      return "专注中"
    case "prompt":
    case "transition":
      return "过渡中"
    case "resting":
      return "休息中"
    case "restDone":
      return "休息结束"
    default:
      return "准备开始"
  }
})

const clock = computed(() => {
  if (state.phase === "idle") return formatClock(state.workSeconds)
  if (state.phase === "restDone") return "00:00"
  return formatClock(state.remaining)
})

const subline = computed(() => {
  switch (state.phase) {
    case "working":
      return `本轮 ${humanDuration(state.total)}，结束后有 ${humanDuration(state.transitionSeconds)} 过渡`
    case "prompt":
    case "transition":
      return `${formatClock(state.remaining)} 后强制休息`
    case "resting":
      return "休息遮罩已铺满屏幕"
    case "restDone":
      return "休息够了，继续工作吧"
    default:
      return "点击下方按钮，开始专注"
  }
})

const primaryLabel = computed(() => {
  if (state.phase === "restDone") return "开始下一轮"
  if (state.running) return "停止"
  return "开始专注"
})

const canRestNow = computed(() =>
  ["working", "prompt", "transition"].includes(state.phase),
)

/** 运行中才值得防连点；空闲时点一下立即开始，不该有延迟感。 */
async function onPrimary() {
  if (busy.value) return
  busy.value = true
  try {
    if (state.phase === "restDone") await continueWork()
    else if (state.running) await stopTimer()
    else await startWork()
  } finally {
    busy.value = false
  }
}

async function onRestNow() {
  if (busy.value) return
  busy.value = true
  try {
    await restNow()
  } finally {
    busy.value = false
  }
}

/**
 * 标题栏的 ✕。
 *
 * 托盘可用时只是隐藏（计时继续）；托盘不可用时（比如被 UIPI 拦了）
 * 隐藏后就再也找不回来了，所以退回「确认后退出」。
 */
function closeWindow() {
  if (!state.trayAvailable) {
    const ok = window.confirm("托盘图标当前不可用，关闭窗口会直接退出程序（计时也会停止）。确定退出吗？")
    if (ok) void quitApp()
    return
  }
  void hideToTray()
}

const footnote = computed(() =>
  state.trayAvailable
    ? "关闭窗口只是隐藏到托盘，计时不会中断"
    : "托盘不可用：关闭窗口会直接退出程序",
)

// 黄条：6 秒后自动收起（期间再来一条就重新计时）。
watch(
  () => notice.at,
  (stamp) => {
    if (!stamp) return
    toastVisible.value = true
    window.setTimeout(() => {
      if (notice.at === stamp) toastVisible.value = false
    }, 6000)
  },
)

onMounted(() => {
  void connect()
})
</script>

<template>
  <div class="view">
    <TitleBar>
      <button class="win-btn gear" :title="hasUpdate() ? '设置（有新版本可用）' : '设置'" @click="showSettings = true">
        ⚙
        <span v-if="hasUpdate()" class="dot" />
      </button>
      <button
        class="win-btn"
        :title="state.trayAvailable ? '关闭窗口（隐藏到托盘，计时继续）' : '关闭窗口（会退出程序）'"
        @click="closeWindow"
      >
        ✕
      </button>
    </TitleBar>

    <section class="stage">
      <div class="ring-wrap">
        <ProgressRing
          :progress="ringProgress"
          :size="248"
          :stroke="12"
          :color="ringColor"
        />
        <div class="ring-center">
          <span class="phase" :class="{ rest: resting }">{{ phaseLabel }}</span>
          <strong class="clock">{{ clock }}</strong>
          <span class="sub">{{ subline }}</span>
        </div>
      </div>

      <div class="stats">
        <span v-if="state.devMode" class="dev-tag" title="RunMode=dev：设置里的数字按秒计算">
          测试模式
        </span>
        <span>第 {{ state.round }} 轮 · 已完成 {{ state.restCount }} 次休息</span>
      </div>
    </section>

    <div class="actions">
      <button class="btn btn-primary" :disabled="busy" @click="onPrimary">
        {{ primaryLabel }}
      </button>
      <button class="btn btn-ghost" :disabled="busy || !canRestNow" @click="onRestNow">
        立即休息
      </button>
    </div>

    <p class="footnote">{{ footnote }}</p>

    <!-- 设置面板是主界面内部的一层，不单独开窗口：改完设置立刻能看到背后的环变化。 -->
    <SettingsPanel v-if="showSettings" @close="showSettings = false" />

    <transition name="toast">
      <div v-if="toastVisible && notice.text" class="toast" @click="dismissNotice()">
        {{ notice.text }}
      </div>
    </transition>
  </div>
</template>

<style scoped>
.view {
  position: relative;
  height: 100%;
  display: flex;
  flex-direction: column;
  padding: 0 16px 14px;
  background: var(--bg);
  overflow: hidden;
}

.win-btn {
  width: 30px;
  height: 30px;
  display: grid;
  place-items: center;
  border-radius: 8px;
  color: var(--text-muted);
  font-size: 14px;
  transition: background-color 140ms ease, color 140ms ease;
}

.win-btn:hover {
  background: rgba(255, 255, 255, 0.08);
  color: var(--text);
}

/* 有新版本时，齿轮右上角点一个小红点，不打扰但看得见 */
.win-btn.gear {
  position: relative;
}

.dot {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #ff6b6b;
  box-shadow: 0 0 0 2px var(--bg);
}

.stage {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 22px;
  min-height: 0;
}

.ring-wrap {
  position: relative;
  width: 248px;
  height: 248px;
  flex: none;
}

.ring-center {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 0 34px;
  text-align: center;
}

.phase {
  font-size: 14px;
  font-weight: 600;
  color: var(--accent);
  letter-spacing: 0.04em;
}

.phase.rest {
  color: var(--rest);
}

.clock {
  font-size: 52px;
  font-weight: 600;
  letter-spacing: 0.01em;
  font-variant-numeric: tabular-nums;
  line-height: 1.12;
}

.sub {
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--text-muted);
  max-width: 168px;
  /* 让中文换行尽量均衡，别出现「专注」两字被挤到下一行。 */
  text-wrap: balance;
}

.stats {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--text-muted);
}

.dev-tag {
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  color: #ffd899;
  border: 1px solid rgba(255, 200, 90, 0.42);
  background: rgba(255, 200, 90, 0.12);
}

.actions {
  display: flex;
  gap: 12px;
  flex: none;
}

.actions .btn {
  flex: 1;
}

.footnote {
  margin: 10px 0 0;
  text-align: center;
  font-size: 11.5px;
  color: #5f6775;
  flex: none;
}

.toast {
  position: absolute;
  left: 16px;
  right: 16px;
  bottom: 16px;
  padding: 12px 14px;
  border-radius: 12px;
  font-size: 12.5px;
  line-height: 1.6;
  color: #ffe0a6;
  background: rgba(255, 196, 92, 0.14);
  border: 1px solid rgba(255, 196, 92, 0.42);
  backdrop-filter: blur(8px);
  cursor: pointer;
}

.toast-enter-active,
.toast-leave-active {
  transition: opacity 220ms ease, transform 220ms ease;
}

.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateY(8px);
}
</style>
