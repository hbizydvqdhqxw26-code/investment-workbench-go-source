import type {Plugin} from 'vite'
import {normalizeQuoteInput} from './src/lib/contract.ts'

// 开发态只读 A 股实时行情中间件（仅 vite serve 生效，不进生产包）：
//  - GET /_dev_market/kline?code=sz300750&klt=101&adj=qfq&limit=420
//    支持全市场 A 股 / 指数 / ETF / 可转债的日/周/月（前/后/不复权，含真实换手率与成交额）与 1/5/15/30/60 分钟 K 线；
//  - GET /_dev_market/search?q=茅台  （全市场代码/拼音/名称实时搜股）
//  - GET /_dev_market/quotes?codes=sz300750,sh600519  （批量实时最新价与涨跌幅）

interface CacheEntry<T> {
  expiresAt: number
  value: T
}

const CACHE_TTL_MS = 15_000
const cache = new Map<string, CacheEntry<unknown>>()

function getCached<T>(key: string): T | null {
  const hit = cache.get(key)
  if (!hit) return null
  if (Date.now() > hit.expiresAt) {
    cache.delete(key)
    return null
  }
  return hit.value as T
}

function setCached<T>(key: string, value: T, ttlMs = CACHE_TTL_MS): T {
  cache.set(key, {expiresAt: Date.now() + ttlMs, value})
  if (cache.size > 240) {
    const firstKey = cache.keys().next().value
    if (firstKey) cache.delete(firstKey)
  }
  return value
}

function formatMinuteStamp(raw: string): string {
  // Tencent mkline gives "202611191430" -> "2026-11-19 14:30"
  const s = raw.trim()
  if (/^\d{12}$/.test(s)) {
    return `${s.slice(0, 4)}-${s.slice(4, 6)}-${s.slice(6, 8)} ${s.slice(8, 10)}:${s.slice(10, 12)}`
  }
  return s
}

interface RawKlineBar {
  day: string
  open: string
  close: string
  high: string
  low: string
  volume: string
  amount: string
  changePercent: string
  changeValue: string
  amplitude: string
  turnoverRate: string
  rawOpen?: string
  rawHigh?: string
  rawLow?: string
  rawClose?: string
  preClose?: string
  avgPrice?: string
  volumeUnit: 'hands'
}

async function fetchTencentSeriesRows(
  code: string,
  periodKey: 'day' | 'week' | 'month',
  adj: 'qfq' | 'hfq' | 'none',
  clampedLimit: number,
): Promise<unknown[][]> {
  const adjParam = adj === 'none' ? '' : adj
  const key = adj === 'none' ? periodKey : `${adj}${periodKey}`
  // newfqkline 返回 9 列（含真实换手率 col[7] 与成交额万元 col[8]）；若未返回则自动回退 kline/kline
  const primaryUrl = adj === 'none'
    ? `https://proxy.finance.qq.com/ifzqgtimg/appstock/app/newkline/get?param=${encodeURIComponent(`${code},${periodKey},,,${clampedLimit}`)}`
    : `https://proxy.finance.qq.com/ifzqgtimg/appstock/app/newfqkline/get?param=${encodeURIComponent(`${code},${periodKey},,,${clampedLimit},${adjParam}`)}`

  try {
    const resp = await fetch(primaryUrl, {signal: AbortSignal.timeout(8000)})
    if (resp.ok) {
      const json = (await resp.json()) as {data?: Record<string, Record<string, unknown>>}
      const node = json?.data?.[code]
      if (node) {
        const rows = (node[key] as unknown[][]) ?? (node[periodKey] as unknown[][]) ?? []
        if (rows.length > 0) return rows
      }
    }
  } catch {
    // fallback below
  }

  const fbUrl = adj === 'none'
    ? `https://web.ifzq.gtimg.cn/appstock/app/kline/kline?param=${encodeURIComponent(`${code},${periodKey},,,${clampedLimit}`)}`
    : `https://web.ifzq.gtimg.cn/appstock/app/fqkline/get?param=${encodeURIComponent(`${code},${periodKey},,,${clampedLimit},${adjParam}`)}`
  const resp = await fetch(fbUrl, {signal: AbortSignal.timeout(8000)})
  if (!resp.ok) throw new Error(`Tencent kline HTTP ${resp.status}`)
  const json = (await resp.json()) as {data?: Record<string, Record<string, unknown>>}
  const node = json?.data?.[code]
  return (node?.[key] as unknown[][]) ?? (node?.[periodKey] as unknown[][]) ?? []
}

interface UnadjBarRef {
  open: number
  close: number
  high: number
  low: number
  prevClose: number | null
}

