import type {HistoricalBarsQuery} from '../../core/backend'
import type {DayK, DayKBar} from './projection'
import {normalizeCode} from '../../lib/contract.ts'
import {ampOf} from './amp.ts'
import {finishDayK} from './calculations.ts'
import {roundPct} from './round.ts'
import {barCategory} from './period.ts'

interface HistoricalRow {
  date: string
  time: string
  open: number
  high: number
  low: number
  close: number
  volume: number | null
  amount: number | null
  provider?: 'tencent'
  fetched_at?: string
}

type HistoricalParams = HistoricalBarsQuery & {
  requested_start_date?: string
  requested_end_date?: string
  next_before?: string | null
}

interface HistoricalPacket {
  layer: 'frozen' | 'live'
  projection: 'historical_bars'
  provider: string | null
  params: HistoricalParams
  as_of: string | null
  fetched_at: string | null
  status: 'ok' | 'partial' | 'empty' | 'unavailable'
  errors: Record<string, string>
  note: string | null
  units: Record<string, string>
  data: {
    current_state: {code: string; period: HistoricalBarsQuery['period']; adjustment: 'none'; rows: HistoricalRow[]}
    evidence: {missing_dates?: string[]; source_revision?: string; online_fill?: {added_dates: string[]}}
  } | null
}

export interface HistoricalView {
  packet: HistoricalPacket
  chart: DayK | null
  resultRef?: string
}

export const historicalTitle = (period: HistoricalBarsQuery['period']) => period === '5m' ? '5分钟K线' : '历史日K'
export {barCategory} from './period.ts'

export const historicalPageDays = (period: HistoricalBarsQuery['period']) => period === '5m' ? 7 : 90

/** Tool receipts also enter this form: use the requested range, not the bounds of the current page. */
export function historicalQueryOf(params: HistoricalParams): HistoricalBarsQuery {
  return {
    code: params.code, period: params.period,
    start_date: params.requested_start_date ?? params.start_date,
    end_date: params.requested_end_date ?? params.end_date,
    time: params.before ? undefined : params.time,
    page_days: params.page_days || undefined,
    before: params.before || undefined,
  }
}

export function historicalOnlineLimit(code: string, period: HistoricalBarsQuery['period']): string {
  if (period === '5m') return '5分钟线只支持本地历史'
  const exchange = normalizeCode(code)?.slice(0, 2)
  if (exchange === 'bj') return '北交所日线只支持本地历史'
  if (exchange !== 'sh' && exchange !== 'sz') return '腾讯补缺仅支持沪深日线'
  return ''
}

export function historicalSourceLabel(provider: string | null): string {
  if (provider === 'tickflow') return '本地 TickFlow'
  if (provider === 'tencent') return '腾讯在线（未冻结）'
  if (provider === 'tickflow+tencent') return '本地 TickFlow + 腾讯在线（未冻结）'
  return '未知来源'
}

export function readHistoricalView(raw: string, digits: number | ((code: string) => number), resultRef?: string): HistoricalView {
  const packet = JSON.parse(raw) as HistoricalPacket
  const online = packet?.layer === 'live' && packet.status === 'partial' && packet.params?.period === '1d' &&
    (packet.provider === 'tencent' || packet.provider === 'tickflow+tencent')
  if ((packet?.layer !== 'frozen' && !online) || packet.projection !== 'historical_bars' ||
      !['ok', 'partial', 'empty', 'unavailable'].includes(packet.status) ||
      !['1d', '5m'].includes(packet.params?.period) || !packet.params?.code) {
    throw new Error('历史 K 线结果格式无效')
  }
  if (packet.status === 'unavailable') return {packet, chart: null, resultRef}
  const state = packet.data?.current_state
  if (!state || state.adjustment !== 'none' || state.period !== packet.params.period ||
      state.code !== packet.params.code || !Array.isArray(state.rows)) throw new Error('历史 K 线口径无效')
  if (state.rows.length && (packet.units?.volume !== '手' || packet.units?.amount !== '元')) {
    throw new Error('历史 K 线量额单位无效')
  }
  let previous: DayKBar | undefined
  const bars = state.rows.map((row): DayKBar => {
    if (!/^\d{4}-\d{2}-\d{2}$/.test(row.date) || !/^\d{2}:\d{2}$/.test(row.time) ||
        ![row.open, row.high, row.low, row.close].every(value => Number.isFinite(value) && value > 0)) {
      throw new Error('历史 K 线包含无效记录')
    }
    const bar: DayKBar = {
      day: row.date, time: state.period === '5m' ? row.time : undefined,
      open: row.open, high: row.high, low: row.low, close: row.close,
      volume: row.volume, amount: row.amount,
      pct: previous ? roundPct((row.close / previous.close - 1) * 100) : null,
      amp: ampOf(row.high, row.low, previous?.close ?? row.open),
      turnover: null, openPct: null, ma5: null, ma10: null, ma20: null, ma30: null, ma60: null,
      history: online && row.provider === 'tencent' ? {
        provider: 'tencent',
        fetchedAt: /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(row.fetched_at ?? '') ? row.fetched_at : undefined,
      } : {provider: 'tickflow'},
    }
    if (previous && barCategory(previous) >= barCategory(bar)) throw new Error('历史 K 线时间顺序无效')
    previous = bar
    return bar
  })
  return {packet, chart: finishDayK(bars, packet.provider ?? '', 'none', typeof digits === 'function' ? digits(state.code) : digits), resultRef}
}
