// mock 后端的周期口径（R-WB-062，卡 WB-MOCK-KLT-FIXTURE-FE）：开发预览里「点周/点月」不能拿日线冒充。
// 纯函数；数值判定只走 lib/contract 的 num（C03），`node --experimental-strip-types` 可直接单测（mockKlt.test.mjs）。
//
// 真机（Wails → Go）由数据源直接给周K/月K，前端不做聚合（见 panels/dayk/period.ts 的头注释）；
// 这里只在 **mock** 之上按日线聚合，让浏览器预览与真机口径一致：bar 的 day 是**该周期最后一个交易日**，
// 周一对齐键（区间统计用）不写进 bar。101 原样；不认识的值（60 / null / 对象）按 101，
// 与 periodOf 的兜底一致。

import type {KLineBar} from './backend'
import {num} from '../lib/contract.ts'

export type MockKlt = '101' | '102' | '103'

/** klt → mock 认的周期：只认 101/102/103，其余一律按日线。 */
export function mockKltOf(v: unknown): MockKlt {
  const s = typeof v === 'number' ? String(v) : typeof v === 'string' ? v.trim() : ''
  return s === '102' || s === '103' ? s : '101'
}

/** 数值或 0（mock 夹具的缺值兜底）：解析只走 lib 的 num（C03），这里只补默认值。 */
const numOr0 = (v: unknown): number => num(v) ?? 0

/** "YYYY-MM-DD" → 该周期归并用的键：周 = 该周周一（用于分组），月 = "YYYY-MM"。 */
export function periodKeyOf(day: string, klt: MockKlt): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(String(day ?? '').trim())
  if (!m) return String(day ?? '')
  if (klt === '103') return `${m[1]}-${m[2]}`
  if (klt !== '102') return day
  const t = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])))
  // 周一为一周之始：getUTCDay() 里周日是 0，这里换算成「距离本周一几天」
  const back = (t.getUTCDay() + 6) % 7
  t.setUTCDate(t.getUTCDate() - back)
  return t.toISOString().slice(0, 10)
}

/** 日线 → 周/月：open 取首、close 取末、high 最大、low 最小、量额求和；
 *  day 取该周期**最后一个交易日**；涨跌幅/振幅以**上一根（上一周期）收盘**为基准，
 *  换手率按周期内求和。101 原样返回（同一个数组）。 */
export function aggregateBars(bars: KLineBar[], klt: MockKlt): KLineBar[] {
  if (klt === '101' || bars.length === 0) return bars
  const dp = /\.\d{3}$/.test(bars[0].open) ? 3 : 2
  const groups: KLineBar[][] = []
  let key: string | null = null
  for (const b of bars) {
    const k = periodKeyOf(b.day, klt)
    if (k !== key) { groups.push([]); key = k }
    groups[groups.length - 1].push(b)
  }
  let prevClose: number | null = null
  return groups.map(g => {
    const open = numOr0(g[0].open)
    const close = numOr0(g[g.length - 1].close)
    let high = -Infinity
    let low = Infinity
    let volume = 0
    let amount = 0
    let turnover = 0
    for (const b of g) {
      high = Math.max(high, numOr0(b.high))
      low = Math.min(low, numOr0(b.low))
      volume += numOr0(b.volume)
      amount += numOr0(b.amount)
      turnover += numOr0(b.turnoverRate)
    }
    const prev = prevClose ?? open
    const bar: KLineBar = {
      day: g[g.length - 1].day,
      open: open.toFixed(dp),
      close: close.toFixed(dp),
      high: high.toFixed(dp),
      low: low.toFixed(dp),
      volume: String(Math.round(volume)),
      amount: String(Math.round(amount)),
      changePercent: prev > 0 ? ((close / prev - 1) * 100).toFixed(2) : '',
      changeValue: (close - prev).toFixed(dp),
      amplitude: prev > 0 ? (((high - low) / prev) * 100).toFixed(2) : '',
      turnoverRate: turnover.toFixed(2),
    }
    prevClose = close
    return bar
  })
}
