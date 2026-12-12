import {ChevronDown, ChevronUp, Layers} from 'lucide-react'
import {useEffect, useLayoutEffect, useMemo, useRef, useState} from 'react'
import {FeedGate, PanelEmpty, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {app, panelLink, panelSymbol} from '../../core/appState'
import {execute} from '../../core/commands'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {trading} from '../../core/trading'
import {cn} from '../../lib/cn'
import {asOfText, dirClass, fmtHandsShort, fmtMoney, fmtPct, fmtPrice, footSource, normalizeCode} from '../../lib/format'
import {bkDict, lookupBk, useBoardAnchors} from '../board/projection'
import {StockLhbBadge, StockPoolBadge, StockWatchStar} from '../crossContext/CrossBadges'
import {bareCode6, type StockCrossProfile} from '../crossContext/model'
import {useStockCrossContext} from '../crossContext/useCrossContext'
import {AddToWatchMenu, type AddToWatchTarget} from '../ranking/AddToWatchMenu'
import {ScrollArea} from '../../ui/ScrollArea'
import {Segmented} from '../../ui/Segmented'
import {aggregateAnomalies, type FlowItem} from './aggregate'
import {filterAnomalyRows, isFocusedStock, summarizeAnomalyImpulse} from './derived'
import {
  liveRows,
  rtFootHint,
  TYPE_PRESETS,
  timeText,
  type AnomalyRow,
  type LiveView,
  type TypePreset,
  typeLabel,
} from './model'
import {useRealtime} from './projection'

// 异动监控：盘中实时 10 秒一轮的东财盘口异动雷达（默认「聚合流」把 5 分钟内同行业 ≥3 只异动收拢为共振卡，
// 同时混排财联社板块异动；支持切换 8 列自适应「明细表」、按多空/热门行业/仅自选连板过滤，单击联动盘口、双击看板、右键加自选）。

type RtViewMode = 'aggregate' | 'stream'

const PRESET_OPTIONS: readonly {value: TypePreset; label: string}[] = TYPE_PRESETS.map(p => ({
  value: p.id,
  label: p.label,
}))

const RT_VIEW_OPTIONS: readonly {value: RtViewMode; label: string}[] = [
  {value: 'aggregate', label: '聚合流'},
  {value: 'stream', label: '明细表'},
]

const presetFromParams = (v: unknown): TypePreset => (v === 'bull' || v === 'bear' ? v : 'all')

export function AnomalyView({panel}: PanelProps) {
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const [preset, setPreset] = useState<TypePreset>(() => presetFromParams(params?.preset))
  const [rtView, setRtView] = useState<RtViewMode>(() => (params?.aggregate === false ? 'stream' : 'aggregate'))
  const [activeIndustry, setActiveIndustry] = useState<string | null>(null)
  const [onlyFocus, setOnlyFocus] = useState(false)
  const [menu, setMenu] = useState<AddToWatchTarget | null>(null)
  const [hint, setHint] = useState<string | null>(null)

  const link = panelLink(panel)
  const current = useStore(app, s => (panelLink(panel) === 'none' ? null : panelSymbol(panel, s)?.code ?? null))
  const {stockMap} = useStockCrossContext()

  useEffect(() => {
    if (!hint) return
    const t = setTimeout(() => setHint(null), 4000)
    return () => clearTimeout(t)
  }, [hint])

  function applyParams(patch: Record<string, unknown>) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, mode: 'rt', ...patch}})
  }

  function pickStock(r: {code: string; name: string}) {
    if (link === 'none') {
      setHint('本格未加入联动组，右键容器设联动组后可同步切换盘口与 K 线')
      return
    }
    const code = normalizeCode(r.code)
    void execute('link.setSymbol', {link, panelId: panel.id, code, name: r.name})
  }

  function openStock(r: {code: string; name: string; industry?: string | null}) {
    const code = normalizeCode(r.code)
    void bkDict().catch(() => ({} as Record<string, string>)).then(m => {
      const bk = r.industry ? lookupBk(m, r.industry) : ''
      void execute('stock.openContext', {code, name: r.name, ...(bk ? {bk, sector: r.industry ?? ''} : {})})
    })
  }

  function openBoardByName(name: string) {
    void bkDict().catch(() => ({} as Record<string, string>)).then(m => {
      const bk = lookupBk(m, name)
      if (!bk) {
        setHint(`东财没有与「${name}」同名的板块，打不开板块看板`)
        return
      }
      void execute('board.openContext', {bk, name})
    })
  }

  function openMenu(r: {code: string; name: string}, x: number, y: number, onOpenContext?: () => void) {
    setMenu({
      code: normalizeCode(r.code),
      name: r.name,
      x,
      y: y + 4,
      onOpenContext,
    })
  }

  return (
    <div className="@container relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <RealtimeBody
        key={preset}
        preset={preset}
        onChangePreset={next => {
          setPreset(next)
          setActiveIndustry(null)
          applyParams({preset: next})
        }}
        rtView={rtView}
        onChangeRtView={next => {
          setRtView(next)
          applyParams({aggregate: next === 'aggregate'})
        }}
        activeIndustry={activeIndustry}
        onSelectIndustry={setActiveIndustry}
        onlyFocus={onlyFocus}
        onToggleFocus={() => setOnlyFocus(v => !v)}
        current={current}
        stockMap={stockMap}
        hint={hint}
        onCloseHint={() => setHint(null)}
        onPick={pickStock}
        onOpenStock={openStock}
        onOpenBoard={openBoardByName}
        onMenu={openMenu}
      />

      {menu && <AddToWatchMenu target={menu} onClose={() => setMenu(null)} />}
    </div>
  )
}

