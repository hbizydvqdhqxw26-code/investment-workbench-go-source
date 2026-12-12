import {backend, type LhbDailySummary, type LhbSeatDetailData, type LongTigerRankData} from '../../core/backend'
import {peekFeed, useFeed, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS, SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {lhbDateParam, rowsFrom, seatsFrom, summaryFrom, type LhbRow, type SeatsIn, type SummaryIn} from './model'

// 龙虎榜 / 游资动向投影：两条按「日期」立 key 的取数，席位明细不进投影（一天就点几次，
// 点开时现取，也给模型留一条 `lhb.seats` 命令，口径同一份）。
// 榜单一天只发布一份（收盘后约 17 点），盘后取数没有意义，轮询放慢到 10 分钟；
// 游资汇总要在 Go 侧逐只扫席位页，很重，只在「游资动向」页签显示时订阅、15 分钟一次。

export function rankKey(date: string): string {
  return `lhb-rank:${date}`
}

export function summaryKey(date: string): string {
  return `lhb-summary:${date}`
}

const rankMs = () => pollMs(300_000, 600_000)
const summaryMs = () => pollMs(600_000, 1_800_000)

export async function loadRank(date: string): Promise<{data: LhbRow[]; asOf: string | null}> {
  const res: LongTigerRankData[] | null = await backend().LongTigerRank(date)
  // 绑定缺失/超时才算这一路失败（null 或抛错）。空数组＝这一日真的没有榜单，视图写「该日无榜单」。
  // 已知边界：Go 的 LongTiger 在 HTTP 失败时也返回空数组，接口没有错误通道，这里分不出来（记在回执）。
  if (res == null) throw new Error('龙虎榜本次没有返回数据')
  const rows = rowsFrom(res)
  return {data: rows, asOf: rows[0]?.tradeDate || date}
}

export async function loadSummary(date: string): Promise<{data: SummaryIn; asOf: string | null}> {
  const res: LhbDailySummary | null = await backend().GetLhbDailySummary(date)
  if (res == null) throw new Error('游资动向本次没有返回数据')
  const summary = summaryFrom(res)
  if (!summary) throw new Error('游资动向返回的形状不对（不是 summary 对象）')
  return {data: summary, asOf: summary.date || date}
}

/** 席位明细（弹窗与 `lhb.seats` 共用）。date 为空时由 Go 回退到最近交易日，这里把日期填实。 */
export async function loadSeats(code: string, date: string): Promise<SeatsIn> {
  const res: LhbSeatDetailData | null = await backend().GetLhbSeatDetail(code, date)
  if (res == null) throw new Error('席位明细本次没有返回数据')
  const seats = seatsFrom(res)
  if (!seats) throw new Error('席位明细返回的形状不对')
  // Go 在「该股当日没上榜 / 拉取失败」两种情况下都给空列表，接口没有错误通道：这里如实给空，
  // 由调用方写「该股当日无席位明细」，不编失败、也不写 0。
  return seats
}

export function useRank(date: string, active: boolean): FeedState<LhbRow[]> {
  return useFeed<LhbRow[]>(active ? rankKey(date) : null, () => loadRank(date), rankMs, QUERY_TIMEOUT_MS)
}

export function useSummary(date: string, active: boolean): FeedState<SummaryIn> {
  return useFeed<SummaryIn>(active ? summaryKey(date) : null, () => loadSummary(date), summaryMs, SNAPSHOT_TIMEOUT_MS)
}

export const peekRank = (date: string) => peekFeed<LhbRow[]>(rankKey(date))
export const peekSummary = (date: string) => peekFeed<SummaryIn>(summaryKey(date))

/** 面板快照用：按面板参数里那个日期读（没有参数＝默认交易日，同 Go `data.LatestLhbTradeDate()`）。 */
export function panelDate(params: Record<string, unknown> | undefined, now = new Date()): string {
  return lhbDateParam(params?.date, now)
}
