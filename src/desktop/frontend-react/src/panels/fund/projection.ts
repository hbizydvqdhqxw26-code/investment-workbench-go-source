// 基金（迁移序 20）取数：自选分页、排行分页、十大持仓、历史净值、多周期净值 K 线、代码搜索、关注/取关。
// 每个取数都走 core/feed 的共享投影（同 key 只取一份，视图与 snapshot() 读同一份）；
// 失败保留上一份并标错误，空表单独说明（Go 侧把「取数失败」也压成空数组，不能当「真的没有」）。
import {backend} from '../../core/backend'
import {peekFeed, refreshFeed, useFeed} from '../../core/feed'
import {pollMs} from '../../core/trading'
import {adjustOfSource, type AdjustResult} from '../dayk/period'
import {
  barsFrom, cardsFrom, clampPage, holdingsFrom, historyFrom, pagingOf, rankRowsFrom,
  type Bar, type FundCard, type FundKlt, type HoldingRow, type HistoryRow, type Market, type SortOrder,
} from './model'

// —— 自选（分页；Go 侧每页都会顺带抓一轮净值/估值，所以 60 秒）——

export interface FollowData {
  cards: FundCard[]
  total: number
  pages: number
  page: number
  pageSize: number
  keyword: string
  /** 估值/净值里最新的时点（不是取数时刻） */
  asOf: string | null
  /** 空表说明：没有关注就是真空白；接口失败也是空表，只能并列说明 */
  note: string | null
}

export const FOLLOW_PAGE_SIZE = 4

const followKey = (page: number, pageSize: number, keyword: string) => `fund:follow:${page}:${pageSize}:${keyword}`

export async function loadFollow(pageIndex: number, pageSize: number, keyword: string) {
  const res = await backend().GetFollowedFundPaged(pageIndex, pageSize, keyword)
  const cards = cardsFrom(res?.items)
  const pg = pagingOf(res)
  const page = clampPage(pageIndex, pg.pages)
  let asOf: string | null = null
  for (const c of cards) {
    const t = c.estimateTime ?? c.navDate
    if (t && (!asOf || t > asOf)) asOf = t
  }
  return {
    data: {
      cards, total: pg.total, pages: pg.pages, page, pageSize, keyword,
      asOf,
      note: cards.length
        ? null
        : keyword
          ? `没有匹配「${keyword}」的关注基金`
          : '还没有关注基金（Go 侧关注表为空，不是取数失败；也可能是接口没返回，用「刷新」再确认）',
    } satisfies FollowData,
    asOf,
  }
}

export const useFollow = (page: number, pageSize: number, keyword: string) =>
  useFeed<FollowData>(followKey(page, pageSize, keyword), () => loadFollow(page, pageSize, keyword), () => pollMs(60000, 300000))

export const peekFollow = (page: number, pageSize: number, keyword: string) =>
  peekFeed<FollowData>(followKey(page, pageSize, keyword))

/** 关注／取关之后重取当前页（只刷这一条，别把排行也惊动一遍）。 */
export const refreshFollow = (page: number, pageSize: number, keyword: string) =>
  refreshFeed(followKey(page, pageSize, keyword))

// —— 排行（分页；一天里只按收盘净值变，5 分钟/15 分钟）——

export interface RankData {
  rows: ReturnType<typeof rankRowsFrom>
  total: number
  pages: number
  page: number
  market: Market
  fundType: string
  sortField: string
  sortOrder: SortOrder
  asOf: string | null
  note: string | null
}

const rankKey = (market: Market, fundType: string, sortField: string, sortOrder: SortOrder, page: number, pageSize: number) =>
  `fund:rank:${market}:${fundType}:${sortField}:${sortOrder}:${page}:${pageSize}`

export async function loadRanking(
  market: Market, fundType: string, sortField: string, sortOrder: SortOrder, pageIndex: number, pageSize: number,
) {
  const res = await backend().GetFundRanking(market, fundType, sortField, sortOrder, pageIndex, pageSize)
  const rows = rankRowsFrom((res as {items?: unknown} | null)?.items)
  const pg = pagingOf(res)
  const page = clampPage(pageIndex, pg.pages)
  let asOf: string | null = null
  for (const r of rows) if (r.navDate && (!asOf || r.navDate > asOf)) asOf = r.navDate
  return {
    data: {
      rows, total: pg.total, pages: pg.pages, page, market, fundType, sortField, sortOrder, asOf,
      note: rows.length ? null : '这一档排行没有返回行（接口失败与真的没有数据都长这样，用「刷新」再确认）',
    } satisfies RankData,
    asOf,
  }
}

