// 板块上下文看板的纯计算（《看板信息架构》第三节）：线上包 → 视图要的形状。
// 无 React、无 DOM——node --experimental-strip-types 可直接单测。
//
// 口径：数字一律「未知与 0 分开」；时点只用 Go 给的 as_of / fetched_at，不自己拼。

import type {BoardContextWire, BoardMemberWire, MinuteSparksWire, FundFlowHistoryPacket} from '../../core/boardContextWire'
import {finite} from '../../views/scale.ts'
import {sessionX, type SeriesPoint} from '../../views/series.ts'

export type MemberSort = 'pct' | 'main' | 'amount'
export const MEMBER_SORTS: readonly {key: MemberSort; label: string}[] = [
  {key: 'pct', label: '涨幅'},
  {key: 'main', label: '主力'},
  {key: 'amount', label: '成交'},
]
export function memberSortOf(v: unknown): MemberSort {
  return v === 'main' || v === 'amount' ? v : 'pct'
}

/** 同组小图一次最多画多少只（与 Go MinuteSparkLimit 一致；更多的看成分股表）。 */
export const SPARK_LIMIT = 40

export interface Member {
  code: string
  name: string
  price: number | null
  preClose: number | null
  changePct: number | null
  amount: number | null
  turnover: number | null
  mainNet: number | null
  limitUp: boolean
  broken: boolean
  boardCount: number | null
  reason: string | null
}

export interface BoardCtx {
  code: string
  name: string
  kind: 'industry' | 'concept' | null
  tradeDate: string
  phase: string
  asOf: string | null
  fetchedAt: string | null
  provider: string | null
  quote: {
    price: number | null
    changePct: number | null
    mainNet: number | null
    mainPct: number | null
    upCount: number | null
    downCount: number | null
    amount: number | null
    leader: string | null
    leaderPct: number | null
  } | null
  amountAvg20: number | null
  amountRatio: number | null
  amountNote: string | null
  trendDate: string | null
  trend: SeriesPoint[]
  flow: SeriesPoint[]
  days: {date: string; changePct: number | null; amount: number | null; mainNet: number | null}[]
  fundFlowHistory: FundFlowHistoryPacket | null
  members: Member[]
  memberTotal: number
  memberStatus: string
  summary: {count: number; up: number; down: number; flat: number; follow: number; limitUp: number; broken: number}
  events: {time: string | null; kind: string; dir: 'up' | 'down' | null; code: string | null; name: string | null; text: string}[]
  errors: Record<string, string>
}

const text = (v: unknown): string | null => {
  const s = typeof v === 'string' ? v.trim() : ''
  return s || null
}
const int = (v: unknown): number => (typeof v === 'number' && Number.isFinite(v) ? Math.max(0, Math.round(v)) : 0)

function memberOf(m: BoardMemberWire): Member {
  return {
    code: String(m.code ?? '').toLowerCase(),
    name: String(m.name ?? ''),
    price: finite(m.price),
    preClose: finite(m.pre_close),
    changePct: finite(m.change_pct),
    amount: finite(m.amount),
    turnover: finite(m.turnover),
    mainNet: finite(m.main_net),
    limitUp: m.limit_up === true,
    broken: m.broken === true,
    boardCount: finite(m.board_count),
    reason: text(m.reason),
  }
}

/** 日期对齐仅负责呈现；资金值直接消费 CLI/MCP 同一回包，不由日 K 的成败决定。 */
export function historyDaysOf(w: BoardContextWire): BoardCtx['days'] {
  const packet = w.fund_flow_history
  const days = new Map((w.days ?? []).map(d => [d.date, {
    date: String(d.date ?? ''), changePct: finite(d.change_pct), amount: finite(d.amount),
    mainNet: packet ? null : finite(d.main_net),
  }]))
  const data = packet?.status === 'unavailable' ? null : packet?.data
  const ensure = (date: string) => {
    if (!days.has(date)) days.set(date, {date, changePct: null, amount: null, mainNet: null})
    return days.get(date)!
  }
  for (const date of data?.current_state?.missing_dates ?? []) ensure(date)
  for (const date of data?.current_state?.calendar_unknown_dates ?? []) ensure(date)
  for (const row of data?.process ?? []) ensure(row.date).mainNet = finite(row.net_inflow)
  return [...days.values()].sort((a, b) => a.date.localeCompare(b.date)).slice(-15)
}

export function fundFlowDayHints(c: BoardCtx): string[] {
  const data = c.fundFlowHistory?.data
  const rows = new Map((data?.process ?? []).map(row => [row.date, row]))
  return c.days.map(day => {
    const row = rows.get(day.date)
    if (!row) return c.fundFlowHistory ? '该日没有可用资金归档' : ''
    return `${row.complete ? '收盘后采集' : '盘中采集，非全天终值'}${row.fetched_at ? ` · 取于 ${row.fetched_at}` : ''}`
  })
}

