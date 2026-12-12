import {normalizeCode, num} from '../../lib/contract.ts'
import {planColumns} from '../../lib/tableCols.ts'

// 基金（自选 / 排行 / 历史净值，迁移序 20）的纯换算：入参归一、页签/市场/类型/排序/分页取值、
// 卡片行与排行行的字段合并、空值口径、排行表列预算。
// 只依赖同样零依赖的 lib/tableCols.ts（纯函数、不碰 DOM），`node --experimental-strip-types` 可直接跑单测（model.test.mjs）。
//
// 空值口径：Go 侧净值/涨跌/规模都是 `*float64`，取不到是 null → 显示「—」；
// 净值 <= 0 也不当有效值（净值 0 不存在，是解析失败的 0），同样显示「—」。

/** 后端常把缺失值写成 ''、'-'、'--'；这些都由 lib/contract 的 num 统一判成未知（null）。 */

const text = (v: unknown): string | null => {
  const s = String(v ?? '').trim()
  return s || null
}

// —— 页签 ——

export type FundTab = 'follow' | 'rank'

export const FUND_TABS: readonly {key: FundTab; label: string}[] = [
  {key: 'follow', label: '基金自选'},
  {key: 'rank', label: '基金排行'},
]

export const fundTabOf = (v: unknown): FundTab => (v === 'rank' ? 'rank' : 'follow')

// —— 排行筛选：场外/场内、类型、排序 ——

export type Market = 'kf' | 'fb'

export const MARKET_OPTIONS: readonly {key: Market; label: string}[] = [
  {key: 'kf', label: '场外'},
  {key: 'fb', label: '场内'},
]

export const marketOf = (v: unknown): Market => (v === 'fb' ? 'fb' : 'kf')

export const OFF_TYPES: readonly {key: string; label: string}[] = [
  {key: 'all', label: '全部'},
  {key: 'gp', label: '股票型'},
  {key: 'hh', label: '混合型'},
  {key: 'zq', label: '债券型'},
  {key: 'zs', label: '指数型'},
  {key: 'qdii', label: 'QDII'},
  {key: 'fof', label: 'FOF'},
]

export const ON_TYPES: readonly {key: string; label: string}[] = [
  {key: 'ct', label: '全部'},
  {key: 'etf', label: 'ETF'},
  {key: 'lof', label: 'LOF'},
]

export const fundTypeOptionsOf = (m: Market) => (m === 'fb' ? ON_TYPES : OFF_TYPES)

/** 市场切换后类型必须落在该市场的那一档（复盘版：场外回到 all，场内回到 ct）。 */
export function fundTypeOf(m: Market, v: unknown): string {
  const opts = fundTypeOptionsOf(m)
  const s = String(v ?? '').trim()
  return opts.some(o => o.key === s) ? s : opts[0].key
}

export const SORT_FIELDS: readonly {key: string; label: string}[] = [
  {key: 'jnzf', label: '今年来涨幅'},
  {key: 'rzdf', label: '日涨幅'},
  {key: '1yzf', label: '近1周'},
  {key: '1mzf', label: '近1月'},
  {key: '3mzf', label: '近3月'},
  {key: '6mzf', label: '近6月'},
  {key: '1nzf', label: '近1年'},
  {key: '2nzf', label: '近2年'},
  {key: '3nzf', label: '近3年'},
  {key: 'clzf', label: '成立来'},
  {key: 'gm', label: '规模'},
  {key: 'dwjz', label: '单位净值'},
  {key: 'ljjz', label: '累计净值'},
]

export const DEFAULT_SORT = 'jnzf'

export const sortFieldOf = (v: unknown): string => {
  const s = String(v ?? '').trim()
  return SORT_FIELDS.some(f => f.key === s) ? s : DEFAULT_SORT
}

export type SortOrder = 'asc' | 'desc'
export const sortOrderOf = (v: unknown): SortOrder => (v === 'asc' ? 'asc' : 'desc')

/** 表头点一下：同一列翻转方向，换列默认降序（复盘版 handleSorterChange 同义）。 */
export function nextSort(curField: string, curOrder: SortOrder, click: string): {field: string; order: SortOrder} {
  const f = sortFieldOf(click)
  if (f !== curField) return {field: f, order: 'desc'}
  return {field: f, order: curOrder === 'asc' ? 'desc' : 'asc'}
}

