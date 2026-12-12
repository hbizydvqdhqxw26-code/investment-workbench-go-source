import type {TradingRecordItemWire, TradingRecordStatisticsWire} from '../../core/backend'
import {BASE_UNITS} from '../../core/units.ts'
import {codeWithMarket, num, type Unit} from '../../lib/contract.ts'

/** 一条交易记录（本地面板的行形状）。键名与 Go `wb_trading_records` 的行同义（snake_case 由 index 出包时补）。 */
export interface TradeRow {
  id: number
  code: string
  name: string
  direction: string
  price: number | null
  /** 数量（股）：Go `Amount = Price × Volume` 自证 */
  shares: number | null
  amount: number | null
  fee: number | null
  /** 成交时刻，本地显示用 `MM-DD HH:mm` */
  time: string
  /** 成交时刻，包内用 `YYYY-MM-DD HH:mm`（与 Go `wbTradingRecords` 的 trading_time 同一格式） */
  rawTime: string
  reason: string | null
  mindset: string | null
  stopLoss: number | null
  takeProfit: number | null
  /** 行内价格与性质（C11）：close=交易日收盘 / quote=盘中报价 / snapshot=库内快照 / trade=回退成交价 */
  close: number | null
  closeKind: string | null
  closeDate: string | null
  closeSource: string | null
  profit: number | null
  profitPct: number | null
  profitKnown: boolean
}

function strOrNull(v: unknown): string | null {
  return typeof v === 'string' && v.trim() ? v.trim() : null
}

/** RFC3339 → 两种文本（本机时区）：界面 `MM-DD HH:mm`、包内 `YYYY-MM-DD HH:mm`。
 *  解析不了就原样截 16 位，不编一个时间。 */
