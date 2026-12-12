import {useCallback, useEffect, useMemo, useRef, useState} from 'react'
import {Check, ChevronDown, Database, Plus} from 'lucide-react'
import {app, panelSymbol} from '../../core/appState'
import {annotationsFor} from '../../core/annotations'
import {execute} from '../../core/commands'
import {stage} from '../../core/stage'
import {useStore} from '../../core/store'
import {clearCursorSync, cursorSync, setChartView} from '../../core/uiState'
import type {PanelProps} from '../../core/panels'
import {FeedRetryNote, PanelEmpty, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {asOfText, priceDigits, shortError} from '../../lib/format'
import {thsBoardID} from '../../lib/contract'
import {cn} from '../../lib/cn'
import {InlineCitation, PopoverPanel} from '../../ui/HoverCard'
import {Segmented} from '../../ui/Segmented'
import {SelectMenu, type SelectOption} from '../../ui/SelectMenu'
import {PanelToolbar, ToolbarButton} from '../../ui/Toolbar'
import {KlineChartCanvas} from '../klineTemplate/KlineChartCanvas'
import {StockContextMenu} from '../watchlist/StockContextMenu'
import {
  OVERLAY_SPECS,
  PANE_SPECS,
  TEMPLATE_PRESETS,
  applyPreset,
  detectActivePreset,
  hasSourceStudyMounted,
  legacyIndicatorsFromStudies,
  movePane,
  removeOverlay,
  removePane,
  resolveDaykStudies,
  setOverlayVisible,
  setPaneVisible,
  toggleOverlay,
  toggleOverlaySeries,
  togglePane,
  togglePaneSeries,
  type ChartStudyState,
  type TemplatePresetId,
} from '../klineTemplate/registry'
import {historicalByPanel, HistoricalForm, selectHistorical} from './HistoricalControls'
import {historicalSourceLabel, historicalTitle} from './historical'
import {adjustLabel} from './packet'
import {daykNoteTone, daykStatusMessage} from './stockKlineSource'
import {daykPanning} from './PanSwitch'
import {
  MINUTE_PERIODS,
  isDomesticIndex,
  isMinutePeriod,
  klineSourceStatusLabel,
  loadingText,
  periodName,
  periodOf,
  periodText,
  periodTitle,
  sourceLabel,
  supportsLivePeriod,
  type Period,
} from './period'
import {requestedAdjust, useDayK, type Adjust} from './projection'
import {RangeStatsDialog} from './RangeStatsDialog'

// 桌面端正式日K 面板（阶段二统一版）：
//  - 默认「标准经典」模板（红涨绿跌标准 K + MA5/10/20/30/60 + 成交量 VOL），保持观察行情纯净，
//    支持 TradingView 式「+ 指标」自由叠加 / 多副图拖拽与「4组原式 / 纯裸K」一键切换；
//  - 在线原生多周期优先（日/周/月/1~60分 + 前/后/不复权）+ 盘中实时末根幂等合成，本地历史按需兜底；
//  - 完整保留 AI 标注（水平价位线/趋势连线）、多图同步光标（cursorSync）、框选区间统计（RangeStatsDialog）
//    与本地历史查档（HistoricalControls）。

const BASE_PERIOD_OPTIONS: readonly {value: Period; label: string}[] = [
  {value: '101', label: '日'},
  {value: '102', label: '周'},
  {value: '103', label: '月'},
]

const MINUTE_OPTIONS: readonly SelectOption<Period>[] = MINUTE_PERIODS.map(m => ({
  value: m,
  label: `${m}分钟`,
}))

const ALL_PERIOD_OPTIONS: readonly SelectOption<Period>[] = [
  {value: '101', label: '日线'},
  {value: '102', label: '周线'},
  {value: '103', label: '月线'},
  ...MINUTE_OPTIONS,
]

const ADJUST_OPTIONS: readonly SelectOption<Adjust>[] = [
  {value: 'qfq', label: '前复权', hint: '以当前价为基准向前复权（默认）'},
  {value: 'hfq', label: '后复权', hint: '以上市首日为基准向后复权'},
  {value: 'none', label: '不复权', hint: '原始成交价（含除权缺口）'},
]

interface BrushMenu {
  start: number
  end: number
  left: number
  top: number
}

export function DayKView({panel}: PanelProps) {
  const sym = useStore(app, s => panelSymbol(panel, s))
  const liveParams = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const theme = useStore(app, s => s.theme)
  const upDown = useStore(app, s => s.upDown)
  const stored = useStore(historicalByPanel, s => s[panel.id])
  const panning = useStore(app, () => daykPanning(panel.id))
  const cursorState = useStore(cursorSync, s => s)
  const stageAnnsRaw = useStore(stage, s => s?.panels[panel.id]?.params?.annotations)

  const [docTick, setDocTick] = useState(0)
  const [menu, setMenu] = useState<BrushMenu | null>(null)
  const [ctxMenu, setCtxMenu] = useState<{x: number; y: number} | null>(null)
  const [stats, setStats] = useState<{start: number; end: number} | null>(null)
  const [zoomReq, setZoomReq] = useState<{start: number; end: number; nonce: number} | null>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const statsBtnRef = useRef<HTMLButtonElement>(null)

  // 监听 <html> data-theme / data-updown 真正落到 DOM 后再重读 CSS token
  useEffect(() => {
    const el = document.documentElement
    const obs = new MutationObserver(() => setDocTick(n => n + 1))
    obs.observe(el, {attributes: true, attributeFilter: ['data-theme', 'data-updown']})
    return () => obs.disconnect()
  }, [])

  const period = periodOf(liveParams?.klt)
  const nativeBoard = sym ? thsBoardID(sym.code) : null
  const isSector = !!sym && (sym.type === 'sector' || /^bk\d+$/i.test(sym.code) || nativeBoard !== null)
  const isIndex = !!sym && isDomesticIndex(sym.code)
  const reqAdjust = requestedAdjust(sym, liveParams?.adjust, period)
  const historical = sym && stored?.code === sym.code ? stored : undefined
  const historyMode = !!historical
  const historyPeriod = historical?.view?.packet.params.period
  const effectivePeriod: Period = historyMode ? (historyPeriod === '5m' ? '5' : '101') : period
  const minuteActive = !historyMode && isMinutePeriod(period)
  const hasMinutes = !!sym && supportsLivePeriod(sym.code, '5')
  const livePeriodSupported = !sym || supportsLivePeriod(sym.code, period)

  const feed = useDayK(historyMode ? null : sym, period, reqAdjust)
  const data = historyMode ? historical?.view?.chart ?? null : feed.data
  const digits = sym ? priceDigits(sym.code) : 2

  const studies = useMemo(() => resolveDaykStudies(liveParams), [liveParams])
  const activePreset = useMemo(() => detectActivePreset(studies), [studies])
  const showSourceCitation = useMemo(() => hasSourceStudyMounted(studies), [studies])

  const anns = useMemo(
    () => (sym && !historyMode ? annotationsFor({...panel, params: liveParams}, sym.code, period) : []),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [liveParams?.annotations, stageAnnsRaw, sym?.code, period, historyMode],
  )

  const setParams = useCallback(
    (patch: Record<string, unknown>) => {
      void execute('panel.setParams', {panelId: panel.id, params: patch}, 'user')
    },
    [panel.id],
  )

  const updateStudies = useCallback(
    (fn: (prev: ChartStudyState) => ChartStudyState) => {
      const next = fn(studies)
      setParams({studies: next, indicators: legacyIndicatorsFromStudies(next)})
    },
    [studies, setParams],
  )

  const setPeriod = useCallback(
    (next: Period) => {
      if (next === period) return
      setParams({klt: next})
    },
    [period, setParams],
  )

  const setAdjust = useCallback(
    (next: Adjust) => {
      if (next === reqAdjust) return
      setParams({adjust: next})
    },
    [reqAdjust, setParams],
  )

  const closeMenu = useCallback(() => setMenu(null), [])

  // 切周期 / 切本地历史 / 换标的时收起框选菜单与区间统计弹窗
  useEffect(() => {
    setMenu(null)
    setStats(null)
  }, [period, historyMode, historical, sym?.code])

  // 点击菜单外或按 Esc 关闭框选菜单
  useEffect(() => {
    if (!menu) return
    const onDown = (e: PointerEvent) => {
      if (!menuRef.current?.contains(e.target as Node)) setMenu(null)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMenu(null)
    }
    window.addEventListener('pointerdown', onDown)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('pointerdown', onDown)
      window.removeEventListener('keydown', onKey)
    }
  }, [menu])

  const onVisibleRangeChange = useCallback(
    (view: {start: number; end: number}) => {
      setChartView(panel.id, view)
    },
    [panel.id],
  )

  const onUserCursorMove = useCallback(() => {
    if (cursorSync.get().day) clearCursorSync()
  }, [])

  const dayCursorSync = period === '101' ? cursorState.day : null

  // 当选股命中/历史验证点击的目标日期早于当前已加载日 K 首根时，自动按页向前补加载直到覆盖或到达历史尽头
  useEffect(() => {
    if (historyMode || period !== '101' || !dayCursorSync || !data?.bars.length) return
    const firstDay = data.bars[0].day
    if (dayCursorSync < firstDay && feed.loadOlder && !feed.historyStatus) {
      feed.loadOlder('gesture')
    }
  }, [historyMode, period, dayCursorSync, data?.bars, feed.loadOlder, feed.historyStatus])

  const openStats = useCallback(() => {
    if (!menu) return
    setStats({start: menu.start, end: menu.end})
    setMenu(null)
  }, [menu])

  const applyZoom = useCallback(() => {
    if (!menu) return
    setZoomReq(prev => ({start: menu.start, end: menu.end, nonce: (prev?.nonce ?? 0) + 1}))
    setMenu(null)
  }, [menu])

  if (!sym) return <PanelEmpty>还没有选中证券。点自选里的一行，或在命令面板执行 panel.setSymbol。</PanelEmpty>

  const bars = data?.bars ?? []
  const packet = historical?.view?.packet
  const hasHistoryGap = packet?.status === 'partial'
  const evidence = packet?.data?.evidence
  const missingDates = evidence?.missing_dates
  const addedDates = evidence?.online_fill?.added_dates
  const histErrors = Object.entries(packet?.errors ?? {})
    .filter(([key]) => key !== 'source_revision' && key !== 'dataset_index_sha256')
    .map(([, value]) => value)

  const adjustText = !data ? '' : isSector ? '板块指数' : isIndex ? '指数点位' : adjustLabel(data.adjust)
  const unit = historyMode ? `${historicalTitle(historyPeriod ?? '1d')} · ${isIndex ? '指数点位' : '未复权'}` : periodText(period, adjustText)
  const originSuffix =
    !historyMode && data?.barOrigin === 'live-merged'
      ? '(实时合成)'
      : !historyMode && data?.barOrigin === 'resampled'
        ? '(日线聚合)'
        : ''
  const themeKey = `${theme}:${upDown}:${docTick}`
  const basicPanes = PANE_SPECS.filter(s => s.category === 'basicPane')
  const sourcePanes = PANE_SPECS.filter(s => s.category === 'sourcePane')
  const mountedCount = studies.overlays.length + studies.panes.length
  const stale = !historyMode && feed.quality === 'error' && !!data

  return (
    <div className="@container flex h-full min-h-0 min-w-0 flex-col">
      {/* ── 单行清爽工具栏（与样板 KlineTemplateView 1:1 对齐）：周期 + 复权 + 本地历史兜底 ｜ TradingView「+ 指标」+ 模板 + 口径 ── */}
      <PanelToolbar className="justify-between gap-1.5 py-1.5" divider>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          {!historyMode && (
            <>
              <div className="hidden items-center gap-1 @min-[380px]:inline-flex">
                <Segmented
                  ariaLabel="K 线基础周期"
                  value={minuteActive ? ('' as Period) : period}
                  options={nativeBoard ? BASE_PERIOD_OPTIONS.slice(0, 1) : BASE_PERIOD_OPTIONS}
                  onChange={setPeriod}
                />
                {(hasMinutes || minuteActive) && (
                  <PopoverPanel
                    ariaLabel="选择分钟周期"
                    align="start"
                    width={124}
                    trigger={({open, toggle, ref}) => (
                      <ToolbarButton
                        ref={ref}
                        active={open || minuteActive}
                        variant={minuteActive ? 'subtle' : 'quiet'}
                        onClick={toggle}
                        title="切换 1 / 5 / 15 / 30 / 60 分钟 K 线"
                      >
                        <span>{minuteActive ? `${period}分钟` : '分钟'}</span>
                        <ChevronDown size={11} className="text-faint" />
                      </ToolbarButton>
                    )}
                  >
                    {close => (
                      <div className="flex flex-col gap-0.5 text-[12px]">
                        {MINUTE_OPTIONS.map(opt => (
                          <button
                            key={opt.value}
                            type="button"
                            disabled={!hasMinutes}
                            onClick={() => {
                              setPeriod(opt.value)
                              close()
                            }}
                            className={cn(
                              'flex items-center justify-between rounded-[6px] px-2 py-1 text-left transition-colors disabled:opacity-40',
                              period === opt.value ? 'bg-row-on font-medium text-accent' : 'text-fg hover:bg-hover',
                            )}
                          >
                            <span>{opt.label}</span>
                            {period === opt.value && <Check size={12} />}
                          </button>
                        ))}
                      </div>
                    )}
                  </PopoverPanel>
                )}
              </div>

              {/* 极窄容器折叠为单个周期菜单 */}
              <div className="inline-flex @min-[380px]:hidden">
                <SelectMenu
                  ariaLabel="K 线周期"
                  variant="subtle"
                  value={period}
                  menuMinWidth={104}
                  options={hasMinutes ? ALL_PERIOD_OPTIONS : ALL_PERIOD_OPTIONS.slice(0, nativeBoard ? 1 : 3)}
                  onChange={setPeriod}
                />
              </div>

              {/* 复权切换（分钟线与板块指数诚实锁定） */}
              {minuteActive || isSector || isIndex ? (
                <span className="hidden rounded-[5px] bg-tile px-1.5 py-0.5 text-[10.5px] text-faint @min-[290px]:inline-block">
                  {isSector ? '板块指数' : isIndex ? '指数点位' : '不复权'}
                </span>
              ) : (
                <div className="hidden items-center gap-1 @min-[290px]:inline-flex">
                  <SelectMenu
                    ariaLabel="复权口径"
                    variant="quiet"
                    value={reqAdjust}
                    menuMinWidth={172}
                    options={ADJUST_OPTIONS}
                    onChange={setAdjust}
                  />
                  {data && data.adjust !== reqAdjust && (
                    <span className="text-[10.5px] text-faint" title={sourceLabel(data.source)}>
                      实际 {adjustLabel(data.adjust)}
                    </span>
                  )}
                </div>
              )}
            </>
          )}

          {/* 本地历史兜底开关（保留既有本地未复权查档能力） */}
          {!nativeBoard && <ToolbarButton
            variant={historyMode ? 'subtle' : 'quiet'}
            active={historyMode}
            onClick={() => selectHistorical(panel.id, historyMode ? undefined : {code: sym.code})}
            title={historyMode ? '退出本地未复权历史查档，回到在线行情' : '查看本地冻结未复权历史日线或 5 分钟线'}
          >
            <Database size={11} />
            <span>{historyMode ? '返回行情' : '本地历史'}</span>
          </ToolbarButton>}

          {historyMode && packet && (
            <span className="hidden truncate text-[10.5px] text-faint @min-[460px]:inline" data-wb-unit>
              {historicalSourceLabel(packet.provider)} · 未复权
            </span>
          )}
        </div>

        <div className="flex flex-none items-center gap-1">
          {/* TradingView 风格「+ 指标」入口 */}
          <PopoverPanel
            ariaLabel="管理主图叠加与副图指标"
            align="end"
            width={296}
            trigger={({open, toggle, ref}) => (
              <ToolbarButton
                ref={ref}
                active={open}
                variant="subtle"
                onClick={toggle}
                title="添加或移除主图叠加与多副图指标"
              >
                <Plus size={13} />
                <span>指标</span>
                {mountedCount > 0 && (
                  <span className="num rounded bg-panel/85 px-1 text-[10px] text-muted ring-1 ring-line-soft">
                    {mountedCount}
                  </span>
                )}
              </ToolbarButton>
            )}
          >
            {() => (
              <div className="flex max-h-[420px] flex-col gap-3 overflow-y-auto pr-0.5 text-[12px]">
                <div className="flex flex-col gap-1">
                  <span className="text-[10.5px] font-medium text-faint">快速预设模板</span>
                  <div className="grid grid-cols-3 gap-1">
                    {TEMPLATE_PRESETS.map(p => (
                      <button
                        key={p.id}
                        type="button"
                        onClick={() => updateStudies(() => applyPreset(p.id))}
                        title={p.hint}
                        className={cn(
                          'rounded-[6px] px-2 py-1 text-[11px] transition-[background-color,color,transform] duration-150 active:scale-[0.97]',
                          activePreset === p.id
                            ? 'bg-row-on font-medium text-accent ring-1 ring-accent/30'
                            : 'bg-tile text-muted hover:bg-hover hover:text-fg',
                        )}
                      >
                        {p.label}
                      </button>
                    ))}
                  </div>
                </div>

                {/* 分组 1：主图叠加 */}
                <div className="flex flex-col gap-1">
                  <div className="flex items-center justify-between text-[10.5px] font-medium text-faint">
                    <span>主图叠加（Overlay · Pane 0）</span>
                    <span className="num">{studies.overlays.length} 项</span>
                  </div>
                  {OVERLAY_SPECS.map(spec => {
                    const active = studies.overlays.some(o => o.id === spec.id)
                    return (
                      <button
                        key={spec.id}
                        type="button"
                        onClick={() => updateStudies(prev => toggleOverlay(prev, spec.id))}
                        className={cn(
                          'flex items-start gap-2 rounded-[7px] px-2 py-1.5 text-left transition-[background-color,transform] duration-150 active:scale-[0.99]',
                          active ? 'bg-row-on/80 text-fg' : 'hover:bg-hover',
                        )}
                      >
                        <span
                          className={cn(
                            'mt-0.5 flex size-3.5 flex-none items-center justify-center rounded-[4px] border',
                            active ? 'border-accent bg-accent text-white' : 'border-field-line bg-panel',
                          )}
                        >
                          {active && <Check size={10} strokeWidth={3} />}
                        </span>
                        <span className="min-w-0 leading-snug">
                          <span className="block font-medium text-fg">{spec.name}</span>
                          <span className="block text-[10.5px] text-faint">{spec.desc}</span>
                        </span>
                      </button>
                    )
                  })}
                </div>

                {/* 分组 2：基础副图 */}
                <div className="flex flex-col gap-1 border-t border-inner pt-2">
                  <div className="flex items-center justify-between text-[10.5px] font-medium text-faint">
                    <span>基础副图（可多开并列）</span>
                    <span className="num">
                      {studies.panes.filter(p => basicPanes.some(b => b.id === p.id)).length} 项
                    </span>
                  </div>
                  {basicPanes.map(spec => {
                    const active = studies.panes.some(p => p.id === spec.id)
                    return (
                      <button
                        key={spec.id}
                        type="button"
                        onClick={() => updateStudies(prev => togglePane(prev, spec.id))}
                        className={cn(
                          'flex items-start gap-2 rounded-[7px] px-2 py-1.5 text-left transition-[background-color,transform] duration-150 active:scale-[0.99]',
                          active ? 'bg-row-on/80 text-fg' : 'hover:bg-hover',
                        )}
                      >
                        <span
                          className={cn(
                            'mt-0.5 flex size-3.5 flex-none items-center justify-center rounded-[4px] border',
                            active ? 'border-accent bg-accent text-white' : 'border-field-line bg-panel',
                          )}
                        >
                          {active && <Check size={10} strokeWidth={3} />}
                        </span>
                        <span className="min-w-0 leading-snug">
                          <span className="block font-medium text-fg">{spec.name}</span>
                          <span className="block text-[10.5px] text-faint">{spec.desc}</span>
                        </span>
                      </button>
                    )
                  })}
                </div>

                {/* 分组 3：原式指标副图 */}
                <div className="flex flex-col gap-1 border-t border-inner pt-2">
                  <div className="flex items-center justify-between text-[10.5px] font-medium text-faint">
                    <span>原式指标副图（可自由堆叠）</span>
                    <span className="num">
                      {studies.panes.filter(p => sourcePanes.some(s => s.id === p.id)).length} 项
                    </span>
                  </div>
                  {sourcePanes.map(spec => {
                    const active = studies.panes.some(p => p.id === spec.id)
                    return (
                      <button
                        key={spec.id}
                        type="button"
                        onClick={() => updateStudies(prev => togglePane(prev, spec.id))}
                        className={cn(
                          'flex items-start gap-2 rounded-[7px] px-2 py-1.5 text-left transition-[background-color,transform] duration-150 active:scale-[0.99]',
                          active ? 'bg-row-on/80 text-fg' : 'hover:bg-hover',
                        )}
                      >
                        <span
                          className={cn(
                            'mt-0.5 flex size-3.5 flex-none items-center justify-center rounded-[4px] border',
                            active ? 'border-accent bg-accent text-white' : 'border-field-line bg-panel',
                          )}
                        >
                          {active && <Check size={10} strokeWidth={3} />}
                        </span>
                        <span className="min-w-0 leading-snug">
                          <span className="block font-medium text-fg">{spec.name}</span>
                          <span className="block text-[10.5px] text-faint">{spec.desc}</span>
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>
            )}
          </PopoverPanel>

          {/* 一键模板快捷切换 */}
          <div className="hidden @min-[340px]:inline-flex">
            <SelectMenu
              ariaLabel="K 线模板预设"
              variant="quiet"
              prefix="模板 · "
              value={activePreset}
              menuMinWidth={210}
              options={[
                ...TEMPLATE_PRESETS.map(p => ({value: p.id as TemplatePresetId | 'custom', label: p.label, hint: p.hint})),
                ...(activePreset === 'custom'
                  ? [{value: 'custom' as const, label: '自定义', hint: '已手动增减主图叠加或副图'}]
                  : []),
              ]}
              onChange={next => {
                if (next !== 'custom') updateStudies(() => applyPreset(next))
              }}
            />
          </div>

          {showSourceCitation && (
            <div className="hidden @min-[480px]:inline-flex">
              <InlineCitation
                size="xs"
                tone="subtle"
                align="end"
                width={324}
                label="口径"
                heading="4 组零重复原式指标（与源码同词同源）"
                badge="原式口径"
                facts={[
                  {label: '顶/底信号', value: '顶·黄K(暖金) / 底·蓝K(原橙) 互斥锁存；底确认=橙转+MA20上↑；弱反抽=20日下反抽'},
                  {label: '横盘突破Z', value: '15日箱幅≤20% + 量比>2 + 五线<1.03；◆共振 / ☆突破 / 冻结上轨'},
                  {label: '完美量能', value: '右轴成交量与柱顶事件，左轴 WMA5 连续倍数。2.0× 以上区分上行和退坡。'},
                  {label: '捕捞季节', value: 'XYS1/2 动量 + CYS13>5 四档叠柱（日线有效；非日线屏蔽防累计换手误报）'},
                ]}
              >
                默认使用「标准经典」保持观察行情纯净；可一键切至「4组原式」或按需叠加任意指标。
              </InlineCitation>
            </div>
          )}
        </div>
      </PanelToolbar>

      {/* 本地历史查询表单与缺口说明（仅「本地历史」模式展开） */}
      {historyMode && stored && <HistoricalForm key={stored.revision} panelId={panel.id} selection={stored} />}
      {hasHistoryGap && (
        <details className="flex-none border-b border-inner bg-tile/60 px-3 py-1 text-[11px] text-muted">
          <summary className="cursor-pointer">
            本地覆盖有缺口{missingDates?.length ? ` · 本地缺 ${missingDates.length} 个已观测交易日` : ''}
            {addedDates?.length ? ` · 腾讯补入 ${addedDates.length} 根（未冻结）` : ''}
            {!addedDates?.length && packet?.params.online_fill ? ' · 腾讯未补入' : ''}
          </summary>
          <ul className="max-h-16 list-disc overflow-auto pl-4">
            {histErrors.map((err, i) => <li key={i}>{err}</li>)}
            {!!missingDates?.length && <li>本地缺失日期：{missingDates.join('、')}</li>}
            {!!addedDates?.length && <li>在线补入日期：{addedDates.join('、')}</li>}
          </ul>
        </details>
      )}

      {/* 刷新失败保旧图提示 / 非日线原式口径提示 */}
      {stale && (
        <PanelStatusBar compact tone="stale" asOf={asOfText(feed.asOf, feed.fetchedAt)} title={feed.error ?? undefined}>
          本次未更新，保留旧数据（{shortError(feed.error, 64)}）<FeedRetryNote feed={feed} />
        </PanelStatusBar>
      )}
      {!stale && (() => {
        const msg = daykStatusMessage(data?.sourceNote, data?.sourceIssues)
        if (!msg) return null
        const items = msg.split('；').map(s => s.trim()).filter(Boolean)
        const showDetail = items.length > 1 || msg.length > 32
        return (
          <PanelStatusBar
            compact
            tone={daykNoteTone(data?.sourceStatus, data?.sourceIssues)}
            title={msg}
            action={showDetail ? (
              <PopoverPanel
                ariaLabel="K 线数据提示详情"
                align="end"
                width={300}
                trigger={({open, toggle, ref}) => (
                  <button
                    ref={ref}
                    type="button"
                    onClick={toggle}
                    aria-expanded={open}
                    className="flex-none cursor-pointer rounded px-1.5 py-0.5 text-[10.5px] font-medium text-current/90 ring-1 ring-current/25 hover:bg-panel/40"
                  >
                    详情{items.length > 1 ? `(${items.length})` : ''}
                  </button>
                )}
              >
                {() => (
                  <ul className="flex flex-col gap-1.5 text-[11.5px] leading-relaxed text-fg">
                    {items.map((item, idx) => (
                      <li key={idx} className="flex items-start gap-1.5">
                        <span className="mt-1.5 size-1 flex-none rounded-full bg-warn" />
                        <span className="min-w-0 break-words">{item}</span>
                      </li>
                    ))}
                  </ul>
                )}
              </PopoverPanel>
            ) : undefined}
          >
            {msg}
          </PanelStatusBar>
        )
      })()}
      {!stale && showSourceCitation && data?.periodGuard.note && (
        <PanelStatusBar compact tone="info" title={data.periodGuard.note}>{data.periodGuard.note}</PanelStatusBar>
      )}

      {/* 主图表舞台（图体右键直出统一个股右键菜单：加自选/固定分组/打开超图/个股上下文/向观澜 AI 提问） */}
      <div
        className="relative flex min-h-0 flex-1 flex-col"
        onContextMenu={e => {
          if (!sym || isSector || isIndex) return
          e.preventDefault()
          e.stopPropagation()
          setMenu(null)
          setCtxMenu({x: e.clientX, y: e.clientY})
        }}
      >
        {bars.length > 0 && data ? (
          <KlineChartCanvas
            symbolName={sym.name || sym.code}
            scopeKey={`${sym.code}:${effectivePeriod}:${data.adjust}:${historyMode}`}
            klt={effectivePeriod}
            bars={bars}
            std={data.indicators}
            rows={data.sourceRows}
            periodGuard={data.periodGuard}
            digits={digits}
            medianTurnover={data.medianTurnover}
            studies={studies}
            themeKey={themeKey}
            annotations={anns}
            cursorSyncDay={dayCursorSync}
            onUserCursorMove={onUserCursorMove}
            onVisibleRangeChange={onVisibleRangeChange}
            onLoadOlder={historyMode ? undefined : feed.loadOlder}
            historyStatus={historyMode ? undefined : feed.historyStatus}
            historyAutoRetry={historyMode ? undefined : feed.historyAutoRetry}
            panning={panning}
            onBrushSelect={setMenu}
            zoomRequest={zoomReq}
            onToggleOverlayVisible={(id, vis) => updateStudies(prev => setOverlayVisible(prev, id, vis))}
            onToggleOverlaySeries={(id, key) => updateStudies(prev => toggleOverlaySeries(prev, id, key))}
            onRemoveOverlay={id => updateStudies(prev => removeOverlay(prev, id))}
            onTogglePaneVisible={(id, vis) => updateStudies(prev => setPaneVisible(prev, id, vis))}
            onTogglePaneSeries={(id, key) => updateStudies(prev => togglePaneSeries(prev, id, key))}
            onMovePane={(id, dir) => updateStudies(prev => movePane(prev, id, dir))}
            onRemovePane={id => updateStudies(prev => removePane(prev, id))}
          />
        ) : (
          <div className="grid min-h-0 flex-1 place-items-center px-6 text-center text-[12.5px] text-muted">
            {historyMode ? (
              packet?.status === 'empty'
                ? '查询时点前没有已完成的 K 线'
                : packet?.status === 'unavailable'
                  ? histErrors.join('；') || '本地历史 K 线不可用'
                  : '请选择起止日期并读取本地数据'
            ) : !livePeriodSupported ? (
              `当前标的暂未接入${periodName(period)}`
            ) : feed.quality === 'error' ? (
              <span title={feed.error ?? undefined}>
                {shortError(feed.error, 80)}
                <FeedRetryNote feed={feed} />
              </span>
            ) : data && data.bars.length === 0 ? (
              `没有可显示的${periodTitle(period)}`
            ) : (
              loadingText(period)
            )}
          </div>
        )}

        {/* 框选菜单（区间统计 / 放大，保持与既有 WB-PORT-11 证据属性一致） */}
        {menu && (
          <div
            ref={menuRef}
            role="menu"
            aria-label="选区操作"
            data-wb-menu
            data-wb-start={menu.start.toFixed(3)}
            data-wb-end={menu.end.toFixed(3)}
            className="absolute z-30 w-[92px] rounded-ctl border border-line bg-float p-1 shadow-float"
            style={{left: menu.left, top: menu.top + 64}}
          >
            <button
              ref={statsBtnRef}
              type="button"
              role="menuitem"
              data-wb-menu-stats
              onClick={openStats}
              className="flex w-full items-center rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover"
            >
              区间统计
            </button>
            <button
              type="button"
              role="menuitem"
              onClick={applyZoom}
              className="flex w-full items-center rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover"
            >
              放大
            </button>
          </div>
        )}
      </div>

      {/* 页脚（契约 §7.3）：左槽根数与周期口径（标清原生/实时合成），右槽「截至 时点 · 来源」 */}
      <PanelFoot
        left={data ? `${data.bars.length} 根 · ${unit}${originSuffix}` : ''}
        right={
          historyMode
            ? packet?.as_of
              ? `截至 ${packet.as_of}`
              : ''
            : data
              ? `截至 ${asOfText(feed.asOf, feed.fetchedAt)} · ${klineSourceStatusLabel(data.source, data.cached, data.provisional)}`
              : ''
        }
      />

      {ctxMenu && sym && !isSector && !isIndex && (
        <StockContextMenu
          x={ctxMenu.x}
          y={ctxMenu.y}
          stock={{
            code: sym.code,
            name: sym.name || sym.code,
            price: bars.length > 0 ? bars[bars.length - 1].close : null,
          }}
          onClose={() => setCtxMenu(null)}
        />
      )}

      {stats && data && (
        <RangeStatsDialog
          sym={sym}
          digits={digits}
          bars={data.bars}
          source={data.source}
          adjust={data.adjust}
          unit={unit}
          klt={period}
          historyPeriod={historyPeriod}
          start={stats.start}
          end={stats.end}
          onClose={() => {
            setStats(null)
            closeMenu()
          }}
        />
      )}
    </div>
  )
}
