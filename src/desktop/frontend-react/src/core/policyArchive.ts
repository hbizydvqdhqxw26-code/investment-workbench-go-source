import type {Packet} from './panels'
import {shanghaiClock} from '../lib/tradingWindow.ts'
export interface PolicyQuery {start_date: string; end_date: string; source: string; keyword: string; limit: number; cursor?: string}
export interface PolicyRow {id: number; title: string; url: string; date: string; source: string; fetched_at: string}
export type PolicyPacket = Packet<{current_state: {total_matches: number; returned: number; has_more: boolean; next_cursor: string | null; body_available: boolean}; process: PolicyRow[]; gaps: string[]}>
export function policyQuery(params: Record<string, unknown> = {}, now = new Date()): PolicyQuery {
  const today = shanghaiClock(now).date
  const text = (key: string, fallback = '') => typeof params[key] === 'string' ? params[key] as string : fallback
  return {start_date: text('policyStart', today.slice(0,8) + '01'), end_date: text('policyEnd', today), source: text('policySource'), keyword: text('policyKeyword'), limit: 30, ...(text('policyCursor') ? {cursor: text('policyCursor')} : {})}
}
export const policyKey = (query: PolicyQuery) => 'news-policy:' + JSON.stringify(query)
export function policyPacket(raw: string): PolicyPacket {
  const p = JSON.parse(raw)
  if (p?.projection !== 'policy_news_archive' || !['ok','empty','partial','unavailable','stale'].includes(p.status)) throw new Error('政策归档回包格式无效')
  if (p.status !== 'unavailable' && (!Array.isArray(p.data?.process) || !p.data?.current_state)) throw new Error('政策归档缺少查询结果')
  return p
}
export function policyQuestion(row: PolicyRow): string {
  return '请核对并解读这条政策归档：' + row.date + '，' + row.source + '，《' + row.title + '》。先查原始归档，区分发布日期与首次入库时点；目前只有标题和原文链接，不能据此声称已经读过正文。'
}
export function policyLink(raw: string): string | null {
  try { const url = new URL(raw); return ['http:','https:'].includes(url.protocol) ? url.href : null } catch { return null }
}
