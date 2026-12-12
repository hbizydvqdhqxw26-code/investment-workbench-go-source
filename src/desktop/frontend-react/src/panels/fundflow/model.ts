// 资金流向（迁移序 15）的纯换算：入参归一、排序/日期/页签取值、流入流出 Top、分时演变切片。
// 不 import React/DOM/取数，`node --experimental-strip-types` 可直接跑单测（model.test.mjs）。
//
// 单位（与复盘版 industryMoneyRank.vue / rankTable.vue / bkFundFlowChart.vue 同口径）：
//  - 金额字段（inamount/outamount/netamount/amount/r0_*/r3_*/netInflow）= **元**，视图层换亿元并标单位；
//  - `avg_changeratio` / `changeratio` / `ratioamount` / `r0_ratio` / `r3_ratio` = **小数**（0.0123 = +1.23%），
//    这里统一乘 100 转成百分数，视图只做两位小数，不再各自判断；
//  - `turnover` = **0.01%**（500 = 5.00%，复盘版写的是 turnover/100），这里也转成百分数；
//  - 未知一律 null，**不补 0**：0 是「真的为 0」，null 是「没取到」。
//
// 本文件只用 lib 的纯函数（零运行时依赖）：`node --experimental-strip-types` 直接单测；
// 日期与数值解析统一走 lib/format、lib/contract，不在面板里另写同义函数。

import {fmtYi, num} from '../../lib/format.ts'
import {normalizeAsOf, thsBoardID} from '../../lib/contract.ts'
import {shanghaiClock} from '../../lib/tradingWindow.ts'

export const ymd = (date = new Date()): string => shanghaiClock(date).date

export type FundFlowTab = 'industry' | 'stock' | 'sector' | 'concept'

export const FF_TABS: readonly {key: FundFlowTab; label: string}[] = [
  {key: 'industry', label: '行业'},
  {key: 'stock', label: '个股'},
  {key: 'sector', label: '板块'},
  {key: 'concept', label: '概念'},
]

export const ffTabOf = (v: unknown): FundFlowTab =>
  v === 'stock' || v === 'sector' || v === 'concept' ? v : 'industry'

/** 板块/概念两个页签共用一套取数，只有接口与字典不同。 */
export type FlowKind = 'sector' | 'concept'
export const flowKindOfTab = (tab: FundFlowTab): FlowKind | null =>
  tab === 'sector' ? 'sector' : tab === 'concept' ? 'concept' : null
export const kindLabel = (kind: FlowKind) => (kind === 'concept' ? '概念' : '板块')

/** 已保存的板块看板也用 sel/selName；普通市场排名没有固定的板块。 */
export function boardFlowSelection(params: Record<string, unknown> | undefined) {
  const kind = flowKindOfTab(ffTabOf(params?.tab))
  const code = String(params?.sel ?? '').trim().toUpperCase()
  if (!kind || (!/^BK\d+$/.test(code) && !thsBoardID(code))) return null
  return {kind, code, name: String(params?.selName ?? '').trim() || code}
}

/** 只消费价格分时自己给出的日期，避免用系统日期补齐未知。 */
export function boardFlowDate(minuteDate: unknown): string | null {
  return normalizeAsOf(minuteDate)?.slice(0, 10) ?? null
}

// —— 行业：涨幅 / 资金两个子页签 ——

export type IndustrySort = 'change' | 'money'

export const INDUSTRY_SORTS: readonly {key: IndustrySort; label: string}[] = [
  {key: 'change', label: '涨幅'},
  {key: 'money', label: '资金'},
]

export const industrySortOf = (v: unknown): IndustrySort => (v === 'money' ? 'money' : 'change')

/** 行业页签走东财板块排行（GetBoardRank('industry', sort, desc)）：涨幅按 `change`，资金按主力净额 `main`。
 *  与板块/概念同一套东财板块：行里自带 BK 代码，点行不再按名字猜板块。 */
export const industryBoardSort = (sort: IndustrySort): 'change' | 'main' =>
  sort === 'money' ? 'main' : 'change'

// —— 个股：四个排序页签 ——

export type StockSort = 'netamount' | 'ratioamount' | 'r0_net' | 'r3_net'

export const STOCK_SORTS: readonly {key: StockSort; label: string}[] = [
  {key: 'netamount', label: '净流入额'},
  {key: 'ratioamount', label: '净流入率'},
  {key: 'r0_net', label: '主力'},
  {key: 'r3_net', label: '散户'},
]

