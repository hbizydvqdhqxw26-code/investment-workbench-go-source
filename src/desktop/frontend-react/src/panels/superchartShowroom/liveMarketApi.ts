import type {KLineSourceResult} from '../../core/backend'

// 开发态浏览器直连真实 A 股行情客户端（对接 vite.config.ts 中的 devMarketPlugin）：
// 仅在开发样板间「真实实时行情」模式下调用，零外部依赖、零写入正式软件配置。

export interface LiveSearchItem {
  code: string
  name: string
  kind: '个股' | '指数' | '转债'
  pinyin: string
}

export interface LiveQuoteItem {
  code: string
  name: string
  price: number | null
  preClose: number | null
  pct: number | null
  volume: number | null
  amount: number | null
  date: string
  time: string
}

export async function fetchLiveKline(
  code: string,
  klt: string,
  adjust: 'qfq' | 'hfq' | 'none',
  limit: number,
): Promise<KLineSourceResult> {
  const qs = new URLSearchParams({
    code,
    klt,
    adj: adjust,
    limit: String(limit),
  })
  const resp = await fetch(`/_dev_market/kline?${qs.toString()}`)
  if (!resp.ok) {
    const body = (await resp.json().catch(() => ({}))) as {error?: string}
    throw new Error(body.error || `实时行情拉取失败 (HTTP ${resp.status})`)
  }
  return (await resp.json()) as KLineSourceResult
}

export async function searchLiveSymbols(query: string): Promise<LiveSearchItem[]> {
  const clean = query.trim()
  if (!clean) return []
  const resp = await fetch(`/_dev_market/search?q=${encodeURIComponent(clean)}`)
  if (!resp.ok) return []
  const json = (await resp.json()) as {items?: LiveSearchItem[]}
  return json.items ?? []
}

export async function fetchLiveQuotes(codes: readonly string[]): Promise<LiveQuoteItem[]> {
  if (codes.length === 0) return []
  const resp = await fetch(`/_dev_market/quotes?codes=${encodeURIComponent(codes.join(','))}`)
  if (!resp.ok) return []
  const json = (await resp.json()) as {items?: LiveQuoteItem[]}
  return json.items ?? []
}
