import {useEffect, useState} from 'react'
import {backend} from './backend'
import {loadBoardCatalog} from './boardCatalog'
import {peekPulse} from './intradayPulse'
import {createStore, useStore} from './store'
import {noteEntities, suggestMentions, type MentionCandidate} from './timelineNote'
import type {TimelineEventWire} from './workflowWire'

// 当日实况轴的共享状态：面板、复盘页左栏与 AI 侧栏「沉淀到实况轴」读同一份。
// 真值在 Go 落盘的 timeline.jsonl：进页 ListTimelineEvents 取一次，之后靠 workflow:timeline 推送追加。

export interface TimelineState {
  day: string
  events: TimelineEventWire[]
  loading: boolean
  error: string | null
  available: boolean
}

export const timelineState = createStore<TimelineState>({day: '', events: [], loading: false, error: null, available: true})

let unsubscribe: (() => void) | null = null

function mergeEvent(list: TimelineEventWire[], ev: TimelineEventWire): TimelineEventWire[] {
  if (list.some(e => e.id === ev.id)) return list
  return [...list, ev].sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
}

function ensureSubscribed() {
  if (unsubscribe) return
  const on = backend().OnWorkflowTimeline
  if (!on) return
  unsubscribe = on(ev => {
    timelineState.set(s => (s.day === ev.day ? {...s, events: mergeEvent(s.events, ev)} : s))
  })
}

export async function loadTimeline(day: string): Promise<void> {
  const b = backend()
  ensureSubscribed()
  if (!b.ListTimelineEvents) {
    timelineState.set({day, events: [], loading: false, error: null, available: false})
    return
  }
  timelineState.set(s => ({...s, day, loading: true, error: null, available: true, events: s.day === day ? s.events : []}))
  try {
    const list = (await b.ListTimelineEvents(day)) ?? []
    timelineState.set(s => (s.day === day ? {...s, loading: false, events: [...list].sort((x, y) => Date.parse(x.at) - Date.parse(y.at))} : s))
  } catch (e) {
    const msg = e instanceof Error ? e.message : String(e)
    timelineState.set(s => (s.day === day ? {...s, loading: false, error: msg} : s))
  }
}

export function useTimeline(day: string): TimelineState {
  useEffect(() => {
    if (day) void loadTimeline(day)
  }, [day])
  return useStore(timelineState, s => s)
}

/** 冻结快照：写入瞬间的情绪脉搏最后一行 + 涉及个股的现价（都是后端算好的读数，原样带上）。 */
export async function freezeSnapshot(entities: readonly string[]): Promise<Record<string, unknown>> {
  const pulseRows = peekPulse().data?.today ?? []
  const last = pulseRows.length ? pulseRows[pulseRows.length - 1] : null
  const stocks = entities.filter(c => /^(sh|sz|bj)\d{6}$/.test(c))
  let quotes: Record<string, {price: number; changePercent: number | null; time: string}> = {}
  if (stocks.length) {
    try {
      const rows = await backend().GetWatchQuotes(stocks)
      quotes = Object.fromEntries((rows ?? []).map(q => [q.code, {price: q.price, changePercent: q.changePercent ?? null, time: q.time}]))
    } catch {
      quotes = {}
    }
  }
  return {pulse: last, quotes}
}

export async function appendTimelineNote(text: string, candidates: readonly MentionCandidate[] = []): Promise<TimelineEventWire> {
  const append = backend().AppendTimelineNote
  if (!append) throw new Error('当前桌面程序尚未接入盘中实况轴，请更新桌面程序。')
  const entities = noteEntities(text, candidates)
  const snapshot = await freezeSnapshot(entities)
  const ev = await append({text: text.trim(), entities, snapshot})
  timelineState.set(s => (s.day === ev.day ? {...s, events: mergeEvent(s.events, ev)} : s))
  return ev
}

function stockCandidate(row: {ts_code?: string; symbol?: string; name?: string}): MentionCandidate | null {
  const m = /^(\d{6})\.(SH|SZ|BJ)$/i.exec(String(row.ts_code ?? ''))
  if (!m || !row.name) return null
  return {kind: 'stock', code: `${m[2].toLowerCase()}${m[1]}`, name: row.name}
}

let boardCands: MentionCandidate[] | null = null

/** @ 联想候选：个股走 GetStockList 模糊查，板块走板块目录；空查询不发请求。 */
export function useMentionCandidates(query: string | null): MentionCandidate[] {
  const [cands, setCands] = useState<MentionCandidate[]>([])
  useEffect(() => {
    if (query == null || !query.trim()) { setCands([]); return }
    let live = true
    const q = query.trim()
    const t = setTimeout(async () => {
      const [stocks, boards] = await Promise.all([
        backend().GetStockList(q).then(rows => (rows ?? []).map(stockCandidate).filter((c): c is MentionCandidate => c != null)).catch(() => []),
        boardCands
          ? Promise.resolve(boardCands)
          : loadBoardCatalog().then(r => (boardCands = r.entries.map(e => ({kind: 'board' as const, code: e.bk, name: e.name})))).catch(() => []),
      ])
      if (live) setCands(suggestMentions(q, [...stocks.slice(0, 6), ...boards], 8))
    }, 120)
    return () => { live = false; clearTimeout(t) }
  }, [query])
  return cands
}
