import type {BoardRow} from '../../../panels/board/projection'
import type {FlowModel} from '../../../panels/fundflow/flowLines'
import {divergences, streakText} from '../../../panels/fundflow/flowLines'
import {moneyYi, type StockRow} from '../../../panels/fundflow/model'

export type FlowDivergenceFlag = '涨而资金出' | '跌而资金进' | null

export interface EnrichedBoardFlowRow {
  code: string
  name: string
  changePct: number | null
  mainNet: number
  mainPct: number | null
  superLargeNet: number | null
  upCount: number | null
  downCount: number | null
  leader: string | null
  leaderPct: number | null
  flag: FlowDivergenceFlag
}

export interface BipolarBoardLists {
  inflow: EnrichedBoardFlowRow[]
  outflow: EnrichedBoardFlowRow[]
  maxAbs: number
  divCount: number
  inflowSum: number
  outflowSum: number
}

export function boardDivergenceFlag(changePct: number | null, mainNet: number | null): FlowDivergenceFlag {
  if (changePct == null || mainNet == null) return null
  if (changePct >= 1.0 && mainNet < 0) return '涨而资金出'
  if (changePct <= -1.0 && mainNet > 0) return '跌而资金进'
  return null
}

/** 合并行业/概念主力净流入与净流出两头，保留超大单净额、涨跌家数与领涨股（不再丢弃）。 */
export function buildBipolarBoards(
  descRows: readonly BoardRow[] | null | undefined,
  ascRows: readonly BoardRow[] | null | undefined,
  limit = 8,
): BipolarBoardLists {
  const toRow = (r: BoardRow): EnrichedBoardFlowRow => ({
    code: r.code,
    name: r.name,
    changePct: r.changePct,
    mainNet: r.mainNet as number,
    mainPct: r.mainPct,
    superLargeNet: r.superLargeNet,
    upCount: r.upCount,
    downCount: r.downCount,
    leader: r.leader,
    leaderPct: r.leaderPct,
    flag: boardDivergenceFlag(r.changePct, r.mainNet),
  })

  const inflow = (descRows ?? [])
    .filter(r => r.mainNet != null && Number.isFinite(r.mainNet) && r.mainNet > 0)
    .slice(0, limit)
    .map(toRow)
  const outflow = (ascRows ?? [])
    .filter(r => r.mainNet != null && Number.isFinite(r.mainNet) && r.mainNet < 0)
    .slice(0, limit)
    .map(toRow)

  const maxAbs = Math.max(
    1,
    ...inflow.map(r => Math.abs(r.mainNet)),
    ...outflow.map(r => Math.abs(r.mainNet)),
  )
  const divCount = [...inflow, ...outflow].filter(r => r.flag != null).length
  const inflowSum = inflow.reduce((s, r) => s + r.mainNet, 0)
  const outflowSum = outflow.reduce((s, r) => s + r.mainNet, 0)

  return {inflow, outflow, maxAbs, divCount, inflowSum, outflowSum}
}

export interface FlowSignalBadge {
  key: string
  code: string
  name: string
  text: string
  tone: 'warn' | 'up' | 'down'
  detail: string
}

/** 从盘中 5 分钟资金流模型提炼顶部增量信号：
 * - 双极列表页本身已展示行内背离，顶部仅保留「15分拐头/回流」与「多日连流」；
 * - 轨迹/热力图不含涨跌幅，补充展示「价资背离」信号。 */
export function buildFlowSignalBadges(
  model: FlowModel | null | undefined,
  quoteRows?: readonly BoardRow[] | null | undefined,
  includeDivergence = false,
): FlowSignalBadge[] {
  if (!model?.boards.length) return []
  const out: FlowSignalBadge[] = []
  const seen = new Set<string>()
  const fmtSigned = (v: number) => `${v > 0 ? '+' : ''}${moneyYi(v)}`

  for (const b of model.boards) {
    if (!b.turn) continue
    const lastDelta = b.deltas[b.deltas.length - 1] ?? 0
    seen.add(b.code)
    out.push({
      key: `turn:${b.code}`,
      code: b.code,
      name: b.name,
      text: b.turn === 'down' ? `${b.name} 拐头流出` : `${b.name} 资金回流`,
      tone: 'warn',
      detail: `近 15 分钟主力净变化 ${fmtSigned(lastDelta)}`,
    })
    if (out.length >= 2) break
  }

  if (includeDivergence) {
    const quoteMap = new Map((quoteRows ?? []).map(q => [q.code, q.changePct]))
    for (const d of divergences(model.boards, quoteMap).slice(0, 2)) {
      if (seen.has(d.code)) continue
      seen.add(d.code)
      out.push({
        key: `div:${d.code}`,
        code: d.code,
        name: d.name,
        text: `${d.name} ${d.flag}`,
        tone: 'warn',
        detail: `涨幅 ${d.changePct > 0 ? '+' : ''}${d.changePct.toFixed(2)}% · 主力 ${fmtSigned(d.mainNet)}`,
      })
    }
  }

  const streaks = model.boards
    .flatMap(b => {
      const txt = streakText(b.streak)
      return txt ? [{code: b.code, name: b.name, txt, n: Math.abs(b.streak ?? 0), up: (b.streak ?? 0) > 0}] : []
    })
    .sort((a, b) => b.n - a.n)

  for (const s of streaks) {
    if (out.length >= (includeDivergence ? 5 : 4)) break
    if (seen.has(s.code)) continue
    seen.add(s.code)
    out.push({
      key: `str:${s.code}`,
      code: s.code,
      name: s.name,
      text: `${s.name} ${s.txt}`,
      tone: s.up ? 'up' : 'down',
      detail: `连续多日资金${s.up ? '净流入' : '净流出'}`,
    })
  }

  return out
}

export type StockBattleTag = '筹码集中' | '主力派发' | '合力净买' | '合力净卖' | null

/** 识别个股「主力 vs 散户」对垒结构（唤醒 StockRow 里已解析的 mainNet 与 retailNet）。 */
export function stockBattleTag(r: StockRow): StockBattleTag {
  const m = r.mainNet
  const ret = r.retailNet
  if (m == null || ret == null) return null
  if (m > 0 && ret < 0) return '筹码集中'
  if (m < 0 && ret > 0) return '主力派发'
  if (m > 0 && ret > 0) return '合力净买'
  if (m < 0 && ret < 0) return '合力净卖'
  return null
}

/** 紧凑带符号亿元文案。 */
export function signedYi(yuan: number | null): string {
  if (yuan == null || !Number.isFinite(yuan)) return '—'
  return `${yuan > 0 ? '+' : ''}${moneyYi(yuan)}`
}
