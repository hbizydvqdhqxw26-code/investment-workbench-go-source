// 涨停梯队的纯换算（迁移序 16）：东财涨停热度的第三方回包 → 四视图（涨停高度 / 板块热度 / 个股热度 / 炸板股）。
// 不碰取数与 React，node --experimental-strip-types 可直接跑。
//
// 回包的真实限制（Go backend/data/market_news_api.go:GetUplimitHot + 同目录 tools 的四个读数工具都这么用）：
//  - `ban_info` 与 `stocks` 是**全量**（每级家数、当日全部涨停代码）；
//  - `plate_stocks` / `plate_stocks_zb` 只覆盖 `plate` 里的板块（limit=20），所以「有家数、没明细」是常态。
//    这种缺口必须单独写出来（missing），不能拿明细条数冒充家数，也不能当成 0。
//  - 金额字段（amount / market_c）已经是**亿**、fd_max / fd_close 是**百分数**，回包没有再换算。

import {fmtYiAlready, num} from '../../lib/format.ts'

export interface UpStockIn {
  stock_code?: string
  stock_name?: string
  up_limit_keep_times?: number
  up_limit_type?: string
  up_limit_desc?: string
  up_limit_time?: string
  fd_max?: number | string
  fd_close?: number | string
  amount?: number | string
  market_c?: number | string
}

export interface UplimitHotIn {
  code?: number
  message?: string
  data?: {
    today?: boolean
    max_count?: number
    stocks?: string
    ban_info?: Record<string, {count?: number}>
    plate?: unknown[][]
    plate_info?: Record<string, {name?: string}>
    plate_stocks?: Record<string, UpStockIn[]>
    plate_stocks_zb?: Record<string, UpStockIn[]>
    stock_info?: Record<string, {plates?: unknown[]}>
    stocks_hot?: Record<string, number>
    stocks_hot_n?: number
    [key: string]: unknown
  } | null
  [key: string]: unknown
}

export type UpState = 'ok' | 'empty' | 'error'

export interface UpStock {
  code: string
  name: string
  /** 连板数（1 = 首板）；炸板股这里是「曾到几板」 */
  boards: number | null
  /** 原样的板型码：一 / T / 自 / 烂N / 炸 */
  type: string
  desc: string
  time: string
  /** 封单比（%），取不到 null */
  fdMax: number | null
  /** 收盘封单（%），取不到 null */
  fdClose: number | null
  /** 成交额（亿） */
  amount: number | null
  /** 流通市值（亿） */
  cap: number | null
  /** 所属概念/板块名 */
  plates: string[]
}

/** 一级连板：count 是 ban_info 的全量家数，stocks 只有拿到板块明细的那几只。 */
export interface UpLevel {
  boards: number
  count: number | null
  stocks: UpStock[]
  /** 有家数、没明细的只数（count − stocks.length）；count 未知时是 0 且不解释 */
  missing: number
}

export interface UpPlate {
  code: string
  name: string
  score: number | null
  /** 该板块涨停只数（明细里数的）；明细里没有这个板块就是 null，不是 0 */
  zt: number | null
  zb: number | null
}

export interface UpHot {
  code: string
  name: string
  score: number
  plates: string[]
  /** 热度 ≥ stocks_hot_n */
  superHot: boolean
}

export interface UpData {
  /** 这一天确实没有数据（非交易日 / 数据源尚未更新）：不是「0 家涨停」，界面要写清楚 */
  empty: boolean
  today: boolean
  /** 当日涨停家数：以 stocks 为准（全量）；拿不到就是 null */
  totalZt: number | null
  maxCount: number | null
  levels: UpLevel[]
  plates: UpPlate[]
  hot: UpHot[]
  /** 超级热门门槛；回包没给就是 null（不自己定一个） */
  hotN: number | null
  zb: UpStock[]
}

/** 金额/封单这类「0 等于没有」的字段：0 读作取不到。 */
const pos = (v: unknown): number | null => {
  const n = num(v)
  return n != null && n > 0 ? n : null
}
const text = (v: unknown): string => (typeof v === 'string' ? v.trim() : '')

function stockOf(s: UpStockIn, plates: string[], fallbackName = ''): UpStock {
  return {
    code: text(s.stock_code),
    name: text(s.stock_name) || fallbackName,
    boards: num(s.up_limit_keep_times),
    type: text(s.up_limit_type),
    desc: text(s.up_limit_desc),
    time: text(s.up_limit_time),
    fdMax: pos(s.fd_max),
    fdClose: pos(s.fd_close),
    amount: pos(s.amount),
    cap: pos(s.market_c),
    plates,
  }
}

function platesOf(info: Record<string, {plates?: unknown[]}> | undefined, code: string): string[] {
  const raw = info?.[code]?.plates
  if (!Array.isArray(raw)) return []
  return raw.map(p => text(p)).filter(Boolean)
}

