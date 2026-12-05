<script setup lang="ts">
// 设置面板：从右侧滑入，盖住主界面。
//
// 用的是「草稿 + 保存」而不是改一下立刻生效：时长是靠 ± 按钮调的，
// 如果每点一下都落盘，会写很多次配置文件，也容易误操作。
import { computed, onMounted, reactive, ref } from "vue"

import type { SettingsDTO } from "../../bindings/sitreminder/models"
import { State as UpdateState } from "../../bindings/sitreminder/internal/update/models"
import {
  checkUpdate,
  downloadUpdate,
  loadSettings,
  restartToUpdate,
  saveSettings,
  state,
  updateInfo,
} from "../lib/session"

const emit = defineEmits<{ (e: "close"): void }>()

/** 与后端 config.Default() 保持一致。 */
const DEFAULTS: SettingsDTO = {
  workMinutes: 45,
  restMinutes: 5,
  transitionMinutes: 5,
  soundEnabled: true,
  emergencyEscape: true,
  launchAtLogin: false,
}

const draft = reactive<SettingsDTO>({ ...DEFAULTS })
const loading = ref(true)
const saving = ref(false)
const error = ref("")

/** dev 模式下单位是秒，其它情况是分钟。 */
const unit = computed(() => (state.devMode ? "秒" : "分钟"))

/** 开机自启的说明会随「是否管理员」「托盘是否可用」变化。 */
const autostartHint = computed(() => {
  if (state.elevated) {
    return "随系统登录自动启动，并以管理员权限运行（托盘图标可用）"
  }
  if (!state.trayAvailable) {
    return "随系统登录自动启动（普通权限，登录后可能看不到托盘图标）"
  }
  return "随系统登录自动启动"
})

type NumericKey = "workMinutes" | "restMinutes" | "transitionMinutes"

interface FieldSpec {
  key: NumericKey
  label: string
  hint: string
  min: number
  max: number
  step: number
}

const fields: FieldSpec[] = [
  { key: "workMinutes", label: "工作时间", hint: "专注多久后提醒你休息", min: 1, max: 240, step: 5 },
  { key: "restMinutes", label: "休息时间", hint: "强制休息的时长", min: 1, max: 120, step: 5 },
  {
    key: "transitionMinutes",
    label: "过渡时间",
    hint: "提醒后留给你收尾的时间，到点强制休息",
    min: 0,
    max: 60,
    step: 1,
  },
]

/** 失焦时把输入框里的数字夹回合法范围。 */
function normalize(spec: FieldSpec) {
  const value = Math.round(draft[spec.key] || spec.min)
  draft[spec.key] = Math.min(spec.max, Math.max(spec.min, value))
}

function bump(spec: FieldSpec, delta: number) {
  draft[spec.key] = Math.min(spec.max, Math.max(spec.min, draft[spec.key] + delta))
}

function resetDefaults() {
  Object.assign(draft, DEFAULTS)
  error.value = ""
}

