// 资金流向的「线族 / 热力」两种画法（《看板信息架构》盘中「钱去哪了」）：Go GetBoardFlowLines 的线上包 →
// 每个板块一条 5 分钟主力累计线、每 15 分钟的变化、拐头标记。纯计算，可直接单测。

import type {BoardFlowLinesWire} from '../../core/intradayWire'
import {bucketDeltas, sessionX, type SeriesPoint} from '../../views/series.ts'
import {finite} from '../../views/scale.ts'

/** 线族里上色的前几名（流入、流出各几条） */
export const EMPHASIS = 3
/** 热力格一列是几个 5 分钟格（15 分钟） */
export const HEAT_STEP = 3

export interface FlowBoard {
  code: string
  name: string
  side: 'in' | 'out'
  rank: number
  last: number
  points: SeriesPoint[]
  /** 每 15 分钟的净流入变化（元） */
  deltas: (number | null)[]
  /** 主线资金拐头 / 流出板块资金回流 */
  turn: 'down' | 'up' | null
  /** 连续流入（正）/流出（负）的交易日数；后端没给为 null */
  streak: number | null
}

export interface FlowModel {
  kind: string
  date: string
  asOf: string | null
  note: string | null
  boards: FlowBoard[]
  heatCols: string[]
}

/** 拐头：流入板块最近一段转为净流出、而之前两段都在流入；流出板块反过来叫回流。 */
export function turnOf(side: 'in' | 'out', deltas: readonly (number | null)[]): 'down' | 'up' | null {
  const n = deltas.length
  if (n < 3) return null
  const [a, b, c] = [deltas[n - 3], deltas[n - 2], deltas[n - 1]]
  if (a == null || b == null || c == null) return null
  if (side === 'in' && a > 0 && b > 0 && c < 0) return 'down'
  if (side === 'out' && a < 0 && b < 0 && c > 0) return 'up'
  return null
}

export function flowModel(w: BoardFlowLinesWire): FlowModel {
  const times = w.times ?? []
  const xs = times.map(sessionX)
  const board = (side: 'in' | 'out') => (l: NonNullable<BoardFlowLinesWire['inflow']>[number], rank: number): FlowBoard => {
    const values = (l.values ?? []).map(v => finite(v))
    const deltas = bucketDeltas(values, HEAT_STEP)
    return {
      code: String(l.code ?? ''), name: String(l.name ?? ''), side, rank, last: finite(l.last) ?? 0,
      points: values.flatMap((y, i) => (xs[i] == null ? [] : [{x: xs[i] as number, y}])),
      deltas, turn: turnOf(side, deltas),
      streak: typeof l.streak === 'number' && Number.isFinite(l.streak) && l.streak !== 0 ? l.streak : null,
    }
  }
  // 热力格的列：每 15 分钟一列，列名是这一段最后一格的钟点（最后不足一段也算一列）
  const heatCols: string[] = []
  for (let i = 0; i < times.length; i++) if ((i + 1) % HEAT_STEP === 0 || i === times.length - 1) heatCols.push(times[i])
  return {
    kind: String(w.kind ?? ''),
    date: String(w.date ?? ''),
    asOf: typeof w.as_of === 'string' && w.as_of ? w.as_of : null,
    note: w.note || null,
    boards: [...(w.inflow ?? []).map(board('in')), ...(w.outflow ?? []).map(board('out'))],
    heatCols,
  }
}

/** 线色：流入前 3、流出前 3 上色，深浅随名次；其余是灰色背景线。 */
export function emphasisCls(b: FlowBoard): string | undefined {
  if (b.rank >= EMPHASIS) return undefined
  const shade = ['', 'opacity-80', 'opacity-60'][b.rank]
  return `${b.side === 'in' ? 'text-up' : 'text-down'} ${shade}`.trim()
}

export interface Divergence {
  code: string
  name: string
  flag: '涨而资金出' | '跌而资金进'
  changePct: number
  mainNet: number
}

/** 价资背离：线族里的板块，涨幅（来自板块排行）与主力方向相反的挑出来，按主力净额绝对值排序。 */
export function divergences(boards: readonly FlowBoard[], quotes: ReadonlyMap<string, number | null>): Divergence[] {
  const out: Divergence[] = []
  for (const b of boards) {
    const pct = quotes.get(b.code)
    if (pct == null || b.last === 0) continue
    if (pct > 0 && b.last < 0) out.push({code: b.code, name: b.name, flag: '涨而资金出', changePct: pct, mainNet: b.last})
    else if (pct < 0 && b.last > 0) out.push({code: b.code, name: b.name, flag: '跌而资金进', changePct: pct, mainNet: b.last})
  }
  return out.sort((a, b) => Math.abs(b.mainNet) - Math.abs(a.mainNet))
}

/** 连续天数的短文案：连 3 日流入 / 连 2 日流出；只有今天这一天（±1）不写。 */
export function streakText(n: number | null): string | null {
  if (n == null || Math.abs(n) < 2) return null
  return `连 ${Math.abs(n)} 日${n > 0 ? '流入' : '流出'}`
}
