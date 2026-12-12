import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {pollMs} from '../../core/trading'
import {SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {normalizeAsOf} from '../../lib/contract'
import {errorText, ladderDataFrom, singleDayOf, type LadderData} from './model'

// 连板天梯投影（复盘版 LadderPanel.vue 的同一条取数）：GetLadderHistory(10)。
// Go 侧从指数日K取交易日、逐日拉涨停池、4 路并发、5 分钟缓存；某天失败记进 errors 且不补 0。
// 轮询沿用旧版 usePoll(180000, 900000) 同档：盘中 3 分钟，盘后由 pollMs 的默认值放到 10 倍（30 分钟）。
//
// 失败分两级：
//  - 某天没取到 → errors[YYYYMMDD] 记原文，整份历史照常返回；这里当 partial，缺的那天由视图画「缺」；
//  - 整份取不到（调用抛错）→ 抛给 feed：保留上一份并标 stale，容器内写「本次未更新」。

export const LADDER_DAYS = 10

export function ladderKey(days = LADDER_DAYS): string {
  return `ladder:${days}`
}

/** 取近 N 个交易日的连板梯队。单日缺只影响那一天的列，不影响整份。 */
export async function loadLadder(days = LADDER_DAYS): Promise<FeedResult<LadderData>> {
  const raw = await backend().GetLadderHistory(days)
  const data = ladderDataFrom(raw)
  const latest = singleDayOf(data.days)
  // Go 的 ZT 汇总说明是「近 N 日没有数据」，不当成网络失败。日期项和 trade_dates 才是实际取数失败。
  const retryError = errorText(Object.fromEntries(Object.entries(data.errors).filter(([key]) => key !== 'ZT'))) || null
  if (!data.days.length && retryError) throw new Error(retryError)
  return {
    data,
    // 行情时点取最近一个真实交易日的日期；缺日不拿来冒充「最新」
    asOf: normalizeAsOf(latest?.date),
    // 缺哪天就报哪天（partial），但数据照常交给视图画其余列
    partial: errorText(data.errors) || null,
    retryError,
  }
}

export function useLadder(days = LADDER_DAYS): FeedState<LadderData> {
  const key = ladderKey(days)
  // 后端近十日聚合总预算 30 秒；复用快照类 60 秒上限，留出桥开销，不把合法慢成功判成超时。
  return useFeed<LadderData>(key, () => loadLadder(days), () => pollMs(180000), SNAPSHOT_TIMEOUT_MS)
}

export const peekLadder = (days = LADDER_DAYS) => peekFeed<LadderData>(ladderKey(days))
