import {definePanel, type Snapshot} from '../../core/panels'
import {timelineState} from '../../core/timelineFeed'
import {TimelinePanel} from './TimelinePanel'

const PROJECTION = 'ListTimelineEvents(day) · AppendTimelineNote(note) · 事件 workflow:timeline（app_workflow.go）'
const NO_PROVIDER = '源未记来源：实况轴是本机 workspace/reviews/<day>/timeline.jsonl 的记录，不经外部数据源'

export const timelinePanel = definePanel({
  type: 'timeline',
  title: '盘中实况轴',
  description: '盘中情绪脉搏 + 速记 / 工作流 / 告警时间线；@股票 @板块 锁快照，单条或框选时段可拖给 AI 与复盘画布',
  keywords: 'shikuang timeline 实况 速记 情绪轴 盘中 记录',
  group: '研究与复盘',
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(): Snapshot {
    const s = timelineState.get()
    const status = !s.available ? 'unavailable' : s.error ? (s.events.length ? 'stale' : 'unavailable') : s.loading && !s.events.length ? 'unavailable' : s.events.length ? 'ok' : 'empty'
    return {
      type: 'timeline',
      source: 'live',
      projection: PROJECTION,
      params: {day: s.day},
      asOf: s.day || null,
      fetchedAt: null,
      status,
      errors: s.error ? {实况轴: s.error} : {},
      provider: null,
      note: NO_PROVIDER,
      data: s.available ? {day: s.day, count: s.events.length, events: s.events.map(e => ({at: e.at, kind: e.kind, text: e.text, entities: e.entities ?? [], snapshot: e.snapshot ?? null}))} : null,
    }
  },
  commands: ['canvas.removePanel', 'ai.ref.add'],
  minPxW: 280,
  minPxH: 260,
  defaultW: 4,
  defaultH: 14,
  View: () => <TimelinePanel />,
})
