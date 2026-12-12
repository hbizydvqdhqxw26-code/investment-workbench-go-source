import {useRef, useState, type DragEvent, type KeyboardEvent, type PointerEvent} from 'react'
import {cn} from '../lib/cn'
import {SESSION_MINUTES, linePath, type SeriesPoint} from './series'
import {clockOfIso, clockOfX, eventX, percentOfX, sortedRange, xOfPointer} from './timelineAxis'

// 盘中实况与情绪演变轴（纯视图：数据与回调全部由调用方传入，不认 core / ui / 后端）。
//  · 顶部：09:30–15:00 情绪脉搏折线 + 事件分钟刻度；按住拖动框选时段，框出的时段芯片可拖走；
//  · 中部：按时间排的实况卡（速记 / 工作流 / 告警 / AI 轨迹），每张卡可拖走；
//  · 底部：单行速记框，@ 联想由调用方给候选，回车提交。

export type TimelineItemKind = 'note' | 'workflow' | 'alert' | 'ai'

export interface TimelineItem {
  id: string
  /** ISO 时刻或 HH:MM */
  at: string
  kind: TimelineItemKind
  text: string
  /** 标的展示名（调用方已解析） */
  entities?: readonly string[]
}

export interface TimelineSuggestion {
  key: string
  label: string
  hint?: string
}

export interface IntradayTimelineViewProps {
  title?: string
  pulse: readonly SeriesPoint[]
  pulseLabel?: string
  pulseDomain?: {lo: number; hi: number}
  items: readonly TimelineItem[]
  draft: string
  onDraftChange(text: string, caret: number): void
  onSubmit(): void
  suggestions?: readonly TimelineSuggestion[]
  onPickSuggestion?(key: string): void
  busy?: boolean
  emptyText?: string
  /** 拖走单条：调用方往 dataTransfer 写上下文芯片 */
  onItemDragStart?(item: TimelineItem, e: DragEvent<HTMLElement>): void
  /** 拖走框选时段（分钟 0–240） */
  onRangeDragStart?(range: {from: number; to: number}, e: DragEvent<HTMLElement>): void
  /** 单条右侧动作（例如「打开上下文」），给了才画 */
  onPickItem?(item: TimelineItem): void
  compact?: boolean
  className?: string
}

const KIND_LABEL: Record<TimelineItemKind, string> = {note: '速记', workflow: '工作流', alert: '告警', ai: 'AI'}
const KIND_DOT: Record<TimelineItemKind, string> = {note: 'bg-muted', workflow: 'bg-accent', alert: 'bg-warn', ai: 'bg-faint'}

const PULSE_W = 240
const PULSE_H = 48

