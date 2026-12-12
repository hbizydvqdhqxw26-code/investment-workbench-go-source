import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState, type FeedResult} from '../../core/feed'
import {QUERY_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import type {MinuteSparksWire} from '../../core/minuteSparksWire'
import {
  errorsText, pageFromPacket, partialText, UNAVAILABLE_TEXT, type ConstituentRow, type ConstituentsPage, type SortKey,
} from './packet'

// 板块成分股投影（复盘版 ConstituentsPanel.vue）：
//   GetBKConstituentsPacket(bk) —— 东财 clist 翻页抓取，包自带 ok/empty/partial/unavailable 状态与
//   source_total/fetched/failed_pages（C10）；行业与概念共用 BK 代码体系。
// 排序在**客户端**做（旧版也是）：只有降序，未知始终排最后，真实 0 仍按 0 参与。规则在 packet.ts。
// 未知与 0：后端按 UnknownFields 回 null，真实 0 保留；时点、来源和说明取该次数据包。

export type {ConstituentRow, ConstituentsPage}
export {
  SORT_KEYS, codeText, defaultSortKey, sortRows, type SortKey,
} from './packet'

/** 成分股按板块一条 feed：板块不变就复用，换板块立刻按新 key 取数（旧 feed 没人订阅就停轮询）。
 *  没有板块时不订阅（key=null），也不发请求——「未选板块」是界面上的一句话，不是一次空读。 */
export const constituentsKey = (bk: string) => `constituents:${bk}`

export async function loadConstituents(bk: string): Promise<FeedResult<ConstituentsPage>> {
  const page = pageFromPacket(await backend().GetBKConstituentsPacket(bk))
  if (page.status === 'unavailable') throw new Error(errorsText(page.errors) || page.note || UNAVAILABLE_TEXT)
  // 包说 partial 时把「已取/源共/失败页」带进 feed 的错误位：界面按包状态渲染，这一行只补说明
  const partial = page.status === 'partial' ? partialText(page) : null
  return {data: page, partial, retryError: partial && (page.failedPages.length || Object.keys(page.errors).length) ? partial : null,
    asOf: page.asOf, fetchedAt: page.fetchedAt}
}

/** 复盘版 usePoll(load, 15000, 300000)：盘中 15 秒、其余 5 分钟。 */
export function useConstituents(bk: string | null): FeedState<ConstituentsPage> {
  return useFeed<ConstituentsPage>(
    bk ? constituentsKey(bk) : null,
    () => loadConstituents(bk as string),
    () => pollMs(15000, 300000),
    QUERY_TIMEOUT_MS,
  )
}

export const peekConstituents = (bk: string | null): FeedState<ConstituentsPage> | null =>
  bk ? peekFeed<ConstituentsPage>(constituentsKey(bk)) : null

/** 联动组里的板块目标（core/appState.panelSector 的返回形状）。 */
export type Sector = {bk: string; name: string}

/** 交给模型的 data：键名与 Go `wbConstituentRow` 对齐（snake_case 由本层归一），
 *  分页字段 source_total/fetched/failed_pages 随包带上（C10）。 */
export function constituentsPacket(sector: Sector | null, sortKey: SortKey, page: ConstituentsPage) {
  if (!sector) return null
  const rows = page.rows
  return {
    kind: 'constituents',
    bk: sector.bk,
    name: sector.name,
    sort_key: sortKey,
    direction: 'desc',
    status: page.status,
    source_total: page.sourceTotal,
    fetched: page.fetched,
    failed_pages: page.failedPages,
    total: rows.length,
    units: {
      price: '元',
      deal_amount: '元',
      flow_mv: '元',
      total_mv: '元',
      main_net: '元',
      volume: '手',
      change_pct: '百分数（3.5 表示 3.5%）',
      turnover: '百分数',
      main_net_pct: '百分数',
      pe: '倍',
      pb: '倍',
    },
    note: page.note,
    rows: rows.map(r => ({
      code: r.code,
      name: r.name,
      price: r.price,
      change_pct: r.changePct,
      change: r.change,
      volume: r.volume,
      deal_amount: r.dealAmount,
      turnover: r.turnover,
      volume_ratio: r.volumeRatio,
      flow_mv: r.flowMv,
      total_mv: r.totalMv,
      pe: r.pe,
      pb: r.pb,
      main_net: r.mainNet,
      main_net_pct: r.mainNetPct,
    })),
  }
}

/** 容器参数里固定的板块（展台里拼板块看板时这样传）；没有就返回 null，由联动组决定。 */
export function fixedSector(params: Record<string, unknown> | undefined | null): {bk: string; name: string} | null {
  const bk = typeof params?.bk === 'string' ? params.bk.trim().toUpperCase() : ''
  if (!/^BK\d+$/.test(bk)) return null
  return {bk, name: typeof params?.name === 'string' && params.name.trim() ? params.name.trim() : bk}
}

// —— 小图画法：成分股批量分时（Go GetMinuteSparks，通达信，一次最多 40 只）——
// 与板块上下文看板共用同一条 `sparks:` feed key，同一组代码不重复取数。分钟级数据，一分钟一次，盘后 10 分钟。
export const sparksKey = (codes: readonly string[]) => `sparks:${codes.join(',')}`

import {sparksResult} from './sparks'

export {sparksAsOf, sparksResult} from './sparks'

async function loadSparks(codes: readonly string[]): Promise<FeedResult<MinuteSparksWire>> {
  const res = await backend().GetMinuteSparks!([...codes])
  return sparksResult(res)
}

export function useSparks(codes: readonly string[]): FeedState<MinuteSparksWire> {
  return useFeed<MinuteSparksWire>(codes.length ? sparksKey(codes) : null, () => loadSparks(codes), () => pollMs(60000, 600000), QUERY_TIMEOUT_MS)
}
