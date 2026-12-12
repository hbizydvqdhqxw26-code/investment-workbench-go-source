import {useEffect} from 'react'
import {app} from '../../core/appState'
import {backend, type Group, type GroupStock, type WatchQuote} from '../../core/backend'
import {peekFeed, refreshFeed, useFeed, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS} from '../../core/retry'
import {rememberSymbolNames} from '../../core/symbolName'
import {pollMs} from '../../core/trading'
import {price as quotePrice, priceDigits} from '../../lib/format'

// 自选投影：GetFollowList(0) 给名单，GetGroupList/GetAllGroupStocks 给分组，GetWatchQuotes 一次批量取行情
// （与 wb_watchlist 同一绑定、同一组字段）。没取到的那只留 null（未知）而不是 0；
// 整份投影标「部分失败」，行不丢。分组与归属随名单一起取：复盘版 refreshAll 也是这三条同批。

export interface WatchRow {
  code: string
  name: string
  /** 价格小数位，按板块规则从代码推 */
  digits: number
  price: number | null
  preClose: number | null
  open: number | null
  high: number | null
  low: number | null
  bidVolume: number | null
  askVolume: number | null
  /** 涨跌额（元）；昨收缺失时未知 */
  change: number | null
  /** 涨跌幅（%）；昨收缺失时未知 */
  pct: number | null
  /** 开盘涨幅（%）：今开与昨收齐全时才算 */
  openPct: number | null
  /** 振幅（%）：最高最低与昨收齐全时才算 */
  amplitude: number | null
  /** 委比（%）：五档申报合计齐全且昨收有效时才算 */
  bidRate: number | null
  /** 成交额（元） */
  amount: number | null
  /** 成交量（手，源口径同 Go WatchQuote.volume） */
  volume: number | null
  volumeRatio: number | null
  /** 自选价格（Go followed_stock.Price，加入自选时的现价）；未记录为 null */
  addPrice: number | null
  /** 自选时间（源给的 RFC3339 → `YYYY-MM-DD HH:MM`）；未记录为 null */
  addTime: string | null
  /** 自选收益（%）：现价与自选价齐全时才算 */
  addReturn: number | null
  /** 行情日期（源给的 YYYY-MM-DD，Go 侧 H1 起随行下发）；未知为 null */
  date: string | null
  /** 行情时间戳，源给的原文 */
  time: string | null
  /** 这一行实际取自哪个数据商（腾讯/新浪），后端分流给出；没取到行情为 null，不猜 */
  provider: string | null
  live: boolean
}

export interface Watchlist {
  groupId: number
  rows: WatchRow[]
  /** 本份数据实际用到的数据商，按首次出现顺序去重；整份没取到行情时为空 */
  providers: string[]
  /** 分组（Go stock_groups，按 sort 升序） */
  groups: Group[]
  /** 分组-股票归属（一只股票可在多个组） */
  memberships: GroupStock[]
}

export const WATCH_KEY = 'watchlist:0'

function finite(v: number | undefined | null): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null
}

