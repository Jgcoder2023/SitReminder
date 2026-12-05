<script setup lang="ts">
// 休息遮罩：每块屏幕一个窗口，铺满该屏的工作区。
//
// 设计取舍：
//   - 不用 JS 定时器驱动呼吸动画，纯 CSS keyframes —— 窗口即便被降频也不跑偏；
//   - 倒计时数字仍然来自后端，所以两块屏幕上的数字永远一致；
//   - 「提前结束休息」按钮受设置开关控制，关掉时连 Esc 也不响应。
import { computed, onMounted, onUnmounted } from "vue"
import ProgressRing from "./ProgressRing.vue"
import { formatClock, progressOf } from "../lib/format"
import { connect, continueWork, extendRest, finishRest, state } from "../lib/session"

/** 休息自然结束后，遮罩会停在「选择下一步」的样子。 */
const done = computed(() => state.phase === "restDone")
const progress = computed(() => progressOf(state.remaining, state.total))
const unitLabel = computed(() => (state.devMode ? "秒" : "分钟"))

/** 提前结束：既受开关约束，也只在休息进行中有效。 */
function finishEarly() {
  if (done.value) return
  if (!state.emergencyEscape) return
  void finishRest()
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === "Escape") {
    event.preventDefault()
    finishEarly()
  }
}

onMounted(() => {
  void connect()
  window.addEventListener("keydown", onKeydown)
})
onUnmounted(() => window.removeEventListener("keydown", onKeydown))
</script>

<template>
  <div class="overlay">
    <!-- 会缓慢呼吸的光斑，给「深呼一口气」一点视觉暗示。 -->
    <div class="ambient" aria-hidden="true" />

    <div class="center">
      <div class="ring-wrap">
        <ProgressRing :progress="progress" :size="320" :stroke="6" color="var(--rest)" />
        <div class="ring-center">
          <span class="phase">{{ done ? "休息结束" : "休息中" }}</span>
          <strong class="clock">{{ done ? formatClock(state.total) : formatClock(state.remaining) }}</strong>
          <span class="sub">{{ done ? "坐太久了，站起来活动一下" : "跟着光点深呼吸" }}</span>
        </div>
      </div>

      <p class="lead" v-if="!done">站起来走两步，看看窗外最远的地方。</p>

      <div class="actions" v-if="done">
        <button class="btn btn-primary" @click="continueWork()">继续工作</button>
        <button class="btn btn-ghost" @click="extendRest(5)">继续休息 5 {{ unitLabel }}</button>
      </div>
    </div>

    <footer class="footer">
      <span class="breathe">
        <span class="inhale">吸气…</span>
        <span class="exhale">呼气…</span>
      </span>

      <button
        v-if="state.emergencyEscape && !done"
        class="escape"
        title="提前结束本次休息（Esc）"
        @click="finishEarly"
      >
        提前结束休息
      </button>
      <span v-else-if="!done" class="escape-hint">休息结束后可选择继续工作</span>
    </footer>
  </div>
</template>

<style scoped>
.overlay {
  position: relative;
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  /* 亚克力之上再压一层，保证文字在亮色壁纸上也清楚。 */
  background: radial-gradient(circle at 50% 45%, rgba(24, 28, 40, 0.55), rgba(10, 11, 16, 0.88));
  color: var(--text);
}

.ambient {
  position: absolute;
  width: 46vmin;
  height: 46vmin;
  border-radius: 50%;
  background: radial-gradient(circle, rgba(122, 162, 255, 0.22), transparent 65%);
  filter: blur(20px);
  animation: breathe 10s ease-in-out infinite;
  pointer-events: none;
}

.center {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 26px;
}

.ring-wrap {
  position: relative;
  width: 320px;
  height: 320px;
}

.ring-center {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
}

.phase {
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.16em;
  color: var(--rest);
  text-transform: uppercase;
}

.clock {
  font-size: 66px;
  font-weight: 300;
  letter-spacing: 0.04em;
  font-variant-numeric: tabular-nums;
  line-height: 1;
}

.sub {
  font-size: 12.5px;
  color: var(--text-muted);
}

.lead {
  margin: 0;
  font-size: 14.5px;
  color: #c6cdd8;
  letter-spacing: 0.02em;
}

.actions {
  display: flex;
  gap: 14px;
}

.actions .btn {
  height: 48px;
  padding: 0 28px;
  font-size: 16px;
}

.footer {
  position: absolute;
  bottom: 26px;
  left: 0;
  right: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 22px;
  font-size: 12.5px;
  color: #6b7686;
}

/* 吸气 4s、呼气 6s，用两个纯 CSS 动画做显隐，避免 JS 定时器。 */
.breathe {
  position: relative;
  display: inline-block;
  min-width: 44px;
  height: 18px;
}

.inhale,
.exhale {
  position: absolute;
  inset: 0;
  animation-duration: 10s;
  animation-iteration-count: infinite;
  animation-timing-function: ease-in-out;
  opacity: 0;
}

.inhale {
  animation-name: show-inhale;
}

.exhale {
  animation-name: show-exhale;
}

.escape {
  padding: 6px 14px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: rgba(255, 255, 255, 0.05);
  color: #c3cad4;
  font-size: 12.5px;
  transition: background-color 160ms ease, border-color 160ms ease;
}

.escape:hover {
  background: rgba(255, 255, 255, 0.1);
  border-color: rgba(255, 255, 255, 0.24);
}

.escape-hint {
  opacity: 0.75;
}

@keyframes breathe {
  0%,
  100% {
    transform: scale(0.86);
    opacity: 0.55;
  }
  40% {
    transform: scale(1.12);
    opacity: 1;
  }
}

@keyframes show-inhale {
  0%,
  34% {
    opacity: 1;
  }
  44%,
  100% {
    opacity: 0;
  }
}

@keyframes show-exhale {
  0%,
  52% {
    opacity: 0;
  }
  60%,
  88% {
    opacity: 1;
  }
  100% {
    opacity: 0;
  }
}
</style>
