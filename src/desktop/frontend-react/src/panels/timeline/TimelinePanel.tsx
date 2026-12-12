import {useMemo, useRef, useState, type DragEvent} from 'react'
import {execute} from '../../core/commands'
import {usePulse, pulseSeries} from '../../core/intradayPulse'
import {showToast} from '../../core/toast'
import {eventChip, rangeChip, writeChip} from '../../core/timelineDrag'
import {appendTimelineNote, useMentionCandidates, useTimeline} from '../../core/timelineFeed'
import {activeMentionQuery, applyMention, type MentionCandidate} from '../../core/timelineNote'
import type {TimelineEventWire} from '../../core/workflowWire'
import {localDate} from '../../lib/format'
import {IntradayTimelineView, type TimelineItem} from '../../views/IntradayTimelineView'
import {clockOfX, isoAt} from '../../views/timelineAxis'

// 实况情绪轴容器：取当日实况、情绪脉搏与 @ 联想，把拖拽写成上下文芯片；视图本身零后端依赖。

export function toTimelineItems(events: readonly TimelineEventWire[]): TimelineItem[] {
  return events.map(e => ({id: e.id, at: e.at, kind: e.kind === 'workflow' ? 'workflow' : 'note', text: e.text, entities: e.entities ?? []}))
}

export function TimelinePanel({day: dayProp, compact}: {day?: string; compact?: boolean}) {
  const day = dayProp || localDate()
  const tl = useTimeline(day)
  const pulse = usePulse()
  const [draft, setDraft] = useState('')
  const [caret, setCaret] = useState(0)
  const [busy, setBusy] = useState(false)
  const picked = useRef<MentionCandidate[]>([])
  const mq = activeMentionQuery(draft, caret)
  const cands = useMentionCandidates(mq?.query ?? null)
  const series = useMemo(() => pulseSeries(pulse.data?.today ?? null, 'median'), [pulse.data])
  const items = useMemo(() => toTimelineItems(tl.events), [tl.events])

  const submit = async () => {
    const text = draft.trim()
    if (!text) return
    setBusy(true)
    try {
      await appendTimelineNote(text, picked.current)
      setDraft('')
      picked.current = []
    } catch (e) {
      showToast(`速记没有记下：${e instanceof Error ? e.message : String(e)}`, {tone: 'error'})
    } finally {
      setBusy(false)
    }
  }

  const byId = (id: string) => tl.events.find(e => e.id === id)
  const onItemDrag = (it: TimelineItem, e: DragEvent<HTMLElement>) => {
    const ev = byId(it.id)
    if (!ev) return
    e.dataTransfer.effectAllowed = 'copy'
    writeChip(e.dataTransfer, eventChip(ev))
  }
  const onRangeDrag = (r: {from: number; to: number}, e: DragEvent<HTMLElement>) => {
    e.dataTransfer.effectAllowed = 'copy'
    writeChip(e.dataTransfer, rangeChip(day, isoAt(day, clockOfX(r.from)), isoAt(day, clockOfX(r.to)), tl.events))
  }
  const onPickItem = (it: TimelineItem) => {
    const code = it.entities?.[0]
    if (!code) return
    const cmd = /^(sh|sz|bj)\d{6}$/.test(code) ? execute('stock.openContext', {code}) : execute('board.openContext', {bk: code})
    void cmd.then(r => { if (!r.ok) showToast(r.error, {tone: 'error'}) })
  }

  return (
    <IntradayTimelineView
      title={`盘中实况 ${day.slice(5)}`}
      pulse={series}
      pulseLabel={series.length ? '中位数涨幅脉搏' : tl.available ? '脉搏暂无留存' : '宿主未接入实况轴'}
      items={items}
      draft={draft}
      busy={busy || !tl.available}
      emptyText={tl.error ? `实况没有取到：${tl.error}` : tl.loading ? '读取中…' : undefined}
      onDraftChange={(text, c) => { setDraft(text); setCaret(c) }}
      onSubmit={() => void submit()}
      suggestions={mq ? cands.map(c => ({key: `${c.kind}:${c.code}`, label: c.name || c.code, hint: c.code})) : []}
      onPickSuggestion={key => {
        const c = cands.find(x => `${x.kind}:${x.code}` === key)
        if (!c) return
        picked.current = [...picked.current.filter(p => p.code !== c.code), c]
        const next = applyMention(draft, caret, c)
        setDraft(next.text)
        setCaret(next.caret)
      }}
      onItemDragStart={onItemDrag}
      onRangeDragStart={onRangeDrag}
      onPickItem={onPickItem}
      compact={compact}
    />
  )
}