export const stockSortOf = (v: unknown): StockSort =>
  v === 'ratioamount' || v === 'r0_net' || v === 'r3_net' ? v : 'netamount'

/** 页签间切换：点当前那个不重复取数（返回 null 表示没变化）。 */
export function nextStockSort(cur: StockSort, click: StockSort | string): StockSort | null {
  const next = stockSortOf(click)
  return next === cur ? null : next
}

// —— 板块 / 概念：日期 + 流入/流出 ——

export type FlowDir = 'in' | 'out'
export const flowDirOf = (v: unknown): FlowDir => (v === 'out' ? 'out' : 'in')

const YMD = /^(\d{4})-(\d{2})-(\d{2})$/

/** `YYYY-MM-DD` 且是真实存在的日期（2026-02-30 不算）。 */
export function isYmd(v: unknown): v is string {
  const s = String(v ?? '').trim()
  const m = YMD.exec(s)
  if (!m) return false
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  return d.getFullYear() === Number(m[1]) && d.getMonth() === Number(m[2]) - 1 && d.getDate() === Number(m[3])
}

/** params.date → 要查的日期：没给/格式不对一律回当天（不猜上一个交易日，空表就按空表显示）。 */
export const dateOf = (v: unknown, today = new Date()): string => (isYmd(v) ? v : ymd(today))

/** 日期加减（切换日期用）；非法输入回 null，不硬算。 */
export function shiftDate(date: string, delta: number): string | null {
  if (!isYmd(date)) return null
  const [y, m, d] = date.split('-').map(Number)
  const x = new Date(Date.UTC(y, m - 1, d + delta))
  return ymd(x)
}

// —— 行：行业 ——

export interface IndustryRow {
  /** 东财板块代码（BK0428）；旧数据或源没给时 null，置灰不联动 */
  code: string | null
  name: string
  /** 涨跌幅（百分数） */
  changePct: number | null
  /** 东财板块排行不提供总流入/总流出，固定 null；净额只有主力口径（main_net） */
  inAmount: number | null
  outAmount: number | null
  netAmount: number | null
  /** 主力净占比（百分数，东财 main_pct） */
  netPct: number | null
  leader: string | null
  leaderChangePct: number | null
  leaderPrice: number | null
  leaderNetPct: number | null
}

/** 小数 → 百分数；未知保持 null（不把 null 当 0 乘）。
 *  乘 100 会带出浮点尾数（-0.0045 × 100 = -0.44999999999999996），保留 6 位有效小数收干净；
 *  显示只到两位，6 位足够而且不会把 1.23456789% 这种真值截断。 */
export const ratioToPct = (v: unknown): number | null => {
  const n = num(v)
  return n == null ? null : Number((n * 100).toFixed(6))
}

/** `turnover` 是 0.01%（500 = 5.00%）。 */
export const turnoverToPct = (v: unknown): number | null => {
  const n = num(v)
  return n == null ? null : n / 100
}

/** 东财板块排行的一行 → 行业行。值已在 board/projection 归一成 number | null，这里只换字段名；
 *  没有总流入/流出与领涨股价格，照实留 null（不补 0）。 */
export function industryRowFromBoard(r: {
  code?: unknown
  name?: unknown
  changePct?: unknown
  mainNet?: unknown
  mainPct?: unknown
  leader?: unknown
  leaderPct?: unknown
}): IndustryRow | null {
  const name = String(r?.name ?? '').trim()
  // 没有名字的行不能显示，也没有可联动的东西
  if (!name) return null
  return {
    code: String(r?.code ?? '').trim() || null,
    name,
    changePct: num(r.changePct),
    inAmount: null,
    outAmount: null,
    netAmount: num(r.mainNet),
    netPct: num(r.mainPct),
    leader: String(r?.leader ?? '').trim() || null,
    leaderChangePct: num(r.leaderPct),
    leaderPrice: null,
    leaderNetPct: null,
  }
}

export const industryRowsOfBoard = (list: unknown): IndustryRow[] =>
  Array.isArray(list) ? (list as Record<string, unknown>[]).map(industryRowFromBoard).filter((r): r is IndustryRow => !!r) : []

// —— 行：个股 ——