export function IntradayTimelineView({
  title = '盘中实况',
  pulse,
  pulseLabel,
  pulseDomain,
  items,
  draft,
  onDraftChange,
  onSubmit,
  suggestions = [],
  onPickSuggestion,
  busy,
  emptyText = '还没有实况：下方输入一句，@股票 / @板块 会锁定当时快照',
  onItemDragStart,
  onRangeDragStart,
  onPickItem,
  compact,
  className,
}: IntradayTimelineViewProps) {
  const [sel, setSel] = useState<{from: number; to: number} | null>(null)
  const [hot, setHot] = useState(0)
  const anchor = useRef<number | null>(null)
  const ys = pulse.map(p => p.y).filter((y): y is number => y != null && Number.isFinite(y))
  const lo = pulseDomain?.lo ?? (ys.length ? Math.min(...ys) : 0)
  const hiRaw = pulseDomain?.hi ?? (ys.length ? Math.max(...ys) : 1)
  const hi = hiRaw > lo ? hiRaw : lo + 1
  const path = linePath(pulse, PULSE_W, PULSE_H, lo, hi, SESSION_MINUTES)
  const marks = items.flatMap(it => {
    const x = eventX(it.at)
    return x == null ? [] : [{id: it.id, x, kind: it.kind}]
  })

  const onDown = (e: PointerEvent<HTMLDivElement>) => {
    const x = xOfPointer(e.nativeEvent.offsetX, e.currentTarget.clientWidth)
    anchor.current = x
    setSel({from: x, to: x})
    e.currentTarget.setPointerCapture(e.pointerId)
  }
  const onMove = (e: PointerEvent<HTMLDivElement>) => {
    if (anchor.current == null) return
    setSel(sortedRange(anchor.current, xOfPointer(e.nativeEvent.offsetX, e.currentTarget.clientWidth)))
  }
  const onUp = () => {
    anchor.current = null
    setSel(s => (s && s.to - s.from < 1 ? null : s))
  }
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (suggestions.length && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      e.preventDefault()
      setHot(h => (h + (e.key === 'ArrowDown' ? 1 : suggestions.length - 1)) % suggestions.length)
      return
    }
    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      if (suggestions.length && onPickSuggestion) {
        onPickSuggestion(suggestions[Math.min(hot, suggestions.length - 1)].key)
        setHot(0)
      } else if (draft.trim() && !busy) {
        onSubmit()
      }
    }
  }

  return (
    <div className={cn('@container flex h-full min-h-0 min-w-0 flex-col bg-panel', className)}>
      <div className="flex min-h-8 min-w-0 shrink-0 items-center gap-2 px-3 pt-2">
        <b className="min-w-0 truncate text-[12.5px] font-semibold text-fg">{title}</b>
        {pulseLabel && <span className="min-w-0 truncate text-[11px] text-muted">{pulseLabel}</span>}
        {sel && sel.to > sel.from && (
          <span
            draggable={!!onRangeDragStart}
            onDragStart={e => onRangeDragStart?.(sel, e)}
            className="ml-auto shrink-0 cursor-grab rounded-ctl border border-line bg-tile px-2 py-0.5 text-[11px] text-fg num"
            title="拖到 AI 侧栏或复盘画布"
          >
            {clockOfX(sel.from)}–{clockOfX(sel.to)} ⠿
          </span>
        )}
      </div>
      <div className="relative mx-3 mt-1 shrink-0 select-none" style={{height: compact ? 40 : 56}}>
        <div
          role="slider"
          aria-label="框选时段"
          aria-valuemin={0}
          aria-valuemax={SESSION_MINUTES}
          aria-valuenow={sel?.from ?? 0}
          tabIndex={0}
          className="absolute inset-0 cursor-crosshair rounded-ctl bg-tile"
          onPointerDown={onDown}
          onPointerMove={onMove}
          onPointerUp={onUp}
          onPointerCancel={onUp}
        >
          <svg viewBox={`0 0 ${PULSE_W} ${PULSE_H}`} preserveAspectRatio="none" className="pointer-events-none absolute inset-0 size-full">
            {path && <path d={path} fill="none" stroke="var(--fg)" strokeWidth={1.25} vectorEffect="non-scaling-stroke" opacity={0.8} />}
          </svg>
          {marks.map(m => (
            <span
              key={m.id}
              aria-hidden
              className={cn('pointer-events-none absolute bottom-0 w-px', m.kind === 'alert' ? 'bg-warn' : m.kind === 'workflow' ? 'bg-accent' : 'bg-muted')}
              style={{left: `${percentOfX(m.x)}%`, height: '38%'}}
            />
          ))}
          {sel && sel.to > sel.from && (
            <span
              aria-hidden
              className="pointer-events-none absolute inset-y-0 rounded-ctl border border-sel-line bg-row-on opacity-70"
              style={{left: `${percentOfX(sel.from)}%`, width: `${percentOfX(sel.to) - percentOfX(sel.from)}%`}}
            />
          )}
        </div>
      </div>
      <div className="flex shrink-0 justify-between px-3 pt-0.5 text-[11px] text-faint num">
        <span>09:30</span><span>11:30/13:00</span><span>15:00</span>
      </div>
      <ol className="min-h-0 flex-1 overflow-y-auto px-3 py-1.5">
        {items.length === 0 && <li className="py-6 text-center text-[12px] text-muted">{emptyText}</li>}
        {items.map(it => (
          <li
            key={it.id}
            draggable={!!onItemDragStart}
            onDragStart={e => onItemDragStart?.(it, e)}
            className="group flex min-h-8 min-w-0 cursor-grab items-start gap-2 border-b border-row-line py-1.5 last:border-b-0"
          >
            <span className="w-10 shrink-0 pt-px text-[11.5px] text-muted num">{clockOfIso(it.at)}</span>
            <span aria-hidden className={cn('mt-1.5 size-1.5 shrink-0 rounded-full', KIND_DOT[it.kind])} />
            <span className="min-w-0 flex-1">
              <span className="block break-words text-[12.5px] leading-snug text-fg">{it.text}</span>
              {(it.entities?.length ?? 0) > 0 && (
                <span className="mt-0.5 block truncate text-[11px] text-muted">{it.entities!.join(' · ')}</span>
              )}
            </span>
            <span className="shrink-0 pt-px text-[11px] text-faint @max-[340px]:hidden">{KIND_LABEL[it.kind]}</span>
            {onPickItem && (it.entities?.length ?? 0) > 0 && (
              <button type="button" className="shrink-0 text-[11px] text-link-fg opacity-0 group-hover:opacity-100 focus-visible:opacity-100" onClick={() => onPickItem(it)}>
                查看
              </button>
            )}
          </li>
        ))}
      </ol>
      <div className="relative shrink-0 border-t border-inner-line px-3 py-2">
        {suggestions.length > 0 && (
          <ul role="listbox" aria-label="标的联想" className="absolute inset-x-3 bottom-full mb-1 max-h-40 overflow-y-auto rounded-ctl border border-line bg-float py-1 shadow-float">
            {suggestions.map((s, i) => (
              <li key={s.key} role="option" aria-selected={i === hot}>
                <button
                  type="button"
                  className={cn('flex w-full min-w-0 items-center gap-2 px-2 py-1 text-left text-[12px]', i === hot ? 'bg-row-on text-fg' : 'text-fg hover:bg-hover')}
                  onPointerDown={e => { e.preventDefault(); onPickSuggestion?.(s.key) }}
                >
                  <span className="min-w-0 truncate">{s.label}</span>
                  {s.hint && <span className="ml-auto shrink-0 text-[11px] text-muted num">{s.hint}</span>}
                </button>
              </li>
            ))}
          </ul>
        )}
        <input
          value={draft}
          disabled={busy}
          onChange={e => { onDraftChange(e.target.value, e.target.selectionStart ?? e.target.value.length); setHot(0) }}
          onKeyDown={onKey}
          placeholder="一句话速记，@股票 / @板块，回车记下"
          aria-label="盘中速记"
          className="h-8 w-full min-w-0 rounded-ctl border border-field-line bg-panel px-2.5 text-[12.5px] text-fg outline-none placeholder:text-faint focus-visible:border-accent"
        />
      </div>
    </div>
  )
}