/** 线上包 → 视图模型。数组字段缺失按空数组（Go 侧取不到时本来就给空数组，这里只防旧包）。 */
export function boardCtxOf(w: BoardContextWire): BoardCtx {
  const q = w.quote
  const s = w.summary ?? ({} as BoardContextWire['summary'])
  return {
    code: String(w.code ?? ''),
    name: String(w.name ?? ''),
    kind: w.kind === 'industry' || w.kind === 'concept' ? w.kind : null,
    tradeDate: String(w.trade_date ?? ''),
    phase: String(w.phase ?? ''),
    asOf: text(w.as_of),
    fetchedAt: text(w.fetched_at),
    provider: text(w.provider),
    quote: q ? {
      price: finite(q.price), changePct: finite(q.change_pct), mainNet: finite(q.main_net), mainPct: finite(q.main_pct),
      upCount: finite(q.up_count), downCount: finite(q.down_count), amount: finite(q.amount),
      leader: text(q.leader), leaderPct: finite(q.leader_pct),
    } : null,
    amountAvg20: finite(w.amount_avg20),
    amountRatio: finite(w.amount_ratio),
    amountNote: text(w.amount_note),
    trendDate: text(w.trend_date),
    trend: (w.trend ?? []).flatMap(p => {
      const x = sessionX(p.time)
      return x == null ? [] : [{x, y: finite(p.pct)}]
    }),
    flow: (w.flow ?? []).flatMap(p => {
      const x = sessionX(p.time)
      return x == null ? [] : [{x, y: finite(p.main_net)}]
    }),
    days: historyDaysOf(w),
    fundFlowHistory: w.fund_flow_history ?? null,
    members: (w.members ?? []).map(memberOf),
    memberTotal: int(w.member_total),
    memberStatus: String(w.member_status ?? ''),
    summary: {
      count: int(s.count), up: int(s.up), down: int(s.down), flat: int(s.flat),
      follow: int(s.follow), limitUp: int(s.limit_up), broken: int(s.broken),
    },
    events: (w.events ?? []).map(e => ({
      time: text(e.time), kind: String(e.kind ?? ''), dir: e.dir === 'up' || e.dir === 'down' ? e.dir : null,
      code: text(e.code), name: text(e.name), text: String(e.text ?? ''),
    })),
    errors: {...(w.errors ?? {}), ...Object.fromEntries(Object.entries(w.fund_flow_history?.errors ?? {}).map(([key, value]) => [`fund_flow_history.${key}`, value]))},
  }
}

/** 成分股排序：降序，未知排最后；同值保持原顺序。 */
export function sortMembers(members: readonly Member[], key: MemberSort): Member[] {
  const pick = (m: Member) => (key === 'main' ? m.mainNet : key === 'amount' ? m.amount : m.changePct)
  return members
    .map((m, i) => ({m, i, v: pick(m)}))
    .sort((a, b) => (a.v == null ? (b.v == null ? a.i - b.i : 1) : b.v == null ? -1 : b.v - a.v || a.i - b.i))
    .map(x => x.m)
}

/** 分时小图使用行情源回包里的交易时刻和同日昨收。 */
export function sparkSeries(sparks: MinuteSparksWire | null, tradeDate: string): Map<string, SeriesPoint[]> {
  const out = new Map<string, SeriesPoint[]>()
  for (const it of sparks?.items ?? []) {
    if (it.date !== tradeDate) continue
    const preClose = finite(it.pre_close)
    const series: SeriesPoint[] = []
    for (const point of it.points ?? []) {
      const x = sessionX(point.time)
      if (x == null) continue
      const price = finite(point.price)
      series.push({x, y: preClose != null && preClose > 0 && price != null && price > 0 ? (price / preClose - 1) * 100 : null})
    }
    out.set(it.code.toLowerCase(), series)
  }
  return out
}

/** 整组小图共用的纵轴半幅：覆盖已知涨幅，A 股涨跌停内取好读的档（2/5/10/20/30）。 */
export function sparkHalf(series: Iterable<readonly SeriesPoint[]>, members: readonly Member[]): number {
  let m = 0
  for (const s of series) for (const p of s) if (p.y != null) m = Math.max(m, Math.abs(p.y))
  for (const x of members) if (x.changePct != null) m = Math.max(m, Math.abs(x.changePct))
  // 留 0.2 的余量：涨停常见 10.01%、20.02% 这种四舍五入后的数，不该因此跳到下一档
  for (const step of [2, 5, 10, 20, 30]) if (m <= step + 0.2) return step
  return Math.ceil(m / 10) * 10
}

/** 一句话读法（不经模型，纯数据）：此刻涨幅、资金方向、跟风与涨停、量能，以及价资背离。 */
export function readingOf(c: BoardCtx): string[] {
  const out: string[] = []
  const q = c.quote
  if (q?.changePct != null && q.mainNet != null && q.changePct > 0 && q.mainNet < 0) out.push('涨而主力净流出')
  if (q?.changePct != null && q.mainNet != null && q.changePct < 0 && q.mainNet > 0) out.push('跌而主力净流入')
  // 涨跌家数优先用板块行情自带的（覆盖全部成分股），没有再用成分股统计
  const up = q?.upCount ?? (c.summary.count ? c.summary.up : null)
  const down = q?.downCount ?? (c.summary.count ? c.summary.down : null)
  if (up != null && down != null && up + down > 0 && q?.changePct != null && q.changePct > 1 && up / (up + down) < 0.5) {
    out.push('涨幅靠少数票撑着，过半成分股在跌')
  }
  if (c.summary.follow >= 5) out.push(`跟风 ${c.summary.follow} 家（涨 >3%）`)
  if (c.summary.limitUp > 0) out.push(`涨停 ${c.summary.limitUp}${c.summary.broken ? ` · 炸板 ${c.summary.broken}` : ''}`)
  if (c.amountRatio != null) {
    if (c.amountRatio >= 1.5) out.push(`放量：成交额为 20 日均值 ${c.amountRatio.toFixed(1)} 倍`)
    else if (c.amountRatio <= 0.6 && c.phase === 'closed') out.push(`缩量：成交额为 20 日均值 ${c.amountRatio.toFixed(1)} 倍`)
  }
  return out
}