function RealtimeBody({
  preset,
  onChangePreset,
  rtView,
  onChangeRtView,
  activeIndustry,
  onSelectIndustry,
  onlyFocus,
  onToggleFocus,
  current,
  stockMap,
  hint,
  onCloseHint,
  onPick,
  onOpenStock,
  onOpenBoard,
  onMenu,
}: {
  preset: TypePreset
  onChangePreset: (p: TypePreset) => void
  rtView: RtViewMode
  onChangeRtView: (v: RtViewMode) => void
  activeIndustry: string | null
  onSelectIndustry: (ind: string | null) => void
  onlyFocus: boolean
  onToggleFocus: () => void
  current: string | null
  stockMap: ReadonlyMap<string, StockCrossProfile>
  hint: string | null
  onCloseHint: () => void
  onPick: (r: {code: string; name: string}) => void
  onOpenStock: (r: {code: string; name: string; industry?: string | null}) => void
  onOpenBoard: (name: string) => void
  onMenu: (r: {code: string; name: string}, x: number, y: number, onOpenContext?: () => void) => void
}) {
  const feed = useRealtime(preset, true)
  const anchorsFeed = useBoardAnchors(true)
  const phase = useStore(trading, s => s.phase)
  const anchorRows = useMemo(() => {
    const list = anchorsFeed.data ?? []
    const day = list[0]?.time.slice(0, 10)
    return list.filter(a => a.time.slice(0, 10) === day)
  }, [anchorsFeed.data])

  const [live, setLive] = useState<LiveView>({rows: [], fresh: [], stale: false, note: null})
  const [atTop, setAtTop] = useState(true)
  const listRef = useRef<HTMLDivElement>(null)
  const lastH = useRef(0)

  useEffect(() => {
    setLive(prev => {
      const v = liveRows(prev.rows, {data: feed.data, quality: feed.quality, error: feed.error})
      if (
        v.rows === prev.rows &&
        v.stale === prev.stale &&
        v.note === prev.note &&
        v.fresh.length === prev.fresh.length
      ) {
        return prev
      }
      return v
    })
  }, [feed.data, feed.quality, feed.error])

  useLayoutEffect(() => {
    const box = listRef.current?.parentElement
    if (!box) {
      lastH.current = 0
      return
    }
    if (lastH.current && box.scrollHeight > lastH.current && box.scrollTop > 0) {
      box.scrollTop += box.scrollHeight - lastH.current
    }
    lastH.current = box.scrollHeight
  }, [live.rows])

  const impulse = useMemo(() => summarizeAnomalyImpulse(live.rows, 4), [live.rows])
  const focusCount = useMemo(
    () => live.rows.filter(r => isFocusedStock(r.code, stockMap)).length,
    [live.rows, stockMap],
  )
  const filteredRows = useMemo(
    () => filterAnomalyRows(live.rows, {industry: activeIndustry, onlyFocus, stockMap}),
    [live.rows, activeIndustry, onlyFocus, stockMap],
  )
  const filteredAnchors = useMemo(() => {
    if (onlyFocus) return []
    return anchorRows.filter(a => {
      if (preset === 'bull' && a.dir !== 'up') return false
      if (preset === 'bear' && a.dir !== 'down') return false
      if (activeIndustry && !a.name.includes(activeIndustry) && !activeIndustry.includes(a.name)) return false
      return true
    })
  }, [anchorRows, preset, activeIndustry, onlyFocus])

  const flowItems = useMemo(
    () => aggregateAnomalies(filteredRows, filteredAnchors),
    [filteredRows, filteredAnchors],
  )
  const boardClusterCount = useMemo(
    () => flowItems.filter(it => it.kind === 'board').length,
    [flowItems],
  )
  const rowByKey = useMemo(() => new Map(live.rows.map(r => [r.key, r])), [live.rows])

  function toTop() {
    const box = listRef.current?.parentElement
    if (box) box.scrollTo({top: 0, behavior: 'smooth'})
  }

  return (
    <>
      {/* 实时雷达工具栏：全部/看多/看空 + 聚合流/明细表 + 仅自选/连板 */}
      <div className="flex flex-none flex-wrap items-center justify-between gap-x-2 gap-y-1.5 border-b border-row-line px-3 py-1.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <Segmented
            ariaLabel="异动多空方向"
            value={preset}
            options={PRESET_OPTIONS}
            onChange={onChangePreset}
          />
          <Segmented
            ariaLabel="异动视图"
            value={rtView}
            options={RT_VIEW_OPTIONS}
            onChange={onChangeRtView}
          />
        </div>

        <button
          type="button"
          aria-pressed={onlyFocus}
          onClick={onToggleFocus}
          title="只看自选股、当日涨停/炸板/昨涨停与龙虎榜上榜股的盘口异动"
          className={cn(
            'num cursor-pointer rounded-ctl border px-2 py-1 text-[11px] leading-none',
            onlyFocus
              ? 'border-accent/45 bg-link-bg font-medium text-link'
              : 'border-line bg-panel text-muted hover:bg-hover hover:text-fg',
          )}
        >
          仅自选/连板 {focusCount}
        </button>
      </div>

      {hint && (
        <div className="flex flex-none items-center justify-between border-b border-row-line bg-link-bg px-3 py-1 text-[11px] text-link">
          <span className="truncate">{hint}</span>
          <button type="button" className="ml-2 cursor-pointer text-faint hover:text-fg" onClick={onCloseHint}>
            关闭
          </button>
        </div>
      )}

      {phase === 'closed' && (
        <PanelStatusBar tone={live.stale && live.rows.length > 0 ? 'stale' : 'info'} asOf={feed.asOf}>
          {feed.data !== null ? rtFootHint(phase) : '已收盘 · 暂无最近观测'}
          {feed.asOf && !(live.stale && live.rows.length > 0) ? ` · ${feed.asOf}` : ''}
        </PanelStatusBar>
      )}
      {phase !== 'closed' && live.stale && live.rows.length > 0 && (
        <PanelStatusBar tone="stale" asOf={asOfText(feed.asOf)}>
          {live.note ?? '本次未更新，沿用上一份异动'}
        </PanelStatusBar>
      )}
      {feed.quality === 'partial' && (
        <PanelStatusBar tone="partial">{feed.error}</PanelStatusBar>
      )}

      {/* 多空冲刺脉冲 + 最热异动行业快捷过滤 */}
      {live.rows.length > 0 && (
        <div className="flex flex-none flex-wrap items-center justify-between gap-x-3 gap-y-1.5 border-b border-row-line bg-tile/25 px-3 py-1.5 text-[11px]">
          <div className="num flex items-center gap-2">
            <span className="text-muted">
              多空 <b className="font-semibold text-up">{impulse.bullCount}</b>
              <span className="mx-1 text-faint">/</span>
              <b className="font-semibold text-down">{impulse.bearCount}</b>
            </span>
            {impulse.bullPct != null && (
              <div
                className="flex h-[5px] w-[70px] overflow-hidden rounded-[2px] bg-row-line/60 @max-[360px]:w-[44px]"
                title={`看多占比 ${impulse.bullPct.toFixed(0)}%`}
              >
                <div className="h-full bg-up/75" style={{width: `${impulse.bullPct}%`}} />
                <div className="h-full bg-down/70" style={{width: `${100 - impulse.bullPct}%`}} />
              </div>
            )}
            {boardClusterCount > 0 && (
              <span className="rounded-[4px] bg-warn-bg px-1.5 py-0.5 text-[10.5px] leading-none font-medium text-warn">
                {boardClusterCount} 板块共振
              </span>
            )}
          </div>

          {impulse.topIndustries.length > 0 && (
            <div className="flex flex-wrap items-center gap-1 text-[10.5px]">
              <button
                type="button"
                onClick={() => onSelectIndustry(null)}
                className={cn(
                  'cursor-pointer rounded-[4px] px-1.5 py-0.5 leading-snug',
                  activeIndustry == null
                    ? 'bg-row-on font-medium text-fg'
                    : 'text-muted hover:bg-hover hover:text-fg',
                )}
              >
                全部 {live.rows.length}
              </button>
              {impulse.topIndustries.map(ind => {
                const on = activeIndustry === ind.name
                return (
                  <button
                    key={ind.name}
                    type="button"
                    onClick={() => onSelectIndustry(on ? null : ind.name)}
                    title={`${ind.name}：看多 ${ind.bull} / 看空 ${ind.bear}`}
                    className={cn(
                      'num inline-flex cursor-pointer items-baseline gap-1 rounded-[4px] border px-1.5 py-0.5 leading-snug',
                      on
                        ? 'border-accent/45 bg-link-bg font-medium text-link'
                        : 'border-line bg-panel text-fg hover:bg-hover',
                    )}
                  >
                    <span>{ind.name}</span>
                    <span className={ind.bull >= ind.bear ? 'font-medium text-up' : 'font-medium text-down'}>
                      {ind.count}
                    </span>
                  </button>
                )
              })}
            </div>
          )}
        </div>
      )}

      {/* 主体：聚合流 / 8列自适应明细表 */}
      {live.rows.length === 0 ? (
        <FeedGate feed={feed} loading="正在取实时盘口异动…">
          {() => <PanelEmpty>{feed.quality === 'error' ? '最近观测暂无异动' : '当前观测暂无异动'}</PanelEmpty>}
        </FeedGate>
      ) : (
        <ScrollArea
          className="[overflow-anchor:none]"
          onScroll={() => {
            const box = listRef.current?.parentElement
            setAtTop(!box || box.scrollTop <= 4)
          }}
        >
          <div ref={listRef} className="min-h-full">
            {rtView === 'aggregate' ? (
              flowItems.length === 0 ? (
                <PanelEmpty>
                  当前筛选条件下暂无异动
                  {(activeIndustry || onlyFocus) && (
                    <button
                      type="button"
                      onClick={() => {
                        onSelectIndustry(null)
                        if (onlyFocus) onToggleFocus()
                      }}
                      className="ml-2 cursor-pointer text-accent hover:underline"
                    >
                      清除筛选
                    </button>
                  )}
                </PanelEmpty>
              ) : (
                <AggregateFlowList
                  items={flowItems}
                  rowByKey={rowByKey}
                  current={current}
                  stockMap={stockMap}
                  onPick={onPick}
                  onOpenStock={onOpenStock}
                  onOpenBoard={onOpenBoard}
                  onMenu={onMenu}
                />
              )
            ) : filteredRows.length === 0 ? (
              <PanelEmpty>
                当前筛选条件下暂无异动
                {(activeIndustry || onlyFocus) && (
                  <button
                    type="button"
                    onClick={() => {
                      onSelectIndustry(null)
                      if (onlyFocus) onToggleFocus()
                    }}
                    className="ml-2 cursor-pointer text-accent hover:underline"
                  >
                    清除筛选
                  </button>
                )}
              </PanelEmpty>
            ) : (
              <ResponsiveAnomalyTable
                rows={filteredRows}
                current={current}
                stockMap={stockMap}
                onPick={onPick}
                onOpenStock={onOpenStock}
                onMenu={onMenu}
              />
            )}
          </div>
        </ScrollArea>
      )}

      {!atTop && live.fresh.length > 0 && (
        <button
          type="button"
          onClick={toTop}
          className="absolute top-24 left-1/2 z-(--z-sticky) -translate-x-1/2 cursor-pointer rounded-full bg-panel px-2.5 py-1 text-[11px] font-medium text-fg shadow-float ring-1 ring-line"
        >
          ↑ {live.fresh.length} 条新异动
        </button>
      )}

      <PanelFoot
        left={`${filteredRows.length === live.rows.length ? `${live.rows.length} 条` : `筛选 ${filteredRows.length} / ${live.rows.length} 条`}${boardClusterCount ? ` · 聚合 ${boardClusterCount} 板块` : ''}${live.fresh.length ? ` · 本轮 +${live.fresh.length}` : ''}${phase === 'closed' ? '' : ` · ${rtFootHint(phase)}`}`}
        right={phase === 'closed' ? '东财异动' : footSource(feed.asOf, feed.fetchedAt, '东财异动')}
      />
    </>
  )
}

