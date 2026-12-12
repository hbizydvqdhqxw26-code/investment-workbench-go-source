// 龙虎榜 / 机构 / 游资三榜（WB-PORT-LHB-FE，迁移清单序 14）的纯逻辑：默认交易日、行映射、上榜原因过滤、
// 列头排序、席位与汇总的归一、窄格列规则。不碰 DOM/React；数值与日期只用 lib 的唯一实现，
// 本模块不另写同义函数（R-WB-204），Node 的 --experimental-strip-types 可直接跑单测。
import {planColumns} from '../../lib/tableCols.ts'
import {codeWithMarket, num} from '../../lib/contract.ts'
import {shanghaiClock} from '../../lib/tradingWindow.ts'

const str = (v: unknown): string => (typeof v === 'string' ? v.trim() : typeof v === 'number' ? String(v) : '')

export function resolveLhbTabs(params?: Record<string, unknown>): {tab: 'rank' | 'summary'; sub: 'hot' | 'inst'} {
  return {
    tab: params?.tab === 'rank' ? 'rank' : 'summary',
    sub: params?.sub === 'inst' ? 'inst' : 'hot',
  }
}

// ---------------- 交易日 ----------------

/**
 * 默认查询的交易日，与 Go `data.LatestLhbTradeDate()` 同口径：东财龙虎榜交易日收盘后约 17 点发布，
 * 当天 17 点后取今天，否则向前跳过周末取上一个工作日（节假日本地判断不了，与 Go 一样交给空榜兜底）。
 * 只按本地时钟算，不请求后端。
 */
