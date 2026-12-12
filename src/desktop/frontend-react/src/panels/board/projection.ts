import {backend, type SectorAnchor} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {QUERY_TIMEOUT_MS, SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {parseAsOf} from '../../lib/format'
import {projectBoardRank, type BoardData} from './rankPacket'

export type {BoardData, BoardRow} from './rankPacket'

// 板块投影（复盘版 BoardPanel.vue 的三条取数）：
//   排行/资金 GetBoardRank(type, 'change'|'main', asc, 100)（东财 clist，行业 m:90 t:2 / 概念 t:3）
//   异动     GetSectorAnchors('')（财联社盘面异动，只留 cls* 板块条目）
//   字典     GetAllBKCodes() + GetAllConceptCodes()（异动只给板块名，点行要映射回东财 BK）
// 单位：main_net 等 = 元，change_pct / main_pct / leader_pct = 百分数。未知留 null，不写 0。

export type BoardType = 'industry' | 'concept'
export type BoardTab = 'rank' | 'fund' | 'move' | 'dynamic'
// 板块名 ↔ 东财 BK 的唯一实现留在 core/boardCatalog；这里只转发给沿用旧导入路径的面板。
export {bkDict, lookupBk} from '../../core/boardCatalog'

export const BOARD_TABS: {key: BoardTab; label: string}[] = [
  {key: 'rank', label: '排行'},
  {key: 'fund', label: '资金'},
  {key: 'move', label: '异动'},
  {key: 'dynamic', label: '动态板块'},
]

export function defaultTab(v: unknown): BoardTab {
  return v === 'fund' || v === 'move' || v === 'dynamic' ? v : 'rank'
}

export function defaultBoardType(v: unknown): BoardType {
  return v === 'concept' ? 'concept' : 'industry'
}

/** 每个「类型 + 排序 + 方向」一条 feed：换页签/换排序立刻按新 key 取数，旧 key 没人订阅就不再轮询。 */
export function boardKey(type: BoardType, sort: 'change' | 'main', asc: boolean): string {
  return `board:${type}:${sort}:${asc ? 'asc' : 'desc'}`
}

export async function loadBoard(
  type: BoardType,
  sort: 'change' | 'main',
  asc: boolean,
): Promise<FeedResult<BoardData>> {
  return projectBoardRank(await backend().GetBoardRank(type, sort, asc, 100))
}

/** 复盘版 `usePoll(loadActive, 30000, 300000)` 同档；只有当前页签的那条在订阅。 */
export function useBoard(
  type: BoardType,
  sort: 'change' | 'main',
  asc: boolean,
  active: boolean,
): FeedState<BoardData> {
  return useFeed<BoardData>(
    active ? boardKey(type, sort, asc) : null,
    () => loadBoard(type, sort, asc),
    () => pollMs(30000, 300000),
    QUERY_TIMEOUT_MS,
  )
}

export const peekBoard = (type: BoardType, sort: 'change' | 'main', asc: boolean): FeedState<BoardData> =>
  peekFeed<BoardData>(boardKey(type, sort, asc))

// —— 异动（财联社）——

export interface AnchorRow {
  id: string
  /** "YYYY-MM-DD HH:MM:SS" */
  time: string
  name: string
  dir: 'up' | 'down'
}

export const ANCHOR_KEY = 'board-anchors:today'
/** 复盘版只留 cls* 板块条目、按时间倒序、最多 80 条；日期不筛（页脚显示最近一条的日期）。 */
export const ANCHOR_LIMIT = 80

export async function loadBoardAnchors(): Promise<{data: AnchorRow[]; asOf: string | null}> {
  const list = await backend().GetSectorAnchors('')
  const rows = (Array.isArray(list) ? (list as SectorAnchor[]) : [])
    .filter(a => String(a.symbol_code || '').toLowerCase().startsWith('cls') && a.symbol_name)
    .map(a => ({
      id: [a.c_time, a.symbol_code, a.symbol_name].join('|'),
      time: String(a.c_time || ''),
      name: String(a.symbol_name),
      dir: (a.float === 'down' ? 'down' : 'up') as 'up' | 'down',
    }))
    .filter(a => a.time)
    .sort((a, b) => b.time.localeCompare(a.time))
    .slice(0, ANCHOR_LIMIT)
  // 时点只写日期：财联社锚点是 YYYY-MM-DD HH:MM:SS，按 C01 解析出 date 段，不自己截串
  return {data: rows, asOf: parseAsOf(rows[0]?.time ?? null).date}
}

/** 复盘版 `usePoll(loadAnchors, 300000, 900000)`：只在异动页签订阅，切走就停。 */
export function useBoardAnchors(active: boolean): FeedState<AnchorRow[]> {
  return useFeed<AnchorRow[]>(active ? ANCHOR_KEY : null, loadBoardAnchors, () => pollMs(300000, 900000), SNAPSHOT_TIMEOUT_MS)
}

export const peekBoardAnchors = (): FeedState<AnchorRow[]> => peekFeed<AnchorRow[]>(ANCHOR_KEY)

/** 页脚时点：复盘版「更新 HH:MM:SS」，不是今天写「更新 MM-DD HH:MM:SS」；取不到「未取到」。 */
export function boardAsOf(asOf: string | null, today = new Date()): string {
  const s = String(asOf || '')
  if (!s) return '未取到'
  if (s.includes(' ')) {
    const d = s.slice(0, 10)
    const t = s.slice(11, 19)
    const ymd = today.toLocaleDateString('sv-SE')
    return d === ymd ? '更新 ' + t : '更新 ' + d.slice(5) + ' ' + t
  }
  return '更新 ' + s
}

/** 异动行的时间只显示 HH:MM（复盘版 hhmm）。 */
export const hmText = (s: string) => String(s || '').slice(11, 16)