/** 复盘版 dateTimeText：`YYYY-MM-DD HH:MM`（本地时区）；解析不了返回 null。 */
export function dateTimeText(raw: string | null | undefined): string | null {
  if (!raw) return null
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return null
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

/** 各行行情时间的最大值；全是未知时返回 null。格式同源，可按字符串比较。 */
function latestTime(times: (string | null)[]): string | null {
  let max: string | null = null
  for (const t of times) if (t && (!max || t > max)) max = t
  return max
}

export async function loadWatchlist(): Promise<{data: Watchlist; partial: string | null; asOf: string | null}> {
  const be = backend()
  const [list, groups, memberships] = await Promise.all([
    be.GetFollowList(0),
    be.GetGroupList(),
    be.GetAllGroupStocks(),
  ])
  if (!Array.isArray(list)) throw new Error('自选名单未返回')
  if (!Array.isArray(groups)) throw new Error('自选分组未返回')
  if (!Array.isArray(memberships)) throw new Error('自选分组归属未返回')
  const sorted = [...list].sort((a, b) => (a.Sort ?? 0) - (b.Sort ?? 0))
  const codes = sorted.map(f => f.StockCode)
  const quotes: WatchQuote[] = codes.length ? ((await be.GetWatchQuotes(codes)) ?? []) : []
  const byCode = new Map(quotes.map(q => [q.code, q]))
  const rows: WatchRow[] = sorted.map(f => {
    const q = byCode.get(f.StockCode)
    const price = quotePrice(q?.price)
    const preClose = quotePrice(q?.preClose)
    const open = quotePrice(q?.open)
    const high = quotePrice(q?.high)
    const low = quotePrice(q?.low)
    const bid = finite(q?.bidVolume)
    const ask = finite(q?.askVolume)
    const addPrice = quotePrice(f.Price)
    const addTime = dateTimeText(f.Time)
    return {
      code: f.StockCode,
      name: q?.name || f.Name,
      digits: priceDigits(f.StockCode),
      price,
      preClose,
      open,
      high,
      low,
      bidVolume: bid,
      askVolume: ask,
      change: finite(q?.changeAmount),
      pct: finite(q?.changePercent),
      openPct: finite(q?.openPct),
      amplitude: finite(q?.amplitude),
      // 复盘版口径：委比只在昨收有效时算；五档都没有（指数）留空
      bidRate: bid != null && ask != null && bid + ask > 0 && preClose != null && preClose > 0 ? (bid - ask) / (bid + ask) * 100 : null,
      amount: finite(q?.amount),
      volume: finite(q?.volume),
      volumeRatio: finite(q?.volumeRatio),
      addPrice,
      addTime,
      addReturn: price != null && price > 0 && addPrice != null && addPrice > 0 ? (price - addPrice) / addPrice * 100 : null,
      date: q?.date || null,
      time: q?.time || null,
      provider: q?.provider || null,
      live: price != null,
    }
  })
  rememberSymbolNames(rows)
  // 数据商由后端逐行给出，这里按首次出现顺序去重，供页脚与包级别字段使用（WB-034）
  const providers: string[] = []
  for (const r of rows) if (r.provider && !providers.includes(r.provider)) providers.push(r.provider)
  const miss = rows.filter(r => !r.live).length
  // 行情时点取各行 time 的最大值；取不到就是 null，不拿本机取数时刻顶替
  return {
    data: {groupId: 0, rows, providers, groups, memberships},
    partial: miss ? `${miss} 只没有取到实时价` : null,
    asOf: latestTime(rows.map(r => r.time)),
  }
}

/** 各行行情日期的最大值（YYYY-MM-DD 可按字符串比较）；全未知返回 null，不拿本机日期补。 */
export function watchlistAsOfDate(w: Watchlist | null): string | null {
  return w ? latestTime(w.rows.map(r => r.date)) : null
}

/** 某只股票是否属于某分组（代码统一小写比较：Go 侧归一成 sh/sz/bj 前缀）。 */
export function inGroup(memberships: GroupStock[], groupId: number, code: string): boolean {
  if (!groupId) return true
  const c = String(code).toLowerCase()
  return memberships.some(m => m.groupId === groupId && String(m.stockCode).toLowerCase() === c)
}

/** 交给模型的 data：键名与 Go `wb_watchlist` 的 data 相同（契约 §4 合一）。
 *  给了 groupId 就只交给模型这一组的行——与容器里看到的名单一致。 */
export function watchlistPacketData(w: Watchlist | null, groupId = 0) {
  if (!w) return null
  const rows = groupId ? w.rows.filter(r => inGroup(w.memberships, groupId, r.code)) : w.rows
  return {
    count: rows.length,
    providers: w.providers,
    rows: rows.map(r => ({
      code: r.code,
      name: r.name,
      price: r.price,
      pre_close: r.preClose,
      change_pct: r.pct,
      change_amount: r.change,
      amount: r.amount,
      volume_ratio: r.volumeRatio,
      date: r.date,
      time: r.time,
      provider: r.provider,
    })),
  }
}

export function useWatchlist(): FeedState<Watchlist> {
  // CLI changes share SQLite with the desktop. Focus rereads the existing Query
  // projection; its normal (slower after close) polling also rereads all groups.
  useEffect(() => {
    const refresh = () => refreshWatchlist()
    window.addEventListener('focus', refresh)
    return () => window.removeEventListener('focus', refresh)
  }, [])
  return useFeed<Watchlist>(WATCH_KEY, loadWatchlist, () => pollMs(app.get().refreshMs), QUERY_TIMEOUT_MS)
}

export const peekWatchlist = () => peekFeed<Watchlist>(WATCH_KEY)
export const refreshWatchlist = () => refreshFeed(WATCH_KEY)