/** 一页 50 条（与复盘版 FundRanking.vue 的 pageSize 一致，第一页就是同一批行）。 */
export const PAGE_SIZE = 50

export const pageOf = (v: unknown): number => {
  const n = Math.trunc(Number(v))
  return Number.isFinite(n) && n >= 1 ? Math.min(n, 500) : 1
}

/** 翻页：夹在 [1, totalPages]；总页数还没回来（0）时只保证 >= 1。 */
export function clampPage(page: number, totalPages: number): number {
  const p = pageOf(page)
  if (totalPages > 0 && p > totalPages) return totalPages
  return p
}

// —— 场内/场外 ——

/** 场内基金（ETF/LOF）号段：15/16/50/51/52/53/56/58 开头（复盘版 isOnExchangeFund）。
 *  场内用行情口径（收盘价/成交额），场外用净值口径（单位净值/累计净值/申购赎回）。 */
export function isOnExchangeFund(code: unknown): boolean {
  const c = String(code ?? '').trim()
  if (c.length < 2) return false
  return ['15', '16', '50', '51', '52', '53', '56', '58'].includes(c.slice(0, 2))
}

/** 包里的代码字段（C02）：场内基金写带交易所前缀的 `code`；场外基金写 6 位原样的 `fund_code`，
 *  不走号段表——场外号段（`110022` 的 `11`）在表里属于别的品种，加前缀会变成错的市场事实。 */
export function codeFieldOf(code: string): {code: string} | {fund_code: string} {
  const c = String(code ?? '').trim()
  if (!isOnExchangeFund(c)) return {fund_code: c}
  const normalized = normalizeCode(c)
  return normalized ? {code: normalized} : {fund_code: c}
}

// —— 显示格式 ——

/** 净值四位小数；null 或 <=0 都是「—」。 */
export const navText = (v: number | null): string => (v == null || v <= 0 ? '—' : v.toFixed(4))

/** 涨跌两位带符号；未知「—」，真实 0 写 0.00%。 */
export const growthText = (v: number | null): string =>
  v == null ? '—' : (v > 0 ? '+' : '') + v.toFixed(2) + '%'

/** 规模（亿）：两位小数；未知「—」。 */
export const scaleText = (v: number | null): string => (v == null ? '—' : v.toFixed(2))

/** 占比（十大持仓）：两位小数 + %；未知「—」。 */
export const ratioText = (v: number | null): string => (v == null ? '—' : v.toFixed(2) + '%')

/** 价格：两位小数；null 或 <=0 都是「—」。 */
export const priceText = (v: number | null): string => (v == null || v <= 0 ? '—' : v.toFixed(2))

// —— 基金自选卡片 ——

export interface FundBasicIn {
  fullName?: string
  type?: string
  company?: string
  manager?: string
  scale?: string | number | null
  netUnitValue?: number | null
  netUnitValueDate?: string
  netEstimatedUnit?: number | null
  netEstimatedRate?: number | null
  netGrowth1?: number | null
  netGrowth3?: number | null
  netGrowth6?: number | null
  netGrowth12?: number | null
  netGrowth36?: number | null
  netGrowth60?: number | null
  netGrowthYTD?: number | null
  netGrowthAll?: number | null
}

export interface FundFollowIn {
  code?: string
  name?: string
  netUnitValue?: number | null
  netUnitValueDate?: string
  netEstimatedUnit?: number | null
  netEstimatedUnitTime?: string
  netAccumulated?: number | null
  netEstimatedRate?: number | null
  netActualRate?: number | null
  fundBasic?: FundBasicIn | null
}

export interface GrowthTag {
  key: string
  label: string
  value: number | null
}

export interface FundCard {
  code: string
  name: string
  type: string | null
  company: string | null
  manager: string | null
  /** 规模（亿） */
  scale: number | null
  /** 单位净值（实际净值） */
  nav: number | null
  navDate: string | null
  accumulated: number | null
  /** 估算净值 / 场内实时价 */
  estimate: number | null
  estimateRate: number | null
  estimateTime: string | null
  /** 昨日净值（算实际涨跌用） */
  prevNav: number | null
  /** 实际涨跌：优先后端 netActualRate，没有就用 (净值/前一日净值 - 1) 算 */
  actualRate: number | null
  onExchange: boolean
  growths: GrowthTag[]
}