export interface StockRow {
  /** 带市场前缀（新浪 symbol 原样，如 sh600519） */
  code: string
  name: string
  price: number | null
  changePct: number | null
  turnoverPct: number | null
  /** 成交额（元） */
  amount: number | null
  inAmount: number | null
  outAmount: number | null
  netAmount: number | null
  netPct: number | null
  mainOut: number | null
  mainIn: number | null
  mainNet: number | null
  mainPct: number | null
  retailOut: number | null
  retailIn: number | null
  retailNet: number | null
  retailPct: number | null
}

export function stockRowFrom(m: Record<string, unknown>): StockRow | null {
  const code = String(m?.symbol ?? '').trim()
  if (!code) return null
  return {
    code,
    name: String(m.name ?? '').trim() || code,
    price: num(m.trade),
    changePct: ratioToPct(m.changeratio),
    turnoverPct: turnoverToPct(m.turnover),
    amount: num(m.amount),
    inAmount: num(m.inamount),
    outAmount: num(m.outamount),
    netAmount: num(m.netamount),
    netPct: ratioToPct(m.ratioamount),
    mainOut: num(m.r0_out),
    mainIn: num(m.r0_in),
    mainNet: num(m.r0_net),
    mainPct: ratioToPct(m.r0_ratio),
    retailOut: num(m.r3_out),
    retailIn: num(m.r3_in),
    retailNet: num(m.r3_net),
    retailPct: ratioToPct(m.r3_ratio),
  }
}

export const stockRowsOf = (list: unknown): StockRow[] =>
  Array.isArray(list) ? (list as Record<string, unknown>[]).map(stockRowFrom).filter((r): r is StockRow => !!r) : []

// —— 行：板块 / 概念（本地库快照）——

export interface FlowRow {
  code: string
  name: string
  /** 主力净流入（元） */
  netInflow: number | null
  /** 快照时间 `YYYY-MM-DD HH:MM:SS` */
  snapTime: string
}

export function flowRowFrom(m: Record<string, unknown>): FlowRow | null {
  const code = String(m?.code ?? '').trim()
  if (!code) return null
  const net = num(m.netInflow)
  return {
    code,
    name: String(m.name ?? '').trim() || code,
    // 快照值是 int64，不会缺；缺了就是未知，不当 0 排进流出榜
    netInflow: net,
    snapTime: String(m.snapTime ?? '').trim(),
  }
}

export const flowRowsOf = (list: unknown): FlowRow[] =>
  Array.isArray(list) ? (list as Record<string, unknown>[]).map(flowRowFrom).filter((r): r is FlowRow => !!r) : []

export const TOP_N = 20

/** 按净额降序（未知排末位），再取流入前 N 与流出前 N（流出榜最负的在前）。
 *  净额恰好 0 的两边都不进——它既不是流入也不是流出，不凑数。 */
export function splitTop(rows: FlowRow[], n = TOP_N): {inflow: FlowRow[]; outflow: FlowRow[]; zero: number} {
  const sorted = [...rows].sort((a, b) => {
    const p = a.netInflow
    const q = b.netInflow
    if (p == null && q == null) return 0
    if (p == null) return 1
    if (q == null) return -1
    return q - p
  })
  const inflow = sorted.filter(r => r.netInflow != null && r.netInflow > 0).slice(0, n)
  const outflow = sorted.filter(r => r.netInflow != null && r.netInflow < 0).slice(-n).reverse()
  const zero = sorted.filter(r => r.netInflow === 0).length
  return {inflow, outflow, zero}
}

// —— 分时演变（板块/概念当日快照序列）——

export interface SeriesPoint {
  /** HH:MM */
  time: string
  /** 主力净流入（元） */
  value: number
}

/** `YYYY-MM-DD HH:MM:SS` → HH:MM；其它格式原样（复盘版 extractTime 同口径）。 */
export function extractTime(snapTime: unknown): string {
  const s = String(snapTime ?? '')
  return s.length >= 16 ? s.slice(11, 16) : s
}

/** 丢弃 9:29 之前的快照（复盘版 isValidTime：569 分钟）。 */
export function isSessionTime(t: string): boolean {
  if (!t || t.length < 5) return false
  const h = Number(t.slice(0, 2))
  const m = Number(t.slice(3, 5))
  if (!Number.isFinite(h) || !Number.isFinite(m)) return false
  return h * 60 + m >= 569
}

