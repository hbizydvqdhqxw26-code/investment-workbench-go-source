import {useMemo, useState} from 'react'
import {Activity, Plus, RefreshCw, Search, Trash2, X} from 'lucide-react'
import type {
  DynamicBoardEventWire,
  DynamicBoardStateWire,
  DynamicBoardSummaryWire,
  ScreenSpecWire,
} from '../../core/screenerWire'
import {Segmented} from '../../ui/Segmented'
import {cn} from '../../lib/cn'
import {dirClass, fmtPct} from '../../lib/format'
import {formatEnteredClock, type ScenarioPreset} from './model'

export type SidebarTab = 'library' | 'monitor'

export interface DynamicBoardSidebarProps {
  specs: ScreenSpecWire[]
  templates: ScenarioPreset[]
  summaryMap: Map<string, DynamicBoardSummaryWire>
  activeBoardId: string | null
  boardState: DynamicBoardStateWire | null
  boardEvents: DynamicBoardEventWire[]
  allBoardEvents: DynamicBoardEventWire[]
  ticking: boolean
  onSelectBoard: (spec: ScreenSpecWire) => void
  onSelectTemplate: (preset: ScenarioPreset) => void
  onNewBoard: () => void
  onDeleteBoard: (id: string, name: string) => void
  onContextMenuBoard: (e: React.MouseEvent, spec: ScreenSpecWire) => void
  onRunTick: () => void
  onPickEvent: (ev: DynamicBoardEventWire) => void
  onContextMenuEvent: (e: React.MouseEvent, ev: DynamicBoardEventWire) => void
}

