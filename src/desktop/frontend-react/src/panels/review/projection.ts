import {backend} from '../../core/backend'
import {peekFeed, useFeed} from '../../core/feed'
import {KIND_LABEL, pageFrom, recordFrom, type ReviewKind, type ReviewPage, type ReviewRecord} from './model'

// 每日复盘 / 盘前策略的投影：
//  - `review-daily:<date>` / `review-strategy:<date>`：按日取那一条（正文只在按日取里返回）；
//  - `review-list-daily` / `review-list-strategy`：历史页（Go 列表不带正文）。
// 生成是后台任务：调用只回一句「生成中」，正文由 *Progress 事件流进来、*Generated 事件收尾，
// 之后统一走 refreshFeed 重取，界面与数据包读的是同一份。

export const recordKey = (kind: ReviewKind, date: string) => `review-${kind}:${date}`
export const listKey = (kind: ReviewKind) => `review-list-${kind}`

export interface ProgressEvent {
  date: string
  chunk: string
}

export interface GeneratedEvent {
  date: string
  status: string
  summary: string
  errorMessage: string
}

const s = (v: unknown): string => (typeof v === 'string' ? v : '')

export async function loadRecord(kind: ReviewKind, date: string): Promise<{data: ReviewRecord | null; asOf: string | null}> {
  const b = backend()
  const raw = kind === 'daily'
    ? await b.GetDailyReviewByDate(date)
    : await b.GetMorningStrategyByDate(date)
  const rec = recordFrom(raw, kind)
  // 没有记录时 as_of 留 null：这天没有报告，不能拿查询日期冒充「报告日期」
  return {data: rec, asOf: rec?.date || null}
}

export async function loadList(kind: ReviewKind, page = 1, pageSize = 50): Promise<{data: ReviewPage}> {
  const b = backend()
  const raw = kind === 'daily'
    ? await b.GetDailyReviewList(page, pageSize)
    : await b.GetMorningStrategyList(page, pageSize)
  const p = pageFrom(raw, kind)
  if (!p) throw new Error(`${KIND_LABEL[kind]}历史本次没有返回数据`)
  return {data: p}
}

/** 按日取（共享投影）：生成中 3 秒一取兜底事件丢失，平时 60 秒。 */
export function useRecord(kind: ReviewKind, date: string, fast: () => boolean) {
  return useFeed<ReviewRecord | null>(
    recordKey(kind, date),
    () => loadRecord(kind, date),
    () => (fast() ? 3000 : 60000),
  )
}

export function useList(kind: ReviewKind) {
  return useFeed<ReviewPage>(listKey(kind), () => loadList(kind), () => 60000)
}

export const peekRecord = (kind: ReviewKind, date: string) => peekFeed<ReviewRecord | null>(recordKey(kind, date))
export const peekList = (kind: ReviewKind) => peekFeed<ReviewPage>(listKey(kind))

/** 手动生成：Go 立刻返回一句「生成中」，真正的流水线在后台协程里（回执里会贴这句原文）。 */
export function reviewGenerator(kind: ReviewKind) {
  const b = backend()
  return b.GenerateReview ? (date: string, configId: number, digest: string) => b.GenerateReview!(kind, date, configId, digest) : undefined
}

/** 删除：Go 只回一句中文结果（删除成功 / 删除失败：…），没有错误通道。 */
export async function remove(kind: ReviewKind, id: number): Promise<string> {
  const b = backend()
  return s(kind === 'daily' ? await b.DeleteDailyReview(id) : await b.DeleteMorningStrategy(id))
}

/** 订阅生成事件（*Progress 增量 / *Generated 收尾）。照 core/backend.ts 既有的 EventsOn 封装接，
 *  不另造一套；返回取消订阅函数（两个事件一起解绑）。 */
export function subscribeReview(
  kind: ReviewKind,
  onProgress: (ev: ProgressEvent) => void,
  onGenerated: (ev: GeneratedEvent) => void,
): () => void {
  const b = backend()
  if (!b.GenerateReview) return () => {}
  const progress = (payload: unknown) => {
    const p = (payload ?? {}) as Record<string, unknown>
    onProgress({date: s(p.date), chunk: s(p.chunk)})
  }
  const generated = (payload: unknown) => {
    const p = (payload ?? {}) as Record<string, unknown>
    onGenerated({date: s(p.date), status: s(p.status), summary: s(p.summary), errorMessage: s(p.errorMessage)})
  }
  const offP = kind === 'daily' ? b.OnDailyReviewProgress(progress) : b.OnMorningStrategyProgress(progress)
  const offG = kind === 'daily' ? b.OnDailyReviewGenerated(generated) : b.OnMorningStrategyGenerated(generated)
  return () => { offP(); offG() }
}