function timeText(v: unknown): {short: string; raw: string} {
  const s = typeof v === 'string' ? v : ''
  if (!s) return {short: '—', raw: ''}
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) return {short: s.slice(0, 16), raw: s.slice(0, 16)}
  const p = (n: number) => String(n).padStart(2, '0')
  const md = `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
  return {short: md, raw: `${d.getFullYear()}-${md}`}
}

/** 线上形状 → 行。基础字段没有 json tag（按 Go 字段名来），行内价格/盈亏是驼峰：两种都收，
 *  缺的留 null（未知不当 0）。 */
export function rowsFrom(list: readonly TradingRecordItemWire[]): TradeRow[] {
  const out: TradeRow[] = []
  for (const r of list) {
    const code = strOrNull(r.StockCode ?? r.stockCode) ?? ''
    const name = strOrNull(r.StockName ?? r.stockName) ?? ''
    if (!code && !name) continue
    const t = timeText(r.TradingTime ?? r.tradingTime)
    out.push({
      id: typeof r.ID === 'number' ? r.ID : out.length,
      code,
      name,
      direction: strOrNull(r.Direction ?? r.direction) ?? '',
      price: num(r.Price ?? r.price),
      shares: num(r.Volume ?? r.volume),
      amount: num(r.Amount ?? r.amount),
      fee: num(r.Fee ?? r.fee),
      time: t.short,
      rawTime: t.raw,
      reason: strOrNull(r.Reason ?? r.reason),
      mindset: strOrNull(r.Mindset ?? r.mindset),
      stopLoss: num(r.StopLossPrice ?? r.stopLossPrice),
      takeProfit: num(r.TakeProfitPrice ?? r.takeProfitPrice),
      close: num(r.closePrice),
      closeKind: strOrNull(r.closePriceKind),
      closeDate: strOrNull(r.closePriceDate),
      closeSource: strOrNull(r.closePriceSource),
      profit: num(r.profitAmount),
      profitPct: num(r.profitPercent),
      profitKnown: r.profitKnown !== false,
    })
  }
  return out
}

/** 统计字段精简成面板要显示的那几个（其余原样进包给模型）。 */
export interface TradeStats {
  totalProfit: number | null
  profitRate: number | null
  holdingsAmount: number | null
  currentValue: number | null
  stockCount: number | null
  todayProfit: number | null
  valuationState: string | null
  /** 缺报价的持仓（原写法）与原因：界面要把它们点名，不能只写「覆盖不全」 */
  unpricedCodes: string[]
  unpricedCount: number | null
  valuationErrors: Record<string, string>
  /** 估值覆盖：false 时上面的市值/合计盈亏/收益率各自不是全组合口径（C11） */
  currentValueKnown: boolean
  totalProfitKnown: boolean
  profitRateKnown: boolean
}

export function statsFrom(s: TradingRecordStatisticsWire | null): TradeStats | null {
  if (!s) return null
  const v = s.valuation
  return {
    totalProfit: num(s.totalProfit),
    profitRate: num(s.profitRate),
    holdingsAmount: num(s.holdingsAmount),
    currentValue: num(s.currentValue),
    stockCount: num(s.stockCount),
    todayProfit: num(s.todayProfit),
    valuationState: v ? String(v.state ?? '') : null,
    unpricedCodes: Array.isArray(v?.unpricedCodes) ? v.unpricedCodes.map(String) : [],
    unpricedCount: num(v?.unpricedCount),
    valuationErrors: v?.errors && typeof v.errors === 'object' ? {...v.errors} : {},
    currentValueKnown: v?.currentValueKnown !== false,
    totalProfitKnown: v?.totalProfitKnown !== false,
    profitRateKnown: v?.profitRateKnown !== false,
  }
}

/** 一行交给模型的样子：键名逐条对齐 Go `wbTradingRecords`（close_kind / close_date / close_source /
 *  profit_known 与界面同源），未知一律 null，真实 0 照留 0。 */
export function recordPacket(r: TradeRow) {
  return {
    code: r.code ? codeWithMarket(r.code) : null,
    name: r.name || null,
    direction: r.direction || null,
    price: r.price,
    volume: r.shares,
    amount: r.amount,
    fee: r.fee,
    trading_time: r.rawTime || null,
    reason: r.reason,
    mindset: r.mindset,
    stop_loss: r.stopLoss,
    take_profit: r.takeProfit,
    close: r.close,
    profit: r.profit,
    profit_pct: r.profitPct,
    close_kind: r.closeKind,
    close_date: r.closeDate,
    close_source: r.closeSource,
    profit_known: r.profitKnown,
  }
}

/** 单位：键与本包字段同名。数量在这张表里是**股**——Go `Amount = Price × Volume`
 *  （backend/data/stock_data_api.go:2927）自证，词表里「股」是合法取值；不用通用表的「手」。 */
export const UNITS: Record<string, Unit> = {
  price: BASE_UNITS.price,
  volume: '股',
  amount: BASE_UNITS.amount,
  fee: '元',
  stop_loss: '元',
  take_profit: '元',
  close: '元',
  profit: '元',
  profit_pct: BASE_UNITS.pct,
}

export const TRADES_LIMIT = 20

export interface TradesFilter {
  keyword: string
  direction: '' | '买入' | '卖出'
  start: string
  end: string
}

export const EMPTY_FILTER: TradesFilter = {keyword: '', direction: '', start: '', end: ''}

/** 缓存键：四个过滤条件都进键（只改排序/分页不换键） */
export function tradesKey(f: TradesFilter): string {
  return `trades:${f.keyword}|${f.direction}|${f.start}|${f.end}`
}

export function filterOf(params: Record<string, unknown> | undefined): TradesFilter {
  const dir = params?.direction
  return {
    keyword: typeof params?.keyword === 'string' ? params.keyword : '',
    direction: dir === '买入' || dir === '卖出' ? dir : '',
    start: typeof params?.start === 'string' ? params.start : '',
    end: typeof params?.end === 'string' ? params.end : '',
  }
}
