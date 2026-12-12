import {backend} from '../../core/backend'
import type {MinuteSparksWire} from '../../core/boardContextWire'
import {peekFeed, useFeed, type FeedResult, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS, SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {normalizeAsOf} from '../../lib/contract'
import {formatErrorMap} from '../../lib/format'
import {boardCtxOf, type BoardCtx} from './model'

// 板块上下文看板的两条投影：整包（GetBoardContext）与同组分时小图（GetMinuteSparks）。
// 整包按板块一条 feed；小图按「这一组代码」一条 feed——换排序换了前 N 只就是另一组。

export const boardCtxKey = (bk: string) => `boardctx:${bk.toUpperCase()}`

export async function loadBoardCtx(bk: string, name: string): Promise<FeedResult<BoardCtx>> {
  const res = await backend().GetBoardContext!(bk, name)
  const ctx = boardCtxOf(res)
  const errs = Object.entries(ctx.errors)
  const {summary} = formatErrorMap(ctx.errors)
  // 行情、分时、成分股全没取到：当这一轮失败（保留上一份），不拿空壳冒充「这个板块什么都没有」
  if (!ctx.quote && !ctx.trend.length && !ctx.members.length && !ctx.days.some(d => d.mainNet != null) && errs.length) {
    throw new Error(summary || errs.map(([k, v]) => `${k}：${v}`).join('；'))
  }
  const partial = summary || null
  return {data: ctx, asOf: normalizeAsOf(ctx.asOf), fetchedAt: normalizeAsOf(ctx.fetchedAt), partial}
}

/** 交易时段 30 秒、盘后 5 分钟，与板块排行同档。 */
export function useBoardCtx(bk: string | null, name: string): FeedState<BoardCtx> {
  return useFeed<BoardCtx>(bk ? boardCtxKey(bk) : null, () => loadBoardCtx(bk!, name), () => pollMs(30000, 300000), SNAPSHOT_TIMEOUT_MS)
}

export const peekBoardCtx = (bk: string): FeedState<BoardCtx> => peekFeed<BoardCtx>(boardCtxKey(bk))

import {sparksResult} from '../constituents/sparks'

export const sparksKey = (codes: readonly string[]) => `sparks:${codes.join(',')}`

async function loadSparks(codes: readonly string[]): Promise<FeedResult<MinuteSparksWire>> {
  const res = await backend().GetMinuteSparks!([...codes])
  return sparksResult(res)
}

/** 一分钟一次（分时本来就是分钟级），盘后 10 分钟。 */
export function useSparks(codes: readonly string[]): FeedState<MinuteSparksWire> {
  return useFeed<MinuteSparksWire>(codes.length ? sparksKey(codes) : null, () => loadSparks(codes), () => pollMs(60000, 600000), QUERY_TIMEOUT_MS)
}
