import type {Level, OrderBook} from '../../../panels/orderbook/projection'

export type BookLimitState = 'normal' | 'limit_up' | 'limit_down'

export interface OrderBookMetrics {
  bidLots: number | null
  askLots: number | null
  /** 买五占比（0..100）；双边合计 <= 0 为 null */
  bidSharePct: number | null
  /** 委比（-100..+100） */
  weibiPct: number | null
  /** 委差（手，买五 - 卖五） */
  weichaLots: number | null
  maxLots: number
  maxAskPrice: number | null
  maxBidPrice: number | null
  limitState: BookLimitState
  /** 封板时买一/卖一估算封单金额（元） */
  sealAmount: number | null
  /** 封板时买一/卖一封单手数 */
  sealLots: number | null
  /** 振幅（%） */
  amplitudePct: number | null
  /** 经高低价区间校验的当日均价；口径异常或缺失时为 null */
  avgPrice: number | null
  /** 现价相对均价偏离（%） */
  vsAvgPct: number | null
  /** 现价在 [low, high] 中的位置（0..100） */
  pricePosPct: number | null
  /** 均价在 [low, high] 中的位置（0..100） */
  avgPosPct: number | null
}

/** 单档挂单估算金额（元）：价格 × 手数 × 100 股/手。 */
export function levelAmountYuan(l: Level): number | null {
  if (l.price == null || l.volume == null || !(l.price > 0) || !(l.volume > 0)) return null
  return l.price * l.volume * 100
}

/** 紧凑金额文本（盘口单档列宽有限：万 / 亿）。 */
export function fmtBookAmount(yuan: number | null): string {
  if (yuan == null || !Number.isFinite(yuan) || yuan <= 0) return '—'
  if (yuan >= 1e8) return `${(yuan / 1e8).toFixed(2)}亿`
  if (yuan >= 1e4) return `${Math.round(yuan / 1e4).toLocaleString('zh-CN')}万`
  return `${Math.round(yuan)}`
}

/** 校验成交额/成交量得出的均价，兼容股与手两种源口径，超出合理区间一律返回 null。 */
function validatedAvgPrice(ob: OrderBook): number | null {
  if (ob.amount == null || ob.volume == null || !(ob.amount > 0) || !(ob.volume > 0)) return null
  const refs = [ob.low, ob.high, ob.price, ob.preClose].filter((v): v is number => v != null && v > 0)
  if (!refs.length) return null
  const lo = Math.min(...refs) * 0.92
  const hi = Math.max(...refs) * 1.08
  const c1 = ob.amount / ob.volume
  if (c1 >= lo && c1 <= hi) return c1
  const c2 = ob.amount / (ob.volume * 100)
  if (c2 >= lo && c2 <= hi) return c2
  return null
}

function sumLots(levels: readonly Level[]): number | null {
  let sum = 0
  let any = false
  for (const l of levels) {
    if (l.volume != null && Number.isFinite(l.volume)) {
      sum += l.volume
      any = true
    }
  }
  return any ? sum : null
}

