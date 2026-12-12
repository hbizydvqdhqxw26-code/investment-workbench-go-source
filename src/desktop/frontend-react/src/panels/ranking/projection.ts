import {backend, type MarketRankRow} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {SNAPSHOT_BUILDING_TEXT, SNAPSHOT_TIMEOUT_MS, buildingError} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {num} from '../../lib/format'
import {normalizeAsOf} from '../../lib/contract'

// 榜单投影（复盘版 RankingPanel.vue 的同一条取数）：GetMarketRank({field, asc, limit:100})。
// 数据来自 Go 进程内的全市场快照（代码表 30 分钟、行情 15 秒），多个榜单同时打开也只打一轮行情。
// 单位：amount / main_net / float_mv = 元，change_pct / main_net_pct / turnover / speed = 百分数。
// 未知（后端没有该字段）留 null，不写 0；真实 0 照常参与排序与显示。

/** 排序来源：与复盘版 `rankFields.js` 的项与顺序一致，key 就是 MarketRankRequest.field。 */
export const RANK_FIELDS = [
  {key: 'change_pct', label: '涨幅'},
  {key: 'speed', label: '涨速'},
  {key: 'turnover', label: '换手'},
  {key: 'volume_ratio', label: '量比'},
  {key: 'amount', label: '成交额'},
  {key: 'main_net', label: '主力净额'},
  {key: 'main_net_pct', label: '主力占比'},
  {key: 'price', label: '现价'},
  {key: 'float_mv', label: '流通市值'},
] as const

export type RankField = (typeof RANK_FIELDS)[number]['key']

export function isRankField(v: unknown): v is RankField {
  return RANK_FIELDS.some(f => f.key === v)
}

export function defaultRankField(v: unknown): RankField {
  return isRankField(v) ? v : 'change_pct'
}

/** 一行榜单。字段名转成 TS 惯用写法，取值已归一成 number | null。 */
export interface RankRow {
  code: string
  name: string
  price: number | null
  preClose: number | null
  changePct: number | null
  speed: number | null
  volume: number | null
  turnover: number | null
  volumeRatio: number | null
  amount: number | null
  totalMv: number | null
  floatMv: number | null
  mainNet: number | null
  mainNetPct: number | null
  industry: string | null
  board: string | null
  isSt: boolean
  /** 该行行情时点（源给的原文） */
  asOf: string | null
}

export interface RankData {
  rows: RankRow[]
  field: RankField
  asc: boolean
  /** 代码表数量；null = 后端没给 */
  universe: number | null
  /** 本轮取到行情的数量 */
  quoted: number | null
  /** 过滤后参与排序的数量 */
  matched: number | null
  /** 行情时点（源给的原文）；取不到为 null */
  asOf: string | null
  /** 后端给的取数时刻（不进 as_of，只在包里如实转交） */
  fetchedAt: string | null
  /** 本轮刷新失败、沿用上一轮快照 */
  stale: boolean
  /** 后端随包回来的错误原文（有缓存时只提示，不清行） */
  sourceError: string | null
}

const text = (v: unknown): string | null => {
  const s = String(v ?? '').trim()
  return s || null
}

export function rowFrom(r: MarketRankRow): RankRow {
  return {
    code: String(r.code ?? ''),
    name: String(r.name ?? ''),
    price: num(r.price),
    preClose: num(r.pre_close),
    changePct: num(r.change_pct),
    speed: num(r.speed),
    volume: num(r.volume),
    turnover: num(r.turnover),
    volumeRatio: num(r.volume_ratio),
    amount: num(r.amount),
    totalMv: num(r.total_mv),
    floatMv: num(r.float_mv),
    mainNet: num(r.main_net),
    mainNetPct: num(r.main_net_pct),
    industry: text(r.industry),
    board: text(r.board),
    isSt: !!r.is_st,
    asOf: text(r.as_of),
  }
}

/** 取数：空榜 + quoted=0 且没有 error = 快照还在建，报进度而不是给一张「0 行」的榜单（R-WB-160：走加载态）。
 *  后端给了 error 但仍有行（stale）→ 照常出行，partial 带上原文。 */
export async function loadRank(
  field: RankField,
  asc: boolean,
): Promise<FeedResult<RankData>> {
  const res = await backend().GetMarketRank({field, asc, limit: 100})
  const rows = Array.isArray(res?.rows) ? res.rows.map(rowFrom) : []
  const quoted = num(res?.quoted)
  const data: RankData = {
    rows,
    field: isRankField(res?.field) ? res.field : field,
    asc: !!res?.asc,
    universe: num(res?.universe),
    quoted,
    matched: num(res?.matched),
    asOf: text(res?.as_of),
    fetchedAt: normalizeAsOf(res?.fetched_at),
    stale: !!res?.stale,
    sourceError: text(res?.error),
  }
  if (!rows.length && !quoted && !data.sourceError) {
    throw buildingError(SNAPSHOT_BUILDING_TEXT)
  }
  if (!rows.length && data.sourceError && !data.stale) throw new Error(data.sourceError)
  return {data, asOf: data.asOf, partial: data.sourceError, retryError: data.stale ? data.sourceError : null,
    stale: data.stale, fetchedAt: data.fetchedAt}
}

/** 每个「来源 + 方向」各一条 feed：换来源立刻按新 key 取数，旧 key 没人订阅就不再轮询。
 *  复盘版 15 秒、盘后 300 秒；请求序号防「换排序后旧请求晚到」的作用由 key 本身承担。
 *  单次上限 60 秒：冷启动要同步建全市场快照，实测 25.4～33.6 秒（R-WB-160）。 */
export function rankKey(field: RankField, asc: boolean): string {
  return `rank:${field}:${asc ? 'asc' : 'desc'}`
}

export function useRank(field: RankField, asc: boolean): FeedState<RankData> {
  const key = rankKey(field, asc)
  return useFeed<RankData>(key, () => loadRank(field, asc), () => pollMs(15000, 300000), SNAPSHOT_TIMEOUT_MS)
}

export const peekRank = (field: RankField, asc: boolean) => peekFeed<RankData>(rankKey(field, asc))

/** 6 位代码：名称列右侧显示用。 */
export function shortCode(code: string): string {
  return String(code || '').replace(/^(sh|sz|bj)/i, '')
}

/** 交给模型的 data：键名与 Go `wb_market_rank` 的 data 相同（契约 §4 合一）。
 *  rows 与 Go 行同构（面板上 11 列用到的字段一个不少），模型看包里的数与屏幕上看到的能对上。 */
export function rankPacketData(d: RankData | null) {
  if (!d) return null
  return {
    units: {
      price: '元', amount: '元', main_net: '元', float_mv: '元', total_mv: '元', volume: '手',
      pct: '百分数（3.5 表示 3.5%）',
    },
    field: d.field,
    asc: d.asc,
    rows: d.rows.map(r => ({
      code: r.code,
      name: r.name,
      price: r.price,
      pre_close: r.preClose,
      change_pct: r.changePct,
      speed: r.speed,
      volume: r.volume,
      amount: r.amount,
      turnover: r.turnover,
      volume_ratio: r.volumeRatio,
      total_mv: r.totalMv,
      float_mv: r.floatMv,
      main_net: r.mainNet,
      main_net_pct: r.mainNetPct,
      industry: r.industry,
      board: r.board,
      is_st: r.isSt,
      as_of: r.asOf,
    })),
    universe: d.universe,
    quoted: d.quoted,
    matched: d.matched,
    stale: d.stale,
    fetched_at: d.fetchedAt,
  }
}
