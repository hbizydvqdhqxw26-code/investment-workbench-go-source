import {backend, type IndexQuoteItem, type MarketEmotion, type Telegraph} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {QUERY_TIMEOUT_MS, SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {shortError} from '../../lib/format'
import {normalizeAsOf} from '../../lib/contract'
import {pollMs} from '../../core/trading'
import {columnFrom, indexCards, marqueeFrom, type IndexCardIn, type MarqueeIn, type Source, type StatsIn, statsFrom, type TelegraphIn} from './model'

// 市场快讯投影：六条各自独立的取数（全球股指 / 市场热度 / 四大指数 / 三列快讯）。
// 分开是为了「某一路失败不清掉别的」：新浪那列挂了，财联社与外媒照常显示，errors 里单独记一条。
// 轮询：股指/热度/指数 60 秒（盘后 5 分钟）；快讯 60 秒（盘后 3 分钟）。
// 每列等待本来源刷新。首次刷新失败时可读该列的持久缓存，缓存仍标为旧数据。

export const GLOBAL_KEY = 'news-global'
export const EMOTION_KEY = 'news-emotion'
export const QUOTES_KEY = 'news-quotes'

/** 每列一条 feed：key 里带来源名，三列各自失败、各自刷新。 */
export function telegraphKey(source: Source): string {
  return `news-telegraph:${source}`
}

const SLOW_MS = 300_000
const TELEGRAPH_SLOW_MS = 180_000
const TELEGRAPH_TIMEOUT_MS = 60_000
const quoteMs = () => pollMs(60_000, SLOW_MS)
const telegraphMs = () => pollMs(60_000, TELEGRAPH_SLOW_MS)

function telegraphList(res: Telegraph[] | null, source: Source): TelegraphIn[] {
  if (!Array.isArray(res)) throw new Error('「' + source + '」本次没有返回快讯列表')
  return columnFrom(res)
}

export async function loadGlobal(): Promise<{data: MarqueeIn[]; asOf: string | null}> {
  const res = await backend().GlobalStockIndexes()
  // 整块没返回才算这一路失败；返回了但一个指数都没有，是「真的没有」（data 为空数组，不冒充失败）
  if (!res || !['common', 'asia', 'america', 'europe', 'other'].some(key => Array.isArray(res[key]))) {
    throw new Error('全球股指本次没有返回有效数据')
  }
  return {data: marqueeFrom(res), asOf: null}
}

export async function loadEmotion(): Promise<{data: StatsIn; asOf: string | null}> {
  const res: MarketEmotion | null = await backend().GetMarketEmotion()
  if (res == null) throw new Error('市场热度本次没有返回数据')
  return {data: statsFrom(res), asOf: null}
}

export async function loadQuotes(): Promise<FeedResult<IndexCardIn[]>> {
  const res: IndexQuoteItem[] | null = await backend().GetIndexQuotes()
  if (res == null) throw new Error('指数行情本次没有返回数据')
  const asOf = normalizeAsOf(res[0]?.as_of)
  const fetchedAt = normalizeAsOf(res[0]?.fetched_at)
  return {
    data: indexCards(res),
    asOf: res.every(row => normalizeAsOf(row.as_of) === asOf) ? asOf : null,
    fetchedAt: res.every(row => normalizeAsOf(row.fetched_at) === fetchedAt) ? fetchedAt : null,
  }
}

export async function loadTelegraph(source: Source): Promise<FeedResult<TelegraphIn[]>> {
  const api = backend()
  try {
    const data = telegraphList(await api.ReFleshTelegraphList(source), source)
    return {data, asOf: null}
  } catch (error) {
    if (peekTelegraph(source).data !== null) throw error
    let cached: TelegraphIn[]
    try {
      cached = telegraphList(await api.GetTelegraphList(source), source)
    } catch (cacheError) {
      throw new Error(shortError(error, 160) + '；读取本地快讯缓存也失败：' + shortError(cacheError, 160))
    }
    if (!cached.length) throw error
    return {data: cached, asOf: null, fetchedAt: null, stale: true, retryError: shortError(error, 160)}
  }
}

export function useGlobal(): FeedState<MarqueeIn[]> {
  return useFeed<MarqueeIn[]>(GLOBAL_KEY, loadGlobal, quoteMs, SNAPSHOT_TIMEOUT_MS)
}

export function useEmotion(): FeedState<StatsIn> {
  return useFeed<StatsIn>(EMOTION_KEY, loadEmotion, quoteMs, QUERY_TIMEOUT_MS)
}

export function useQuotes(): FeedState<IndexCardIn[]> {
  return useFeed<IndexCardIn[]>(QUOTES_KEY, loadQuotes, quoteMs, QUERY_TIMEOUT_MS)
}

export function useTelegraph(source: Source): FeedState<TelegraphIn[]> {
  return useFeed<TelegraphIn[]>(telegraphKey(source), () => loadTelegraph(source), telegraphMs, TELEGRAPH_TIMEOUT_MS)
}

export const peekGlobal = () => peekFeed<MarqueeIn[]>(GLOBAL_KEY)
export const peekEmotion = () => peekFeed<StatsIn>(EMOTION_KEY)
export const peekQuotes = () => peekFeed<IndexCardIn[]>(QUOTES_KEY)
export const peekTelegraph = (source: Source) => peekFeed<TelegraphIn[]>(telegraphKey(source))