function AggregateFlowList({
  items,
  rowByKey,
  current,
  stockMap,
  onPick,
  onOpenStock,
  onOpenBoard,
  onMenu,
}: {
  items: readonly FlowItem[]
  rowByKey: ReadonlyMap<string, AnomalyRow>
  current: string | null
  stockMap: ReadonlyMap<string, StockCrossProfile>
  onPick: (r: {code: string; name: string}) => void
  onOpenStock: (r: {code: string; name: string; industry?: string | null}) => void
  onOpenBoard: (name: string) => void
  onMenu: (r: {code: string; name: string}, x: number, y: number, onOpenContext?: () => void) => void
}) {
  const cur = current ? current.toLowerCase() : ''
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})

  const toggleExpand = (key: string) => {
    setExpanded(prev => ({...prev, [key]: !prev[key]}))
  }

  return (
    <ul className="flex flex-col" data-anomaly-aggregate={items.filter(i => i.kind === 'board').length}>
      {items.map(it => {
        if (it.kind === 'board') {
          const isBull = it.bull > it.bear
          const isBear = it.bear > it.bull
          const tagCls = isBull
            ? 'bg-up-bg text-up ring-1 ring-inset ring-up/25'
            : isBear
              ? 'bg-down-bg text-down ring-1 ring-inset ring-down/25'
              : 'bg-warn-bg text-warn ring-1 ring-inset ring-warn/25'
          const tagText = isBull ? '多头共振' : isBear ? '空头共振' : '分歧共振'
          const spanText = it.from && it.from !== it.time ? `${it.from}–${it.time}` : '同分钟'
          const memberRows = it.rows ?? it.leaders
          const isOpen = !!expanded[it.key]
          return (
            <li key={it.key} className="px-2.5 py-2">
              <div
                className="overflow-hidden rounded-[9px] border border-field-line bg-me shadow-panel ring-1 ring-inset ring-fg/[0.04]"
                onDoubleClick={() => onOpenBoard(it.industry)}
                title={`双击打开「${it.industry}」板块看板 · 单击下方个股实时联动盘口`}
              >
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 border-b border-line px-3 py-1.5 text-[12px]">
                  <span className="num w-[38px] flex-none text-[11px] text-faint">{it.time}</span>
                  <Layers size={12} aria-hidden className="flex-none text-muted" />
                  <span className={cn('flex-none rounded-[4px] px-1.5 py-0.5 text-[10.5px] leading-none font-medium', tagCls)}>
                    {tagText}
                  </span>
                  <button
                    type="button"
                    onClick={e => {
                      e.stopPropagation()
                      onOpenBoard(it.industry)
                    }}
                    className="cursor-pointer truncate font-semibold text-fg hover:text-accent"
                  >
                    {it.industry}
                  </button>
                  <span className="num flex-none text-[11px] text-muted">
                    {it.count} 只 · {spanText}
                  </span>
                  <span className="num ml-auto flex flex-none items-center gap-2 text-[11px]">
                    <span className="font-medium">
                      <span className="text-up">多 {it.bull}</span>
                      <span className="mx-1 text-faint">/</span>
                      <span className="text-down">空 {it.bear}</span>
                    </span>
                    {memberRows.length > 0 && (
                      <button
                        type="button"
                        onClick={e => {
                          e.stopPropagation()
                          toggleExpand(it.key)
                        }}
                        className="inline-flex cursor-pointer items-center gap-0.5 rounded-[4px] bg-panel px-1.5 py-0.5 text-[10.5px] leading-none text-muted ring-1 ring-inset ring-line transition-colors hover:bg-hover hover:text-fg"
                      >
                        <span>{isOpen ? '收起' : `明细 ${memberRows.length}`}</span>
                        {isOpen ? <ChevronUp size={11} aria-hidden /> : <ChevronDown size={11} aria-hidden />}
                      </button>
                    )}
                  </span>
                </div>

                {!isOpen ? (
                  <div className="flex flex-wrap items-center gap-1.5 px-3 py-2">
                    {it.leaders.map(r => {
                      const cross = stockMap.get(bareCode6(r.code))
                      const chipActive = !!cur && (cur === r.code.toLowerCase() || cur === normalizeCode(r.code).toLowerCase())
                      return (
                        <span
                          key={r.code}
                          role="button"
                          tabIndex={0}
                          onClick={e => {
                            e.stopPropagation()
                            onPick({code: r.code, name: r.name})
                          }}
                          onDoubleClick={e => {
                            e.stopPropagation()
                            onOpenStock({code: r.code, name: r.name, industry: r.industry})
                          }}
                          onKeyDown={e => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault()
                              e.stopPropagation()
                              onPick({code: r.code, name: r.name})
                            }
                          }}
                          onContextMenu={e => {
                            e.preventDefault()
                            e.stopPropagation()
                            onMenu({code: r.code, name: r.name}, e.clientX, e.clientY, () =>
                              onOpenStock({code: r.code, name: r.name, industry: r.industry}),
                            )
                          }}
                          title={`${r.name} · ${r.typeName} · ${fmtPct(r.changeRate)}`}
                          className={cn(
                            'inline-flex cursor-pointer items-center gap-1.5 rounded-[6px] border px-2 py-1 text-[11.5px]',
                            chipActive
                              ? 'border-sel-line bg-row-on'
                              : 'border-line bg-panel shadow-[0_1px_1px_rgba(0,0,0,0.03)] hover:border-field-line hover:bg-hover',
                          )}
                        >
                          <StockWatchStar profile={cross} />
                          <span className="font-medium text-fg">{r.name}</span>
                          <StockPoolBadge pool={cross?.pool} stockName={r.name} />
                          <span className="text-[10.5px] text-muted @max-[420px]:hidden">{r.typeName}</span>
                          {r.changeRate != null && (
                            <span className={cn('num text-[11px] font-medium', dirClass(r.changeRate))}>
                              {fmtPct(r.changeRate)}
                            </span>
                          )}
                        </span>
                      )
                    })}
                  </div>
                ) : (
                  <div className="mx-2.5 my-2 overflow-hidden rounded-[6px] border border-line bg-panel divide-y divide-row-line/70">
                    {memberRows.map(r => {
                      const full = rowByKey.get(r.key)
                      const cross = stockMap.get(bareCode6(r.code))
                      const rowActive = !!cur && (cur === r.code.toLowerCase() || cur === normalizeCode(r.code).toLowerCase())
                      return (
                        <div
                          key={r.key}
                          role="button"
                          tabIndex={0}
                          onClick={e => {
                            e.stopPropagation()
                            onPick({code: r.code, name: r.name})
                          }}
                          onDoubleClick={e => {
                            e.stopPropagation()
                            onOpenStock({code: r.code, name: r.name, industry: r.industry})
                          }}
                          onKeyDown={e => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault()
                              e.stopPropagation()
                              onPick({code: r.code, name: r.name})
                            }
                          }}
                          className={cn(
                            'grid min-h-[29px] cursor-pointer grid-cols-[40px_minmax(0,1fr)_82px_58px] items-center gap-2 px-3 py-1 text-[11.5px] hover:bg-hover',
                            rowActive && 'bg-row-on',
                          )}
                        >
                          <span className="num text-[11px] text-faint">{r.time.slice(0, 5)}</span>
                          <span className="flex min-w-0 items-center gap-1">
                            <StockWatchStar profile={cross} />
                            <span className="truncate font-medium text-fg">{r.name}</span>
                            <StockPoolBadge pool={cross?.pool} stockName={r.name} />
                          </span>
                          <span className="flex min-w-0 items-center justify-end gap-1 truncate text-[11px] text-muted">
                            <i
                              aria-hidden
                              className={cn('size-1.5 flex-none rounded-full', r.bull === true ? 'bg-up' : r.bull === false ? 'bg-down' : 'bg-faint')}
                            />
                            <span className="truncate">{r.typeName}</span>
                          </span>
                          <span className={cn('num text-right text-[11.5px] font-medium', dirClass(full?.changeRate ?? r.changeRate))}>
                            {fmtPct(full?.changeRate ?? r.changeRate)}
                          </span>
                        </div>
                      )
                    })}
                  </div>
                )}
              </div>
            </li>
          )
        }

        if (it.kind === 'anchor') {
          return (
            <li
              key={it.key}
              className="flex cursor-pointer items-baseline gap-2 border-b border-row-line/55 bg-tile/35 px-3 py-1.5 text-[12px] hover:bg-hover"
              onDoubleClick={() => onOpenBoard(it.name)}
              title="双击打开板块看板"
            >
              <span className="num w-[42px] flex-none text-[11px] text-faint">{it.time}</span>
              <span className="flex-none rounded-[3px] border border-line bg-panel px-1 py-px text-[10px] leading-tight text-muted">
                财联社
              </span>
              <span className="truncate font-medium text-fg">{it.name}</span>
              <span className={cn('flex-none text-[11.5px] font-medium', it.dir === 'up' ? 'text-up' : 'text-down')}>
                板块异动{it.dir === 'up' ? '拉升' : '下挫'}
              </span>
            </li>
          )
        }

        const r = it.row
        const full = rowByKey.get(r.key)
        const normCode = normalizeCode(r.code).toLowerCase()
        const active = !!cur && (cur === r.code.toLowerCase() || cur === normCode)
        const cross = stockMap.get(bareCode6(r.code))

        return (
          <li key={it.key}>
            <div
              role="button"
              tabIndex={0}
              aria-selected={active}
              onClick={() => onPick({code: r.code, name: r.name})}
              onDoubleClick={() => onOpenStock({code: r.code, name: r.name, industry: r.industry})}
              onKeyDown={e => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault()
                  onPick({code: r.code, name: r.name})
                }
              }}
              onContextMenu={e => {
                e.preventDefault()
                e.stopPropagation()
                onMenu({code: r.code, name: r.name}, e.clientX, e.clientY, () =>
                  onOpenStock({code: r.code, name: r.name, industry: r.industry}),
                )
              }}
              title="单击联动盘口 · 双击个股看板 · 右键加自选"
              className={cn(
                'grid min-h-[30px] w-full cursor-pointer items-center gap-2 border-b border-row-line/45 px-3 py-1 text-left text-[11.5px] hover:bg-hover focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-accent',
                'grid-cols-[42px_minmax(0,1fr)_60px_54px]',
                '@[420px]:grid-cols-[42px_minmax(0,1.25fr)_68px_58px_minmax(0,0.65fr)]',
                '@[600px]:grid-cols-[42px_minmax(0,1.3fr)_72px_58px_68px_minmax(0,0.75fr)]',
                active && 'bg-row-on shadow-[inset_0_1px_0_var(--sel-line),inset_0_-1px_0_var(--sel-line)]',
              )}
            >
              <span className="num text-[11px] text-faint">{it.time}</span>

              <span className="flex min-w-0 items-center gap-1" data-superchart-code={r.code} data-superchart-name={r.name}>
                <StockWatchStar profile={cross} />
                <span className="truncate font-medium text-fg">{r.name}</span>
                <StockPoolBadge pool={cross?.pool} stockName={r.name} />
                <span className="inline-flex flex-none @max-[340px]:hidden">
                  <StockLhbBadge lhb={cross?.lhb} stockName={r.name} compact />
                </span>
              </span>

              <span className="flex min-w-0 items-center gap-1 truncate text-[11px] text-muted">
                <i
                  aria-hidden
                  className={cn('size-1.5 flex-none rounded-full', r.bull === true ? 'bg-up' : r.bull === false ? 'bg-down' : 'bg-faint')}
                />
                <span className="truncate">{r.typeName}</span>
              </span>

              <span className={cn('num text-right font-medium', dirClass(r.changeRate))}>
                {r.changeRate == null ? '—' : fmtPct(r.changeRate)}
              </span>

              <span className="num hidden truncate text-right text-[11px] text-muted @[600px]:block">
                {full?.amount != null ? fmtMoney(full.amount) : full?.volume != null ? `${fmtHandsShort(full.volume)}手` : '—'}
              </span>

              <span className="hidden truncate text-right text-[11px] text-faint @[420px]:block">
                {r.industry ?? '—'}
              </span>
            </div>
          </li>
        )
      })}
    </ul>
  )
}