/** 全部拿到明细的股（按代码去重：同一只可能在多个板块里出现，第一次为准）。 */
function detailMap(data: NonNullable<UplimitHotIn['data']>): Map<string, UpStockIn> {
  const out = new Map<string, UpStockIn>()
  for (const list of Object.values(data.plate_stocks ?? {})) {
    for (const s of Array.isArray(list) ? list : []) {
      const code = text(s?.stock_code)
      if (code && !out.has(code)) out.set(code, s)
    }
  }
  return out
}

/** 炸板股：多个板块会重复列出同一只，按代码去重；明细里有的字段用明细补（复盘版同样兜底）。 */
function zbStocks(data: NonNullable<UplimitHotIn['data']>, details: Map<string, UpStockIn>): UpStock[] {
  const out = new Map<string, UpStock>()
  for (const list of Object.values(data.plate_stocks_zb ?? {})) {
    for (const s of Array.isArray(list) ? list : []) {
      const code = text(s?.stock_code)
      if (!code || out.has(code)) continue
      const detail = details.get(code)
      const merged: UpStockIn = {
        ...detail,
        ...s,
        fd_max: pos(s?.fd_max) ?? pos(detail?.fd_max) ?? undefined,
        amount: pos(s?.amount) ?? pos(detail?.amount) ?? undefined,
        market_c: pos(s?.market_c) ?? pos(detail?.market_c) ?? undefined,
      }
      out.set(code, stockOf(merged, platesOf(data.stock_info, code)))
    }
  }
  return [...out.values()].sort(byTimeThenName)
}

const byTimeThenName = (a: UpStock, b: UpStock): number => {
  // 没有时间的排末位（取不到就是取不到，不当成 00:00:00）
  if (a.time !== b.time) {
    if (!a.time) return 1
    if (!b.time) return -1
    return a.time < b.time ? -1 : 1
  }
  return a.code < b.code ? -1 : a.code > b.code ? 1 : 0
}

function levelsOf(data: NonNullable<UplimitHotIn['data']>, details: Map<string, UpStockIn>): UpLevel[] {
  const byLevel = new Map<number, UpStock[]>()
  for (const [code, s] of details) {
    const boards = num(s.up_limit_keep_times)
    if (boards == null || boards < 1) continue
    const arr = byLevel.get(boards) ?? []
    arr.push(stockOf(s, platesOf(data.stock_info, code)))
    byLevel.set(boards, arr)
  }
  // 家数以 ban_info（全量）为准；没有 ban_info 时才用明细条数，并据此算 missing=0
  const counts = new Map<number, number | null>()
  for (const [k, v] of Object.entries(data.ban_info ?? {})) {
    const boards = Number(k)
    if (!Number.isFinite(boards)) continue
    counts.set(boards, num(v?.count))
  }
  const all = new Set<number>([...counts.keys(), ...byLevel.keys()])
  return [...all]
    .sort((a, b) => b - a) // 最高板在上
    .map(boards => {
      const stocks = (byLevel.get(boards) ?? []).sort(byTimeThenName)
      const count = counts.get(boards) ?? null
      return {boards, count, stocks, missing: count == null ? 0 : Math.max(0, count - stocks.length)}
    })
}

function platesOfData(data: NonNullable<UplimitHotIn['data']>): UpPlate[] {
  const raw = Array.isArray(data.plate) ? data.plate : []
  const rows: UpPlate[] = []
  for (const item of raw) {
    if (!Array.isArray(item)) continue
    const name = text(item[0])
    const code = text(item[1])
    if (!name && !code) continue
    const list = data.plate_stocks?.[code]
    const zbList = data.plate_stocks_zb?.[code]
    rows.push({
      code,
      name: name || data.plate_info?.[code]?.name || code,
      score: num(item[2]),
      zt: Array.isArray(list) ? list.length : null,
      zb: Array.isArray(zbList) ? zbList.length : null,
    })
  }
  return rows
}

function hotOfData(data: NonNullable<UplimitHotIn['data']>, details: Map<string, UpStockIn>): {hot: UpHot[]; hotN: number | null} {
  const hotN = num(data.stocks_hot_n)
  const hot: UpHot[] = []
  for (const [code, score] of Object.entries(data.stocks_hot ?? {})) {
    const n = num(score)
    if (n == null) continue
    hot.push({
      code,
      name: text(details.get(code)?.stock_name),
      score: n,
      plates: platesOf(data.stock_info, code),
      superHot: hotN != null && n >= hotN,
    })
  }
  // 热度降序；同分按代码，保证两轮刷新顺序一致
  hot.sort((a, b) => b.score - a.score || (a.code < b.code ? -1 : a.code > b.code ? 1 : 0))
  return {hot, hotN}
}

