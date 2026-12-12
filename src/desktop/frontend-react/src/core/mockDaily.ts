// mock 的**规范日线**（卡 WB-MOCK-KLT-FIXTURE-FE 第 2 轮）：一条与请求根数 n 无关的价格路径。
//
// 第 1 轮的 mock 是「按 n 步随机游走、再把末根归一到 target」——路径本身随 n 变，
// 于是同一标的同一天，日线（250 根那条）与周线（1255 根那条）的收盘能差 40% 以上，
// 切个周期就像换了只股票。现在固定总长 CANON_BARS 生成一次，末根归一到 target，
// 日/周/月都从这**同一条**序列的尾部切片：同一天的收盘、开高低永远相同。
//
// 纯逻辑；日期统一走 lib/format 的 localDate，`node --experimental-strip-types` 可直接单测（mockDaily.test.mjs）。

import type {KLineBar} from './backend'
import {localDate} from '../lib/format.ts'

/** 规范日线总长：约 24 年交易日，够 250 根月线（约 21.7 年）还有余量。 */
export const CANON_BARS = 6000

/** 最后一根规范日线的日期（与真机 mock 其它行情同一时点）。 */
export const LAST_DAY = '2026-11-06'

export function hash(s: string): number {
  let h = 2166136261
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619)
  return h >>> 0
}

export function rng(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

/** 以 LAST_DAY 结尾、只跳周末的交易日历（mock 不放假）。 */
export function lastTradingDays(n: number): string[] {
  const out: string[] = []
  const d = new Date(2026, 10, 6)
  while (out.length < n) {
    const w = d.getDay()
    if (w >= 1 && w <= 5) out.unshift(localDate(d))
    d.setDate(d.getDate() - 1)
  }
  return out
}

const cache = new Map<string, KLineBar[]>()

/** 某一代码的规范日线：固定总长、固定种子、固定起点 `target*0.82`，只在最后按 `target/末根收盘` 归一一次。
 *  结果按 `${code}|${days}|${target}` 缓存，同一进程内只算一次。
 *  返回的数组**不要就地改**（日线切片与周/月聚合都从这里取）。 */
export function canonicalDaily(code: string, target: number, days = CANON_BARS): KLineBar[] {
  const key = `${code}|${days}|${target}`
  const hit = cache.get(key)
  if (hit) return hit
  const dp = /^(sh|sz)(5|15|16|11|12)/.test(code) ? 3 : 2
  const r = rng(hash(code) ^ 0x4b1d)
  const dayList = lastTradingDays(days)
  let close = target * 0.82
  const raw = dayList.map(day => {
    const open = close * (1 + (r() - 0.5) * 0.02)
    close = open * (1 + (r() - 0.5) * 0.05)
    const high = Math.max(open, close) * (1 + r() * 0.012)
    const low = Math.min(open, close) * (1 - r() * 0.012)
    const volume = Math.round((3e6 + r() * 2.4e7) / 100) * 100
    return {day, open, close, high, low, volume}
  })
  // 让最后一根收在目标价附近（行情卡与日K对得上）；整条路径一起缩放，形态不变
  const scale = target / raw[raw.length - 1].close
  const bars: KLineBar[] = raw.map((b, i) => {
    const prev = i ? raw[i - 1].close * scale : b.open * scale
    const o = +(b.open * scale).toFixed(dp)
    const c = +(b.close * scale).toFixed(dp)
    const h = +(Math.max(b.high * scale, o, c)).toFixed(dp)
    const l = +(Math.min(b.low * scale, o, c)).toFixed(dp)
    const change = +(c - prev).toFixed(dp)
    return {
      day: b.day,
      open: o.toFixed(dp),
      close: c.toFixed(dp),
      high: h.toFixed(dp),
      low: l.toFixed(dp),
      volume: String(b.volume),
      amount: String(Math.round(b.volume * c)),
      changePercent: prev > 0 ? ((c / prev - 1) * 100).toFixed(2) : '',
      changeValue: change.toFixed(dp),
      amplitude: prev > 0 ? (((h - l) / prev) * 100).toFixed(2) : '',
      turnoverRate: (0.4 + (hash(b.day) % 900) / 100).toFixed(2),
    }
  })
  cache.set(key, bars)
  return bars
}
