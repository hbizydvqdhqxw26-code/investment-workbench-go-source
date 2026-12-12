import {useCallback, useEffect, useMemo, useSyncExternalStore} from 'react'
import type {SymbolRef} from '../../core/appState'
import {peekFeed, retainFeed, subscribeFeed, type FeedResult, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS, SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {ANCHOR_KEY, boardKey, loadBoard, loadBoardAnchors, type AnchorRow, type BoardData} from '../board/projection'
import {latestLhbDate, type LhbRow} from '../lhb/model'
import {loadRank as loadLhbRank, peekSummary, rankKey as lhbRankKey} from '../lhb/projection'
import {feedKey as minuteFeedKey, loadMinute, type Minute} from '../minute/projection'
import {loadPool, POOL_KEY, POOL_TIMEOUT_MS} from '../pool/projection'
import type {PoolData} from '../pool/model'
import {loadWatchlist, WATCH_KEY, type Watchlist} from '../watchlist/projection'
import {
  buildSectorCrossMap,
  buildStockCrossMap,
  normDate,
  type SectorCrossProfile,
  type StockCrossProfile,
} from './model'

// 跨源环境投影订阅器：
//  - 与业务面板主投影共用 core/feed 同一个 key（多处挂载只发一次请求、无人订阅自动停）；
//  - 不向宿主 PanelFrame 的 FeedScope 登记辅助 key，避免某一路辅助脉络偶发超时把宿主面板误标成失败；
//  - 辅助路未就绪或失败时静默回 null，宿主只少一枚内联微胶囊，绝不阻塞主画面或把未知渲染成 0。

const EMPTY_FEED: FeedState<never> = {data: null, asOf: null, fetchedAt: null, quality: 'loading', error: null}

export function useAmbientFeed<T>(
  key: string | null,
  load: () => Promise<FeedResult<T>>,
  intervalMs: () => number,
  timeoutMs?: number,
): FeedState<T> {
  useEffect(() => {
    if (!key) return
    return retainFeed(key, load, intervalMs, timeoutMs)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])

  const subscribe = useCallback(
    (onStoreChange: () => void) => (key ? subscribeFeed(key, onStoreChange) : () => {}),
    [key],
  )
  const get = useCallback(
    () => (key ? peekFeed<T>(key) : (EMPTY_FEED as FeedState<T>)),
    [key],
  )
  return useSyncExternalStore(subscribe, get, get)
}

/** 共享同日个股跨源画像（四池 + 龙虎榜 + 盘面异动 + 自选归属）。 */
export function useStockCrossContext(targetDate?: string | null, active = true): {
  stockMap: ReadonlyMap<string, StockCrossProfile>
  poolData: PoolData | null
  anchors: AnchorRow[] | null
  lhbDate: string
} {
  const poolFeed = useAmbientFeed<PoolData>(active ? POOL_KEY : null, loadPool, () => pollMs(60_000), POOL_TIMEOUT_MS)
  const inferredDate = normDate(targetDate) ?? normDate(poolFeed.data?.date) ?? latestLhbDate()
  const lhbFeed = useAmbientFeed<LhbRow[]>(
    active ? lhbRankKey(inferredDate) : null,
    () => loadLhbRank(inferredDate),
    () => pollMs(300_000, 600_000),
    QUERY_TIMEOUT_MS,
  )
  const anchorFeed = useAmbientFeed<AnchorRow[]>(
    active ? ANCHOR_KEY : null,
    loadBoardAnchors,
    () => pollMs(300_000, 900_000),
    SNAPSHOT_TIMEOUT_MS,
  )
  const watchFeed = useAmbientFeed<Watchlist>(
    active ? WATCH_KEY : null,
    loadWatchlist,
    () => pollMs(30_000, 300_000),
    QUERY_TIMEOUT_MS,
  )
  // 若龙虎榜面板已拉过当日机构/游资汇总，直接消费其缓存升级席位定性（不主动触发重扫）
  const summarySnap = active ? peekSummary(inferredDate).data : null

  const stockMap = useMemo(
    () =>
      buildStockCrossMap({
        targetDate: inferredDate,
        pool: poolFeed.data,
        lhbRows: lhbFeed.data,
        lhbSummary: summarySnap,
        watchlist: watchFeed.data,
        anchors: anchorFeed.data,
        anchorDate: anchorFeed.asOf,
      }),
    [inferredDate, poolFeed.data, lhbFeed.data, summarySnap, watchFeed.data, anchorFeed.data, anchorFeed.asOf],
  )

  return {stockMap, poolData: poolFeed.data, anchors: anchorFeed.data, lhbDate: inferredDate}
}

/** 共享同日板块跨源画像（板块内涨停家数/最高板 + 财联社盘面异动脉搏）。 */
export function useSectorCrossContext(targetDate?: string | null): {
  sectorMap: ReadonlyMap<string, SectorCrossProfile>
  poolData: PoolData | null
  anchors: AnchorRow[] | null
} {
  const poolFeed = useAmbientFeed<PoolData>(POOL_KEY, loadPool, () => pollMs(60_000), POOL_TIMEOUT_MS)
  const anchorFeed = useAmbientFeed<AnchorRow[]>(
    ANCHOR_KEY,
    loadBoardAnchors,
    () => pollMs(300_000, 900_000),
    SNAPSHOT_TIMEOUT_MS,
  )
  const inferredDate = normDate(targetDate) ?? normDate(poolFeed.data?.date)

  const sectorMap = useMemo(
    () =>
      buildSectorCrossMap({
        targetDate: inferredDate,
        pool: poolFeed.data,
        anchors: anchorFeed.data,
      }),
    [inferredDate, poolFeed.data, anchorFeed.data],
  )

  return {sectorMap, poolData: poolFeed.data, anchors: anchorFeed.data}
}

/** 辅助订阅某只指数或板块的分时（供个股分时叠同轴参照、期货读同日现货点位）。 */
export function useAmbientMinute(sym: SymbolRef | null): FeedState<Minute> {
  return useAmbientFeed<Minute>(
    sym ? minuteFeedKey(sym.code) : null,
    () => loadMinute(sym!),
    () => pollMs(30_000, 300_000),
    QUERY_TIMEOUT_MS,
  )
}

/** 辅助订阅行业板块排行（供成分股头部的板块涨幅对照、商品期货的 A 股映射板块联动）。 */
export function useAmbientIndustryBoards(active = true): FeedState<BoardData> {
  return useAmbientFeed<BoardData>(
    active ? boardKey('industry', 'change', false) : null,
    () => loadBoard('industry', 'change', false),
    () => pollMs(60_000, 300_000),
    QUERY_TIMEOUT_MS,
  )
}

export function useAmbientConceptBoards(active = true): FeedState<BoardData> {
  return useAmbientFeed<BoardData>(
    active ? boardKey('concept', 'change', false) : null,
    () => loadBoard('concept', 'change', false),
    () => pollMs(60_000, 300_000),
    QUERY_TIMEOUT_MS,
  )
}
