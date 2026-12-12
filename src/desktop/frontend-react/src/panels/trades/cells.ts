import {dirClass, fmtMoney, fmtPct, fmtPrice, fmtSigned} from '../../lib/format.ts'
import type {TradeRow, TradeStats} from './model.ts'

// 交易记录的展示文本（C11）：未知一律「—」，真实 0 照写 0；close_kind 与估值覆盖必须在界面上看得见。
// 视图只做绑定，判定都在这里——`node --experimental-strip-types` 可直接单测（trades.test.mjs）。

const dash = '—'

/** C11 行内价格性质：close=交易日收盘 / quote=盘中实时报价 / snapshot=库内已核验快照 / trade=回退成交价。 */
export const CLOSE_KIND_LABEL: Record<string, string> = {
  close: '收盘',
  quote: '报价',
  snapshot: '快照',
  trade: '成交价',
}

/** 行内价格：值 + 性质（性质未知就只写值，不猜）。 */
export function closeText(r: TradeRow): string {
  if (r.close == null) return dash
  const label = r.closeKind ? CLOSE_KIND_LABEL[r.closeKind] ?? r.closeKind : ''
  return label ? `${fmtPrice(r.close)} ${label}` : fmtPrice(r.close)
}

/** 行内价格的 hover 说明：日期、来源与「回退成交价」的含义。 */
export function closeHint(r: TradeRow): string {
  if (r.close == null) return '这一行没有行内价格'
  const label = r.closeKind ? CLOSE_KIND_LABEL[r.closeKind] ?? r.closeKind : '性质未知'
  const day = r.closeDate ? ` · ${r.closeDate}` : ''
  const src = r.closeSource ? ` · 来源 ${r.closeSource}` : ''
  if (r.closeKind === 'trade') return `成交价（回退）${day}${src}：取不到行情，这一行的盈亏按成交价算，不是真实盈亏`
  return `${label}${day}${src}`
}

/** 盈亏：profitKnown=false 一律「—」（原因见 profitHint），真实 0 写 0.00——两者不可互换。 */
export function profitText(r: TradeRow): string {
  return r.profitKnown ? fmtSigned(r.profit) : dash
}

export function profitPctText(r: TradeRow): string {
  return r.profitKnown ? fmtPct(r.profitPct) : dash
}

/** 盈亏未知时的原因（已知时没有 hint）。 */
export function profitHint(r: TradeRow): string | undefined {
  if (r.profitKnown) return undefined
  return r.closeKind === 'trade'
    ? '盈亏未知：取不到行情，按回退成交价计算，不是真实盈亏（profit_known=false）'
    : '盈亏未知：这一行没有可用的行情估值价（profit_known=false）'
}

export function sharesText(v: number | null): string {
  if (v == null) return dash
  // 数量是股（Go `Amount = Price × Volume` 自证）：显示原数，不折算成「手」冒充别的口径
  return v.toLocaleString('en-US', {maximumFractionDigits: 2})
}

export interface StatCell {
  label: string
  text: string
  tone?: string
  hint?: string
}

/** 估值覆盖的一句话：缺报价的持仓点名（含原因），说清哪个数值不是全组合口径。 */
export function valuationLine(s: TradeStats | null): string | null {
  if (!s || !s.valuationState) return null
  const codes = s.unpricedCodes
  const n = s.unpricedCount ?? codes.length
  if (s.valuationState === 'ok' && n === 0) return '估值覆盖：全部持仓都有行情报价'
  const named = codes.length
    ? `（${codes.map(c => s.valuationErrors[c] ? `${c} ${s.valuationErrors[c]}` : c).join('、')}）`
    : ''
  const head = s.valuationState === 'unavailable'
    ? `估值不可用：${n} 只持仓都没有报价${named}`
    : `估值覆盖不全：${n} 只持仓缺报价${named}`
  return `${head}；市值、合计盈亏与收益率只按已估值持仓计算`
}

function valuationReason(s: TradeStats): string {
  const n = s.unpricedCount ?? s.unpricedCodes.length
  const state = s.valuationState ?? '未知'
  return n > 0 ? `估值覆盖不全（${state}，${n} 只缺报价）` : `估值覆盖不全（${state}）`
}

/** 统计条四格：未知写「—」，覆盖不全时说明只覆盖已估值部分，不把缺的当 0。 */
export function statsCells(s: TradeStats | null): StatCell[] {
  if (!s) {
    return [
      {label: '浮动盈亏', text: dash},
      {label: '收益率', text: dash},
      {label: '持仓市值', text: dash},
      {label: '持仓数', text: dash},
    ]
  }
  return [
    {
      label: '浮动盈亏',
      text: s.totalProfitKnown ? fmtSigned(s.totalProfit) : dash,
      tone: s.totalProfitKnown ? dirClass(s.totalProfit) : undefined,
      hint: s.totalProfitKnown
        ? '已平仓 + 持仓浮盈（本地账本口径）'
        : `${valuationReason(s)}，合计盈亏只覆盖已估值持仓`,
    },
    {
      label: '收益率',
      text: s.profitRateKnown ? fmtPct(s.profitRate) : dash,
      tone: s.profitRateKnown ? dirClass(s.profitRate) : undefined,
      hint: s.profitRateKnown ? '分母为已估值持仓的成本' : `${valuationReason(s)}，收益率不可用`,
    },
    {
      label: '持仓市值',
      text: s.currentValueKnown ? fmtMoney(s.currentValue) : dash,
      hint: s.currentValueKnown ? undefined : `${valuationReason(s)}，市值不是全组合口径`,
    },
    {label: '持仓数', text: s.stockCount == null ? dash : String(s.stockCount)},
  ]
}
