import {useEffect, useMemo, useState} from 'react'
import {Check, ChevronDown, Layers, Plus} from 'lucide-react'
import {app, panelSymbol} from '../../core/appState'
import {execute} from '../../core/commands'
import type {PanelProps} from '../../core/panels'
import {useStore} from '../../core/store'
import {FeedGate, PanelEmpty, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {cn} from '../../lib/cn'
import {footProvenance, priceDigits} from '../../lib/format'
import {InlineCitation, PopoverPanel} from '../../ui/HoverCard'
import {Segmented} from '../../ui/Segmented'
import {SelectMenu} from '../../ui/SelectMenu'
import {PanelToolbar, ToolbarButton} from '../../ui/Toolbar'
import {
  MINUTE_PERIODS,
  isDomesticIndex,
  isMinutePeriod,
  klineSourceStatusLabel,
  periodName,
  periodOf,
  type Period,
} from '../dayk/period'
import {KlineChartCanvas} from './KlineChartCanvas'
import {
  adjustParamOf,
  displayAdjustLabel,
  useKlineTemplate,
  type RequestedAdjust,
} from './projection'
import {
  OVERLAY_SPECS,
  PANE_SPECS,
  TEMPLATE_PRESETS,
  applyPreset,
  detectActivePreset,
  hasSourceStudyMounted,
  movePane,
  removeOverlay,
  removePane,
  resolveKlineTemplateStudies,
  setOverlayVisible,
  setPaneVisible,
  toggleOverlay,
  toggleOverlaySeries,
  togglePane,
  togglePaneSeries,
  type ChartStudyState,
  type TemplatePresetId,
} from './registry'

const BASE_PERIODS: readonly {value: Period; label: string}[] = [
  {value: '101', label: '日'},
  {value: '102', label: '周'},
  {value: '103', label: '月'},
]

const ALL_PERIOD_OPTIONS: readonly {value: Period; label: string}[] = [
  {value: '101', label: '日线'},
  {value: '102', label: '周线'},
  {value: '103', label: '月线'},
  ...MINUTE_PERIODS.map(m => ({value: m as Period, label: `${m}分钟`})),
]

const ADJUST_OPTIONS: readonly {value: RequestedAdjust; label: string; hint: string}[] = [
  {value: 'qfq', label: '前复权', hint: '以当前价为基准向前复权（推荐看趋势与指标）'},
  {value: 'hfq', label: '后复权', hint: '以上市首日为基准向后复权（看长期真实复利）'},
  {value: 'none', label: '不复权', hint: '原始交易价（除权日会留缺口）'},
]

export function KlineTemplateView({panel}: PanelProps) {
  const sym = useStore(app, s => panelSymbol(panel, s))
  const params = useStore(app, s => s.panels[panel.id]?.params ?? panel.params)
  const theme = useStore(app, s => s.theme)
  const upDown = useStore(app, s => s.upDown)
  const [docTick, setDocTick] = useState(0)
  useEffect(() => {
    const mo = new MutationObserver(() => setDocTick(t => t + 1))
    mo.observe(document.documentElement, {attributes: true, attributeFilter: ['data-theme', 'data-updown']})
    return () => mo.disconnect()
  }, [])

  const klt = periodOf(params?.klt)
  const isIndex = !!sym && isDomesticIndex(sym.code)
  const reqAdjust = isIndex ? 'none' : adjustParamOf(params?.adjust)
  const studies = useMemo(
    () => resolveKlineTemplateStudies(params),
    [params?.studies, params?.preset],
  )

  const activePreset = useMemo(() => detectActivePreset(studies), [studies])
  const showSourceCitation = useMemo(() => hasSourceStudyMounted(studies), [studies])

  const setParam = (patch: Record<string, unknown>) => {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, ...patch}})
  }

  const updateStudies = (updater: (prev: ChartStudyState) => ChartStudyState) => {
    const next = updater(studies)
    setParam({
      studies: next,
      preset: detectActivePreset(next),
      overlays: next.overlays.filter(o => o.visible).map(o => o.id),
      panes: next.panes.filter(pane => pane.visible).map(pane => pane.id),
    })
  }

  const feed = useKlineTemplate(sym, klt, reqAdjust)

  if (!sym) return <PanelEmpty>未指定证券标的，请在顶栏或自选中选择一只股票</PanelEmpty>

  const d = feed.data
  const bars = d?.bars ?? []
  const digits = priceDigits(sym.code)
  const stale = feed.quality === 'error' && !!d
  const themeKey = `${theme}:${upDown}:${docTick}`
  const minuteActive = isMinutePeriod(klt)
  const isSector = sym.type === 'sector' || /^bk\d+$/i.test(sym.code)
  const adjLabel = isIndex ? '指数点位' : displayAdjustLabel(d?.adjust ?? (minuteActive || isSector ? 'none' : reqAdjust))
  const mountedCount = studies.overlays.length + studies.panes.length
  const presetLabel =
    activePreset === 'naked'
      ? '纯裸K'
      : activePreset === 'classic'
        ? '标准经典'
        : activePreset === 'source5'
          ? '4组原式'
          : '自定义'

  const basicPanes = PANE_SPECS.filter(s => s.category === 'basicPane')
  const sourcePanes = PANE_SPECS.filter(s => s.category === 'sourcePane')

  return (
    <div className="@container flex h-full min-h-0 min-w-0 flex-col">
      {/* ── 纯净标准 K 线顶栏：左（多周期 + 复权）｜ 右（TradingView 指标入口 + 模板） ── */}
      <PanelToolbar className="justify-between gap-y-1 py-1.5" divider>
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          {/* 宽屏：日/周/月分段 + 独立的「分钟」下拉（未选分钟时明确显示「分钟」，不误显「5分钟」） */}
          <div className="hidden items-center gap-1 @min-[400px]:inline-flex">
            <Segmented
              ariaLabel="日周月周期"
              value={minuteActive ? ('' as Period) : klt}
              options={BASE_PERIODS}
              onChange={next => setParam({klt: next})}
            />
            <PopoverPanel
              ariaLabel="选择分钟周期"
              align="start"
              width={116}
              trigger={({open, toggle, ref}) => (
                <ToolbarButton
                  ref={ref}
                  active={minuteActive || open}
                  variant={minuteActive ? 'subtle' : 'quiet'}
                  onClick={toggle}
                  title="切换分钟 K 线"
                >
                  <span>{minuteActive ? `${klt}分钟` : '分钟'}</span>
                  <ChevronDown size={11} className="opacity-65" />
                </ToolbarButton>
              )}
            >
              {close => (
                <div className="flex flex-col gap-0.5 text-[12px]">
                  {MINUTE_PERIODS.map(m => {
                    const active = klt === m
                    return (
                      <button
                        key={m}
                        type="button"
                        onClick={() => {
                          setParam({klt: m})
                          close()
                        }}
                        className={cn(
                          'flex items-center justify-between rounded-[6px] px-2 py-1 text-left transition-colors',
                          active ? 'bg-row-on font-medium text-accent' : 'text-fg hover:bg-hover',
                        )}
                      >
                        <span>{m}分钟</span>
                        {active && <Check size={12} />}
                      </button>
                    )
                  })}
                </div>
              )}
            </PopoverPanel>
          </div>
          <div className="inline-flex @min-[400px]:hidden">
            <SelectMenu
              ariaLabel="K 线周期"
              value={klt}
              menuMinWidth={104}
              options={ALL_PERIOD_OPTIONS}
              onChange={next => setParam({klt: next})}
            />
          </div>

          {minuteActive || isSector || isIndex ? (
            <span className="hidden rounded-[5px] bg-tile px-1.5 py-0.5 text-[10.5px] text-faint @min-[290px]:inline-block">
              {isIndex ? '指数点位' : '不复权'}
            </span>
          ) : (
            <div className="hidden @min-[290px]:inline-flex">
              <SelectMenu
                ariaLabel="复权口径"
                variant="quiet"
                value={reqAdjust}
                menuMinWidth={172}
                options={ADJUST_OPTIONS}
                onChange={next => setParam({adjust: next})}
              />
            </div>
          )}
        </div>

        <div className="flex flex-none items-center gap-1">
          {/* TradingView 风格「+ 指标」入口：三分组清晰陈列，不混淆基础与原式 */}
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

          {/* 一键模板快捷菜单 */}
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

          {/* 仅当挂载了原式指标时显示「口径」说明；名词与源码 100% 保持一致 */}
          {showSourceCitation && (
            <div className="hidden @min-[480px]:inline-flex">
              <InlineCitation
                size="xs"
                tone="subtle"
                align="end"
                width={324}
                label="口径"
                heading="4 组原式指标与行情口径"
                badge="原式口径"
                facts={[
                  {label: '顶/底信号', value: '顶·黄K(暖金多头锁存) / 底·蓝K(海蓝空头锁存) 互斥；底确认=蓝转+MA20上↑；弱反抽=20日下反抽'},
                  {label: '横盘突破Z', value: '15日箱幅≤20% + 量比>2 + 五线<1.03；◆共振 / ☆突破 / 冻结上轨（仅个股）'},
                  {label: '完美量能', value: '右轴实量柱（盘中末根叠虚量预估）+ 250日量王，左轴 WMA5 堆量 2.0× 以上上行实线、退坡虚线。'},
                  {label: '捕捞季节', value: 'CYS 使用同复权成交均价。满足日线阈值时四档柱高为 0.5 / 1 / 1.5 / 2。'},
                  ...(d?.source === 'sample-aligned'
                    ? [{label: '样板行情', value: '本地对齐归档。宁德、博纳前复权取东财，茅台、金科取腾讯。原价、量额与换手来自逐日对齐表。'}]
                    : []),
                ]}
              >
                指标读取当前图中的行情序列。日线历史不足、缺字段或周期不适用时在图例提示。
              </InlineCitation>
            </div>
          )}
        </div>
      </PanelToolbar>

      {/* 异常 / 部分缺失状态条（文档流内，不遮挡 K 线） */}
      {!stale && d?.sourceNote && <PanelStatusBar tone="partial">{d.sourceNote}</PanelStatusBar>}
      {!stale && d?.partialNote && (
        <PanelStatusBar tone="partial">{d.partialNote}</PanelStatusBar>
      )}
      {!stale && !d?.partialNote && showSourceCitation && d?.periodGuard.note && (
        <PanelStatusBar tone="info">{d.periodGuard.note}</PanelStatusBar>
      )}

      {/* 图表主舞台 */}
      <FeedGate feed={feed} loading={`正在加载 ${sym.name || sym.code} ${periodName(klt)}…`}>
        {() =>
          bars.length === 0 ? (
            <PanelEmpty>源已正常响应，{sym.name || sym.code} 暂无{periodName(klt)}数据</PanelEmpty>
          ) : (
            <KlineChartCanvas
              symbolName={sym.name || sym.code}
              scopeKey={`${sym.code}:${klt}:${d!.adjust}`}
              klt={klt}
              bars={bars}
              std={d!.std}
              rows={d!.rows}
              periodGuard={d!.periodGuard}
              digits={digits}
              medianTurnover={d!.medianTurnover}
              studies={studies}
              themeKey={themeKey}
              onLoadOlder={feed.loadOlder}
              historyStatus={feed.historyStatus}
              historyAutoRetry={feed.historyAutoRetry}
              onToggleOverlayVisible={(id, vis) => updateStudies(prev => setOverlayVisible(prev, id, vis))}
              onToggleOverlaySeries={(id, key) => updateStudies(prev => toggleOverlaySeries(prev, id, key))}
              onRemoveOverlay={id => updateStudies(prev => removeOverlay(prev, id))}
              onTogglePaneVisible={(id, vis) => updateStudies(prev => setPaneVisible(prev, id, vis))}
              onTogglePaneSeries={(id, key) => updateStudies(prev => togglePaneSeries(prev, id, key))}
              onMovePane={(id, dir) => updateStudies(prev => movePane(prev, id, dir))}
              onRemovePane={id => updateStudies(prev => removePane(prev, id))}
            />
          )
        }
      </FeedGate>

      {/* 统一页脚 */}
      <PanelFoot
        left={
          d ? (
            <span className="inline-flex items-center gap-1.5">
              <span>
                {bars.length} 根 · {periodName(klt)}
                {d.barOrigin === 'resampled' ? '(日线聚合)' : d.barOrigin === 'live-merged' ? '(实时合成)' : ''} · {adjLabel}
              </span>
              <span className="hidden items-center gap-1 text-faint @min-[360px]:inline-flex">
                <Layers size={10} />
                {presetLabel}
              </span>
            </span>
          ) : feed.quality === 'error' ? (
            '未取到'
          ) : (
            periodName(klt)
          )
        }
        right={
          d
            ? footProvenance(klineSourceStatusLabel(d.source, d.cached, d.provisional), feed.asOf, '日期未知')
            : feed.quality === 'error'
              ? '未取到'
              : ''
        }
      />
    </div>
  )
}