async function load() {
  loading.value = true
  try {
    Object.assign(draft, await loadSettings())
  } catch (err) {
    error.value = `读取设置失败：${(err as Error)?.message ?? err}`
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  error.value = ""
  try {
    await saveSettings({ ...draft })
    emit("close")
  } catch (err) {
    error.value = `保存设置失败：${(err as Error)?.message ?? err}`
  } finally {
    saving.value = false
  }
}

onMounted(load)

// --- 软件更新 ---

/** 检查中/下载中都算“忙”，按钮要禁用，防止连点。 */
const updateBusy = computed(
  () => updateInfo.state === UpdateState.StateChecking || updateInfo.state === UpdateState.StateDownloading,
)

/** 更新那一行的状态文案：直接把后端的阶段翻译成人话。 */
const updateStatus = computed(() => {
  switch (updateInfo.state) {
    case UpdateState.StateChecking:
      return "正在检查…"
    case UpdateState.StateUpToDate:
      return "已是最新版本"
    case UpdateState.StateAvailable:
      return `发现新版本 ${updateInfo.latestVersion}`
    case UpdateState.StateDownloading:
      return `正在下载 ${updateInfo.percent}%`
    case UpdateState.StateReady:
      return "下载完成，重启后生效"
    case UpdateState.StateError:
      return updateInfo.error || "检查失败"
    default:
      return "还没有检查过"
  }
})

/** 有可下载的新版本 / 已经准备好重启，各自控制一个按钮的显示。 */
const updateAvailable = computed(() => updateInfo.state === UpdateState.StateAvailable)
const updateReady = computed(() => updateInfo.state === UpdateState.StateReady)

/** 把字节数换成 MB，进度那行只在下载时用到。 */
function formatSize(bytes: number): string {
  if (!bytes) return ""
  const mb = bytes / (1024 * 1024)
  if (mb >= 1) return `${mb.toFixed(1)} MB`
  return `${Math.max(1, Math.round(bytes / 1024))} KB`
}

async function onCheckUpdate() {
  await checkUpdate()
}

async function onDownloadUpdate() {
  await downloadUpdate()
}

async function onRestartToUpdate() {
  try {
    await restartToUpdate()
  } catch {
    // 后端已经把可读原因写进 updateInfo.error（并推了事件），这里不用再拼一遍，
    // 只是把 promise 的 rejection 吃掉，避免控制台出现未捕获异常。
  }
}
</script>

<template>
  <div class="backdrop" @click.self="emit('close')">
    <aside class="panel" style="--wails-draggable: none">
      <header class="head">
        <h2>设置</h2>
        <button class="close" title="关闭" @click="emit('close')">✕</button>
      </header>

      <p v-if="state.devMode" class="dev-note">
        测试模式：下面的数字按秒计算（45 就是 45 秒）
      </p>

      <div v-if="loading" class="loading">读取中…</div>

      <template v-else>
        <div v-for="spec in fields" :key="spec.key" class="field">
          <div class="field-text">
            <span class="label">{{ spec.label }}</span>
            <span class="hint">{{ spec.hint }}</span>
          </div>

          <div class="stepper">
            <button class="step" :disabled="draft[spec.key] <= spec.min" @click="bump(spec, -spec.step)">
              −
            </button>
            <input
              v-model.number="draft[spec.key]"
              class="number"
              type="number"
              :min="spec.min"
              :max="spec.max"
              @blur="normalize(spec)"
            />
            <span class="unit">{{ unit }}</span>
            <button class="step" :disabled="draft[spec.key] >= spec.max" @click="bump(spec, spec.step)">
              +
            </button>
          </div>
        </div>

        <label class="switch-row">
          <div class="field-text">
            <span class="label">提示音</span>
            <span class="hint">到点时播放系统提示音</span>
          </div>
          <span class="switch" :class="{ on: draft.soundEnabled }">
            <input v-model="draft.soundEnabled" type="checkbox" />
            <span class="knob" />
          </span>
        </label>

        <label class="switch-row">
          <div class="field-text">
            <span class="label">允许提前结束休息</span>
            <span class="hint">休息遮罩上显示「提前结束休息」按钮，也允许按 Esc 提前结束</span>
          </div>
          <span class="switch" :class="{ on: draft.emergencyEscape }">
            <input v-model="draft.emergencyEscape" type="checkbox" />
            <span class="knob" />
          </span>
        </label>

        <label class="switch-row">
          <div class="field-text">
            <span class="label">开机自启</span>
            <span class="hint">{{ autostartHint }}</span>
          </div>
          <span class="switch" :class="{ on: draft.launchAtLogin }">
            <input v-model="draft.launchAtLogin" type="checkbox" />
            <span class="knob" />
          </span>
        </label>

        <section class="update">
          <div class="update-head">
            <div class="field-text">
              <span class="label">软件更新</span>
              <span class="hint">{{ updateStatus }}</span>
            </div>
            <span class="version">v{{ updateInfo.currentVersion || "—" }}</span>
          </div>

          <div v-if="updateInfo.state === UpdateState.StateDownloading" class="bar">
            <span :style="{ width: `${updateInfo.percent}%` }" />
          </div>

          <p v-if="updateAvailable && updateInfo.notes" class="notes">{{ updateInfo.notes }}</p>
          <p v-if="updateInfo.state === UpdateState.StateDownloading && updateInfo.size" class="notes">
            {{ formatSize(updateInfo.downloaded) }} / {{ formatSize(updateInfo.size) }}
          </p>

          <div class="update-actions">
            <button class="btn btn-ghost small" :disabled="updateBusy" @click="onCheckUpdate">
              {{ updateBusy ? "请稍候…" : "检查更新" }}
            </button>
            <button v-if="updateAvailable" class="btn btn-primary small" @click="onDownloadUpdate">
              下载并安装
            </button>
            <button v-if="updateReady" class="btn btn-primary small" @click="onRestartToUpdate">
              立即重启
            </button>
          </div>
        </section>

        <p v-if="error" class="error">{{ error }}</p>
      </template>

      <footer class="foot">
        <button class="btn btn-ghost" :disabled="saving" @click="resetDefaults">恢复默认</button>
        <button class="btn btn-primary" :disabled="saving || loading" @click="save">
          {{ saving ? "保存中…" : "保存" }}
        </button>
      </footer>
    </aside>
  </div>
</template>

<style scoped>
.backdrop {
  position: absolute;
  inset: 0;
  display: flex;
  justify-content: flex-end;
  background: rgba(0, 0, 0, 0.42);
  backdrop-filter: blur(2px);
  z-index: 10;
}

.panel {
  width: 100%;
  height: 100%;
  padding: 20px 18px 16px;
  display: flex;
  flex-direction: column;
  gap: 10px;
  overflow-y: auto;
  background: #171922;
  border-left: 1px solid var(--border);
  animation: slide-in 220ms ease;
}

@keyframes slide-in {
  from {
    transform: translateX(24px);
    opacity: 0;
  }
  to {
    transform: translateX(0);
    opacity: 1;
  }
}

.head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.head h2 {
  margin: 0;
  font-size: 19px;
  font-weight: 650;
}

.close {
  width: 30px;
  height: 30px;
  display: grid;
  place-items: center;
  border-radius: 8px;
  color: var(--text-muted);
}

.close:hover {
  background: rgba(255, 255, 255, 0.08);
  color: var(--text);
}

.dev-note {
  margin: 2px 0 0;
  padding: 8px 12px;
  border-radius: 10px;
  font-size: 12px;
  line-height: 1.5;
  color: #ffd899;
  background: rgba(255, 200, 90, 0.12);
  border: 1px solid rgba(255, 200, 90, 0.35);
}

.loading {
  padding: 24px 0;
  text-align: center;
  color: var(--text-muted);
  font-size: 13px;
}

.field,
.switch-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
  border-radius: 14px;
  background: var(--bg-raised);
  border: 1px solid var(--border);
}

