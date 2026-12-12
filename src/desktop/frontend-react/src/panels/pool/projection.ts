import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {normalizeAsOf} from '../../lib/contract'
import {formatErrorMap} from '../../lib/format'
import {poolName, poolSourceLine, snapshotFrom, unknownPools, type PoolData} from './model'

// 池子投影（复盘版 ZTPoolPanel.vue / SentimentPanel.vue 的同一条取数）：GetPoolSnapshot('')。
// 涨停池与短线情绪共用一条 feed（key = pool:snapshot）：两个组件同时开着也只打一轮，
// 60 秒缓存由 Go 侧兜底，这里盘中 60 秒、盘后 600 秒（pollMs 默认盘后 10 倍，与现役 feed 口径一致）。
//
// 失败分两级：
//  - 某个池没取到 → Go 在 errors 里按池名记原文，整份快照照常返回；这里当 partial，界面照常画其余池；
//  - 整份取不到（调用抛错）→ 抛给 feed：保留上一份并标 stale，容器内写「本次未更新」。

export const POOL_KEY = 'pool:snapshot'
/** 四池快照后端总预算 28s~44s（多池+同花顺备源回退），前端单次上限对齐 60 秒，避免在后端恢复前被提前掐断。 */
export const POOL_TIMEOUT_MS = SNAPSHOT_TIMEOUT_MS

/** errors → 给人看的人话摘要（剥离原始 URL / Go 英文超时）；空对象返回空串。 */
export function errorText(errors: Record<string, string>): string {
  return formatErrorMap(errors, poolName).summary
}

/** errors → 保留原文的技术明细（供悬浮 title 排查）。 */
export function errorDetail(errors: Record<string, string>): string {
  return formatErrorMap(errors, poolName).detail
}

export async function loadPool(): Promise<FeedResult<PoolData>> {
  const raw = await backend().GetPoolSnapshot('')
  const data = snapshotFrom(raw)
  const isStale = data.status === 'stale'
  const isUnavailable = data.status === 'unavailable'
  const failure = errorText(data.errors) ||
    (isStale || data.status === 'partial' || isUnavailable ? data.issueText : null) ||
    null
  if (isUnavailable || unknownPools(data).length === 4) throw new Error(failure ?? '池子取数失败')
  return {
    data,
    asOf: data.date,
    stale: isStale,
    partial: failure,
    retryError: isStale ? (failure ?? '本次刷新失败，沿用旧数据') : (data.layer === 'frozen' ? null : failure),
    fetchedAt: data.fetchedAt,
  }
}

/** 交易时段 60 秒、盘后 600 秒（pollMs 的盘后默认值 = 10 倍、至少 60 秒）。切走（没人订阅）即停。 */
export function usePool(): FeedState<PoolData> {
  return useFeed<PoolData>(POOL_KEY, loadPool, () => pollMs(60000), POOL_TIMEOUT_MS)
}

export const peekPool = () => peekFeed<PoolData>(POOL_KEY)

export function sourceLine(d: PoolData, compact = false): string {
  return poolSourceLine(d, d.date, compact)
}

export function poolSnapshotMeta(f: FeedState<PoolData>) {
  const d = f.data
  const errors = {...(d?.errors ?? {})}
  if (f.quality === 'error') errors[d ? 'refresh' : 'snapshot'] = f.error ?? '本次未更新'
  const notes: string[] = []
  if (d?.note) notes.push(d.note)
  if (d) {
    const missing = errorText(d.errors)
    if (missing) notes.push(missing)
    if (f.quality === 'error') notes.push('本次刷新失败，沿用上一份快照')
    if (!d.layer) notes.push('响应未记录在线或归档类型')
    if (!d.provider) notes.push('响应未记录数据商')
    if (!d.fetchedAt) notes.push('响应未记录完整采集时点')
    if (!d.date) notes.push('响应未确认数据日期')
  }
  if (!d?.layer) notes.push('包头 source 沿用协议默认值，实际类型见 data.layer')
  return {
    source: d?.layer ?? 'live' as const,
    provider: d?.provider ?? null,
    asOf: normalizeAsOf(d?.date),
    fetchedAt: d?.fetchedAt ?? null,
    errors,
    notes,
  }
}
