<script setup lang="ts">
// 三个窗口共用同一个前端入口，用 hash 分流：
//   #/main    主界面（420×620）
//   #/prompt  到点提醒（520×340）
//   #/overlay 休息遮罩（每块屏幕一个，铺满工作区）
// 用 hash 而不是路径，是因为 Wails 的资源服务只在根路径返回 index.html，
// 深层路径会直接 404。
import { onMounted, onUnmounted, ref } from "vue"
import MainView from "./components/MainView.vue"
import PromptView from "./components/PromptView.vue"
import OverlayView from "./components/OverlayView.vue"

type View = "main" | "prompt" | "overlay"

function parseHash(): View {
  const hash = window.location.hash
  if (hash.startsWith("#/prompt")) return "prompt"
  if (hash.startsWith("#/overlay")) return "overlay"
  return "main"
}

const view = ref<View>(parseHash())

function onHashChange() {
  view.value = parseHash()
}

onMounted(() => window.addEventListener("hashchange", onHashChange))
onUnmounted(() => window.removeEventListener("hashchange", onHashChange))
</script>

<template>
  <MainView v-if="view === 'main'" />
  <PromptView v-else-if="view === 'prompt'" />
  <OverlayView v-else />
</template>
