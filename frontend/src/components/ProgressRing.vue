<script setup lang="ts">
// 倒计时圆环。
//
// 用 SVG 而不是 CSS conic-gradient：圆环的端点要做成圆头，且要能平滑过渡，
// SVG 的 stroke-dasharray/dashoffset 是最省事也最稳的做法。
import { computed } from "vue"

const props = withDefaults(
  defineProps<{
    /** 0..1，剩余比例（1 表示刚开始，0 表示结束）。 */
    progress: number
    /** 外径，单位 CSS px。 */
    size?: number
    /** 线条粗细。 */
    stroke?: number
    /** 进度颜色，默认主色。 */
    color?: string
    /** 底轨颜色。 */
    trackColor?: string
  }>(),
  {
    size: 244,
    stroke: 12,
    color: "var(--accent)",
    trackColor: "rgba(255, 255, 255, 0.07)",
  },
)

const radius = computed(() => (props.size - props.stroke) / 2)
const circumference = computed(() => 2 * Math.PI * radius.value)

const clamped = computed(() => Math.min(1, Math.max(0, props.progress)))
// dashoffset 越大，露出来的弧越短。
const offset = computed(() => circumference.value * (1 - clamped.value))
</script>

<template>
  <svg
    class="ring"
    :width="size"
    :height="size"
    :viewBox="`0 0 ${size} ${size}`"
    aria-hidden="true"
  >
    <!-- 底轨 -->
    <circle
      :cx="size / 2"
      :cy="size / 2"
      :r="radius"
      fill="none"
      :stroke="trackColor"
      :stroke-width="stroke"
    />
    <!-- 进度弧：从 12 点方向开始顺时针走 -->
    <circle
      class="arc"
      :cx="size / 2"
      :cy="size / 2"
      :r="radius"
      fill="none"
      :stroke="color"
      :stroke-width="stroke"
      stroke-linecap="round"
      :stroke-dasharray="circumference"
      :stroke-dashoffset="offset"
      :transform="`rotate(-90 ${size / 2} ${size / 2})`"
    />
  </svg>
</template>

<style scoped>
.ring {
  display: block;
}

/* 后端每 100ms 推一次，0.35s 的线性过渡刚好把两次更新接起来，视觉上是连续走的。 */
.arc {
  transition: stroke-dashoffset 0.35s linear, stroke 0.3s ease;
}
</style>
