import {backend} from '../../core/backend'
import {normalizeQuoteInput} from '../../lib/contract'
import {searchLiveSymbols, type LiveSearchItem} from './liveMarketApi'

// 统一超级图表全市场搜股适配器：
//  - Wails 桌面独立实例：走 Go 侧 GetStockList（securitycatalog.Search，覆盖 A 股/指数/ETF/可转债/港美股）；
//  - 浏览器开发样板间：继续回退 Vite devMarketPlugin 的 /_dev_market/search。

function inferSecurityKind(code: string, name: string): LiveSearchItem['kind'] {
  const c = code.toLowerCase()
  if (/^(sh000|sz399|bj899)/.test(c)) return '指数'
  if (/^(sh11|sz12)/.test(c) || name.includes('转债')) return '转债'
  return '个股'
}

export async function searchSuperchartSymbols(query: string): Promise<LiveSearchItem[]> {
  const clean = query.trim()
  if (!clean) return []

  const api = backend()
  if (api.kind === 'wails') {
    const rows = await api.GetStockList(clean).catch(() => [])
    const seen = new Set<string>()
    const out: LiveSearchItem[] = []
    for (const row of rows ?? []) {
      const raw = (row.ts_code || row.symbol || '').trim()
      const code = raw ? normalizeQuoteInput(raw) : ''
      if (!code || seen.has(code)) continue
      seen.add(code)
      const name = String(row.name || code).trim()
      out.push({
        code,
        name,
        kind: inferSecurityKind(code, name),
        pinyin: '',
      })
      if (out.length >= 30) break
    }
    return out
  }

  return searchLiveSymbols(clean)
}
