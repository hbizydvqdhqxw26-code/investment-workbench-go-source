import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {NOTICE_LIMIT, rowsFrom, type NoticeRow} from './model'

// 公告投影：一条按股票代码取的绑定（App.StockNotice，与 stock_notices 共用后端公告读取）。
// 公告随时可能发布，但不是秒级更新：盘中 5 分钟、盘后 15 分钟轮询（自定）。

export function noticeKey(code: string): string {
  return `notice:${code}`
}

const noticeMs = () => pollMs(300_000, 900_000)

export async function loadNotices(code: string, limit = NOTICE_LIMIT): Promise<{data: NoticeRow[]; asOf: string | null}> {
  const res = await backend().StockNotice(code)
  // 绑定返回 null / 抛错才算这一路失败；返回空数组＝源确认这段时间没有公告（真的没有），不冒充失败。
  if (res == null) throw new Error('公告本次没有返回数据')
  const rows = rowsFrom(res).slice(0, limit)
  // 行情时点＝最新一条公告的日期（源只给到日 + 时刻，日期部分是权威的）
  return {data: rows, asOf: rows[0]?.date || null}
}

export function useNotices(code: string | null): FeedState<NoticeRow[]> {
  return useFeed<NoticeRow[]>(code ? noticeKey(code) : null, () => loadNotices(code ?? ''), noticeMs, QUERY_TIMEOUT_MS)
}

export const peekNotices = (code: string): FeedState<NoticeRow[]> => peekFeed<NoticeRow[]>(noticeKey(code))
