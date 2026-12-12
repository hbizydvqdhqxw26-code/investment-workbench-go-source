import {backend} from './backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from './feed'
import {SNAPSHOT_BUILDING_TEXT, SNAPSHOT_TIMEOUT_MS, buildingError} from './retry'
import {pollMs} from './trading'
import {normalizeAsOf} from '../lib/contract.ts'
import {fullAsOf} from '../lib/format.ts'
import {overviewFrom, overviewReady, type OverviewData} from './overviewModel'

// 全市场快照（GetMarketOverview）的共享投影（R-WB-161）：涨跌分布、顶栏指数条、交给模型的包
// 读的是同一份。key 固定为 `breadth-overview`——改 key 就是第二路请求与第二份数据。
//
// 放在 core 而不是 panels/breadth，是为了让 shell/TopBar 直接订阅时不用反向依赖面板目录。
// 单次上限 60 秒（R-WB-160）：这条要读全市场快照，冷启动时 Go 在同步建。
// 纯规则（形状换算、五个指数的取法、是否本轮）在 overviewModel.ts。
export const OVERVIEW_KEY = 'breadth-overview'

export {INDEX_CODES, INDEX_NAMES, overviewFrom, overviewStale, stripRows} from './overviewModel'
export type {IndexCode, OverviewBin, OverviewData, OverviewIndex, StripRow} from './overviewModel'

export async function loadOverview(): Promise<FeedResult<OverviewData>> {
  const res = await backend().GetMarketOverview()
  const data = overviewFrom(res)
  // 快照还在建（quoted=0、sample=0）：报「正在建」，不拿 0 冒充真实值，下一轮再试。
  // 带 error 的空包是真失败（源挂了），照旧走错误态；没有 error 才是「在建」（R-WB-160）。
  if (!overviewReady(data.quoted, data.sample)) {
    if (data.error) throw new Error(data.error)
    throw buildingError(SNAPSHOT_BUILDING_TEXT)
  }
  // 时点只由 C01 归一产出：有 as_of 就用「日期 + 时刻」拼全；只有日期就写日期。不手拼、不截串。
  const asOf = data.asOf ? fullAsOf(data.asOf, data.date) : normalizeAsOf(data.date)
  // 股票统计和指数各自有错误通道：指数单路失败也由这条共享 feed 恢复，不等下一次慢轮询。
  const failure = [data.error, data.indexError].filter(Boolean).join('；') || null
  // stale 只采用股票快照的明确标志；代码表回退但本轮报价成功仍是 partial，不把所有 error 一律标旧。
  const retryError = [data.stale ? data.error : null, data.indexError].filter(Boolean).join('；') || null
  return {data, partial: failure, retryError, stale: data.stale, fetchedAt: data.fetchedAt, asOf}
}

/** 复盘版 `usePoll(load, 30000, 120000)` 同档。单次上限 60 秒：这条读全市场快照，冷启动要建（R-WB-160）。 */
export function useOverview(): FeedState<OverviewData> {
  return useFeed<OverviewData>(OVERVIEW_KEY, loadOverview, () => pollMs(30000, 120000), SNAPSHOT_TIMEOUT_MS)
}

export const peekOverview = () => peekFeed<OverviewData>(OVERVIEW_KEY)