const GROWTH_FIELDS: readonly {key: keyof FundBasicIn; label: string}[] = [
  {key: 'netGrowth1', label: '近1月'},
  {key: 'netGrowth3', label: '近3月'},
  {key: 'netGrowth6', label: '近6月'},
  {key: 'netGrowth12', label: '近1年'},
  {key: 'netGrowth36', label: '近3年'},
  {key: 'netGrowth60', label: '近5年'},
  {key: 'netGrowthYTD', label: '今年来'},
  {key: 'netGrowthAll', label: '成立来'},
]

function actualRateOf(nav: number | null, prev: number | null, given: number | null): number | null {
  if (given != null) return given
  if (nav == null || prev == null || prev <= 0) return null
  return Number((((nav - prev) / prev) * 100).toFixed(2))
}

/** 自选一张卡：顶层字段优先，缺了退到 fundBasic（复盘版 `info.x || info.fundBasic?.x` 同义），
 *  但 **null 不当 0**：两处都缺就是「—」。 */
export function cardFrom(m: FundFollowIn | null | undefined): FundCard | null {
  const code = text(m?.code)
  if (!code) return null
  const top = (m ?? {}) as Record<string, unknown>
  const b = m?.fundBasic ?? null
  // 顶层优先，缺了退到 fundBasic；两处都没有就是 undefined → num() 给 null（不当 0）
  const pick = (k: string): unknown => top[k] ?? (b as Record<string, unknown> | null)?.[k]
  const nav = num(pick('netUnitValue'))
  const prev = num(top.netUnitValuePrev)
  return {
    code,
    name: text(b?.fullName) ?? text(m?.name) ?? code,
    type: text(b?.type),
    company: text(b?.company),
    manager: text(b?.manager),
    scale: num(b?.scale),
    nav,
    navDate: text(pick('netUnitValueDate')),
    accumulated: num(pick('netAccumulated')),
    estimate: num(pick('netEstimatedUnit')),
    estimateRate: num(pick('netEstimatedRate')),
    estimateTime: text(pick('netEstimatedUnitTime')),
    prevNav: prev,
    actualRate: actualRateOf(nav, prev, num(m?.netActualRate)),
    onExchange: isOnExchangeFund(code),
    growths: GROWTH_FIELDS.map(({key, label}) => ({key: String(key), label, value: num(b?.[key])})),
  }
}

export const cardsFrom = (items: unknown): FundCard[] =>
  Array.isArray(items) ? (items as FundFollowIn[]).map(cardFrom).filter((c): c is FundCard => !!c) : []

// —— 基金排行 ——

export interface FundRankIn {
  code?: string
  name?: string
  netValueDate?: string
  netUnitValue?: number | null
  netAccumulated?: number | null
  dailyGrowth?: number | null
  weekGrowth?: number | null
  monthGrowth?: number | null
  threeMonthGrowth?: number | null
  sixMonthGrowth?: number | null
  yearGrowth?: number | null
  twoYearGrowth?: number | null
  threeYearGrowth?: number | null
  ytdGrowth?: number | null
  sinceInception?: number | null
  establishDate?: string
  purchasable?: boolean
  scale?: number | null
  fundTypeDetail?: string
}

export interface FundRankRow {
  code: string
  name: string
  typeDetail: string | null
  navDate: string | null
  nav: number | null
  accumulated: number | null
  growth: Record<string, number | null>
  establishDate: string | null
  purchasable: boolean
  scale: number | null
}

/** 排行行里的涨跌列：键与表头一致（daily/week/month/threeMonth/sixMonth/year/threeYear/ytd/sinceInception）。 */
export const RANK_GROWTH_COLS: readonly {key: string; label: string; field: string}[] = [
  {key: 'daily', label: '日涨幅', field: 'rzdf'},
  {key: 'week', label: '近1周', field: 'zzf'},
  {key: 'month', label: '近1月', field: '1yzf'},
  {key: 'threeMonth', label: '近3月', field: '3yzf'},
  {key: 'sixMonth', label: '近6月', field: '6yzf'},
  {key: 'year', label: '近1年', field: '1nzf'},
  {key: 'threeYear', label: '近3年', field: '3nzf'},
  {key: 'ytd', label: '今年来', field: 'jnzf'},
  {key: 'sinceInception', label: '成立来', field: 'lnzf'},
]

