<script setup lang="ts">
// 自绘标题栏：窗口是无边框的，拖动全靠 --wails-draggable。
// Wails 的运行时会在指针按下时检查元素上的这个 CSS 变量是否等于 "drag"。
defineProps<{ title?: string }>()
</script>

<template>
  <header class="titlebar" style="--wails-draggable: drag">
    <div class="brand">
      <span class="dot" aria-hidden="true" />
      <span class="title">{{ title ?? "久坐提醒" }}</span>
    </div>

    <!-- 按钮区域要显式改回 none，否则点不动。 -->
    <div class="actions" style="--wails-draggable: none">
      <slot />
    </div>
  </header>
</template>

<style scoped>
.titlebar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 46px;
  padding: 0 14px 0 16px;
  flex: none;
}

.brand {
  display: flex;
  align-items: center;
  gap: 8px;
}

/* 一个小绿点当作 logo 占位，和托盘图标的配色呼应。 */
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--accent);
  box-shadow: 0 0 8px rgba(61, 220, 132, 0.7);
}

.title {
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 0.02em;
  color: #dfe4ea;
}

.actions {
  display: flex;
  align-items: center;
  gap: 2px;
}
</style>
