import {app, panelSymbol, type PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {unitsOf} from '../../core/units'
import {OrderBookView} from './OrderBookView'
import {peekOrderBook, peekProvider, type OrderBook} from './projection'
import {volumeSharesToHands} from './units'

const PROJECTION = 'go-stock Greet(code) · 实时行情（腾讯/新浪分流）'

/** 交给模型的 data：键名与 Go `wb_quotes` 对齐（契约 §4 合一）。
 *  provider 取后端 QuoteProvider 的同一次答案（与页脚同一个来源），没问到写 null，不按前缀猜。 */
function orderBookPacketData(b: OrderBook | null, provider: string | null) {
  if (!b) return null
  return {
    code: b.code,
    name: b.name,
    price: b.price,
    pre_close: b.preClose,
    change_pct: b.pct,
    open: b.open,
    high: b.high,
    low: b.low,
    // 单位=手，与 wb_quotes.volume（WatchQuote.Volume = 股数/100）同义；五档量也已归一到手。
    volume: volumeSharesToHands(b.volume),
    amount: b.amount,
    date: b.date,
    time: b.time,
    provider,
    has_depth: b.hasDepth,
    asks: b.asks.map(l => ({label: l.label, price: l.price, volume: l.volume})),
    bids: b.bids.map(l => ({label: l.label, price: l.price, volume: l.volume})),
  }
}

export const orderBookPanel = definePanel({
  type: 'orderbook',
  title: '盘口',
  description: '五档报价 + 今开/昨收/高/低/量/额',
  keywords: 'pk pankou wudang',
  group: '行情',
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const s = app.get()
    const sym = panel ? panelSymbol(panel, s) : null
    const base = {type: 'orderbook', source: 'live' as const, projection: PROJECTION}
    if (!sym) {
      return {...base, params: {}, asOf: null, fetchedAt: null, status: 'unavailable', errors: {}, note: '没有可解析的标的', data: null}
    }
    const f = peekOrderBook(sym.code)
    const provider = peekProvider(sym.code) || null
    const notes: string[] = []
    if (!f.asOf && !(f.quality === 'error' && !f.data)) notes.push('源没给出行情时间，as_of 留空')
    if (!provider) notes.push('源未记来源：行情接口这一路没有回来源字段')
    return {
      ...base,
      params: {code: sym.code},
      asOf: f.asOf,
      asOfDate: f.data?.date ?? null,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!f.data, !!f.data && !f.data.hasDepth),
      errors: f.error ? {quote: f.error} : {},
      note: notes.length ? notes.join('；') : null,
      provider,
      units: unitsOf(['price', 'volume', 'amount']),
      data: orderBookPacketData(f.data, provider),
    }
  },
  commands: ['panel.setSymbol', 'canvas.removePanel', 'ai.ref.add'],
  minPxW: 200,
  minPxH: 200,
  defaultW: 3,
  defaultH: 8,
  View: OrderBookView,
})