.switch-row {
  cursor: pointer;
}

.field-text {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.label {
  font-size: 14.5px;
  font-weight: 600;
}

.hint {
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--text-muted);
}

.stepper {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: none;
}

.step {
  width: 26px;
  height: 26px;
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.07);
  color: var(--text);
  font-size: 15px;
  line-height: 1;
}

.step:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.14);
}

.step:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.number {
  width: 46px;
  padding: 2px 0;
  border: none;
  border-bottom: 1px solid rgba(255, 255, 255, 0.16);
  background: transparent;
  color: var(--text);
  font-size: 16px;
  font-weight: 600;
  text-align: center;
  font-variant-numeric: tabular-nums;
  outline: none;
  -moz-appearance: textfield;
}

.number::-webkit-outer-spin-button,
.number::-webkit-inner-spin-button {
  -webkit-appearance: none;
  margin: 0;
}

.number:focus {
  border-bottom-color: var(--accent);
}

.unit {
  font-size: 12px;
  color: var(--text-muted);
}

/* 开关：用 checkbox 的 :checked 驱动，纯 CSS 不需要额外状态。 */
.switch {
  position: relative;
  width: 42px;
  height: 24px;
  flex: none;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.12);
  transition: background-color 180ms ease;
}

.switch input {
  position: absolute;
  inset: 0;
  opacity: 0;
  cursor: pointer;
  margin: 0;
}

.switch .knob {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  background: #f5f7fa;
  transition: transform 180ms ease;
  pointer-events: none;
}

.switch.on {
  background: var(--accent);
}

.switch.on .knob {
  transform: translateX(18px);
}

.error {
  margin: 2px 0 0;
  padding: 8px 12px;
  border-radius: 10px;
  font-size: 12px;
  color: #ffb4b4;
  background: rgba(255, 107, 107, 0.12);
  border: 1px solid rgba(255, 107, 107, 0.35);
}

.foot {
  margin-top: auto;
  display: flex;
  gap: 10px;
  padding-top: 8px;
}

.foot .btn {
  flex: 1;
  height: 46px;
  font-size: 15px;
}

/* --- 软件更新 --- */

.update {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px;
  border-radius: 14px;
  background: var(--bg-raised);
  border: 1px solid var(--border);
}

.update-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.version {
  flex: none;
  padding: 3px 9px;
  border-radius: 999px;
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  color: var(--text-muted);
  background: rgba(255, 255, 255, 0.06);
}

/* 下载进度条：宽度由 percent 驱动，不用单独做动画 */
.bar {
  height: 6px;
  border-radius: 999px;
  overflow: hidden;
  background: rgba(255, 255, 255, 0.1);
}

.bar span {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: var(--accent);
  transition: width 160ms linear;
}

.notes {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--text-muted);
  white-space: pre-wrap;
  max-height: 96px;
  overflow: auto;
}

.update-actions {
  display: flex;
  gap: 8px;
}

.btn.small {
  height: 34px;
  padding: 0 14px;
  font-size: 13px;
  border-radius: 10px;
}
</style>
