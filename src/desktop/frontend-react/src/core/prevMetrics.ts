import {backend} from './backend'
import {peekFeed, useFeed, type FeedResult, type FeedState} from './feed'
import type {PrevMetricsWire} from './indicators'
import {SNAPSHOT_TIMEOUT_MS} from './retry'
import {pollMs} from './trading'
import {prevMetricsResult} from './prevMetricsModel.ts'

// 指标带投影：按面板拆开读取各自所需来源，避免某一路全市场行情重建拖死短线情绪昨收。
// `GetPrevMetrics` 保留给全量 11 项读取；面板各自走独立通道。

export const PREV_METRICS_KEY = 'prev-metrics'
const MARKET_TEMP_METRICS_KEY = 'markettemp-metrics'
const SENTIMENT_METRICS_KEY = 'sentiment-metrics'
const BREADTH_METRICS_KEY = 'breadth-metrics'

export async function loadPrevMetrics(): Promise<FeedResult<PrevMetricsWire>> {
  return prevMetricsResult(await backend().GetPrevMetrics(''))
}

/** 交易时段 30 秒跟行情，盘后 5 分钟。 */
export function usePrevMetrics(): FeedState<PrevMetricsWire> {
  return useFeed<PrevMetricsWire>(PREV_METRICS_KEY, loadPrevMetrics, () => pollMs(30000, 300000), SNAPSHOT_TIMEOUT_MS)
}

export const peekPrevMetrics = () => peekFeed<PrevMetricsWire>(PREV_METRICS_KEY)

async function loadMarketTempMetrics(): Promise<FeedResult<PrevMetricsWire>> {
  return prevMetricsResult(await backend().GetMarketTempMetrics())
}

export function useMarketTempMetrics(): FeedState<PrevMetricsWire> {
  return useFeed(MARKET_TEMP_METRICS_KEY, loadMarketTempMetrics, () => pollMs(30000, 300000), SNAPSHOT_TIMEOUT_MS)
}

export const peekMarketTempMetrics = () => peekFeed<PrevMetricsWire>(MARKET_TEMP_METRICS_KEY)

async function loadSentimentMetrics(): Promise<FeedResult<PrevMetricsWire>> {
  return prevMetricsResult(await backend().GetSentimentMetrics())
}

export function useSentimentMetrics(): FeedState<PrevMetricsWire> {
  return useFeed(SENTIMENT_METRICS_KEY, loadSentimentMetrics, () => pollMs(30000, 300000), SNAPSHOT_TIMEOUT_MS)
}

export const peekSentimentMetrics = () => peekFeed<PrevMetricsWire>(SENTIMENT_METRICS_KEY)

async function loadBreadthMetrics(): Promise<FeedResult<PrevMetricsWire>> {
  return prevMetricsResult(await backend().GetBreadthMetrics())
}

export function useBreadthMetrics(): FeedState<PrevMetricsWire> {
  return useFeed(BREADTH_METRICS_KEY, loadBreadthMetrics, () => pollMs(30000, 300000), SNAPSHOT_TIMEOUT_MS)
}

export const peekBreadthMetrics = () => peekFeed<PrevMetricsWire>(BREADTH_METRICS_KEY)
