import {useState} from 'react'
import {cn} from '../lib/cn'
import {SESSION_MINUTES, sessionX} from './series'

// ⑪ 共享时间轴事件轨（《可视化组件规划》第二节·十一 + 《观澜视图预览(2)/(3)》）。
// 把原本直接糊在分时折线上的财联社板块异动散点（及后续政策/公告/研报事件）挪到图下共享 09:30–15:00 横轴：
//  - 不同事件类别用形状+语义色区分（sector 板块异动 / policy 政策 / notice 公告 / alert 异常）；
//  - 单游标悬停/键盘聚焦在右侧一行展示时刻 + 标题 + 实体，点击可下钻到板块或个股。

export type MarketEventCategory = 'sector' | 'policy' | 'notice' | 'alert'

export interface MarketEventItem {
  id: string
  /** HH:MM 或 YYYY-MM-DD HH:MM[:SS] */
  time: string
  title: string
  category: MarketEventCategory
  /** 可选方向语义（仅 sector 异动使用） */
  direction?: 'up' | 'down' | 'flat'
  /** 关联实体摘要（如板块名或个股名） */
  entity?: string
  source?: string
}

export interface EventTrackProps {
  events: readonly MarketEventItem[]
  onPickEvent?: (ev: MarketEventItem) => void
  className?: string
  emptyText?: string
}

function markerClass(ev: MarketEventItem): string {
  if (ev.category === 'sector') {
    if (ev.direction === 'up') return 'bg-up text-up'
    if (ev.direction === 'down') return 'bg-down text-down'
    return 'bg-accent text-accent'
  }
  if (ev.category === 'alert') return 'bg-warn text-warn'
  if (ev.category === 'policy') return 'bg-accent text-accent'
  return 'bg-muted text-muted'
}

function shortEventTime(raw: string): string {
  const m = /(\d{1,2}:\d{2})/.exec(raw)
  return m ? m[1] : raw
}

export function EventTrack({
  events,
  onPickEvent,
  className,
  emptyText = '暂无盘中事件催化',
}: EventTrackProps) {
  const [activeId, setActiveId] = useState<string | null>(null)
  const positioned = events
    .map(ev => ({ev, x: sessionX(ev.time)}))
    .filter((item): item is {ev: MarketEventItem; x: number} => item.x != null)
  const active = activeId ? positioned.find(p => p.ev.id === activeId)?.ev ?? null : positioned[positioned.length - 1]?.ev ?? null

  return (
    <div className={cn('flex flex-col gap-1 border-t border-inner pt-1', className)} data-view="event-track">
      <div className="flex min-w-0 items-baseline justify-between gap-2 text-[10.5px] leading-[15px]">
        <span className="flex-none text-faint">事件轨 · {positioned.length}</span>
        <span className="min-w-0 truncate text-right text-muted">
          {active ? (
            <>
              <span className="num text-faint">{shortEventTime(active.time)}</span>
              {' '}
              <span className="text-fg">{active.title}</span>
              {active.source ? <span className="text-faint"> · {active.source}</span> : null}
            </>
          ) : (
            <span className="text-faint">{emptyText}</span>
          )}
        </span>
      </div>

      <div className="relative h-[16px] w-full">
        <div className="absolute inset-x-0 top-1/2 h-px -translate-y-1/2 bg-inner" aria-hidden />
        <div className="absolute left-1/2 top-0.5 bottom-0.5 w-px -translate-x-1/2 border-l border-dashed border-inner" aria-hidden />
        {positioned.map(({ev, x}) => {
          const leftPct = Math.min(98, Math.max(2, (x / SESSION_MINUTES) * 100))
          const isActive = active?.id === ev.id
          return (
            <button
              key={ev.id}
              type="button"
              onMouseEnter={() => setActiveId(ev.id)}
              onFocus={() => setActiveId(ev.id)}
              onClick={() => onPickEvent?.(ev)}
              aria-label={`${ev.time} ${ev.title}`}
              className={cn(
                'absolute top-1/2 -translate-x-1/2 -translate-y-1/2 rounded-full transition-transform focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-accent',
                onPickEvent ? 'cursor-pointer' : 'cursor-default',
                ev.category === 'policy' ? 'h-[7px] w-[7px] rotate-45 rounded-[1px]' : 'h-[7px] w-[7px]',
                markerClass(ev),
                isActive ? 'z-10 scale-125 ring-2 ring-panel' : 'opacity-80 hover:scale-125 hover:opacity-100',
              )}
              style={{left: `${leftPct}%`}}
            />
          )
        })}
      </div>
    </div>
  )
}