export const useRanking = (market: Market, fundType: string, sortField: string, sortOrder: SortOrder, page: number, pageSize: number) =>
  useFeed<RankData>(
    rankKey(market, fundType, sortField, sortOrder, page, pageSize),
    () => loadRanking(market, fundType, sortField, sortOrder, page, pageSize),
    () => pollMs(300000, 900000),
  )

export const peekRanking = (market: Market, fundType: string, sortField: string, sortOrder: SortOrder, page: number, pageSize: number) =>
  peekFeed<RankData>(rankKey(market, fundType, sortField, sortOrder, page, pageSize))

// —— 十大持仓（弹窗打开时才订阅）——

export interface HoldingsData {
  rows: HoldingRow[]
  /** 报告期（季报），没有就是 null */
  quarter: string | null
  note: string | null
}

export async function loadHoldings(code: string) {
  const list = await backend().GetFundTop10Holdings(code)
  const rows = holdingsFrom(list)
  return {
    data: {
      rows,
      quarter: rows.find(r => r.quarter)?.quarter ?? null,
      note: rows.length ? null : '十大持仓返回空表：可能这只基金这期还没披露，也可能取数失败（Go 侧两种情况都返回空）',
    } satisfies HoldingsData,
  }
}

export const useHoldings = (code: string | null) =>
  useFeed<HoldingsData>(code ? `fund:holdings:${code}` : null, () => loadHoldings(code ?? ''), () => pollMs(300000, 900000))

// —— 历史净值（近 30 条；弹窗打开时才订阅）——

export interface HistoryData {
  rows: HistoryRow[]
  asOf: string | null
  note: string | null
}

export async function loadHistory(code: string, rows = 30) {
  const list = await backend().GetFundHistoryNetValue(code, rows, '', '')
  const all = historyFrom(list)
  // Go 已按 pageSize 截；再按日期降序取前 rows 条，保证「最近 30 条」与复盘版同口径
  const sorted = all.filter(r => r.date).sort((a, b) => b.date.localeCompare(a.date)).slice(0, rows)
  return {
    data: {
      rows: sorted,
      asOf: sorted[0]?.date ?? null,
      note: sorted.length ? null : '历史净值返回空表：可能这只基金没有净值记录，也可能取数失败（两种情况都是空）',
    } satisfies HistoryData,
    asOf: sorted[0]?.date ?? null,
  }
}

export const useHistory = (code: string | null) =>
  useFeed<HistoryData>(code ? `fund:history:${code}` : null, () => loadHistory(code ?? ''), () => pollMs(300000, 900000))

// —— 历史净值弹窗里的多周期 K 线（101 日 / 102 周 / 103 月；换周期＝换 key 重取）——

export interface FundKlineData {
  adjustment: AdjustResult | null
  bars: Bar[]
  source: string | null
  klt: FundKlt
  note: string | null
}

export async function loadFundKline(code: string, klt: FundKlt) {
  const limit = klt === '103' ? 120 : klt === '102' ? 160 : 250
  const res = await backend().GetFundKLine(code, klt, limit)
  const bars = barsFrom(res?.data)
  const adjustment = res?.source === 'tencent(场内)' ? adjustOfSource(res.source, code, res.adjustment) : null
  return {
    data: {
      bars, source: res?.source ?? null, adjustment, klt,
      note: bars.length ? null : '净值 K 线返回空表：这只基金这段周期没有数据，或取数失败（两种情况都是空）',
    } satisfies FundKlineData,
    asOf: bars.length ? bars[bars.length - 1].day : null,
  }
}

export const useFundKline = (code: string | null, klt: FundKlt) =>
  useFeed<FundKlineData>(code ? `fund:kline:${code}:${klt}` : null, () => loadFundKline(code ?? '', klt), () => pollMs(300000, 900000))

// —— 搜索代码（关注用）——

export interface FundSearchHit {
  code: string
  name: string
  type: string | null
}

export async function searchFunds(keyword: string): Promise<FundSearchHit[]> {
  const kw = keyword.trim()
  if (!kw) return []
  const list = await backend().SearchFundCodes(kw)
  return Array.isArray(list)
    ? list
        .map(f => ({code: String(f?.code ?? '').trim(), name: String(f?.name ?? '').trim(), type: String(f?.type ?? '').trim() || null}))
        .filter(f => !!f.code)
    : []
}

// —— 关注 / 取关：拿 Go 的回执，不假装成功 ——

export async function followFund(code: string): Promise<string> {
  return backend().FollowFund(code)
}

export async function unfollowFund(code: string): Promise<string> {
  return backend().UnFollowFund(code)
}