export function latestLhbDate(now = new Date()): string {
  const sh = shanghaiClock(now)
  const d = new Date(Date.UTC(sh.year, sh.month - 1, sh.day))
  if (!(sh.hour >= 17 && sh.weekday >= 1 && sh.weekday <= 5)) d.setUTCDate(d.getUTCDate() - 1)
  while (d.getUTCDay() === 0 || d.getUTCDay() === 6) d.setUTCDate(d.getUTCDate() - 1)
  const y = d.getUTCFullYear()
  const m = String(d.getUTCMonth() + 1).padStart(2, '0')
  const day = String(d.getUTCDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

/** 日期框只接受 YYYY-MM-DD；空值/坏值回退到默认交易日（不把 '' 当今天）。
 *  默认值是这个面板的交易日口径，不是 lib dateParam 的「本机日期」，所以单独命名、不复用。 */
export function lhbDateParam(raw: unknown, now = new Date()): string {
  const s = str(raw)
  return /^\d{4}-\d{2}-\d{2}$/.test(s) ? s : latestLhbDate(now)
}

// ---------------- 龙虎榜一行 ----------------

export interface LhbRow {
  /** 行稳定键：同一只股票可能因不同原因上同一天的榜，日期+代码+原因才是唯一的一行 */
  key: string
  /** 6 位代码（SECURITY_CODE；旧宿主没有就从 SECUCODE 拆） */
  code6: string
  /** 带市场前缀的展示代码，如 sz002241（与自选/日K 的代码写法一致） */
  code: string
  name: string
  tradeDate: string
  closePrice: number | null
  /** 当日涨跌幅（百分数） */
  changeRate: number | null
  /** 龙虎榜净买额、买入额、卖出额、成交额（元） */
  netAmt: number | null
  buyAmt: number | null
  sellAmt: number | null
  dealAmt: number | null
  /** 净买额占总成交额比例（百分数，DEAL_NET_RATIO） */
  netRatio: number | null
  /** 换手率（百分数） */
  turnoverRate: number | null
  /** 流通市值（元） */
  freeMarketCap: number | null
  reason: string
}

/** 东财 SECUCODE "002241.SZ" → {code6:'002241', code:'sz002241'}；认不出的原样小写，不猜市场。 */
export function splitSecucode(secucode: string): {code6: string; code: string} {
  const s = secucode.trim()
  const parts = s.split('.')
  if (parts.length >= 2) {
    const mkt = parts[1].toLowerCase()
    return {code6: parts[0], code: mkt + parts[0]}
  }
  const low = s.toLowerCase()
  return {code6: low.replace(/^(sh|sz|bj)/, ''), code: low}
}

/** 板块属性短签（与 DragonTigerCard 对齐：创业板/科创板/北交所标出短签，主板不标以省视觉噪音）。 */
export function boardTagOf(codeOr6: string): {label: '创' | '科' | '北'; kind: 'cy' | 'kc' | 'bj'} | null {
  const c6 = codeOr6.trim().toLowerCase().replace(/^(sh|sz|bj)/, '').replace(/\.(sh|sz|bj)$/, '')
  if (/^30[01]/.test(c6)) return {label: '创', kind: 'cy'}
  if (/^68[89]/.test(c6)) return {label: '科', kind: 'kc'}
  if (/^(43|83|87|92)/.test(c6) || /^bj/i.test(codeOr6.trim())) return {label: '北', kind: 'bj'}
  return null
}

/** 是否为三日累计榜期（东财 EXPLANATION 含「三个交易日」或「3个交易日」）。 */
export function isMultiDayReason(reason: string): boolean {
  return /三个交易日|3个交易日|三日|3日/.test(reason)
}

/** LongTigerRank 一行 → 视图一行。没有代码的行丢掉（连点都联不了，留着只会误点）。 */
export function rowFrom(raw: unknown): LhbRow | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const secucode = str(r.SECUCODE)
  const code6 = str(r.SECURITY_CODE) || splitSecucode(secucode).code6
  if (!code6) return null
  const {code} = splitSecucode(secucode || code6)
  const tradeDate = str(r.TRADE_DATE).slice(0, 10)
  const reason = str(r.EXPLANATION) || str(r.EXPLAIN)
  const netAmt = num(r.BILLBOARD_NET_AMT)
  const dealAmt = num(r.BILLBOARD_DEAL_AMT)
  const rawNetRatio = num(r.DEAL_NET_RATIO)
  const netRatio = rawNetRatio != null
    ? rawNetRatio
    : (netAmt != null && dealAmt != null && dealAmt > 0 ? Math.round((netAmt / dealAmt) * 10000) / 100 : null)
  return {
    key: `${tradeDate}|${code6}|${reason}`,
    code6,
    code,
    name: str(r.SECURITY_NAME_ABBR) || code6,
    tradeDate,
    closePrice: num(r.CLOSE_PRICE),
    changeRate: num(r.CHANGE_RATE),
    netAmt,
    buyAmt: num(r.BILLBOARD_BUY_AMT),
    sellAmt: num(r.BILLBOARD_SELL_AMT),
    dealAmt,
    netRatio,
    turnoverRate: num(r.TURNOVERRATE),
    freeMarketCap: num(r.FREE_MARKET_CAP),
    reason,
  }
}

export function rowsFrom(raw: unknown): LhbRow[] {
  if (!Array.isArray(raw)) return []
  const out: LhbRow[] = []
  for (const item of raw) {
    const row = rowFrom(item)
    if (row) out.push(row)
  }
  return out
}

/** 上榜原因下拉的候选：按出现顺序去重，空原因不占一项。 */
export function reasonsOf(rows: readonly LhbRow[]): string[] {
  const seen = new Set<string>()
  for (const r of rows) if (r.reason) seen.add(r.reason)
  return [...seen]
}

/** 原因过滤：'' 表示不过滤（复盘版 clearable 的下拉同义）。 */
export function filterByReason(rows: readonly LhbRow[], reason: string): LhbRow[] {
  return reason ? rows.filter(r => r.reason === reason) : [...rows]
}

// ---------------- 列头排序 ----------------

export type SortKey = 'name' | 'close' | 'change' | 'net' | 'netRatio' | 'buy' | 'sell' | 'deal' | 'turnover' | 'mv'

/** 列定义（顺序即表头顺序，照复盘版 LongTigerRankList：代码/名称/收盘价/涨跌幅/净买额/买入额/卖出额/成交额/换手率/流通市值/上榜原因）。 */
export interface LhbCol {
  key: SortKey | 'code' | 'reason'
  label: string
  /** 可点表头排序 */
  sortable?: boolean
  left?: boolean
  title?: string
}

/** 存量列预算契约（保留供单测与旧列序口径核对）：主列 82 + Σ(keep≤k 的列宽)。 */
export const LHB_BUDGET = planColumns([
  {key: 'name', main: true},
  {key: 'net', width: 86, keep: 1},
  {key: 'change', width: 66, keep: 2},
  {key: 'code', width: 84, keep: 3},
  {key: 'close', width: 70, keep: 4},
  {key: 'turnover', width: 62, keep: 5},
  {key: 'mv', width: 82, keep: 6},
  {key: 'buy', width: 80, keep: 7},
  {key: 'sell', width: 80, keep: 8},
  {key: 'reason', width: 120, keep: 9},
  {key: 'deal', width: 84, keep: 10},
])

export const LHB_COLS: readonly LhbCol[] = [
  {key: 'code', label: '代码', title: '点击查看买五/卖五席位'},
  {key: 'name', label: '名称', left: true},
  {key: 'close', label: '收盘价', sortable: true},
  {key: 'change', label: '涨跌幅', sortable: true},
  {key: 'net', label: '净买额', sortable: true, title: '龙虎榜净买额'},
  {key: 'buy', label: '买入额', sortable: true},
  {key: 'sell', label: '卖出额', sortable: true},
  {key: 'deal', label: '成交额', sortable: true},
  {key: 'turnover', label: '换手率', sortable: true},
  {key: 'mv', label: '流通市值', sortable: true, title: '流通市值（亿）'},
  {key: 'reason', label: '上榜原因', left: true},
]

export function sortValue(r: LhbRow, key: SortKey): number | string | null {
  switch (key) {
    case 'name': return r.name
    case 'close': return r.closePrice
    case 'change': return r.changeRate
    case 'net': return r.netAmt
    case 'netRatio': return r.netRatio
    case 'buy': return r.buyAmt
    case 'sell': return r.sellAmt
    case 'deal': return r.dealAmt
    case 'turnover': return r.turnoverRate
    case 'mv': return r.freeMarketCap
    default: return null
  }
}

/** 列头排序（不改变原始顺序之外的任何东西）：未知值恒排最后，同值保持原序。 */
export function sortRows(rows: readonly LhbRow[], key: SortKey, asc: boolean): LhbRow[] {
  const arr = [...rows]
  arr.sort((a, b) => {
    const va = sortValue(a, key)
    const vb = sortValue(b, key)
    if (va == null && vb == null) return 0
    if (va == null) return 1
    if (vb == null) return -1
    const cmp = typeof va === 'number' && typeof vb === 'number' ? va - vb : String(va).localeCompare(String(vb), 'zh-CN')
    return asc ? cmp : -cmp
  })
  return arr
}

/** 默认排序：换手率降序（复盘版的接口就是按 TURNOVERRATE 降序给的，首屏看着一致）。 */
export const DEFAULT_SORT: {key: SortKey; asc: boolean} = {key: 'turnover', asc: false}

// ---------------- 席位明细 ----------------

export interface SeatIn {
  name: string
  /** 机构 / 北向资金 / 游资 / 散户 / 量化 / 营业部 / 空 */
  type: string | null
  /** 命中的游资昵称（普通营业部为空） */
  hotMoney: string | null
  /** 游资梯队/风格（悬停说明） */
  note: string | null
  /** 买卖金额（元） */
  amount: number | null
  /** 占总成交比例（百分数） */
  ratio: number | null
}

export interface SeatsIn {
  code: string
  date: string
  explanation: string | null
  buy: SeatIn[]
  sell: SeatIn[]
}

function seatFrom(raw: unknown, side: 'buy' | 'sell'): SeatIn | null {
  if (!raw || typeof raw !== 'object') return null
  const s = raw as Record<string, unknown>
  const name = str(s.operateDeptName)
  if (!name) return null
  const ratio = num(side === 'buy' ? s.buyRatio : s.sellRatio)
  const amount = num(side === 'buy' ? s.buy : s.sell)
  // Go 的席位字段是 float64、没有 null 通道；一席买/卖额与占比同时为 0 只可能是「源没给」，
  // 按未知写「—」。真实 0 的席位不会出现在这一侧的列表里。
  const given = amount != null && amount > 0
  return {
    name,
    type: str(s.seatType) || null,
    hotMoney: str(s.hotMoneyName) || null,
    note: [str(s.tier), str(s.style), str(s.riskLevel) && `风险:${str(s.riskLevel)}`].filter(Boolean).join('｜') || null,
    amount: given ? amount : null,
    // 源给的占比是小数（0.123 = 12.3%），这里换成百分数；同一条「没给」口径
    ratio: given && ratio != null ? Math.round(ratio * 100 * 1e4) / 1e4 : null,
  }
}

/** 席位明细：买卖各最多五席（东财就返回五席，多的不收）；空列表＝该股当日没有这一侧明细。 */
export function seatsFrom(raw: unknown): SeatsIn | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const list = (v: unknown) => (Array.isArray(v) ? v : [])
  const buy = list(r.buySeats).map(s => seatFrom(s, 'buy')).filter((s): s is SeatIn => !!s).slice(0, 5)
  const sell = list(r.sellSeats).map(s => seatFrom(s, 'sell')).filter((s): s is SeatIn => !!s).slice(0, 5)
  return {
    code: str(r.stockCode),
    date: str(r.tradeDate).slice(0, 10),
    explanation: str(r.explanation) || null,
    buy,
    sell,
  }
}

