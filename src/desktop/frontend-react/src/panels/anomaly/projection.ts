import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState} from '../../core/feed'
import {observedPhase, pollMs} from '../../core/trading'
import {historyQuery, realtimeObservation, rtPollMs, type AnomalyRow, type HistoryFilter, type HistoryPageIn, typesOf, type TypePreset} from './model'

// 异动监控投影（迁移序 16）：两条取数，形态完全不同。
//  - 实时 GetStockChanges：盘中 10 秒一轮，收盘停止轮询；
//    按「类型分组」立 key，同一分组只打一轮。
//  - 历史 GetStockChangeHistory：不做轮询，按过滤条件+页码立 key（换个条件就是换一份），
//    取数只在历史页签订阅时发生。
// 失败两级：接口抛错/超时由 feed 保留上一份并标 stale；Go 侧静默失败（实时回 null、
// 历史回 page=0 的零值）不抛错，由 model 的 liveRows / historyView 翻成「本次未更新」。

/** 实时一页条数（自定）：一屏看得下的量，再多也只是滚动。 */
export const RT_SIZE = 50

const RT_PREFIX = 'anomaly:rt:'
const HIST_PREFIX = 'anomaly:hist:'

export function rtKey(preset: TypePreset): string {
  return `${RT_PREFIX}${preset}`
}

export function histKey(f: HistoryFilter): string {
  const q = historyQuery(f)
  return `${HIST_PREFIX}${q.stockCode ?? ''}|${q.stockName ?? ''}|${(q.changeTypes ?? []).join('.')}|${q.startDate ?? ''}|${q.endDate ?? ''}|${q.page}`
}

export async function loadRealtime(preset: TypePreset) {
  return realtimeObservation(await backend().GetStockChanges(typesOf(preset), 0, RT_SIZE))
}

export async function loadHistory(f: HistoryFilter): Promise<{data: HistoryPageIn; asOf: null}> {
  const res = await backend().GetStockChangeHistory(historyQuery(f))
  // 零值也在 res 里（page=0），交给 historyView 判「未更新」还是「无记录」；这里只挡真正的空回包
  if (res == null) throw new Error('异动历史接口本次没有返回数据')
  return {data: res as HistoryPageIn, asOf: null}
}

/** 收盘停止轮询，保留已加载的观测和手动刷新入口。 */
export function useRealtime(preset: TypePreset, active: boolean): FeedState<AnomalyRow[]> {
  return useFeed<AnomalyRow[]>(active ? rtKey(preset) : null, () => loadRealtime(preset), () => rtPollMs(observedPhase()))
}

export function useHistory(f: HistoryFilter, active: boolean): FeedState<HistoryPageIn> {
  // 历史是「查一次看一次」：盘后也按 60 秒兜底，翻页/改条件会换 key 立即重取
  return useFeed<HistoryPageIn>(active ? histKey(f) : null, () => loadHistory(f), () => pollMs(60000, 120000))
}

export const peekRealtime = (preset: TypePreset) => peekFeed<AnomalyRow[]>(rtKey(preset))
export const peekHistory = (f: HistoryFilter) => peekFeed<HistoryPageIn>(histKey(f))