async function fetchTencentUnadjMap(
  code: string,
  periodKey: 'day' | 'week' | 'month',
  clampedLimit: number,
): Promise<Map<string, UnadjBarRef>> {
  const rawCacheKey = `rawmap:${code}:${periodKey}:${clampedLimit}`
  const hit = getCached<Map<string, UnadjBarRef>>(rawCacheKey)
  if (hit) return hit
  try {
    const rawRows = await fetchTencentSeriesRows(code, periodKey, 'none', clampedLimit)
    const map = new Map<string, UnadjBarRef>()
    let prev: number | null = null
    for (const row of rawRows) {
      if (!Array.isArray(row) || row.length < 5) continue
      const day = String(row[0] ?? '').slice(0, 10)
      const open = Number(row[1])
      const close = Number(row[2])
      const high = Number(row[3])
      const low = Number(row[4])
      if (!day || !Number.isFinite(open) || !Number.isFinite(close) || !Number.isFinite(high) || !Number.isFinite(low) || close <= 0) continue
      map.set(day, {open, close, high, low, prevClose: prev})
      prev = close
    }
    if (map.size > 0) setCached(rawCacheKey, map, 60_000)
    return map
  } catch {
    return new Map()
  }
}

async function fetchTencentKline(
  rawCode: string,
  klt: string,
  adj: 'qfq' | 'hfq' | 'none',
  limit: number,
): Promise<{data: RawKlineBar[]; source: string; adjustment: 'qfq' | 'hfq' | 'none'}> {
  const code = normalizeQuoteInput(rawCode)
  const clampedLimit = Math.max(30, Math.min(640, limit || 420))
  const isIndex = /^(sh000|sz399|bj899)/.test(code)
  const isMinute = klt === '1' || klt === '5' || klt === '15' || klt === '30' || klt === '60'
  const effectiveAdj: 'qfq' | 'hfq' | 'none' = isIndex || isMinute ? 'none' : adj

  const cacheKey = `kline:${code}:${klt}:${effectiveAdj}:${clampedLimit}`
  const hit = getCached<{data: RawKlineBar[]; source: string; adjustment: 'qfq' | 'hfq' | 'none'}>(cacheKey)
  if (hit) return hit

  if (isMinute) {
    const mKey = `m${klt}`
    const url = `https://ifzq.gtimg.cn/appstock/app/kline/mkline?param=${encodeURIComponent(`${code},${mKey},,${clampedLimit}`)}`
    const resp = await fetch(url, {signal: AbortSignal.timeout(8000)})
    if (!resp.ok) throw new Error(`Tencent mkline HTTP ${resp.status}`)
    const json = (await resp.json()) as {data?: Record<string, Record<string, unknown>>}
    const rows = (json?.data?.[code]?.[mKey] as unknown[][]) ?? []
    const bars: RawKlineBar[] = []
    let prevClose: number | null = null
    for (const row of rows) {
      if (!Array.isArray(row) || row.length < 6) continue
      const day = formatMinuteStamp(String(row[0] ?? ''))
      const open = Number(row[1])
      const close = Number(row[2])
      const high = Number(row[3])
      const low = Number(row[4])
      const vol = Number(row[5])
      const amtYi = row[7] != null && row[7] !== '' ? Number(row[7]) : NaN
      if (!Number.isFinite(open) || !Number.isFinite(close) || !Number.isFinite(high) || !Number.isFinite(low) || close <= 0) continue
      const base = prevClose && prevClose > 0 ? prevClose : open
      const chgVal = close - base
      const chgPct = base > 0 ? (chgVal / base) * 100 : 0
      const amp = base > 0 ? ((high - low) / base) * 100 : 0
      bars.push({
        day,
        open: String(open),
        close: String(close),
        high: String(high),
        low: String(low),
        volume: Number.isFinite(vol) ? String(vol) : '',
        amount: Number.isFinite(amtYi) ? String(Math.round(amtYi * 1e8)) : '',
        changePercent: chgPct.toFixed(2),
        changeValue: chgVal.toFixed(3),
        amplitude: amp.toFixed(2),
        turnoverRate: '',
        preClose: prevClose != null ? String(prevClose) : undefined,
        volumeUnit: 'hands',
      })
      prevClose = close
    }
    const res = {data: bars, source: 'tencent', adjustment: 'none' as const}
    return bars.length > 0 ? setCached(cacheKey, res) : res
  }

  const periodKey = klt === '102' ? 'week' : klt === '103' ? 'month' : 'day'
  // 复权模式并行拉取不复权对照，用于同复权口径均价 avgPrice（供捕捞季节 CYS13 鱼柱）与原价 rawOHLC（供假阴真阳）
  const [rows, unadjMap] = effectiveAdj === 'none'
    ? [await fetchTencentSeriesRows(code, periodKey, 'none', clampedLimit), null]
    : await Promise.all([
        fetchTencentSeriesRows(code, periodKey, effectiveAdj, clampedLimit),
        fetchTencentUnadjMap(code, periodKey, clampedLimit),
      ])

  const bars: RawKlineBar[] = []
  let prevClose: number | null = null
  for (const row of rows) {
    if (!Array.isArray(row) || row.length < 6) continue
    const day = String(row[0] ?? '').slice(0, 10)
    const open = Number(row[1])
    const close = Number(row[2])
    const high = Number(row[3])
    const low = Number(row[4])
    const vol = Number(row[5])
    const turnover = row.length >= 8 && row[7] !== '' && row[7] != null ? Number(row[7]) : NaN
    const amtWan = row.length >= 9 && row[8] !== '' && row[8] != null ? Number(row[8]) : NaN
    if (!day || !Number.isFinite(open) || !Number.isFinite(close) || !Number.isFinite(high) || !Number.isFinite(low) || close <= 0) continue

    const base = prevClose && prevClose > 0 ? prevClose : open
    const chgVal = close - base
    const chgPct = base > 0 ? (chgVal / base) * 100 : 0
    const amp = base > 0 ? ((high - low) / base) * 100 : 0

    // 计算与本柱 OHLC 严格同复权口径的成交均价 avgPrice（自动过滤非 100 股/手标的如转债）
    const unadj = unadjMap?.get(day)
    let avgPrice: string | undefined
    if (!isIndex && Number.isFinite(amtWan) && amtWan > 0 && Number.isFinite(vol) && vol > 0) {
      const rawAvg = (amtWan * 1e4) / (vol * 100)
      if (effectiveAdj === 'none') {
        if (rawAvg >= low * 0.92 && rawAvg <= high * 1.08) avgPrice = rawAvg.toFixed(4)
      } else if (unadj && unadj.close > 0 && rawAvg >= unadj.low * 0.92 && rawAvg <= unadj.high * 1.08) {
        const adjRatio = close / unadj.close
        const scaledAvg = rawAvg * adjRatio
        if (Number.isFinite(scaledAvg) && scaledAvg > 0) avgPrice = scaledAvg.toFixed(4)
      } else if (!unadj && rawAvg >= low * 0.92 && rawAvg <= high * 1.08) {
        // 回退：除权后未发生新除权的近期区间原价与复权价一致，均价落在本柱高低内即可安全采用
        avgPrice = rawAvg.toFixed(4)
      }
    }

    const bar: RawKlineBar = {
      day,
      open: String(open),
      close: String(close),
      high: String(high),
      low: String(low),
      volume: Number.isFinite(vol) ? String(vol) : '',
      amount: Number.isFinite(amtWan) && amtWan > 0 ? String(Math.round(amtWan * 1e4)) : '',
      changePercent: prevClose != null ? chgPct.toFixed(2) : '',
      changeValue: prevClose != null ? chgVal.toFixed(3) : '',
      amplitude: amp.toFixed(2),
      turnoverRate: Number.isFinite(turnover) ? turnover.toFixed(2) : '',
      preClose: unadj
        ? (unadj.prevClose != null ? String(unadj.prevClose) : undefined)
        : (prevClose != null ? String(prevClose) : undefined),
      ...(unadj ? {
        rawOpen: String(unadj.open),
        rawHigh: String(unadj.high),
        rawLow: String(unadj.low),
        rawClose: String(unadj.close),
      } : {}),
      ...(avgPrice ? {avgPrice} : {}),
      volumeUnit: 'hands',
    }
    bars.push(bar)
    prevClose = close
  }

  const res = {data: bars, source: 'tencent', adjustment: effectiveAdj}
  return bars.length > 0 ? setCached(cacheKey, res) : res
}