/** 席位明细是否「真的没有」（不是失败）：两侧都空且没上榜原因。 */
export function seatsEmpty(s: SeatsIn | null): boolean {
  return !s || (!s.buy.length && !s.sell.length)
}

// ---------------- 游资 / 机构动向 ----------------

export interface HotMoneyStockIn {
  code: string
  name: string
  changeRate: number | null
  buy: number | null
  sell: number | null
  net: number | null
}

export interface HotMoneyIn {
  name: string
  tier: string | null
  note: string | null
  stocks: HotMoneyStockIn[]
  totalBuy: number | null
  totalSell: number | null
}

export interface InstitutionIn {
  code: string
  name: string
  changeRate: number | null
  buyCount: number | null
  sellCount: number | null
  buy: number | null
  sell: number | null
  net: number | null
}

export type InstSortKey = 'change' | 'buyCount' | 'sellCount' | 'buy' | 'sell' | 'net'

export function sortInstitutions(rows: readonly InstitutionIn[], key: InstSortKey, asc: boolean): InstitutionIn[] {
  const pick = (r: InstitutionIn): number | null => {
    switch (key) {
      case 'change': return r.changeRate
      case 'buyCount': return r.buyCount
      case 'sellCount': return r.sellCount
      case 'buy': return r.buy
      case 'sell': return r.sell
      case 'net': return r.net
    }
  }
  const arr = [...rows]
  arr.sort((a, b) => {
    const va = pick(a)
    const vb = pick(b)
    if (va == null && vb == null) return 0
    if (va == null) return 1
    if (vb == null) return -1
    const cmp = va - vb
    return asc ? cmp : -cmp
  })
  return arr
}