export interface UpResult {
  state: UpState
  data: UpData | null
  /** state='error' 时的原因；state='empty' 时的说明 */
  reason: string | null
}

/** 回包 → 四视图数据。**code≠20000 是失败、stocks 与 plate 都空是「该日没有数据」**，
 *  两者都不能画成「0 家涨停」。 */
export function parseUplimit(res: UplimitHotIn | null | undefined): UpResult {
  if (res == null) return {state: 'error', data: null, reason: '涨停梯队接口本次没有返回数据'}
  const code = num(res.code)
  if (code != null && code !== 20000) {
    return {state: 'error', data: null, reason: text(res.message) || `涨停梯队返回 code=${code}`}
  }
  const data = res.data
  if (!data || typeof data !== 'object') return {state: 'error', data: null, reason: '涨停梯队返回的形状不对（没有 data）'}
  const stockCodes = text(data.stocks).split(',').map(s => s.trim()).filter(Boolean)
  const plates = platesOfData(data)
  if (!stockCodes.length && !plates.length) {
    return {
      state: 'empty',
      reason: '该日没有涨停梯队数据（非交易日或数据源尚未更新）',
      data: {empty: true, today: data.today === true, totalZt: null, maxCount: null, levels: [], plates: [], hot: [], hotN: null, zb: []},
    }
  }
  const details = detailMap(data)
  const levels = levelsOf(data, details)
  const {hot, hotN} = hotOfData(data, details)
  const boards = levels.map(l => l.boards)
  return {
    state: 'ok',
    reason: null,
    data: {
      empty: false,
      today: data.today === true,
      totalZt: stockCodes.length || null,
      maxCount: num(data.max_count) ?? (boards.length ? Math.max(...boards) : null),
      levels,
      plates,
      hot,
      hotN,
      zb: zbStocks(data, details),
    },
  }
}

// —— 视图参数 ——

export type UpView = 'ladder' | 'plate' | 'hot' | 'zb'

export const UP_VIEWS: readonly {id: UpView; label: string}[] = [
  {id: 'ladder', label: '涨停高度'},
  {id: 'plate', label: '板块热度'},
  {id: 'hot', label: '个股热度'},
  {id: 'zb', label: '炸板股'},
]

export function viewOf(v: unknown): UpView {
  return v === 'plate' || v === 'hot' || v === 'zb' ? v : 'ladder'
}

/** 「涨停高度」默认展开的前几级（复盘版展开前 3 级非空档）；用户的展开状态不落参数——
 *  它是看的过程，不是布局。 */
export const DEFAULT_EXPANDED = 3

export function expandedOf(levels: UpLevel[]): number[] {
  return levels.filter(l => (l.count ?? l.stocks.length) > 0).slice(0, DEFAULT_EXPANDED).map(l => l.boards)
}

// —— 显示 ——

/** 板型码 → 中文标签（复盘版 getTypeLabel）。 */
export function typeText(type: string): string {
  if (!type) return ''
  if (type === '一') return '一字'
  if (type === 'T') return 'T字'
  if (type === '自') return '自然'
  if (type === '炸') return '炸板'
  if (type.startsWith('烂')) return `烂${type.slice(1)}板`
  return type
}

/** 板型色：一字＝涨停红，T字/烂板＝警示，炸板＝灰。 */
export function typeClass(type: string): string {
  if (type === '一') return 'text-up'  // 非方向色：上涨/下跌家数（计数，不是单只涨跌）
  if (type === 'T' || type.startsWith('烂')) return 'text-warn'
  if (type === '炸') return 'text-faint'
  return 'text-muted'
}

export const boardText = (boards: number | null): string => (boards == null ? '—' : `${boards} 板`)

/** 封单比/收盘封单：回包就是百分数。 */
export const fdText = (v: number | null): string => (v == null ? '—' : `${v.toFixed(2)}%`)

/** 成交额/市值：回包单位是亿（不再换单位，直接补「亿」与两位小数）。 */
export const yiText = fmtYiAlready

export const scoreText = (v: number | null): string => (v == null ? '—' : String(Math.round(v)))

/** 板块热度条：按本视图最高分归一，满分 100（只用于视觉，不参与排序）。 */
export function barPct(score: number | null, max: number | null): number {
  if (score == null || max == null || max <= 0) return 0
  return Math.max(0, Math.min(100, (score / max) * 100))
}

/** 某视图的一行摘要（极窄容器）：涨停高度用家数，其余用条数。 */
export function summaryText(view: UpView, d: UpData): string {
  switch (view) {
    case 'plate': return `${d.plates.length} 个板块`
    case 'hot': return `${d.hot.length} 只热门`
    case 'zb': return `${d.zb.length} 只炸板`
    default: return `涨停 ${d.totalZt ?? '—'} 只 · 最高 ${d.maxCount == null ? '—' : `${d.maxCount} 板`}`
  }
}
