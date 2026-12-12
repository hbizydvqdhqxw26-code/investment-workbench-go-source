import {type SectorAnchor, backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {SLOTS} from '../minute/model'
import {
  filterAnchors,
  type AnchorEvent,
  type RawAnchor,
} from './model'
import {marketTrendResult, type MarketTrendData} from './trendResult'

export {INDEX_ORDER, emptyAmount, marketTrendResult, type MarketTrendData} from './trendResult'

// 大盘温度投影：GetMarketTrend（五个指数 + 两市成交额，来源随包）与 GetSectorAnchors（财联社）。
// 两个接口各自缓存、各自轮询：趋势 30 秒 / 盘后 5 分钟，异动 5 分钟 / 15 分钟。
// 单个指数失败时保留它自己上一版，不把其它指数或整块分时一起清掉（复盘版同口径）。

export const TREND_KEY = 'markettrend'
export const ANCHOR_KEY = 'cls-anchors:'

/** 取一次大盘走势并合并上一版。整个请求失败时 feed 会保留旧数据；这里只处理「接口成功但部分为空」。 */
export async function loadMarketTrend(): Promise<FeedResult<MarketTrendData>> {
  const prev = peekFeed<MarketTrendData>(TREND_KEY).data
  const res = await backend().GetMarketTrend()
  return marketTrendResult(res, prev)
}

/** 复盘版 `usePoll(load, 30000, 300000)` 同档；多开的格共用一份缓存。
 *  单次上限 60 秒：走势与全市场快照同一类冷启动成本。 */
export function useMarketTrend(): FeedState<MarketTrendData> {
  return useFeed<MarketTrendData>(TREND_KEY, loadMarketTrend, () => pollMs(30000, 300000), SNAPSHOT_TIMEOUT_MS)
}

export const peekMarketTrend = () => peekFeed<MarketTrendData>(TREND_KEY)

const EMPTY_ANCHORS: FeedState<AnchorEvent[]> = {
  data: null,
  asOf: null,
  fetchedAt: null,
  quality: 'loading',
  error: null,
}

/** 财联社异动：日期是过滤边界；取不到/日期不符都返回空，不拿别的交易日的标注顶上。 */
export async function loadAnchors(date: string): Promise<{data: AnchorEvent[]; asOf: string | null}> {
  const list = await backend().GetSectorAnchors(date)
  const raw = Array.isArray(list) ? (list as SectorAnchor[] as RawAnchor[]) : []
  return {data: filterAnchors(raw, date, SLOTS), asOf: date || null}
}

/** 复盘版 `usePoll(loadAnchors, 300000, 900000)` 同档；只在上证且日期已知时调用。 */
export function useAnchors(date: string | null): FeedState<AnchorEvent[]> {
  return useFeed<AnchorEvent[]>(
    date ? ANCHOR_KEY + date : null,
    () => loadAnchors(date!),
    () => pollMs(300000, 900000),
    SNAPSHOT_TIMEOUT_MS,
  )
}

export const peekAnchors = (date: string | null): FeedState<AnchorEvent[]> =>
  date ? peekFeed<AnchorEvent[]>(ANCHOR_KEY + date) : EMPTY_ANCHORS