function ResponsiveAnomalyTable({
  rows,
  current,
  stockMap,
  onPick,
  onOpenStock,
  onMenu,
}: {
  rows: readonly AnomalyRow[]
  current: string | null
  stockMap: ReadonlyMap<string, StockCrossProfile>
  onPick: (r: AnomalyRow) => void
  onOpenStock: (r: AnomalyRow) => void
  onMenu: (r: AnomalyRow, x: number, y: number, onOpenContext?: () => void) => void
}) {
  const cur = current ? current.toLowerCase() : ''

  const gridCols = cn(
    'grid items-center gap-2 px-3',
    'grid-cols-[44px_minmax(0,1fr)_56px_52px]',
    '@[380px]:grid-cols-[54px_minmax(0,1.2fr)_64px_56px_minmax(0,0.65fr)]',
    '@[520px]:grid-cols-[58px_minmax(0,1.25fr)_68px_58px_54px_64px_minmax(0,0.75fr)]',
    '@[760px]:grid-cols-[58px_minmax(0,1.25fr)_72px_58px_56px_74px_72px_minmax(0,1fr)]',
  )

  return (
    <div className="flex min-w-0 flex-col">
      <div className={cn(gridCols, 'sticky top-0 z-(--z-sticky) border-b border-row-line bg-panel py-1 text-[10.5px] text-faint')}>
        <span>时间</span>
        <span>股票 · 身份</span>
        <span>异动类型</span>
        <span className="text-right">涨跌幅</span>
        <span className="hidden text-right @[520px]:block">现价</span>
        <span className="hidden text-right @[520px]:block">金额</span>
        <span className="hidden @[380px]:block">行业</span>
        <span className="hidden @[760px]:block">概念</span>
      </div>

      {rows.map(r => {
        const normCode = normalizeCode(r.code).toLowerCase()
        const active = !!cur && (cur === r.code.toLowerCase() || cur === normCode)
        const cross = stockMap.get(bareCode6(r.code))
        const fullTime = timeText(r)
        const shortTime = r.time ? r.time.slice(0, 5) : '—'
        const typeText = r.typeName || typeLabel(r.changeType)

        return (
          <div
            key={r.key}
            role="button"
            tabIndex={0}
            aria-selected={active}
            onClick={() => onPick(r)}
            onDoubleClick={() => onOpenStock(r)}
            onKeyDown={e => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault()
                onPick(r)
              }
            }}
            onContextMenu={e => {
              e.preventDefault()
              e.stopPropagation()
              onMenu(r, e.clientX, e.clientY, () => onOpenStock(r))
            }}
            title={`${fullTime} ${r.name || r.code} · ${typeText} · 现价 ${fmtPrice(r.price)} · 量 ${fmtHandsShort(r.volume)}手 · 额 ${fmtMoney(r.amount)}`}
            className={cn(
              gridCols,
              'min-h-[30px] cursor-pointer border-b border-row-line/45 py-1 text-[11.5px] last:border-b-0 hover:bg-hover focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-accent',
              active && 'bg-row-on shadow-[inset_0_1px_0_var(--sel-line),inset_0_-1px_0_var(--sel-line)]',
            )}
          >
            <span className="num truncate text-[11px] text-faint">
              <span className="@[520px]:hidden">{shortTime}</span>
              <span className="hidden @[520px]:inline">{fullTime}</span>
            </span>

            <span className="flex min-w-0 items-center gap-1" data-superchart-code={r.code} data-superchart-name={r.name}>
              <StockWatchStar profile={cross} />
              <span className="truncate font-medium text-fg">{r.name || r.code}</span>
              <StockPoolBadge pool={cross?.pool} stockName={r.name} />
              <span className="inline-flex flex-none @max-[340px]:hidden">
                <StockLhbBadge lhb={cross?.lhb} stockName={r.name} compact />
              </span>
            </span>

            <span className="flex min-w-0 items-center gap-1 truncate text-[11px] text-muted">
              <i
                aria-hidden
                className={cn('size-1.5 flex-none rounded-full', r.bull === true ? 'bg-up' : r.bull === false ? 'bg-down' : 'bg-faint')}
              />
              <span className="truncate">{typeText}</span>
            </span>

            <span className={cn('num text-right font-medium', dirClass(r.changeRate))}>
              {fmtPct(r.changeRate)}
            </span>

            <span className="num hidden text-right text-muted @[520px]:block">
              {fmtPrice(r.price)}
            </span>

            <span className="num hidden truncate text-right text-muted @[520px]:block">
              {r.amount != null ? fmtMoney(r.amount) : r.volume != null ? `${fmtHandsShort(r.volume)}手` : '—'}
            </span>

            <span className="hidden truncate text-[11px] text-muted @[380px]:block">
              {r.industry ?? '—'}
            </span>

            <span className="hidden truncate text-[11px] text-faint @[760px]:block">
              {r.concept ?? '—'}
            </span>
          </div>
        )
      })}
    </div>
  )
}