export function deriveOrderBookMetrics(ob: OrderBook): OrderBookMetrics {
  const rawAskLots = sumLots(ob.asks)
  const rawBidLots = sumLots(ob.bids)

  let maxLots = 1
  let maxAskLots = 0
  let maxAskPrice: number | null = null
  for (const l of ob.asks) {
    const v = l.volume ?? 0
    if (v > maxLots) maxLots = v
    if (v > maxAskLots && l.price != null) {
      maxAskLots = v
      maxAskPrice = l.price
    }
  }
  let maxBidLots = 0
  let maxBidPrice: number | null = null
  for (const l of ob.bids) {
    const v = l.volume ?? 0
    if (v > maxLots) maxLots = v
    if (v > maxBidLots && l.price != null) {
      maxBidLots = v
      maxBidPrice = l.price
    }
  }

  const allAsksEmpty = ob.asks.every(l => l.price == null || (l.volume ?? 0) <= 0)
  const allBidsEmpty = ob.bids.every(l => l.price == null || (l.volume ?? 0) <= 0)
  const bid1 = ob.bids[0]
  const ask1 = ob.asks[ob.asks.length - 1]

  let limitState: BookLimitState = 'normal'
  let sealAmount: number | null = null
  let sealLots: number | null = null

  if (ob.hasDepth && allAsksEmpty && bid1 && bid1.price != null && (bid1.volume ?? 0) > 0) {
    limitState = 'limit_up'
    sealLots = bid1.volume
    sealAmount = levelAmountYuan(bid1)
  } else if (ob.hasDepth && allBidsEmpty && ask1 && ask1.price != null && (ask1.volume ?? 0) > 0) {
    limitState = 'limit_down'
    sealLots = ask1.volume
    sealAmount = levelAmountYuan(ask1)
  }

  // 涨停封板时卖五全空是「真实 0 手」（委比 +100%），跌停封死时买五全空是「真实 0 手」（委比 -100%）
  const askLots = limitState === 'limit_up' ? 0 : rawAskLots
  const bidLots = limitState === 'limit_down' ? 0 : rawBidLots
  const hasBoth = askLots != null && bidLots != null
  const total = hasBoth ? askLots + bidLots : 0
  const bidSharePct = hasBoth && total > 0 ? (bidLots / total) * 100 : null
  const weibiPct = hasBoth && total > 0 ? ((bidLots - askLots) / total) * 100 : null
  const weichaLots = hasBoth ? bidLots - askLots : null

  const amplitudePct =
    ob.preClose != null && ob.preClose > 0 && ob.high != null && ob.low != null
      ? ((ob.high - ob.low) / ob.preClose) * 100
      : null

  const avgPrice = validatedAvgPrice(ob)
  const vsAvgPct =
    ob.price != null && avgPrice != null && avgPrice > 0 ? ((ob.price / avgPrice) - 1) * 100 : null

  const hasRange = ob.low != null && ob.high != null && ob.high > ob.low
  const clamp = (v: number) => Math.max(0, Math.min(100, v))
  const pricePosPct = hasRange && ob.price != null ? clamp(((ob.price - ob.low!) / (ob.high! - ob.low!)) * 100) : null
  const avgPosPct = hasRange && avgPrice != null ? clamp(((avgPrice - ob.low!) / (ob.high! - ob.low!)) * 100) : null

  return {
    bidLots,
    askLots,
    bidSharePct,
    weibiPct,
    weichaLots,
    maxLots,
    maxAskPrice,
    maxBidPrice,
    limitState,
    sealAmount,
    sealLots,
    amplitudePct,
    avgPrice,
    vsAvgPct,
    pricePosPct,
    avgPosPct,
  }
}

/** 仅用于样板台一键预览「涨停封板 / 跌停封死」盘口态，不改动底层 mock 或后端数据。 */
export function synthesizeLimitBook(ob: OrderBook, mode: 'limit_up' | 'limit_down'): OrderBook {
  const pre = ob.preClose ?? ob.price ?? 100
  const is20 = /^(sz30|sh68)/.test(ob.code.toLowerCase())
  const ratio = is20 ? 0.2 : 0.1
  const dp = ob.digits
  const tick = dp === 3 ? 0.001 : 0.01

  if (mode === 'limit_up') {
    const lp = Number((pre * (1 + ratio)).toFixed(dp))
    return {
      ...ob,
      price: lp,
      high: lp,
      change: Number((lp - pre).toFixed(dp)),
      pct: ratio * 100,
      hasDepth: true,
      asks: ['卖五', '卖四', '卖三', '卖二', '卖一'].map(label => ({label, price: null, volume: null})),
      bids: [
        {label: '买一', price: lp, volume: 10860},
        {label: '买二', price: Number((lp - tick).toFixed(dp)), volume: 2140},
        {label: '买三', price: Number((lp - tick * 2).toFixed(dp)), volume: 960},
        {label: '买四', price: Number((lp - tick * 3).toFixed(dp)), volume: 580},
        {label: '买五', price: Number((lp - tick * 4).toFixed(dp)), volume: 420},
      ],
    }
  }

  const lp = Number((pre * (1 - ratio)).toFixed(dp))
  return {
    ...ob,
    price: lp,
    low: lp,
    change: Number((lp - pre).toFixed(dp)),
    pct: -ratio * 100,
    hasDepth: true,
    asks: [
      {label: '卖五', price: Number((lp + tick * 4).toFixed(dp)), volume: 360},
      {label: '卖四', price: Number((lp + tick * 3).toFixed(dp)), volume: 510},
      {label: '卖三', price: Number((lp + tick * 2).toFixed(dp)), volume: 890},
      {label: '卖二', price: Number((lp + tick).toFixed(dp)), volume: 1640},
      {label: '卖一', price: lp, volume: 14280},
    ],
    bids: ['买一', '买二', '买三', '买四', '买五'].map(label => ({label, price: null, volume: null})),
  }
}