/** 库里的点数按时间升序、同一分钟只留一条，9:29 前的丢掉；netInflow 缺失的点不进序列（不画 0）。 */
export function seriesFrom(points: unknown): SeriesPoint[] {
  if (!Array.isArray(points)) return []
  const byTime = new Map<string, number>()
  for (const p of points as Record<string, unknown>[]) {
    const t = extractTime(p?.snapTime)
    if (!isSessionTime(t)) continue
    const v = num(p?.netInflow)
    if (v == null) continue
    byTime.set(t, v)
  }
  return [...byTime.entries()]
    .sort((a, b) => a[0].localeCompare(b[0]))
    .map(([time, value]) => ({time, value}))
}

/** 有对照日时严格同日。独立资金曲线只取最近一个实际有有效点的采集日。 */
export function boardFlowSeriesFrom(rows: readonly {code?: unknown; snapTime?: unknown; netInflow?: unknown}[], code: string, date: string | null) {
  const matched: {snapTime: string; netInflow: number}[] = []
  let collectedAt: string | null = null
  let otherDate: string | null = null
  let selectedDate = date
  for (const row of rows) {
    const rowCode = String(row?.code ?? '').trim().toUpperCase()
    if (rowCode && rowCode !== code) continue
    const at = normalizeAsOf(row?.snapTime)
    if (!at?.includes(' ')) continue
    const rowDate = at.slice(0, 10)
    if (date && rowDate !== date) {
      if (!otherDate || rowDate > otherDate) otherDate = rowDate
      continue
    }
    const time = extractTime(at)
    if (!((time >= '09:30' && time <= '11:30') || (time >= '13:00' && time <= '15:00'))) continue
    const netInflow = num(row.netInflow)
    if (netInflow == null) continue
    if (selectedDate && rowDate < selectedDate) continue
    if (selectedDate !== rowDate) {
      matched.length = 0
      collectedAt = null
      selectedDate = rowDate
    }
    matched.push({snapTime: at, netInflow})
    if (!collectedAt || at > collectedAt) collectedAt = at
  }
  matched.sort((a, b) => a.snapTime.localeCompare(b.snapTime))
  return {points: seriesFrom(matched), collectedAt, otherDate}
}

/** 播放位置 → 画到第几个点（含当前）；越界夹回 [0, len]。len=0 时返回 0。 */
export function clampIndex(i: unknown, len: number): number {
  const n = Math.trunc(Number(i))
  if (!Number.isFinite(n) || n < 0) return 0
  return n > len ? len : n
}

/** 拖到第 n 个点时，图上应显示的点（0..n-1，n=总数时不切）。 */
export const sliceSeries = (points: SeriesPoint[], index: number): SeriesPoint[] => points.slice(0, clampIndex(index, points.length))

/** 播放位置对应的数值与时间（n=总数时取最后一点）；位置 0（还没播）或没有点返回 null。 */
export function pointAt(points: SeriesPoint[], index: number): SeriesPoint | null {
  const n = clampIndex(index, points.length)
  if (n <= 0 || !points.length) return null
  return points[n - 1] ?? null
}

/** 一秒一格：倍速越高间隔越短，最短 50ms（复盘版 Math.max(50, 300 / speed)）。 */
export const playIntervalMs = (speed: number): number => Math.max(50, 300 / (speed > 0 ? speed : 1))

export const PLAY_SPEEDS: readonly number[] = [0.5, 1, 2, 4, 8]

// —— 包里的单位说明 ——

export const FF_UNITS = {
  amount: '元（视图换亿元显示）',
  net_inflow: '元（视图换亿元显示）',
  change_pct: '百分数（3.5 表示 3.5%）',
  ratio: '百分数',
  turnover: '百分数',
  price: '元',
} as const

/** 金额：一律亿元两位；未知「—」（视图层唯一换算处，lib/format.fmtYi）。 */
export const moneyYi = fmtYi

/** 百分数两位带符号；未知「—」。 */
export const pctText = (v: number | null): string =>
  v == null ? '—' : (v > 0 ? '+' : '') + v.toFixed(2) + '%'

/** 一张条形排行榜的标尺：本表可见行的最大绝对值，只取有值的行。 */
export function barMax(values: readonly (number | null)[]): number {
  let m = 0
  for (const v of values) if (v != null && Number.isFinite(v) && Math.abs(v) > m) m = Math.abs(v)
  return m
}
