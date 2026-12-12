import {SESSION_MINUTES, sessionX} from './series.ts'

// 实况情绪轴的横轴换算（纯函数）：连续竞价分钟 0–240 ↔ HH:MM，指针位置 ↔ 分钟，框选区间。
// 时段边界沿用 views/series.ts 的 sessionX（09:30–11:30 / 13:00–15:00），这里不另写时间字面量。

const pad = (n: number) => String(n).padStart(2, '0')

/** 分钟 0–240 → HH:MM；正好 120 记上午收盘 11:30。 */
export function clockOfX(x: number): string {
  const m = Math.round(Math.min(SESSION_MINUTES, Math.max(0, x)))
  const morning = SESSION_MINUTES / 2
  const base = m <= morning ? 9 * 60 + 30 + m : 13 * 60 + (m - morning)
  return `${pad(Math.floor(base / 60))}:${pad(base % 60)}`
}

/** 指针横坐标 → 分钟（夹在 0–240；宽度为 0 时给 0）。 */
export function xOfPointer(offsetX: number, width: number): number {
  if (!(width > 0)) return 0
  return Math.round(Math.min(1, Math.max(0, offsetX / width)) * SESSION_MINUTES)
}

export function sortedRange(a: number, b: number): {from: number; to: number} {
  return a <= b ? {from: a, to: b} : {from: b, to: a}
}

/** 带时区的 ISO（实况事件 at 字段）或 HH:MM → 轴上分钟；盘前盘后不在轴上为 null。 */
export function eventX(at: string): number | null {
  const m = /T?(\d{2}:\d{2})(?::\d{2})?(?:[+-]\d{2}:\d{2}|Z)?$/.exec(String(at ?? '').trim())
  return m ? sessionX(m[1]) : null
}

export function clockOfIso(at: string): string {
  const m = /T(\d{2}:\d{2})/.exec(String(at ?? ''))
  return m ? m[1] : String(at ?? '')
}

/** 交易日 + HH:MM → 东八区 ISO（与 Go 侧 TimelineEvent.at 同形）。 */
export function isoAt(day: string, clock: string): string {
  return `${day}T${clock}:00+08:00`
}

export function percentOfX(x: number): number {
  return (Math.min(SESSION_MINUTES, Math.max(0, x)) / SESSION_MINUTES) * 100
}
