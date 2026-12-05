// 时间与进度的纯函数。抽出来是为了能单独测、也方便三个视图复用。

/**
 * 把秒数格式化成倒计时文本。
 *
 * 不足一小时用 mm:ss（45:00），超过一小时用 h:mm:ss（1:05:00），
 * 这样 45 分钟的工作和 2 小时的休息都不会显示成怪异的 105:00。
 */
export function formatClock(totalSeconds: number): string {
  const safe = Math.max(0, Math.floor(totalSeconds))
  const hours = Math.floor(safe / 3600)
  const minutes = Math.floor((safe % 3600) / 60)
  const seconds = safe % 60

  const pad = (n: number) => String(n).padStart(2, "0")

  if (hours > 0) {
    return `${hours}:${pad(minutes)}:${pad(seconds)}`
  }
  return `${pad(minutes)}:${pad(seconds)}`
}

/**
 * 把秒数说成人话（用于「还有 5 分钟过渡时间」这类句子）。
 */
export function humanDuration(totalSeconds: number): string {
  const safe = Math.max(0, Math.floor(totalSeconds))
  if (safe < 60) return `${safe} 秒`

  const minutes = Math.round(safe / 60)
  if (minutes < 60) return `${minutes} 分钟`

  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  return rest === 0 ? `${hours} 小时` : `${hours} 小时 ${rest} 分钟`
}

/**
 * 计算进度环/进度条该填多少，范围 0..1。
 *
 * total 为 0（空闲）时返回 0，避免除零。
 */
export function progressOf(remaining: number, total: number): number {
  if (total <= 0) return 0
  const value = remaining / total
  if (value < 0) return 0
  if (value > 1) return 1
  return value
}
