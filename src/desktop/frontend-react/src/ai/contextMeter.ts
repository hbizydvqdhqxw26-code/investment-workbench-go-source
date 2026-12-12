// 上下文余量环的文案换算（R-WB-052）：只认 Go 给的 used / limit，前端不自算预算。
//
// used 含常驻（system + 工具 schema）+ 会话估算；limit = 窗口 − 输出上限。
// 纯函数，单测不依赖 React。

/** ≥1000 用 k（一位小数），<1000 原样。 */
export function formatMeterTokens(n: number): string {
  if (!Number.isFinite(n) || n < 0) return '0'
  if (n < 1000) return String(Math.round(n))
  return (n / 1000).toFixed(1) + 'k'
}

/** 百分比：used / limit，夹 0–100；没有上限时按 0（不画环由调用方判断）。 */
export function meterPercent(used: number, limit: number): number {
  if (!(limit > 0) || !Number.isFinite(used)) return 0
  return Math.max(0, Math.min(100, Math.round((used / limit) * 100)))
}

/** 悬停小条：`上下文 5.2k / 12.0k (43%)`。 */
export function meterTooltip(used: number, limit: number): string {
  return `上下文 ${formatMeterTokens(used)} / ${formatMeterTokens(limit)} (${meterPercent(used, limit)}%)`
}

/** 无障碍标签：`上下文已用 5.2k，上限 12.0k，占 43%`。 */
export function meterAriaLabel(used: number, limit: number): string {
  return `上下文已用 ${formatMeterTokens(used)}，上限 ${formatMeterTokens(limit)}，占 ${meterPercent(used, limit)}%`
}

/** 有没有可画的环：没有数据（还没跑过一轮）或上限无效时不显示。 */
export function meterVisible(used: number | undefined, limit: number | undefined): boolean {
  return typeof used === 'number' && typeof limit === 'number' && limit > 0 && used >= 0
}
