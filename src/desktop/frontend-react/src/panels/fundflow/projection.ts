// 资金流向的取数与共享投影（迁移序 15）：一条页签/排序/日期一个 feed，视图与 snapshot() 读同一份。
// 数据侧 Go 全都有（app.go:3690 GetMoneyRankSina、app_common.go:857/847 板块 Top/序列、
// :882/872 概念 Top/序列）；行业页签复用板块组件的 GetBoardRank（东财行业板块），这里只做形状归一。

import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {pollMs} from '../../core/trading'
import {normalizeAsOf} from '../../lib/contract'
import {peekBoard, useBoard, type BoardData} from '../board/projection'
import {
  boardFlowSeriesFrom, flowRowsOf, industryBoardSort, industryRowsOfBoard, kindLabel, seriesFrom, stockRowsOf, ymd,
  type FlowKind, type FlowRow, type IndustryRow, type IndustrySort, type SeriesPoint, type StockRow, type StockSort,
} from './model'
import {flowModel, type FlowModel} from './flowLines'

export interface IndustryData {
  rows: IndustryRow[]
  note: string | null
  asOf: string | null
  provider: string | null
  total: number | null
}

export interface StockData {
  rows: StockRow[]
  note: string | null
  asOf: string | null
}

export interface TopData {
  rows: FlowRow[]
  note: string | null
  asOf: null
  collectedAt: string | null
  /** 实际提供数据的采集日（YYYY-MM-DD）：今天还没采集时后端回退到最近交易日 */
  actualDate: string | null
}

export interface SeriesData {
  code: string
  date: string
  points: SeriesPoint[]
  note: string | null
  asOf: null
  collectedAt: string | null
  /** 实际提供数据的采集日（YYYY-MM-DD）：今天还没采集时后端回退到最近交易日 */
  actualDate: string | null
}

/** snap_time（YYYY-MM-DD HH:MM:SS）→ 采集日。 */
const dayOf = (at: string | null): string | null => (at && at.includes(' ') ? at.slice(0, 10) : null)

function latestCollection(list: readonly {snapTime?: unknown}[]): string | null {
  let latest: string | null = null
  for (const item of list) {
    const time = normalizeAsOf(item.snapTime)
    if (time?.includes(' ') && (!latest || time > latest)) latest = time
  }
  return latest
}

// —— 行业（东财行业板块排行：涨幅 / 主力净额）——
// 与板块组件、资金方向共用 board:industry:<sort>:desc 这一条投影：同一时间只取一次，
// 行里带 BK 代码，点行直接联动成分股，不再按名字反查板块字典。

function industryDataOf(d: BoardData | null | undefined): IndustryData | null {
  if (!d) return null
  const rows = industryRowsOfBoard(d.rows)
  return {
    rows,
    note: rows.length ? d.sourceError : '东财行业板块排行没有记录',
    asOf: d.asOf,
    provider: d.provider,
    total: d.total,
  }
}

export function useIndustry(sort: IndustrySort, active: boolean): FeedState<IndustryData> {
  const f = useBoard('industry', industryBoardSort(sort), false, active)
  return {...f, data: industryDataOf(f.data)}
}

export const peekIndustry = (sort: IndustrySort): FeedState<IndustryData> => {
  const f = peekBoard('industry', industryBoardSort(sort), false)
  return {...f, data: industryDataOf(f.data)}
}

// —— 个股（四个排序）——

export async function loadStock(sort: StockSort): Promise<{data: StockData; asOf: string | null; partial: string | null}> {
  const res = await backend().GetMoneyRankSina(sort)
  if (!Array.isArray(res)) throw new Error('个股资金排名接口没有返回数组')
  const rows = stockRowsOf(res)
  const note = rows.length ? null : '个股资金排名没有记录'
  return {data: {rows, note, asOf: null}, asOf: null, partial: null}
}

export const stockKey = (sort: StockSort) => `fundflow:stock:${sort}`

export function useStock(sort: StockSort, active: boolean): FeedState<StockData> {
  return useFeed<StockData>(active ? stockKey(sort) : null, () => loadStock(sort), () => pollMs(60000, 600000))
}

export const peekStock = (sort: StockSort): FeedState<StockData> => peekFeed<StockData>(stockKey(sort))

// —— 板块 / 概念：按日期取当日最新一次的 Top ——

export const topKey = (kind: FlowKind, date: string) => `fundflow:top:${kind}:${date}`

export async function loadTop(kind: FlowKind, date: string): Promise<FeedResult<TopData>> {
  const list = kind === 'concept'
    ? await backend().GetConceptFundFlowTopListByDate(date, 1000)
    : await backend().GetBKFundFlowTopListByDate(date, 1000)
  if (!Array.isArray(list)) throw new Error('板块资金排名接口没有返回数组')
  const rows = flowRowsOf(list)
  const collectedAt = latestCollection(rows)
  const actualDate = dayOf(collectedAt)
  const note = rows.length
    ? (actualDate && actualDate !== date ? `${date} 还没有采集，显示最近交易日 ${actualDate} 的榜单` : null)
    : date + ' 没有本地' + kindLabel(kind) + '资金采集记录'
  return {data: {rows, note, asOf: null, collectedAt, actualDate}, asOf: null, fetchedAt: collectedAt}
}