async function fetchTencentSearch(q: string) {
  const clean = q.trim()
  if (!clean) return []
  const cacheKey = `search:${clean.toLowerCase()}`
  const hit = getCached<unknown[]>(cacheKey)
  if (hit) return hit

  const url = `https://smartbox.gtimg.cn/s3/?v=2&t=all&c=1&q=${encodeURIComponent(clean)}`
  const resp = await fetch(url, {signal: AbortSignal.timeout(6000)})
  if (!resp.ok) throw new Error(`Tencent smartbox HTTP ${resp.status}`)
  const text = await resp.text()
  const m = text.match(/v_hint="([^"]*)"/)
  if (!m || !m[1]) return []

  const unescaped = m[1].replace(/\\u([0-9a-fA-F]{4})/g, (_, hex: string) =>
    String.fromCharCode(parseInt(hex, 16)),
  )
  const out: Array<{code: string; name: string; kind: '个股' | '指数' | '转债'; pinyin: string}> = []
  const seen = new Set<string>()
  for (const item of unescaped.split('^')) {
    const parts = item.split('~')
    if (parts.length < 5) continue
    const [market, numCode, name, pinyin, typeTag] = parts
    if (market !== 'sh' && market !== 'sz' && market !== 'bj') continue
    if (!/^\d{6}$/.test(numCode)) continue
    const fullCode = `${market}${numCode}`
    if (seen.has(fullCode)) continue
    seen.add(fullCode)

    let kind: '个股' | '指数' | '转债' = '个股'
    if (typeTag.includes('ZS') || /^(sh000|sz399|bj899)/.test(fullCode)) {
      kind = '指数'
    } else if (typeTag.includes('ZQ') || /^(sh11|sz12)/.test(fullCode)) {
      kind = '转债'
    } else if (!typeTag.includes('GP') && !typeTag.includes('ETF') && !typeTag.includes('LOF')) {
      continue
    }
    out.push({code: fullCode, name, kind, pinyin})
    if (out.length >= 20) break
  }
  return setCached(cacheKey, out, 60_000)
}

