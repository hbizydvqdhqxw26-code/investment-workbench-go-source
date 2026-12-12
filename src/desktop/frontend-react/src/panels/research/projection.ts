import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {RESEARCH_LIMIT, rowsFrom, type ResearchRow} from './model'

// 研报投影：一条按股票代码取的绑定（App.StockResearchReport = 东财 reportapi 近 7 个上海自然日），
// 与 stock_research_reports 共用后端研报读取；工具另可指定日期窗口与分页。研报一天更新几次就够：盘中 10 分钟、盘后 60 分钟（自定）。

export function researchKey(code: string): string {
  return `research:${code}`
}

const researchMs = () => pollMs(600_000, 3_600_000)

export async function loadReports(code: string, limit = RESEARCH_LIMIT): Promise<{data: ResearchRow[]; asOf: string | null}> {
  const res = await backend().StockResearchReport(code)
  // 绑定 null / 抛错才算这一路失败；空数组＝源确认近 7 日没有研报（真的没有）。
  if (res == null) throw new Error('研报本次没有返回数据')
  const rows = rowsFrom(res).slice(0, limit)
  return {data: rows, asOf: rows[0]?.date || null}
}

export function useReports(code: string | null): FeedState<ResearchRow[]> {
  return useFeed<ResearchRow[]>(code ? researchKey(code) : null, () => loadReports(code ?? ''), researchMs, QUERY_TIMEOUT_MS)
}

export const peekReports = (code: string): FeedState<ResearchRow[]> => peekFeed<ResearchRow[]>(researchKey(code))
