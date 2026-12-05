<script setup lang="ts">
// 到点提醒窗口（520×340，无边框置顶磨砂）。
//
// 这里只做两件事：告诉用户「工作结束了、还有多久过渡」，以及把选择权交回去。
// 所有倒计时数字都来自后端推送，前端不本地计时——否则窗口被系统挂起时
// 显示的秒数会和后端对不上。
import { onMounted, onUnmounted } from "vue"
import { humanDuration, formatClock, progressOf } from "../lib/format"
import { acknowledge, connect, restNow, state } from "../lib/session"

const workText = () => humanDuration(state.workSeconds)
const transitionText = () => humanDuration(state.transitionSeconds)
const progress = () => progressOf(state.remaining, state.total)

function onRest() {
  void restNow()
}

function onAck() {
  void acknowledge()
}

/** Esc 等同于「我知道了」：不想被强制休息的人通常就是想按 Esc 关掉。 */
function onKeydown(event: KeyboardEvent) {
  if (event.key === "Escape") {
    event.preventDefault()
    onAck()
  }
}

onMounted(() => {
  void connect()
  window.addEventListener("keydown", onKeydown)
})
onUnmounted(() => window.removeEventListener("keydown", onKeydown))
</script>

<template>
  <div class="prompt">
    <span class="badge">工作时间结束</span>

    <h1 class="headline">
      <strong>{{ workText() }}</strong>工作时间已结束
    </h1>

    <p class="lead">
      还有 <strong>{{ transitionText() }}</strong> 过渡时间，把手上这一下收个尾，然后站起来走走。
    </p>

    <div class="count">{{ formatClock(state.remaining) }}</div>

    <div class="bar">
      <div class="fill" :style="{ transform: `scaleX(${progress()})` }" />
    </div>

    <div class="actions">
      <button class="btn btn-primary" @click="onRest">立即休息</button>
      <button class="btn btn-ghost" @click="onAck">我知道了</button>
    </div>

    <p class="hint">按 <kbd>Esc</kbd> 等同于「我知道了」</p>
  </div>
</template>

<style scoped>
.prompt {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 22px 30px 18px;
  text-align: center;
  /* 窗口本身是亚克力半透明，这里再压一层很淡的渐变让文字更清楚。 */
  background: linear-gradient(180deg, rgba(20, 21, 26, 0.55), rgba(20, 21, 26, 0.8));
  border-radius: 16px;
}

.badge {
  padding: 4px 12px;
  border-radius: 999px;
  font-size: 13px;
  font-weight: 600;
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid rgba(61, 220, 132, 0.32);
}

.headline {
  margin: 2px 0 0;
  font-size: 26px;
  font-weight: 600;
  letter-spacing: 0.01em;
}

.headline strong {
  color: var(--accent);
  font-weight: 700;
}

.lead {
  margin: 0;
  font-size: 14px;
  color: var(--text-muted);
  line-height: 1.6;
}

.lead strong {
  color: #d8dde5;
  font-weight: 600;
}

.count {
  font-size: 44px;
  font-weight: 300;
  letter-spacing: 0.03em;
  font-variant-numeric: tabular-nums;
  line-height: 1.1;
}

.bar {
  width: 100%;
  height: 4px;
  border-radius: 2px;
  background: rgba(255, 255, 255, 0.1);
  overflow: hidden;
}

.fill {
  height: 100%;
  background: var(--accent);
  transform-origin: left center;
  transition: transform 0.35s linear;
}

.actions {
  display: flex;
  gap: 12px;
  margin-top: 4px;
}

.actions .btn {
  height: 46px;
  padding: 0 26px;
  font-size: 16px;
}

.hint {
  margin: 0;
  font-size: 12px;
  color: #6f7887;
}

kbd {
  padding: 1px 6px;
  border-radius: 5px;
  border: 1px solid var(--border);
  background: rgba(255, 255, 255, 0.06);
  font-family: inherit;
  font-size: 11px;
}
</style>