export interface SummaryIn {
  date: string
  /** 当日上榜个股数 */
  stockCount: number
  hotMoney: HotMoneyIn[]
  institutions: InstitutionIn[]
}

export function summaryFrom(raw: unknown): SummaryIn | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const stocks = (v: unknown): HotMoneyStockIn[] =>
    (Array.isArray(v) ? v : []).map(item => {
      const s = (item ?? {}) as Record<string, unknown>
      return {
        code: codeWithMarket(str(s.stockCode)),
        name: str(s.stockName) || str(s.stockCode),
        changeRate: num(s.changeRate),
        buy: num(s.buy),
        sell: num(s.sell),
        net: num(s.net),
      }
    }).filter(s => !!s.code)
  const hotMoney = (Array.isArray(r.hotMoneyActivities) ? r.hotMoneyActivities : []).map(item => {
    const a = (item ?? {}) as Record<string, unknown>
    return {
      name: str(a.hotMoneyName),
      tier: str(a.tier) || null,
      note: [str(a.style), str(a.riskLevel) && `风险:${str(a.riskLevel)}`].filter(Boolean).join('｜') || null,
      stocks: stocks(a.stocks),
      totalBuy: num(a.totalBuy),
      totalSell: num(a.totalSell),
    }
  }).filter(a => !!a.name)
  const institutions = (Array.isArray(r.institutionActions) ? r.institutionActions : []).map(item => {
    const a = (item ?? {}) as Record<string, unknown>
    return {
      code: codeWithMarket(str(a.stockCode)),
      name: str(a.stockName) || str(a.stockCode),
      changeRate: num(a.changeRate),
      buyCount: num(a.buyCount),
      sellCount: num(a.sellCount),
      buy: num(a.buy),
      sell: num(a.sell),
      net: num(a.net),
    }
  }).filter(a => !!a.code)
  return {
    date: str(r.date).slice(0, 10),
    stockCount: num(r.stockCount) ?? 0,
    hotMoney,
    institutions,
  }
}

/** 点游资名：只看这一个游资当日全部上榜（再点一次回全部）。 */
export function filterHotMoney(summary: SummaryIn | null, name: string | null): HotMoneyIn[] {
  if (!summary) return []
  return name ? summary.hotMoney.filter(h => h.name === name) : summary.hotMoney
}

// ---------------- 文案与小工具 ----------------

export const UNITS = {
  price: '元',
  pct: '百分数（3.21 表示 +3.21%）',
  amount: '元',
  free_market_cap: '元',
  ratio: '百分数（12.3 表示 12.3%）',
} as const
