// 动态板块一行 → 自选行情行（纯函数，无 React，便于 node 单测）。
// 直接消费后端算好的 open / pre_close / high / low / amplitude / open_pct，
// 不再用 price/(1+pct/100) 反推昨收、不再把 open/high/low/openPct/amplitude 写死为 null。
import {normalizeCode, price as quotePrice, priceDigits} from '../../lib/format.ts'
import type {ScreenerRowWire} from '../../core/screenerWire'
import type {WatchRow} from './projection'

export interface DynamicBoardMeta {
  asOf?: string | null
  fetchedAt?: string | null
  targetDate?: string | null
  stale?: boolean
}

export function screenerRowToWatchRow(r: ScreenerRowWire & {change_amount?: number | null}): WatchRow {
  const code = normalizeCode(r.code)
  const price = quotePrice(r.price)
  const preClose = quotePrice(r.pre_close)
  return {
    code,
    name: r.name || code,
    digits: priceDigits(code),
    price,
    preClose,
    open: quotePrice(r.open),
    high: quotePrice(r.high),
    low: quotePrice(r.low),
    bidVolume: null,
    askVolume: null,
    change: r.change_amount ?? null,
    pct: r.change_pct ?? null,
    openPct: r.open_pct ?? null,
    amplitude: r.amplitude ?? null,
    bidRate: null,
    amount: r.amount ?? null,
    volume: r.volume ?? null,
    volumeRatio: r.volume_ratio ?? null,
    addPrice: null,
    addTime: null,
    addReturn: null,
    date: null,
    time: null,
    provider: '动态板块',
    live: price != null,
  }
}

/** 动态板块展示时点：严格用筛选快照自身 asOf，绝不串用自选列表的 feed.asOf。 */
export function dynamicBoardDisplayAsOf(meta: DynamicBoardMeta | null | undefined): string | null {
  return meta?.asOf || null
}
