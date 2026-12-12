import {type BreadthHistory, backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {pollMs} from '../../core/trading'
import {normalizeAsOf} from '../../lib/contract'
import {num} from '../../lib/format'
import {type DayIn} from './model'

// 涨跌分布投影：GetMarketOverview（全市场快照逐行算）与 GetBreadthHistory（只读本地复盘批次）。
// 两条各用一份 feed、各自失败：历史挂了不能把当日已取到的数清掉，反过来也一样。
// 当日 30 秒 / 盘后 120 秒；历史跟着一起轮询，Go 侧有 10 分钟缓存。
//
// 当日快照那条投影已迁到 `core/overview.ts`：顶栏指数条要共用同一份，
// shell 不能反向依赖面板目录。key `breadth-overview` 与缓存行为原样保留，这里只做转出，
// 面板与模型包读到的仍是同一个 feed。

export {OVERVIEW_KEY, loadOverview, overviewFrom, peekOverview, useOverview} from '../../core/overview'
export type {OverviewBin, OverviewData, OverviewIndex} from '../../core/overview'

export const HISTORY_KEY = 'breadth-history:10'
export const HISTORY_DAYS = 10

function dayFrom(d: BreadthHistory['days'][number]): DayIn {
  return {
    date: String(d?.date ?? ''),
    up: num(d?.up),
    down: num(d?.down),
    flat: num(d?.flat),
    sample: num(d?.sample),
    source: String(d?.source ?? '').trim() || '未知来源',
    status: String(d?.status ?? '').trim() || 'unknown',
    asOf: normalizeAsOf(d?.as_of),
    fetchedAt: normalizeAsOf(d?.fetched_at),
    universe: num(d?.universe),
    quoted: num(d?.quoted),
    note: d?.note?.trim() || null,
    phase: d?.phase === 'close' || d?.phase === 'intraday' || d?.phase === 'mixed' ? d.phase : null,
  }
}

export async function loadHistory(): Promise<FeedResult<DayIn[]>> {
  const res = await backend().GetBreadthHistory(HISTORY_DAYS)
  const error = String(res?.error ?? '').trim()
  if (!Array.isArray(res?.days)) throw new Error(error || '历史广度没有返回记录列表')
  const days = res.days.map(dayFrom)
  // 有错且一行都没取到：抛给 feed，让它保留上一版已取到的历史（复盘版 histErr 的分流同义）。
  if (!days.length && error) throw new Error(error)
  const incomplete = days.filter(day => day.status === 'partial').length
  const partial = [error, incomplete ? incomplete + ' 日广度记录有缺项' : ''].filter(Boolean).join('；')
  // GetBreadthHistory 只读本地复盘批次、不联网补采，局部缺日无需触发 2/4/8 秒无意义空转重试。
  return {data: days, asOf: null, partial: partial || null, retryError: null}
}

export function useBreadthHistory(): FeedState<DayIn[]> {
  return useFeed<DayIn[]>(HISTORY_KEY, loadHistory, () => pollMs(300_000, 900_000))
}

export const peekBreadthHistory = () => peekFeed<DayIn[]>(HISTORY_KEY)