export function DynamicBoardSidebar({
  specs,
  templates,
  summaryMap,
  activeBoardId,
  boardState,
  boardEvents,
  allBoardEvents,
  ticking,
  onSelectBoard,
  onSelectTemplate,
  onNewBoard,
  onDeleteBoard,
  onContextMenuBoard,
  onRunTick,
  onPickEvent,
  onContextMenuEvent,
}: DynamicBoardSidebarProps) {
  const [tab, setTab] = useState<SidebarTab>('library')
  const [search, setSearch] = useState('')
  const [monitorBoardFilter, setMonitorBoardFilter] = useState<string>('all')

  const q = search.trim().toLowerCase()
  const builtInBoards = useMemo(
    () => specs.filter(b => b.builtIn && (!q || b.name.toLowerCase().includes(q) || (b.description ?? '').toLowerCase().includes(q))),
    [specs, q],
  )
  const customBoards = useMemo(
    () => specs.filter(b => !b.builtIn && (!q || b.name.toLowerCase().includes(q) || (b.description ?? '').toLowerCase().includes(q))),
    [specs, q],
  )
  const visibleTemplates = useMemo(
    () => templates.filter(t => !q || t.label.toLowerCase().includes(q) || t.desc.toLowerCase().includes(q)),
    [templates, q],
  )

  const eventsSource = allBoardEvents.length > 0 ? allBoardEvents : boardEvents
  const filteredEvents = useMemo(
    () => (monitorBoardFilter === 'all' ? eventsSource : eventsSource.filter(ev => ev.boardId === monitorBoardFilter)),
    [eventsSource, monitorBoardFilter],
  )

  const eventStatsByBoard = useMemo(() => {
    const map = new Map<string, {enter: number; exit: number}>()
    for (const ev of eventsSource) {
      const cur = map.get(ev.boardId) ?? {enter: 0, exit: 0}
      if (ev.kind === 'enter') cur.enter += 1
      else cur.exit += 1
      map.set(ev.boardId, cur)
    }
    return map
  }, [eventsSource])

  function renderBoardItem(b: ScreenSpecWire) {
    const sum = summaryMap.get(b.id)
    const active = activeBoardId === b.id
    const unavailable = Boolean(
      sum && (sum.dataStatus === 'unavailable' || (sum.evaluableCount === 0 && (sum.unknownCount ?? 0) > 0)),
    )
    const stale = Boolean(sum && !unavailable && (sum.stale || sum.dataStatus === 'stale'))
    const statusHint = unavailable
      ? sum?.error || '当前行情或池数据暂缺，暂无法评估'
      : stale
        ? sum?.error || '当前显示最近可用快照（待更新）'
        : undefined
    return (
      <div
        key={b.id}
        role="button"
        tabIndex={0}
        onClick={() => onSelectBoard(b)}
        onContextMenu={e => onContextMenuBoard(e, b)}
        onKeyDown={e => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault()
            onSelectBoard(b)
          }
        }}
        className={cn(
          'group flex cursor-pointer flex-col gap-0.5 rounded-ctl border px-2 py-1.5 text-left transition-colors',
          active ? 'border-sel-line bg-row-on text-fg' : 'border-transparent hover:bg-hover/70',
        )}
      >
        <div className="flex items-center justify-between gap-1">
          <span className="truncate text-[12px] font-medium text-fg">{b.name}</span>
          <div className="flex shrink-0 items-center gap-1">
            {unavailable ? (
              <span
                title={statusHint}
                className="rounded border border-warn/40 bg-warn-bg px-1 py-px text-[10px] font-medium text-warn"
              >
                缺数
              </span>
            ) : (
              <span
                title={statusHint}
                className={cn(
                  'num text-[11px] font-semibold',
                  stale ? 'text-warn' : active ? 'text-fg' : 'text-muted',
                )}
              >
                {sum ? sum.matchedCount : '—'}
              </span>
            )}
            {!b.builtIn && (
              <button
                type="button"
                onClick={e => {
                  e.stopPropagation()
                  onDeleteBoard(b.id, b.name)
                }}
                aria-label={`删除 ${b.name}`}
                className="hidden text-faint hover:text-fg group-hover:inline-flex"
              >
                <Trash2 className="size-3" />
              </button>
            )}
          </div>
        </div>
        <div className="flex items-center justify-between text-[11px] text-faint">
          <span className={cn('num', unavailable ? 'text-warn' : dirClass(sum?.avgChangePct ?? null))}>
            {unavailable ? '数据暂缺' : `均 ${fmtPct(sum?.avgChangePct ?? null)}`}
          </span>
          <span className="num">
            {unavailable ? '待恢复' : sum?.limitUpCount ? `涨停 ${sum.limitUpCount}` : b.builtIn ? '动态板块' : '我的策略'}
          </span>
        </div>
      </div>
    )
  }

  return (
    <aside className="flex w-[228px] shrink-0 flex-col border-r border-line bg-panel">
      <div className="flex items-center justify-between gap-1.5 border-b border-line px-2 py-2">
        <Segmented<SidebarTab>
          ariaLabel="选股侧栏切换"
          size="sm"
          value={tab}
          onChange={setTab}
          options={[
            {value: 'library', label: '策略库'},
            {value: 'monitor', label: '板块监控', count: eventsSource.length || undefined},
          ]}
        />
        <div className="flex shrink-0 items-center gap-0.5">
          {tab === 'monitor' ? (
            <button
              type="button"
              disabled={ticking}
              onClick={onRunTick}
              title="立即执行一次状态机评估（检查新入池/出池）"
              className="ib size-6 rounded-ctl text-muted hover:bg-hover hover:text-fg"
            >
              <RefreshCw className={cn('size-3.5', ticking && 'animate-spin')} />
            </button>
          ) : (
            <button
              type="button"
              onClick={onNewBoard}
              title="新建策略"
              aria-label="新建策略"
              className="ib size-6 rounded-ctl text-muted hover:bg-hover hover:text-fg"
            >
              <Plus className="size-3.5" />
            </button>
          )}
        </div>
      </div>

      {tab === 'library' ? (
        <>
          <div className="border-b border-inner px-2 py-1.5">
            <label className="flex h-7 items-center gap-1.5 rounded-ctl border border-field-line bg-field px-2">
              <Search className="size-3 shrink-0 text-faint" />
              <input
                type="text"
                value={search}
                onChange={e => setSearch(e.target.value)}
                placeholder="搜索策略或模板"
                aria-label="搜索策略或模板"
                className="w-full min-w-0 bg-transparent text-[11.5px] text-fg outline-none placeholder:text-faint"
              />
              {search && (
                <button type="button" aria-label="清空搜索" onClick={() => setSearch('')} className="text-faint hover:text-fg">
                  <X className="size-3" />
                </button>
              )}
            </label>
          </div>

          <div className="min-h-0 flex-1 overflow-y-auto p-1.5">
            {builtInBoards.length > 0 && (
              <div className="mb-2">
                <div className="flex items-center justify-between px-1.5 py-1 text-[11px] font-medium text-faint">
                  <span>内置动态板块 · 置顶</span>
                  <span className="num">{builtInBoards.length}</span>
                </div>
                <div className="flex flex-col gap-0.5">{builtInBoards.map(renderBoardItem)}</div>
              </div>
            )}

            <div className="mb-2">
              <div className="flex items-center justify-between px-1.5 py-1 text-[11px] font-medium text-faint">
                <span>我的策略</span>
                <span className="num">{customBoards.length}</span>
              </div>
              {customBoards.length === 0 ? (
                <div className="px-2 py-1.5 text-[11px] text-faint">点上方「+」或保存草案新建</div>
              ) : (
                <div className="flex flex-col gap-0.5">{customBoards.map(renderBoardItem)}</div>
              )}
            </div>

            {visibleTemplates.length > 0 && (
              <div>
                <div className="flex items-center justify-between px-1.5 py-1 text-[11px] font-medium text-faint">
                  <span>场景模板</span>
                  <span>点击载入</span>
                </div>
                <div className="flex flex-col gap-0.5">
                  {visibleTemplates.map(t => (
                    <button
                      key={t.id}
                      type="button"
                      onClick={() => onSelectTemplate(t)}
                      className="flex flex-col items-start gap-0.5 rounded-ctl border border-transparent px-2 py-1.5 text-left transition-colors hover:bg-hover/70"
                    >
                      <span className="truncate text-[12px] font-medium text-fg">{t.label}</span>
                      <span className="line-clamp-1 text-[11px] text-faint">{t.desc}</span>
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>
        </>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col">
          <div className="border-b border-inner p-1.5">
            <div className="mb-1 flex items-center justify-between px-1 text-[11px] text-faint">
              <span className="inline-flex items-center gap-1">
                <Activity className="size-3" />
                全部动态板块
              </span>
              {boardState?.lastSettledDate && (
                <span className="num">定稿 {boardState.lastSettledDate.slice(5)}</span>
              )}
            </div>
            <div className="flex flex-wrap gap-1">
              <button
                type="button"
                onClick={() => setMonitorBoardFilter('all')}
                className={cn(
                  'rounded-ctl border px-1.5 py-0.5 text-[11px] transition-colors',
                  monitorBoardFilter === 'all'
                    ? 'border-sel-line bg-row-on font-medium text-fg'
                    : 'border-line bg-panel text-muted hover:bg-hover',
                )}
              >
                全部 ({eventsSource.length})
              </button>
              {specs.map(b => {
                const st = eventStatsByBoard.get(b.id)
                const sum = summaryMap.get(b.id)
                const on = monitorBoardFilter === b.id
                return (
                  <button
                    key={b.id}
                    type="button"
                    onClick={() => setMonitorBoardFilter(on ? 'all' : b.id)}
                    className={cn(
                      'inline-flex max-w-full items-center gap-1 rounded-ctl border px-1.5 py-0.5 text-[11px] transition-colors',
                      on
                        ? 'border-sel-line bg-row-on font-medium text-fg'
                        : 'border-line bg-panel text-muted hover:bg-hover',
                    )}
                  >
                    <span className="truncate">{b.name}</span>
                    <span className="num text-faint">
                      {sum ? sum.matchedCount : '—'}
                      {st ? ` · +${st.enter}/-${st.exit}` : ''}
                    </span>
                  </button>
                )
              })}
            </div>
          </div>

          <div className="min-h-0 flex-1 overflow-y-auto p-1.5">
            {filteredEvents.length === 0 ? (
              <div className="px-2 py-6 text-center text-[11px] text-faint">
                暂无入池/出池变动记录，盘中定时评估或点上方刷新触发
              </div>
            ) : (
              <div className="flex flex-col gap-1">
                {filteredEvents.map(ev => {
                  const isEnter = ev.kind === 'enter'
                  const clock = formatEnteredClock(ev.at, ev.tradeDate)
                  return (
                    <button
                      key={ev.id}
                      type="button"
                      onClick={() => onPickEvent(ev)}
                      onContextMenu={e => {
                        e.preventDefault()
                        e.stopPropagation()
                        onContextMenuEvent(e, ev)
                      }}
                      className="flex flex-col gap-0.5 rounded-ctl border border-inner bg-tile/40 px-2 py-1.5 text-left transition-colors hover:border-field-line hover:bg-hover/60"
                    >
                      <div className="flex items-center justify-between gap-1 text-[11.5px]">
                        <div className="flex min-w-0 items-center gap-1.5">
                          <span className={cn('grid size-[18px] shrink-0 place-items-center rounded-[4px] border border-line text-[11px]', isEnter ? 'font-semibold text-fg' : 'text-muted')}>
                            {isEnter ? '入' : '出'}
                          </span>
                          <span className="truncate font-medium text-fg">{ev.name}</span>
                        </div>
                        <span className={cn('num shrink-0 text-[11px] font-medium', isEnter ? 'text-fg' : 'text-muted')}>
                          {isEnter ? '新入池' : '已出池'}
                        </span>
                      </div>
                      <div className="flex items-center justify-between gap-1 text-[11px] text-faint">
                        <span className="truncate">{ev.boardName || '动态板块'}</span>
                        <span className="num shrink-0">
                          {clock} · {ev.price != null ? `¥${ev.price.toFixed(2)}` : '—'}
                          {ev.changePct != null && (
                            <span className={cn('ml-1', dirClass(ev.changePct))}>{fmtPct(ev.changePct)}</span>
                          )}
                        </span>
                      </div>
                    </button>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      )}
    </aside>
  )
}
