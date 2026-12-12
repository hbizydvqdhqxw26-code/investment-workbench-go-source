// 资金方向（《可视化组件规划》③ 双极条列表）：板块主力净流入的两头，以中线为零画在同一把标尺上，
// 每行带一句依据（涨幅、主力净占比、领涨股），价格与资金方向相反的标出来（象限气泡里的背离象限）。
// 数据复用板块组件的两条取数（主力净额降序 / 升序，GetBoardRank(type, 'main', asc, 100)），不另打接口。
// 纯函数、无 React：node --experimental-strip-types 可直接单测。

import {fmtRate, fmtYi} from '../../lib/format.ts'

export type FlowKind = 'industry' | 'concept'

/** 与板块组件同一份行形状里本视图用到的字段（未知为 null，不补 0）。 */
export interface FlowBoardRow {
  code: string
  name: string
  changePct: number | null
  mainNet: number | null
  mainPct: number | null
  leader: string | null
  leaderPct: number | null
}

export type FlowFlag = '涨而资金出' | '跌而资金进' | null

export interface FlowRow {
  code: string
  name: string
  mainNet: number
  /** 「涨幅 +2.10% · 主力净占比 +4.20% · 领涨 某某 +9.98%」 */
  basis: string
  flag: FlowFlag
}

export interface FlowLists {
  inflow: FlowRow[]
  outflow: FlowRow[]
  /** 两头共用的标尺：可见行主力净额的最大绝对值 */
  maxAbs: number
}

export const FLOW_TOP_N = 8

export function flowKindOf(v: unknown): FlowKind {
  return v === 'concept' ? 'concept' : 'industry'
}

export function flowFlag(changePct: number | null, mainNet: number | null): FlowFlag {
  if (changePct == null || mainNet == null) return null
  if (changePct > 0 && mainNet < 0) return '涨而资金出'
  if (changePct < 0 && mainNet > 0) return '跌而资金进'
  return null
}

/** 带符号的百分数（涨幅、净占比是变化量，正数要带 +）；未知「—」。 */
const signed = (v: number | null): string => (v != null && v > 0 ? '+' : '') + fmtRate(v)

function basisOf(r: FlowBoardRow): string {
  const parts = [`涨幅 ${signed(r.changePct)}`, `主力净占比 ${signed(r.mainPct)}`]
  if (r.leader) parts.push(`领涨 ${r.leader} ${signed(r.leaderPct)}`)
  return parts.join(' · ')
}

function toRow(r: FlowBoardRow): FlowRow {
  return {code: r.code, name: r.name, mainNet: r.mainNet as number, basis: basisOf(r), flag: flowFlag(r.changePct, r.mainNet)}
}

/** desc：按主力净额降序的一批；asc：升序的一批。各取一头 n 行；主力净额未知的行不进列表。 */
export function flowLists(desc: readonly FlowBoardRow[] | null, asc: readonly FlowBoardRow[] | null, n = FLOW_TOP_N): FlowLists {
  const known = (r: FlowBoardRow) => r.mainNet != null && Number.isFinite(r.mainNet)
  const inflow = (desc ?? []).filter(r => known(r) && (r.mainNet as number) > 0).slice(0, n).map(toRow)
  const outflow = (asc ?? []).filter(r => known(r) && (r.mainNet as number) < 0).slice(0, n).map(toRow)
  const maxAbs = Math.max(0, ...inflow.map(r => Math.abs(r.mainNet)), ...outflow.map(r => Math.abs(r.mainNet)))
  return {inflow, outflow, maxAbs}
}

export const moneyText = (v: number): string => (v > 0 ? '+' : '') + fmtYi(v)
