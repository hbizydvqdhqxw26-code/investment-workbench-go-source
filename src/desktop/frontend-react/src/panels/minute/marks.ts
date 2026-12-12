// 个股分时上的异动标记（《现有组件换画法》·个股看板走势区）：本机异动历史里这只股票当天的记录，
// 按时刻落到分时图上，图下一行写「09:58 有大买盘 · 10:41 封涨停板」。指数、板块不画。
// 纯计算，node --experimental-strip-types 可直接单测；取数在 marksFeed.ts。

import {CHANGE_TYPES} from '../anomaly/model.ts'

export interface MinuteMark {
  time: string
  label: string
  /** 看多 / 看空；类型表里没有的为 null（灰点） */
  bull: boolean | null
  slot: number
}

export interface MarkRowIn {
  changeTime?: string
  changeDate?: string
  changeType?: number
  typeName?: string
}

const BULL = new Map(CHANGE_TYPES.map(t => [t.code, t.bull]))
/** 一天的异动有时上百条（同一分钟反复「大笔买入」）：同一分钟同一类型只留一条，最多画这么多 */
export const MARK_LIMIT = 24

/** 只有个股画：带 sh/sz/bj 前缀的 6 位代码，且不是指数（000xxx 上证指数、399xxx 深证指数、899xxx 北证指数）。 */
export function marksApply(code: string | null | undefined): boolean {
  const m = /^(sh|sz|bj)(\d{6})$/i.exec(String(code ?? ''))
  if (!m) return false
  const [, ex, d] = m
  const x = ex.toLowerCase()
  if (x === 'sh' && d.startsWith('000')) return false
  if (x === 'sz' && d.startsWith('399')) return false
  if (x === 'bj' && d.startsWith('899')) return false
  return true
}

/** 历史行 → 当天的标记：日期对上才收；同一分钟同一类型去重；按时间排；落不到分时槽位的丢掉。 */
export function marksFrom(rows: readonly MarkRowIn[] | null | undefined, date: string | null, slotOf: (t: string) => number | undefined): MinuteMark[] {
  if (!rows?.length || !date) return []
  const seen = new Set<string>()
  const out: MinuteMark[] = []
  for (const r of rows) {
    if (String(r.changeDate ?? '').slice(0, 10) !== date) continue
    const time = (/(\d{2}:\d{2})/.exec(String(r.changeTime ?? '')) || [])[1]
    if (!time) continue
    const slot = slotOf(time)
    if (slot == null) continue
    const key = `${time}|${r.changeType ?? r.typeName}`
    if (seen.has(key)) continue
    seen.add(key)
    out.push({time, label: String(r.typeName ?? '异动'), bull: typeof r.changeType === 'number' ? BULL.get(r.changeType) ?? null : null, slot})
  }
  out.sort((a, b) => a.slot - b.slot)
  return out.length > MARK_LIMIT ? out.slice(out.length - MARK_LIMIT) : out
}
