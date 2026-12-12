import {useEffect, useState} from 'react'
import {app} from '../../core/appState'
import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {deriveQuote, type DerivedQuote} from '../../core/quote'
import {num, price} from '../../lib/format'
import {levelVolumeToHands} from './units'

// 盘口投影：go-stock Greet(code) 给实时行情（五档 + 当日概览）。Greet → getStockInfo →
// GetStockCodeRealTimeData 按代码前缀分流（沪深港走腾讯，其余走新浪），所以页脚与包里的来源
// 都读后端同一条 `QuoteProvider(code)`，不在这里按前缀猜（WB-036）。

export interface Level {
  label: string
  /** null = 这一档没有报价 */
  price: number | null
  /** 手；null = 未知（没有量，或数据商未知无法换算） */
  volume: number | null
}

export interface OrderBook extends DerivedQuote {
  asks: Level[]
  bids: Level[]
  hasDepth: boolean
}

const N = ['一', '二', '三', '四', '五']

export async function loadOrderBook(code: string): Promise<{data: OrderBook; asOf: string | null}> {
  // 五档原始单位由数据商决定（腾讯=手，新浪=股）；先问同一条 QuoteProvider，不按前缀猜。
  const [q, provider] = await Promise.all([backend().Greet(code), loadProvider(code)])
  if (!q || !price(q['当前价格'])) throw new Error(`没有取到 ${code} 的实时行情`)
  const level = (side: '买' | '卖', i: number): Level => ({
    label: side + N[i],
    price: price(q[`${side}${N[i]}报价`]),
    volume: levelVolumeToHands(num(q[`${side}${N[i]}申报`]), provider),
  })
  const asks = [4, 3, 2, 1, 0].map(i => level('卖', i))
  const bids = [0, 1, 2, 3, 4].map(i => level('买', i))
  const d = deriveQuote(code, q)
  return {data: {...d, asks, bids, hasDepth: [...asks, ...bids].some(l => l.price != null)}, asOf: d.time}
}

export const feedKey = (code: string) => `orderbook:${code}`

export function useOrderBook(code: string | null): FeedState<OrderBook> {
  return useFeed<OrderBook>(code ? feedKey(code) : null, () => loadOrderBook(code!), () => pollMs(app.get().refreshMs), QUERY_TIMEOUT_MS)
}

export function peekOrderBook(code: string): FeedState<OrderBook> {
  return peekFeed<OrderBook>(feedKey(code))
}

// 数据商分流是静态规则，一只代码问一次就够，不跟着行情轮询重复取。
// 空串＝后端说这条代码不分流（合约），视图写「来源未知」；'' 也缓存，免得每帧重问。
const providers = new Map<string, string>()
const providerPending = new Map<string, Promise<string>>()

/** 问一次并缓存；并发调用共用同一条请求。后端明确回空串（不分流）也缓存；
 *  请求失败不缓存，下一次取数/重挂载再问，失败只让本次量为未知。 */
export function loadProvider(code: string): Promise<string> {
  const hit = providers.get(code)
  if (hit !== undefined) return Promise.resolve(hit)
  const pending = providerPending.get(code)
  if (pending) return pending
  const req = backend().QuoteProvider(code)
    .then(v => {
      const value = v ?? ''
      providers.set(code, value)
      return value
    })
    .catch(() => '')
    .finally(() => { providerPending.delete(code) })
  providerPending.set(code, req)
  return req
}

/** 同步读已经问到的数据商：给 snapshot()（包）用，没问过返回 undefined。 */
export function peekProvider(code: string): string | undefined {
  return providers.get(code)
}

/** 问一次后端「这只走哪个数据商」。undefined = 还没问到；'' = 未知（不分流或绑定缺失）。 */
export function useQuoteProvider(code: string | null): string | undefined {
  const [got, setGot] = useState<{code: string; value: string} | null>(null)
  useEffect(() => {
    if (!code) return
    const hit = providers.get(code)
    if (hit !== undefined) { setGot({code, value: hit}); return }
    let alive = true
    void loadProvider(code).then(value => { if (alive) setGot({code, value}) })
    return () => { alive = false }
  }, [code])
  // 只认当前这只的答案：切标的的那一帧宁可先不写来源，也不把上一只的挂过来
  const known = code ? providers.get(code) : undefined
  if (known !== undefined) return known
  return code && got?.code === code ? got.value : undefined
}
