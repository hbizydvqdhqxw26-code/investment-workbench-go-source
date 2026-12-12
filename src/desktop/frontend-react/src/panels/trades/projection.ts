import {backend, type TradingRecordStatisticsWire} from '../../core/backend'
import {peekFeed, useFeed, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {TRADES_LIMIT, rowsFrom, statsFrom, tradesKey, type TradeRow, type TradesFilter, type TradeStats} from './model'

// 交易记录投影：两条绑定一起取——分页记录（App.GetTradingRecordList）与统计（App.GetTradingRecordStatistics），
// 与模型工具 `wb_trading_records` 同一份数据（它也是这两条拼起来的）。
// 行内价格要现价算盈亏，盘中 60 秒、盘后 5 分钟轮询（与自选同档）。

export interface TradesData {
  rows: TradeRow[]
  total: number
  /** 展示用的精简统计 */
  stats: TradeStats | null
  /** Go 原值：进包的 statistics 直接用它（与模型工具 wb_trading_records 同一形状） */
  statsRaw: TradingRecordStatisticsWire | null
  statsError: string | null
}

const tradesMs = () => pollMs(60_000, 300_000)

export async function loadTrades(f: TradesFilter, limit = TRADES_LIMIT): Promise<{data: TradesData; asOf: string | null}> {
  const [page, stats] = await Promise.allSettled([
    backend().GetTradingRecordList({
      page: 1,
      pageSize: limit,
      keyword: f.keyword,
      direction: f.direction,
      startDate: f.start,
      endDate: f.end,
    }),
    backend().GetTradingRecordStatistics(),
  ])
  if (page.status === 'rejected') throw new Error(`交易记录本次没有取到：${String((page.reason as Error)?.message ?? page.reason)}`)
  const statsError = stats.status === 'rejected' ? String((stats.reason as Error)?.message ?? stats.reason) : null
  // 统计失败不拖垮记录表：两条本来就是分开的绑定，errors 里单独写一条，记录照常显示。
  const p = page.value
  const rows = rowsFrom(p?.list ?? [])
  return {
    data: {
      rows,
      total: p?.total ?? rows.length,
      stats: stats.status === 'fulfilled' ? statsFrom(stats.value) : null,
      statsRaw: stats.status === 'fulfilled' ? stats.value : null,
      statsError,
    },
    // 交易记录是本地库：行情时点由行内价格性质决定（closeDate），这里不冒充一个「行情时点」
    asOf: null,
  }
}

export function useTrades(f: TradesFilter): FeedState<TradesData> {
  return useFeed<TradesData>(tradesKey(f), () => loadTrades(f), tradesMs, QUERY_TIMEOUT_MS)
}

export const peekTrades = (f: TradesFilter): FeedState<TradesData> => peekFeed<TradesData>(tradesKey(f))
