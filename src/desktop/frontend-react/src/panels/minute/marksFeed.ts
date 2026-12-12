import {backend} from '../../core/backend'
import {useFeed, type FeedResult, type FeedState} from '../../core/feed'
import {pollMs} from '../../core/trading'
import type {StockChangeHistoryRow} from '../../core/backend'
import {marksApply} from './marks'

// 个股分时异动标记的取数：本机异动历史（Go GetStockChangeHistory，读 stock_change_history 表）里
// 这只股票这一天的记录。表由异动保存任务写入：没开那个任务就没有记录，图上什么都不画（不是取数失败）。

async function loadMarks(code: string, date: string): Promise<FeedResult<StockChangeHistoryRow[]>> {
  const be = backend()
  if (typeof be.GetStockChangeHistory !== 'function') return {data: []}
  const res = await be.GetStockChangeHistory({stockCode: code.slice(2), startDate: date, endDate: date, page: 1, pageSize: 200})
  return {data: Array.isArray(res?.list) ? res.list : []}
}

export function useMinuteMarks(code: string | null, date: string | null): FeedState<StockChangeHistoryRow[]> {
  const on = !!code && !!date && marksApply(code)
  return useFeed<StockChangeHistoryRow[]>(on ? `minute-marks:${code}:${date}` : null, () => loadMarks(code!, date!), () => pollMs(30000, 600000))
}