export function useTop(kind: FlowKind, date: string, active: boolean): FeedState<TopData> {
  // 当天盘中一分钟一取；历史日期不会再变，半小时对一次就够（切回去立刻重取）
  const interval = () => (date === ymd() ? pollMs(60000, 600000) : 1800000)
  return useFeed<TopData>(active ? topKey(kind, date) : null, () => loadTop(kind, date), interval)
}

export const peekTop = (kind: FlowKind, date: string): FeedState<TopData> => peekFeed<TopData>(topKey(kind, date))

// —— 板块 / 概念的当日分时演变序列 ——

async function readSeriesRows(kind: FlowKind, code: string, date: string) {
  const list = kind === 'concept'
    ? await backend().GetConceptFundFlowListByDate(code, date)
    : await backend().GetBKFundFlowListByDate(code, date)
  if (!Array.isArray(list)) throw new Error('板块资金流向序列接口没有返回数组')
  return list
}

export async function loadSeries(kind: FlowKind, code: string, date: string): Promise<FeedResult<SeriesData>> {
  const list = await readSeriesRows(kind, code, date)
  const points = seriesFrom(list)
  const collectedAt = latestCollection(list)
  const actualDate = dayOf(collectedAt)
  const note = points.length
    ? (actualDate && actualDate !== date ? `${date} 还没有采集，显示最近交易日 ${actualDate} 的分时` : null)
    : code + ' 在 ' + date + ' 没有可显示的分时采集记录'
  return {data: {code, date, points, note, asOf: null, collectedAt, actualDate}, asOf: null, fetchedAt: collectedAt}
}

// 已知价格交易日时严格同日。价格无日期时直接读取资金采集，日期取有效快照。
const boardSeriesKey = (kind: FlowKind, code: string, date: string | null) => `fundflow:board-series:${kind}:${code}:${date ?? 'latest'}`

async function loadBoardSeries(kind: FlowKind, code: string, date: string | null): Promise<FeedResult<SeriesData>> {
  const requestedDate = date ?? ymd()
  const list = await readSeriesRows(kind, code, requestedDate)
  const {points, collectedAt, otherDate} = boardFlowSeriesFrom(list, code, date)
  const actualDate = dayOf(collectedAt)
  const note = points.length
    ? null
    : otherDate
      ? `${date} 无同日资金采集，来源返回 ${otherDate}`
      : `${requestedDate} 无资金采集记录`
  return {
    data: {code, date: date ?? actualDate ?? requestedDate, points, note, asOf: null, collectedAt, actualDate},
    asOf: null,
    fetchedAt: collectedAt,
  }
}

export function useBoardSeries(kind: FlowKind, code: string, date: string | null): FeedState<SeriesData> {
  return useFeed<SeriesData>(
    boardSeriesKey(kind, code, date),
    () => loadBoardSeries(kind, code, date),
    () => !date || date === ymd() ? pollMs(60000, 600000) : 1800000,
  )
}

export const peekBoardSeries = (kind: FlowKind, code: string, date: string | null): FeedState<SeriesData> =>
  peekFeed<SeriesData>(boardSeriesKey(kind, code, date))

/** 给命令用的 Top 行包（snake_case，与 Go 的 json 形状一致）。 */
export function topRowPacket(r: FlowRow) {
  return {code: r.code, name: r.name, net_inflow: r.netInflow, snap_time: r.snapTime || null}
}

/** 给命令用的序列包：点值已过滤到 9:29 之后、按时间升序；缺失点不入包（不补 0）。 */
export function seriesPacket(d: SeriesData) {
  return {
    code: d.code,
    date: d.date,
    actual_date: d.actualDate,
    points: d.points.map(p => ({time: p.time, net_inflow: p.value})),
    as_of: d.asOf,
    collected_at: d.collectedAt,
    note: d.note,
  }
}

// —— 线族 / 热力（GetBoardFlowLines：本机资金快照，流入、流出各前 N 的板块主力累计，5 分钟对齐）——
export type FlowLinesKind = 'industry' | 'concept'
/** 线族每边取几条：前 3 上色、其余灰色作背景，8 条够看出「是不是一枝独秀」 */
export const FLOW_TOP = 8
const flowLinesKey = (kind: FlowLinesKind) => `intraday:flowlines:${kind}`

async function loadFlowLines(kind: FlowLinesKind): Promise<FeedResult<FlowModel>> {
  const res = await backend().GetBoardFlowLines!(kind, FLOW_TOP)
  if (res?.error) throw new Error(res.error)
  const m = flowModel(res)
  return {data: m, asOf: normalizeAsOf(m.asOf), fetchedAt: normalizeAsOf(res?.fetched_at), partial: m.note}
}

export function useFlowLines(kind: FlowLinesKind, active = true): FeedState<FlowModel> {
  return useFeed<FlowModel>(active ? flowLinesKey(kind) : null, () => loadFlowLines(kind), () => pollMs(60000, 600000))
}
export const peekFlowLines = (kind: FlowLinesKind) => peekFeed<FlowModel>(flowLinesKey(kind))