async function fetchTencentQuotes(codes: string[]) {
  const normalized = codes.map(normalizeQuoteInput).filter(c => /^(sh|sz|bj)\d{6}$/.test(c))
  if (normalized.length === 0) return []
  const cacheKey = `quotes:${normalized.join(',')}`
  const hit = getCached<unknown[]>(cacheKey)
  if (hit) return hit

  const url = `https://qt.gtimg.cn/q=${normalized.join(',')}`
  const resp = await fetch(url, {signal: AbortSignal.timeout(6000)})
  if (!resp.ok) throw new Error(`Tencent quote HTTP ${resp.status}`)
  const buf = await resp.arrayBuffer()
  const text = new TextDecoder('gb18030').decode(buf)

  const out: Array<{
    code: string
    name: string
    price: number | null
    preClose: number | null
    pct: number | null
    volume: number | null
    amount: number | null
    date: string
    time: string
  }> = []

  for (const line of text.split('\n')) {
    const m = line.match(/v_([a-z]{2}\d{6})="([^"]+)"/)
    if (!m) continue
    const code = m[1]!
    const f = m[2]!.split('~')
    if (f.length < 38) continue
    const price = Number(f[3])
    const preClose = Number(f[4])
    const pct = Number(f[32])
    const vol = Number(f[6])
    const amtWan = Number(f[37])
    const rawStamp = f[30] ?? ''
    const date = rawStamp.length >= 8 ? `${rawStamp.slice(0, 4)}-${rawStamp.slice(4, 6)}-${rawStamp.slice(6, 8)}` : ''
    const time = rawStamp.length >= 14 ? `${rawStamp.slice(8, 10)}:${rawStamp.slice(10, 12)}:${rawStamp.slice(12, 14)}` : ''
    out.push({
      code,
      name: f[1] ?? code,
      price: Number.isFinite(price) && price > 0 ? price : null,
      preClose: Number.isFinite(preClose) && preClose > 0 ? preClose : null,
      pct: Number.isFinite(pct) ? pct : null,
      volume: Number.isFinite(vol) ? vol : null,
      amount: Number.isFinite(amtWan) ? amtWan * 1e4 : null,
      date,
      time,
    })
  }
  return setCached(cacheKey, out, 8_000)
}

export function devMarketPlugin(): Plugin {
  return {
    name: 'dev-live-a-share-market',
    apply: 'serve',
    configureServer(server) {
      server.middlewares.use(async (req, res, next) => {
        if (req.method !== 'GET' || !req.url?.startsWith('/_dev_market/')) return next()
        const url = new URL(req.url, 'http://localhost')
        res.setHeader('Content-Type', 'application/json; charset=utf-8')
        try {
          if (url.pathname === '/_dev_market/kline') {
            const code = url.searchParams.get('code') ?? ''
            const klt = url.searchParams.get('klt') ?? '101'
            const rawAdj = url.searchParams.get('adj') ?? 'qfq'
            const adj = rawAdj === 'hfq' || rawAdj === 'none' ? rawAdj : 'qfq'
            const limit = Number(url.searchParams.get('limit') ?? '420')
            const result = await fetchTencentKline(code, klt, adj, limit)
            res.end(JSON.stringify(result))
            return
          }
          if (url.pathname === '/_dev_market/search') {
            const q = url.searchParams.get('q') ?? ''
            const result = await fetchTencentSearch(q)
            res.end(JSON.stringify({items: result}))
            return
          }
          if (url.pathname === '/_dev_market/quotes') {
            const codes = (url.searchParams.get('codes') ?? '').split(',').filter(Boolean)
            const result = await fetchTencentQuotes(codes)
            res.end(JSON.stringify({items: result}))
            return
          }
          res.statusCode = 404
          res.end(JSON.stringify({error: 'not found'}))
        } catch (err) {
          res.statusCode = 502
          res.end(JSON.stringify({error: err instanceof Error ? err.message : String(err)}))
        }
      })
    },
  }
}