export function rankRowFrom(m: FundRankIn | null | undefined): FundRankRow | null {
  const code = text(m?.code)
  if (!code) return null
  return {
    code,
    name: text(m?.name) ?? code,
    typeDetail: text(m?.fundTypeDetail),
    navDate: text(m?.netValueDate),
    nav: num(m?.netUnitValue),
    accumulated: num(m?.netAccumulated),
    growth: {
      daily: num(m?.dailyGrowth),
      week: num(m?.weekGrowth),
      month: num(m?.monthGrowth),
      threeMonth: num(m?.threeMonthGrowth),
      sixMonth: num(m?.sixMonthGrowth),
      year: num(m?.yearGrowth),
      twoYear: num(m?.twoYearGrowth),
      threeYear: num(m?.threeYearGrowth),
      ytd: num(m?.ytdGrowth),
      sinceInception: num(m?.sinceInception),
    },
    establishDate: text(m?.establishDate),
    purchasable: m?.purchasable === true,
    scale: num(m?.scale),
  }
}

export const rankRowsFrom = (items: unknown): FundRankRow[] =>
  Array.isArray(items) ? (items as FundRankIn[]).map(rankRowFrom).filter((r): r is FundRankRow => !!r) : []

/** 排行结果 → 分页信息（Go 回的是 FundRankingResult，取不到就是 0 页）。 */
export function pagingOf(res: unknown): {total: number; pages: number; page: number} {
  const r = (res ?? {}) as {totalCount?: unknown; totalPages?: unknown; pageIndex?: unknown}
  return {
    total: Math.max(0, Math.trunc(num(r.totalCount) ?? 0)),
    pages: Math.max(0, Math.trunc(num(r.totalPages) ?? 0)),
    page: Math.max(1, Math.trunc(num(r.pageIndex) ?? 1)),
  }
}

// —— 十大持仓 ——

export interface HoldingIn {
  rank?: number
  stockCode?: string
  stockName?: string
  ratio?: number | null
  shares?: string
  marketCap?: string
  quarter?: string
  price?: number | null
  changeRate?: number | null
  market?: string
}

export interface HoldingRow {
  rank: number
  code: string
  name: string
  ratio: number | null
  price: number | null
  changeRate: number | null
  quarter: string | null
  market: string | null
}

export const holdingsFrom = (items: unknown): HoldingRow[] =>
  Array.isArray(items)
    ? (items as HoldingIn[]).map((h, i) => ({
        rank: Number.isFinite(Number(h?.rank)) ? Number(h?.rank) : i + 1,
        code: text(h?.stockCode) ?? '',
        name: text(h?.stockName) ?? text(h?.stockCode) ?? '',
        ratio: num(h?.ratio),
        price: num(h?.price),
        changeRate: num(h?.changeRate),
        quarter: text(h?.quarter),
        market: text(h?.market),
      }))
    : []

// —— 历史净值 ——

export interface HistoryIn {
  date?: string
  netValue?: number | null
  accumValue?: number | null
  dailyGrowth?: number | null
  buyStatus?: string
  sellStatus?: string
}

export interface HistoryRow {
  date: string
  netValue: number | null
  accumValue: number | null
  dailyGrowth: number | null
  buyStatus: string | null
  sellStatus: string | null
}

export const HISTORY_ROWS = 30

/** 近 30 条历史净值：净值 <=0 或缺失按未知（「—」），不写 0。 */
export const historyFrom = (items: unknown): HistoryRow[] =>
  Array.isArray(items)
    ? (items as HistoryIn[]).map(h => {
        const nav = num(h?.netValue)
        const acc = num(h?.accumValue)
        return {
          date: text(h?.date) ?? '',
          netValue: nav != null && nav > 0 ? nav : null,
          accumValue: acc != null && acc > 0 ? acc : null,
          dailyGrowth: num(h?.dailyGrowth),
          buyStatus: text(h?.buyStatus),
          sellStatus: text(h?.sellStatus),
        }
      })
    : []

// —— 历史净值弹窗里的多周期 K 线 ——

export type FundKlt = '101' | '102' | '103'

export const FUND_PERIODS: readonly {klt: FundKlt; label: string; limit: number}[] = [
  {klt: '101', label: '日', limit: 250},
  {klt: '102', label: '周', limit: 160},
  {klt: '103', label: '月', limit: 120},
]

export const fundKltOf = (v: unknown): FundKlt => {
  const s = String(v ?? '').trim()
  return s === '102' || s === '103' ? s : '101'
}

export const periodOfFundKlt = (klt: FundKlt) => FUND_PERIODS.find(p => p.klt === klt) ?? FUND_PERIODS[0]

export interface BarIn {
  day?: string
  open?: string
  close?: string
  high?: string
  low?: string
  volume?: string
}

export interface Bar {
  day: string
  open: number | null
  close: number | null
  high: number | null
  low: number | null
  volume: number | null
}

/** K 线：值都是字符串（缺失空串）；day 取日期部分（周/月档由 Go 聚合后仍是日期）。 */
export const barsFrom = (items: unknown): Bar[] =>
  Array.isArray(items)
    ? (items as BarIn[])
        .map(b => ({
          day: String(b?.day ?? '').split(' ')[0],
          open: num(b?.open),
          close: num(b?.close),
          high: num(b?.high),
          low: num(b?.low),
          volume: num(b?.volume),
        }))
        .filter(b => !!b.day)
    : []

// —— 关注 / 取关的回执 ——

export type FollowOutcome = 'ok' | 'duplicate' | 'fail'

/** Go 的回执是中文串：只有「关注成功 / 取消关注成功」算成功；
 *  「已经关注了」是幂等成功（不报错、也不新增）；其余一律算失败，不假装成功。 */
export function followOutcome(result: unknown): FollowOutcome {
  const s = String(result ?? '').trim()
  if (s === '关注成功' || s === '取消关注成功' || s === '移除成功') return 'ok'
  if (s === '已经关注了') return 'duplicate'
  return 'fail'
}

// ---------------- 排行表列预算（前端视图层规范 §4.1） ----------------

export interface RankCol {
  key: string
  label: string
  /** 可点表头排序的字段名（接口里的字段） */
  field?: string
  left?: boolean
}

// 缩容按整列收：先收类型/规模（最右两列），再按周期从长到短收成长列；名称与净值不裁半个字，不出横向滚动条。
// 阈值按 §4.1 由 planColumns 算，不手写累计和——旧的手写只加了净值 78、漏掉常驻的「操作」104，
// 196 宽时名称只剩 14，就是「缩小的时候基金名称不显示」的取值来源。
export const FUND_BUDGET = planColumns([
  // 主列：name——任何宽度都保留（内容最小 64px）
  {key: 'name', main: true},
  // 操作列（关注/持仓/详情）常驻：不参与收列，但每一档预算都要算上它
  {key: 'ops', width: 104, always: true},
  {key: 'nav', width: 78, keep: 1},
  {key: 'daily', width: 70, keep: 2},
  {key: 'ytd', width: 72, keep: 3},
  {key: 'month', width: 68, keep: 4},
  {key: 'threeMonth', width: 68, keep: 5},
  {key: 'acc', width: 78, keep: 6},
  {key: 'week', width: 68, keep: 7},
  {key: 'sixMonth', width: 68, keep: 8},
  {key: 'year', width: 68, keep: 9},
  {key: 'threeYear', width: 68, keep: 10},
  {key: 'sinceInception', width: 72, keep: 11},
  {key: 'scale', width: 66, keep: 12},
  {key: 'type', width: 72, keep: 13},
])

/** 排行表的列（顺序即表头顺序，照复盘版）：只声明语义，宽度与可见档全由 FUND_BUDGET 决定。 */
export const RANK_COLS: readonly RankCol[] = [
  {key: 'name', label: '基金', left: true},
  {key: 'nav', label: '单位净值', field: 'dwjz'},
  {key: 'acc', label: '累计净值', field: 'ljjz'},
  {key: 'daily', label: '日涨幅', field: 'rzdf'},
  {key: 'week', label: '近1周', field: '1yzf'},
  {key: 'month', label: '近1月', field: '1yzf'},
  {key: 'threeMonth', label: '近3月', field: '3yzf'},
  {key: 'sixMonth', label: '近6月', field: '6yzf'},
  {key: 'year', label: '近1年', field: '1nzf'},
  {key: 'threeYear', label: '近3年', field: '3nzf'},
  {key: 'ytd', label: '今年来', field: 'jnzf'},
  {key: 'sinceInception', label: '成立来', field: 'lnzf'},
  {key: 'scale', label: '规模', field: 'gm'},
  {key: 'type', label: '类型'},
]
