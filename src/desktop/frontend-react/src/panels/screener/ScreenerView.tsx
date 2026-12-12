import {useCallback, useEffect, useMemo, useRef, useState} from 'react'
import type {ColumnVisibilityState} from '@tanstack/react-table'
import {
  BookmarkPlus,
  ChevronDown,
  Columns3,
  Copy,
  Filter,
  FolderPlus,
  PanelLeftClose,
  PanelLeftOpen,
  RefreshCw,
  RotateCcw,
  Save,
  Sparkles,
} from 'lucide-react'
import {app, panelLink, panelSymbol} from '../../core/appState'
import type {PanelInstance} from '../../core/appState'
import {backend} from '../../core/backend'
import {bkDict} from '../../core/boardCatalog'
import {execute} from '../../core/commands'
import {useFeed} from '../../core/feed'
import {usePanelContainerSize} from '../../core/panelBox'
import {superchartTarget} from '../../superchart/target'
import type {
  DynamicBoardEventWire,
  ScreenRuleWire,
  ScreenSpecDraftValidationWire,
  ScreenSpecWire,
  ScreenerGroupAggregateWire,
  ScreenerRowWire,
} from '../../core/screenerWire'
import {useStore} from '../../core/store'
import {showToast} from '../../core/toast'
import {SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {setCursorSync} from '../../core/uiState'
import {PanelStatusBar} from '../../canvas/PanelStates'
import {Popover} from '../../ui/Popover'
import {Segmented} from '../../ui/Segmented'
import {cn} from '../../lib/cn'
import {dirClass, fmtPct, normalizeCode} from '../../lib/format'
import {BulkWatchlistPicker} from '../watchlist/BulkWatchlistPicker'
import {useWatchlist} from '../watchlist/projection'
import {DynamicBoardContextMenu, StockContextMenu} from '../watchlist/StockContextMenu'
import {DynamicBoardSidebar} from './DynamicBoardSidebar'
import {AiDraftPanel} from './filter/AiDraftPanel'
import {BlockLibraryPanel} from './filter/BlockLibraryPanel'
import {ConditionBuilder} from './filter/ConditionBuilder'
import {UnknownItemsPopover} from './filter/UnknownItemsPopover'
import {
  DOMAIN_LABELS,
  SCENARIO_PRESETS,
  SCREENER_TABLE_COLUMNS,
  activeRuleGroupsOf,
  appendDraftGroups,
  appendTopLevelAndRule,
  buildFunnelLookup,
  collectUsedStudyIds,
  dedupeScenarioPresets,
  extractBlockRulePayload,
  formatRelaxedRuleAction,
  formatRuleChip,
  formatYi,
  groupUnionCount,
  isSpecDirty,
  relaxRuleOneStep,
  screenSpecFingerprint,
  screenerStatusNote,
  type TableColumnOption,
} from './model'
import {effectiveRuleTree, toggleRuleEnabledInTree, upsertRuleInTree} from './ruleTree'
import {CustomIndicatorDialog} from '../superchartShowroom/CustomIndicatorDialog'
import {
  backendCustomSpecToEditor,
  editorCustomSpecToBackend,
  persistCustomIndicator,
  removeCustomIndicator,
} from '../superchartShowroom/customIndicatorStore'
import type {CustomIndicatorSpecWire as EditorCustomIndicatorSpec} from '../superchartShowroom/customIndicatorTypes'
import {
  DEFAULT_SCREEN_SPEC,
  clearScreenerStudy,
  deleteDynamicBoardById,
  dynamicBoardsStore,
  ensureScreenerCatalog,
  fetchSolidifySnapshot,
  liveScreenerFeedKey,
  liveScreenerFeedLoader,
  loadAllDynamicBoardEvents,
  loadDynamicBoardDetail,
  openBoardInScreener,
  refreshDynamicBoards,
  resetScreenerQueries,
  runScreenerSpec,
  runScreenerStudy,
  saveDynamicBoardSpec,
  screenerWorkspace,
  sortScreenerLocal,
  triggerDynamicBoardTick,
  validateScreenSpecDraft,
  type SolidifySnapshot,
} from './store'
import {ScreenerDataTable} from './views/ScreenerDataTable'
import {screenerPendingSummary} from './emptyState'
import {ScreenerGroupView} from './views/ScreenerGroupView'
import {ScreenerKlineWallView} from './views/ScreenerKlineWallView'
import {ScreenerStudyView} from './views/ScreenerStudyView'

export interface ScreenerViewProps {
  mode: 'page' | 'panel'
  panel?: PanelInstance
}

type ActiveViewKey = 'table' | 'kline' | 'group' | 'study'

export function ScreenerView({mode, panel}: ScreenerViewProps) {
  const dynState = useStore(dynamicBoardsStore, s => s)
  const ws = useStore(screenerWorkspace, s => s)
  const watchFeed = useWatchlist()
  const [bkOptions, setBkOptions] = useState<{code: string; name: string}[]>([])
  const link = panel ? panelLink(panel) : '1'
  const selCode = useStore(app, s => (panel ? panelSymbol(s.panels[panel.id] ?? panel, s)?.code : s.selection?.code) ?? '')

  const [showSide, setShowSide] = useState(mode === 'page')
  const [quickPickOpen, setQuickPickOpen] = useState(mode === 'page')
  const {w: panelBoxWidth} = usePanelContainerSize()
  const [fallbackWidth, setFallbackWidth] = useState(0)
  const rootWidth = panelBoxWidth > 0 ? panelBoxWidth : fallbackWidth
  const [strategyPopoverOpen, setStrategyPopoverOpen] = useState(false)
  const [activeView, setActiveView] = useState<ActiveViewKey>('table')
  const [targetGroupId, setTargetGroupId] = useState<string | null>(null)
  const [sortExprOpen, setSortExprOpen] = useState(false)
  const [sortExprText, setSortExprText] = useState('')
  const [editingRuleId, setEditingRuleId] = useState<string | null>(null)
  const [customDialog, setCustomDialog] = useState<{open: boolean; initial: EditorCustomIndicatorSpec | null}>({open: false, initial: null})
  // 条件区下方的工作面板：积木库与 AI 草案二选一，都在页面内展开、不遮挡结果
  const [workbench, setWorkbench] = useState<{mode: 'none' | 'library' | 'ai'; query: string}>({mode: 'none', query: ''})
  const libraryOpen = workbench.mode === 'library'
  const [studyValidation, setStudyValidation] = useState<ScreenSpecDraftValidationWire | null>(null)

  const [selectedCodes, setSelectedCodes] = useState<Set<string>>(() => new Set())
  const [markedCodes, setMarkedCodes] = useState<Set<string>>(() => new Set())
  const [pickerMode, setPickerMode] = useState<'selected' | 'solidify' | 'single' | null>(null)
  const [solidifySnap, setSolidifySnap] = useState<SolidifySnapshot | null>(null)
  const [singlePickStock, setSinglePickStock] = useState<ScreenerRowWire | null>(null)
  const [rowMenu, setRowMenu] = useState<{x: number; y: number; row: ScreenerRowWire} | null>(null)
  const [boardMenu, setBoardMenu] = useState<{x: number; y: number; board: ScreenSpecWire} | null>(null)
  const [eventMenu, setEventMenu] = useState<{x: number; y: number; ev: DynamicBoardEventWire} | null>(null)
  const [saving, setSaving] = useState(false)
  const [colPickerOpen, setColPickerOpen] = useState(false)
  const [columnVisibility, setColumnVisibility] = useState<ColumnVisibilityState>(() => {
    const init: ColumnVisibilityState = {}
    for (const c of SCREENER_TABLE_COLUMNS) {
      init[c.id] = Boolean(c.defaultVisible)
    }
    return init
  })
  const colsByDomain = useMemo(() => {
    const m = new Map<string, TableColumnOption[]>()
    for (const c of SCREENER_TABLE_COLUMNS) {
      const arr = m.get(c.domain) ?? []
      arr.push(c)
      m.set(c.domain, arr)
    }
    return [...m.entries()]
  }, [])
  const rootRef = useRef<HTMLDivElement>(null)

  const spec: ScreenSpecWire = ws.draft ?? DEFAULT_SCREEN_SPEC
  const result = ws.result
  const pendingSummary = screenerPendingSummary(ws.running, Boolean(result))
  const rows = result?.rows ?? []
  // 结果是否对应当前草案：只比较条件指纹，不新增 store 字段
  const resultStale = Boolean(result && screenSpecFingerprint(spec) !== screenSpecFingerprint(result.spec))
  const savedSpec = spec.id ? dynState.specs.find(b => b.id === spec.id) : undefined
  const dirty = isSpecDirty(spec, savedSpec)
  const templates = useMemo(() => dedupeScenarioPresets(SCENARIO_PRESETS, dynState.specs), [dynState.specs])
  // 盘中草案只靠后端重跑：后端提交新的全市场行情（quotes.market）时 datasetSync 唤醒这条 feed，
  // 由后端按同一份行情重算命中、摘要与时点，前端不叠加报价、不重算汇总。
  const liveFeedKey = result && !resultStale ? liveScreenerFeedKey(result.spec) : null
  const loadLiveDraft = useMemo(
    () => (liveFeedKey ? liveScreenerFeedLoader(liveFeedKey) : async () => ({data: true})),
    [liveFeedKey],
  )
  useFeed(liveFeedKey, loadLiveDraft, () => pollMs(30000, 300000), SNAPSHOT_TIMEOUT_MS)


  useEffect(() => {
    let alive = true
    bkDict()
      .then(dict => {
        if (!alive) return
        const entries = Object.entries(dict ?? {})
          .filter(([name, code]) => Boolean(name && code))
          .map(([name, code]) => ({code, name}))
          .sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'))
        setBkOptions(entries)
      })
      .catch(() => {})
    return () => { alive = false }
  }, [])

  useEffect(() => {
    void ensureScreenerCatalog()
    if (!dynState.specs.length && !dynState.loading) {
      void refreshDynamicBoards(true)
    }
    void loadAllDynamicBoardEvents()
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (panelBoxWidth > 0) return
    const sync = () => {
      const w = Math.round(rootRef.current?.clientWidth ?? 0)
      if (w > 0) setFallbackWidth(w)
    }
    sync()
    window.addEventListener('resize', sync)
    return () => window.removeEventListener('resize', sync)
  }, [panelBoxWidth])

  useEffect(() => {
    if (!ws.draft) {
      const first = dynState.specs[0] ?? DEFAULT_SCREEN_SPEC
      openBoardInScreener(first)
    }
  }, [dynState.specs, ws.draft])

  useEffect(() => {
    setSelectedCodes(prev => {
      if (prev.size === 0) return prev
      const valid = new Set(rows.map(r => r.code))
      const next = new Set<string>()
      for (const c of prev) if (valid.has(c)) next.add(c)
      return next.size === prev.size ? prev : next
    })
  }, [rows])

  // 切到历史研究视图时预检当前规范是否兼容历史回放
  useEffect(() => {
    if (activeView !== 'study') return
    let alive = true
    validateScreenSpecDraft(spec)
      .then(v => { if (alive) setStudyValidation(v) })
      .catch(() => {})
    return () => { alive = false }
  }, [activeView, spec])

  useEffect(() => {
    const el = rootRef.current
    if (!el) return
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null
      if (target?.closest('input, textarea, select')) return
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a' && !e.shiftKey) {
        if (!rows.length) return
        e.preventDefault()
        setSelectedCodes(new Set(rows.map(r => r.code)))
        showToast(`已选中全部 ${rows.length} 只命中标的，按 Ctrl+Shift+W 批量加自选`)
      } else if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === 'w') {
        if (!rows.length) return
        e.preventDefault()
        setPickerMode('selected')
      }
    }
    el.addEventListener('keydown', onKey)
    return () => el.removeEventListener('keydown', onKey)
  }, [rows])

  const watchGroups = useMemo(
    () => [...(watchFeed.data?.groups ?? [])].sort((a, b) => (a.sort ?? a.ID) - (b.sort ?? b.ID)),
    [watchFeed.data],
  )
  const followedSet = useMemo(
    () => new Set((watchFeed.data?.rows ?? []).map(r => normalizeCode(r.code).toLowerCase())),
    [watchFeed.data],
  )
  const summaryMap = useMemo(
    () => new Map(dynState.summaries.map(s => [s.id, s])),
    [dynState.summaries],
  )

  const commitSpec = useCallback((next: ScreenSpecWire, immediate = true) => {
    const prev = screenerWorkspace.get().draft
    if (
      prev?.scope !== next.scope ||
      prev?.rules !== next.rules ||
      prev?.ruleGroups !== next.ruleGroups ||
      prev?.where !== next.where ||
      prev?.exclude !== next.exclude ||
      prev?.excludeSt !== next.excludeSt
    ) {
      clearScreenerStudy()
    }
    screenerWorkspace.set(s => ({...s, draft: next}))
    if (immediate) void runScreenerSpec(next)
  }, [])

  const usedStudies = useMemo(
    () => collectUsedStudyIds(spec, dynState.catalog),
    [spec, dynState.catalog],
  )

  const targetGroupLabel = useMemo(() => {
    const root = effectiveRuleTree(spec)
    if (!targetGroupId || targetGroupId === root.id) return null
    const findName = (node: typeof root): string | null => {
      if (node.id === targetGroupId) return node.name || (node.kind === 'any' ? '任一满足组' : '括号条件组')
      for (const c of node.children ?? []) {
        const hit = findName(c)
        if (hit) return hit
      }
      return null
    }
    return findName(root)
  }, [spec, targetGroupId])

  const bottleneckRecovery = useMemo(() => {
    if (!result || rows.length > 0) return null
    const funnelMap = buildFunnelLookup(result.ruleFunnel)
    const fieldMap = new Map((dynState.catalog?.fields ?? []).map(f => [f.id, f]))
    const blockMap = new Map((dynState.catalog?.blocks ?? []).map(b => [b.id, b]))
    const leaves: {nodeId: string; rule: ScreenRuleWire}[] = []
    const collectLeaves = (node: ReturnType<typeof effectiveRuleTree>) => {
      if (!node.enabled) return
      if (node.kind === 'rule') {
        if (node.rule && node.rule.enabled) leaves.push({nodeId: node.id, rule: node.rule})
        return
      }
      for (const c of node.children ?? []) collectLeaves(c)
    }
    collectLeaves(effectiveRuleTree(spec))
    for (const {nodeId, rule} of leaves) {
      const stat = funnelMap.get(nodeId) ?? funnelMap.get(rule.id)
      const parentUnion = stat?.parentId ? groupUnionCount(result.ruleFunnel, stat.parentId) : undefined
      const isHitZero = stat?.groupLogic === 'or' ? (parentUnion ?? stat.afterCount) === 0 : stat?.afterCount === 0
      if (stat && isHitZero && stat.beforeCount > 0) {
        const fDef = fieldMap.get(rule.field)
        const bDef = rule.field === 'block' ? blockMap.get(extractBlockRulePayload(rule).blockId) : undefined
        const relaxed = relaxRuleOneStep(rule, fDef)
        return {
          label: formatRuleChip(rule, fDef, bDef),
          relaxLabel: relaxed ? formatRelaxedRuleAction(relaxed, fDef) : undefined,
          onDisable: () => commitSpec(toggleRuleEnabledInTree(spec, rule.id)),
          onRelax: relaxed ? () => commitSpec(upsertRuleInTree(spec, relaxed)) : undefined,
        }
      }
    }
    return null
  }, [result, rows.length, dynState.catalog, spec, commitSpec])

  const jumpToStockBar = useCallback(
    (rawCode: string, name: string, focusDay?: string | null) => {
      const code = normalizeCode(rawCode)
      const validDay = focusDay && /^\d{4}-\d{2}-\d{2}$/.test(focusDay) ? focusDay : undefined
      if (mode === 'panel' && link !== 'none') {
        void execute('link.setSymbol', {link, panelId: panel?.id, code, name})
      } else {
        void execute('link.setSymbol', {link: '1', code, name})
      }
      if (validDay) {
        setCursorSync({day: validDay})
      }
      if (usedStudies.length > 0 || validDay) {
        superchartTarget.set({
          code,
          name,
          ...(usedStudies.length > 0 ? {studies: usedStudies} : {}),
          ...(validDay ? {triggerDate: validDay} : {}),
        })
      }
    },
    [mode, link, panel?.id, usedStudies],
  )

  const pickStock = useCallback(
    (r: ScreenerRowWire, focusDay?: string | null) => {
      const day = focusDay ?? r.hit_evidence?.[0]?.triggerDate ?? null
      jumpToStockBar(r.code, r.name, day)
    },
    [jumpToStockBar],
  )

  async function handleSaveBoard(asNew = false) {
    const name = spec.name.trim()
    if (!name) { showToast('请先填写动态板块名称', {tone: 'error'}); return }
    setSaving(true)
    try {
      const saved = await saveDynamicBoardSpec({
        ...spec,
        id: asNew ? '' : spec.id,
        builtIn: asNew ? false : spec.builtIn,
      })
      screenerWorkspace.set(s => ({
        ...s,
        activeBoardId: saved.id,
        draft: saved,
        boardState: null,
        boardEvents: [],
      }))
      void loadDynamicBoardDetail(saved.id)
      showToast(`已保存动态板块「${saved.name}」（自选栏与板块页同步可见）`)
    } catch (err) {
      showToast(String(err), {tone: 'error'})
    } finally {
      setSaving(false)
    }
  }

  async function handleDeleteBoard(id: string, name: string) {
    try {
      await deleteDynamicBoardById(id)
      showToast(`已删除动态板块「${name}」`)
      if (spec.id === id) {
        openBoardInScreener(dynamicBoardsStore.get().specs[0] ?? DEFAULT_SCREEN_SPEC)
      }
    } catch (err) {
      showToast(String(err), {tone: 'error'})
    }
  }

  function handleDrillDownGroup(group: ScreenerGroupAggregateWire, groupBy: string) {
    // 严格保留原始 scope，以顶层 AND 谓词窄化命中集（绝不扩大母集或误挂入 OR 分支）
    if (groupBy === 'board' && ['主板', '创业板', '科创板', '北交所'].includes(group.key)) {
      commitSpec(
        appendTopLevelAndRule(spec, {
          id: 'r_drill_board',
          field: 'board',
          op: '==',
          value: group.key,
          enabled: true,
        }),
      )
      setActiveView('table')
      showToast(`已叠加限定板块「${group.label}」`)
      return
    }
    if (groupBy === 'industry' && group.key && group.key !== '其他行业') {
      commitSpec(
        appendTopLevelAndRule(spec, {
          id: 'r_drill_ind',
          field: 'industry',
          op: '==',
          value: group.key,
          enabled: true,
        }),
      )
      setActiveView('table')
      showToast(`已叠加限定行业「${group.label}」`)
      return
    }
    if (groupBy === 'board_type' && group.key && group.key !== '非涨停') {
      commitSpec(
        appendTopLevelAndRule(spec, {
          id: 'r_drill_btype',
          field: 'board_type',
          op: '==',
          value: group.key,
          enabled: true,
        }),
      )
      setActiveView('table')
      showToast(`已叠加限定板型「${group.label}」`)
      return
    }
    if (groupBy === 'board_count') {
      const m = /^(\d+)(?:板)?$/.exec(group.key)
      if (m && Number(m[1]) >= 1) {
        commitSpec(
          appendTopLevelAndRule(spec, {
            id: 'r_drill_bcount',
            field: 'board_count',
            op: '==',
            value: Number(m[1]),
            enabled: true,
          }),
        )
        setActiveView('table')
        showToast(`已叠加限定连板「${group.label}」`)
        return
      }
    }
  }

  function handleOpenGroupSamples(group: ScreenerGroupAggregateWire) {
    if (!group.sampleCodes?.length) return
    commitSpec({...spec, scope: {kind: 'codes', codes: group.sampleCodes}})
    setActiveView('table')
    showToast(`已载入分组「${group.label}」前 ${group.sampleCodes.length} 只代表样本（共 ${group.count} 只）`)
  }

  function exportScreenerRows(targetRows: ScreenerRowWire[], label: string) {
    if (!navigator.clipboard) { showToast('复制失败', {tone: 'error'}); return }
    const header = ['代码', '名称', '现价', '涨跌幅(%)', '换手率(%)', '成交额', '流通市值', '量比', '板块', '行业', '命中依据'].join('\t')
    const lines = targetRows.map(r => [
      normalizeCode(r.code),
      r.name,
      r.price != null ? r.price.toFixed(2) : '',
      r.change_pct != null ? r.change_pct.toFixed(2) : '',
      r.turnover != null ? r.turnover.toFixed(2) : '',
      formatYi(r.amount),
      formatYi(r.float_mv),
      r.volume_ratio != null ? r.volume_ratio.toFixed(2) : '',
      r.board || '',
      r.industry || '',
      (r.hit_reasons ?? []).join(' / ') || r.reason || '',
    ].join('\t'))
    void navigator.clipboard
      .writeText([header, ...lines].join('\n'))
      .then(() => showToast(`已导出${label}（${targetRows.length} 行）`))
      .catch(() => showToast('复制失败', {tone: 'error'}))
  }

  const pickerItems = useMemo(() => {
    if (pickerMode === 'solidify' && solidifySnap) {
      return solidifySnap.items
    }
    if (pickerMode === 'single' && singlePickStock) {
      return [{code: normalizeCode(singlePickStock.code), name: singlePickStock.name, price: singlePickStock.price ?? undefined}]
    }
    const src = pickerMode === 'solidify'
      ? rows
      : rows.filter(r => selectedCodes.has(r.code))
    return src.map(r => ({code: normalizeCode(r.code), name: r.name, price: r.price ?? undefined}))
  }, [pickerMode, solidifySnap, singlePickStock, rows, selectedCodes])

  const statusNote = screenerStatusNote(result, ws.error)
  const narrowRoot = rootWidth > 0 && rootWidth < 640
  const sideVisible = showSide && !narrowRoot

  function applyTemplatePreset(p: (typeof templates)[number]) {
    setStrategyPopoverOpen(false)
    screenerWorkspace.set(st => ({...st, activeBoardId: null, boardState: null, boardEvents: []}))
    setTargetGroupId(null)
    setEditingRuleId(null)
    commitSpec(p.build())
  }

  return (
    <div ref={rootRef} tabIndex={-1} className="flex h-full min-h-0 w-full overflow-hidden bg-bg text-fg outline-none">
      {sideVisible && (
        <DynamicBoardSidebar
          specs={dynState.specs}
          templates={templates}
          summaryMap={summaryMap}
          activeBoardId={ws.activeBoardId}
          boardState={ws.boardState}
          boardEvents={ws.boardEvents}
          allBoardEvents={ws.allBoardEvents}
          ticking={ws.ticking}
          onSelectBoard={b => openBoardInScreener(b)}
          onSelectTemplate={applyTemplatePreset}
          onNewBoard={() => openBoardInScreener(null)}
          onDeleteBoard={(id, name) => void handleDeleteBoard(id, name)}
          onContextMenuBoard={(e, b) => {
            e.preventDefault()
            e.stopPropagation()
            setBoardMenu({x: e.clientX, y: e.clientY, board: b})
          }}
          onRunTick={() => void triggerDynamicBoardTick()}
          onPickEvent={ev => {
            const inResults = rows.some(r => normalizeCode(r.code) === normalizeCode(ev.code))
            // 出池事件定位到事件日，不伪装成仍在当前池中；入池事件定位当日并在结果中滚到该行
            jumpToStockBar(ev.code, ev.name, ev.tradeDate || null)
            if (inResults) {
              requestAnimationFrame(() => {
                const tr = rootRef.current?.querySelector<HTMLElement>(`tr[data-superchart-code="${CSS.escape(ev.code)}"]`)
                tr?.scrollIntoView({block: 'nearest'})
              })
            } else if (ev.kind !== 'enter') {
              showToast(`「${ev.name}」已于 ${ev.tradeDate || ev.at.slice(0, 10)} 出池，不在当前结果中`)
            }
          }}
          onContextMenuEvent={(e, ev) => {
            e.preventDefault()
            e.stopPropagation()
            setEventMenu({x: e.clientX, y: e.clientY, ev})
          }}
        />
      )}

      <div className="@container flex min-w-0 flex-1 flex-col">
        {/* 顶部标题与动态板块操作行 */}
        <div className="flex items-center justify-between gap-2 border-b border-line bg-panel px-3 py-1.5">
          <div className="flex min-w-0 flex-1 items-center gap-2">
            {narrowRoot ? (
              <Popover
                open={strategyPopoverOpen}
                onOpenChange={setStrategyPopoverOpen}
                className="w-[260px] p-1.5"
                trigger={
                  <button type="button" className="btn inline-flex h-7 shrink-0 items-center gap-1 whitespace-nowrap px-2 text-[11.5px]">
                    <span>策略</span>
                    <ChevronDown className="size-3 text-faint" />
                  </button>
                }
              >
                <div className="flex max-h-[340px] flex-col gap-1 overflow-y-auto">
                  <div className="px-2 py-1 text-[11px] font-medium text-faint">动态板块</div>
                  {dynState.specs.map(b => (
                    <button
                      key={b.id}
                      type="button"
                      onClick={() => {
                        setStrategyPopoverOpen(false)
                        openBoardInScreener(b)
                      }}
                      className={cn(
                        'flex items-center justify-between rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover',
                        ws.activeBoardId === b.id && 'bg-row-on font-medium text-fg',
                      )}
                    >
                      <span className="truncate">{b.name}</span>
                      <span className="num text-[11px] text-muted">{summaryMap.get(b.id)?.matchedCount ?? '—'}</span>
                    </button>
                  ))}
                  {templates.length > 0 && (
                    <>
                      <div className="mt-1 border-t border-inner px-2 pt-1.5 pb-1 text-[11px] font-medium text-faint">场景模板</div>
                      {templates.map(p => (
                        <button
                          key={p.id}
                          type="button"
                          onClick={() => applyTemplatePreset(p)}
                          className="flex flex-col items-start rounded-ctl px-2 py-1.5 text-left hover:bg-hover"
                        >
                          <span className="text-[12px] font-medium text-fg">{p.label}</span>
                          <span className="text-[11px] text-muted">{p.desc}</span>
                        </button>
                      ))}
                    </>
                  )}
                </div>
              </Popover>
            ) : (
              <button
                type="button"
                onClick={() => setShowSide(v => !v)}
                aria-label={showSide ? '隐藏策略侧栏' : '展开策略侧栏'}
                className="ib size-7 shrink-0 rounded-ctl text-muted hover:bg-hover hover:text-fg"
              >
                {showSide ? <PanelLeftClose className="size-4" /> : <PanelLeftOpen className="size-4" />}
              </button>
            )}
            <input
              type="text"
              value={spec.name}
              onChange={e => commitSpec({...spec, name: e.target.value}, false)}
              placeholder="动态板块 / 选股名称"
              aria-label="选股名称"
              className="field h-7 min-w-0 flex-1 max-w-[210px] px-2 text-[12.5px] font-semibold"
            />
            {spec.builtIn && <span className="shrink-0 rounded-ctl bg-tile px-1.5 py-0.5 text-[11px] text-muted @max-[540px]:hidden">内置</span>}
            {dirty && <span className="shrink-0 text-[11.5px] text-muted @max-[440px]:hidden">未保存</span>}
            {ws.running && <span className="shrink-0 text-[11px] text-muted">筛选中…</span>}
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              onClick={() => setWorkbench(w => ({mode: w.mode === 'ai' ? 'none' : 'ai', query: ''}))}
              aria-pressed={workbench.mode === 'ai'}
              title="AI 自然语言或 JSON 选股草案"
              className={cn(
                'btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px]',
                workbench.mode === 'ai' && 'border-sel-line bg-row-on text-fg',
              )}
            >
              <Sparkles className="size-3.5 shrink-0 text-muted" />
              <span className="@max-[520px]:hidden">AI 草案</span>
            </button>
            <button
              type="button"
              disabled={ws.running}
              title="强制刷新筛选结果"
              aria-label="刷新"
              onClick={() => void runScreenerSpec(spec, true)}
              className="ib size-7 rounded-ctl text-muted hover:bg-hover hover:text-fg"
            >
              <RefreshCw className={cn('size-3.5 shrink-0', ws.running && 'animate-spin')} />
            </button>
            {spec.builtIn && dirty && savedSpec && (
              <button
                type="button"
                onClick={() => openBoardInScreener(savedSpec)}
                title="放弃修改并恢复内置策略默认条件"
                className="btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2 text-[11.5px] @max-[620px]:hidden"
              >
                <RotateCcw className="size-3.5 shrink-0" />
                <span>恢复默认</span>
              </button>
            )}
            {spec.builtIn ? (
              <button
                type="button"
                disabled={saving}
                onClick={() => void handleSaveBoard(true)}
                title="内置动态板块不可原地覆盖，点此另存为我的策略"
                className={cn('btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px]', dirty && workbench.mode === 'none' && 'btn-pri')}
              >
                <FolderPlus className="size-3.5 shrink-0" />
                <span className="@max-[520px]:hidden">另存为我的策略</span>
              </button>
            ) : (
              <>
                <button
                  type="button"
                  disabled={saving}
                  onClick={() => void handleSaveBoard(false)}
                  title={spec.id ? '保存动态板块' : '存为动态板块'}
                  className={cn('btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px]', dirty && workbench.mode === 'none' && 'btn-pri')}
                >
                  <Save className="size-3.5 shrink-0" />
                  <span className="@max-[520px]:hidden">{spec.id ? '保存板块' : '存为动态板块'}</span>
                </button>
                {spec.id && (
                  <button
                    type="button"
                    disabled={saving}
                    onClick={() => void handleSaveBoard(true)}
                    title="另存为新的动态板块"
                    className="btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2 text-[11.5px] @max-[720px]:hidden"
                  >
                    <FolderPlus className="size-3.5 shrink-0" />
                    <span>另存</span>
                  </button>
                )}
              </>
            )}
          </div>
        </div>

        {/* 当前草案：范围排雷 · 中文逻辑式 · AND / OR 条件组 · 原位改参 */}
        <ConditionBuilder
          spec={spec}
          catalog={dynState.catalog}
          result={result}
          stale={resultStale}
          watchGroups={watchGroups}
          bkOptions={bkOptions}
          libraryOpen={libraryOpen}
          onToggleLibrary={() => setWorkbench(w => ({mode: w.mode === 'library' ? 'none' : 'library', query: ''}))}
          quickPickOpen={quickPickOpen && !narrowRoot}
          onToggleQuickPick={() => setQuickPickOpen(v => !v)}
          onOpenLibraryForGroup={gid => {
            setTargetGroupId(gid)
            setEditingRuleId(null)
            setWorkbench({mode: 'library', query: ''})
          }}
          editingRuleId={editingRuleId}
          onEditingRuleChange={setEditingRuleId}
          targetGroupId={targetGroupId}
          onTargetGroupChange={setTargetGroupId}
          onChangeSpec={next => commitSpec(next)}
          onOpenStock={(code, name) => void execute('stock.openContext', {code: normalizeCode(code), name})}
          squeezed={workbench.mode !== 'none'}
        />

        {/* 页面内非模态条件积木库：展开时不遮挡结果，连续添加不关闭 */}
        {workbench.mode !== 'none' && (
          <div className="flex min-h-[170px] shrink basis-[360px] flex-col border-b border-line bg-bg p-2 @max-[620px]:min-h-[280px] @max-[620px]:basis-[380px]">
            {workbench.mode === 'ai' ? (
              <AiDraftPanel
                initialQuery={workbench.query}
                baseSpec={spec}
                catalog={dynState.catalog}
                onSwitchToLibrary={() => setWorkbench({mode: 'library', query: ''})}
                onClose={() => setWorkbench({mode: 'none', query: ''})}
                onReplace={draftSpec => {
                  screenerWorkspace.set(st => ({...st, activeBoardId: null, boardState: null, boardEvents: []}))
                  setTargetGroupId(null)
                  setEditingRuleId(null)
                  commitSpec(draftSpec)
                  setWorkbench({mode: 'none', query: ''})
                  showToast(`已载入草案「${draftSpec.name}」（未覆盖已存动态板块）`)
                }}
                onAppend={draftSpec => {
                  const next = appendDraftGroups(spec, draftSpec)
                  commitSpec(next)
                  setTargetGroupId(activeRuleGroupsOf(next).at(-1)?.id ?? null)
                  setWorkbench({mode: 'none', query: ''})
                  showToast('已把草案条件追加为新的条件组')
                }}
              />
            ) : (
            <BlockLibraryPanel
              spec={spec}
              catalog={dynState.catalog}
              boardSpecs={dynState.specs}
              targetGroupLabel={targetGroupLabel}
              onSwitchToAi={() => setWorkbench({mode: 'ai', query: ''})}
              onAddRule={(rule, entry) => {
                commitSpec(upsertRuleInTree(spec, rule, targetGroupId ?? undefined))
                if (entry.kind === 'expr') setEditingRuleId(rule.id)
              }}
              onClose={() => setWorkbench({mode: 'none', query: ''})}
              onNewCustom={() => setCustomDialog({open: true, initial: null})}
              onEditCustom={c => setCustomDialog({open: true, initial: backendCustomSpecToEditor(c)})}
              onDeleteCustom={async id => {
                try {
                  await removeCustomIndicator(id)
                  resetScreenerQueries()
                  await ensureScreenerCatalog(true)
                  showToast(`已删除自定义指标「${id}」`)
                } catch (err) {
                  showToast(String(err instanceof Error ? err.message : err), {tone: 'error'})
                  throw err
                }
              }}
            />
            )}
          </div>
        )}

        {/* 结果区：占满剩余高度，保底 260px（单行定高摘要 + 视图切换 + 工具，消除勾选跳动与重复按钮） */}
        <div className="flex min-h-[220px] flex-1 flex-col bg-panel @max-[620px]:min-h-[140px]">
          {/* 数据状态：统一用 PanelStatusBar（只读结构化字段，不对文案做正则） */}
          {statusNote && (
            <PanelStatusBar
              tone={statusNote.tone}
              asOf={statusNote.asOf}
              className="mx-3"
              action={statusNote.tone === 'partial' && (result?.unknownCount ?? 0) > 0 ? (
                <UnknownItemsPopover
                  compact
                  align="end"
                  count={result?.unknownCount ?? 0}
                  items={result?.unknownItems}
                  label={`查看未知明细 (${result?.unknownCount})`}
                  heading="本轮未知/缺数标的明细"
                  onOpenStock={(code, name) => void execute('stock.openContext', {code: normalizeCode(code), name})}
                />
              ) : undefined}
            >
              {statusNote.text}
            </PanelStatusBar>
          )}

          {/* 单行定高结果头：左槽（摘要 / 已选加自选）原位切换零位移，右槽（排序 / 四视图 / 列配置 / 设为范围 / 固化 / 复制）位置恒定 */}
          <div className="flex min-h-[42px] items-center justify-between gap-2 border-b border-line bg-panel px-3 py-1.5 text-[11.5px] @max-[640px]:flex-wrap">
            <div className="flex h-7 min-w-0 flex-1 items-center gap-2 overflow-hidden">
              {selectedCodes.size > 0 ? (
                <>
                  <strong className="num shrink-0 text-[12.5px] font-semibold text-fg">已选 {selectedCodes.size}</strong>
                  {resultStale && <span className="shrink-0 text-[11px] text-warn">条件已改，更新中…</span>}
                  <button
                    type="button"
                    disabled={resultStale}
                    title={resultStale ? '结果尚未对应当前条件' : '将已选标的批量加入自选分组'}
                    onClick={() => setPickerMode('selected')}
                    className="btn h-6 shrink-0 px-2 text-[11px] disabled:opacity-45"
                  >
                    加自选
                  </button>
                  <button
                    type="button"
                    onClick={() => setSelectedCodes(new Set())}
                    className="shrink-0 rounded-ctl px-1.5 py-0.5 text-[11px] text-muted hover:bg-hover hover:text-fg"
                  >
                    取消
                  </button>
                </>
              ) : pendingSummary ? (
                <span className="truncate text-[12px] text-muted">{pendingSummary}</span>
              ) : resultStale ? (
                <span className="truncate text-[12px] text-muted">条件已改，更新中…</span>
              ) : (
                <>
                  <span
                    className="num shrink-0 whitespace-nowrap"
                    title={`命中 ${result?.matchedCount ?? 0} / 范围 ${result?.scopeCount ?? 0} / 全市场 ${result?.universeCount ?? 0}`}
                  >
                    <strong className="text-[13.5px] font-semibold text-fg">{result?.matchedCount ?? 0}</strong>
                    <span className="ml-0.5 text-muted">命中</span>
                    <span className="text-faint"> / {result?.scopeCount ?? 0}</span>
                  </span>
                  {result?.summary && (
                    <span className="num flex min-w-0 items-center gap-2 truncate text-muted">
                      <span className={cn('shrink-0', dirClass(result.summary.avgChangePct ?? null))}>
                        均 {fmtPct(result.summary.avgChangePct ?? null)}
                      </span>
                      <span className="shrink-0">
                        <span className="text-up">涨 {result.summary.upCount}</span>
                        <span className="mx-0.5 text-faint">/</span>
                        <span className="text-down">跌 {result.summary.downCount}</span>
                      </span>
                      <span className="shrink-0 @max-[920px]:hidden">涨停 {result.summary.limitUpCount}</span>
                      <span className="shrink-0 @max-[1100px]:hidden">额 {formatYi(result.summary.totalAmount)}</span>
                    </span>
                  )}
                  {result?.asOf && (
                    <span className="num shrink-0 text-[11px] text-faint @max-[860px]:hidden" title={`选股快照：${result.asOf}`}>
                      {result.asOf}
                    </span>
                  )}
                  {(result?.unknownCount ?? 0) > 0 && (
                    <UnknownItemsPopover
                      count={result?.unknownCount ?? 0}
                      items={result?.unknownItems}
                      label={`未知 ${result?.unknownCount}`}
                      heading="本轮未知/缺数标的明细"
                      className="shrink-0 @max-[760px]:hidden"
                      onOpenStock={(code, name) => void execute('stock.openContext', {code: normalizeCode(code), name})}
                    />
                  )}
                </>
              )}
            </div>

            <div className="flex shrink-0 items-center gap-1.5">
              <Popover
                open={sortExprOpen}
                onOpenChange={open => {
                  setSortExprOpen(open)
                  if (open) setSortExprText(spec.sortExpr ?? '')
                }}
                className="w-[320px]"
                trigger={
                  <button type="button" title="按白名单公式打分排序，留空则按表头列排序" className={cn('whitespace-nowrap rounded-ctl px-1.5 py-0.5 text-[11px] hover:bg-hover @max-[720px]:hidden', spec.sortExpr ? 'font-medium text-fg' : 'text-muted')}>
                    {spec.sortExpr ? '公式排序' : '打分排序'}
                  </button>
                }
              >
                <form
                  className="flex flex-col gap-2 text-[12px]"
                  onSubmit={e => {
                    e.preventDefault()
                    commitSpec({...spec, sortExpr: sortExprText.trim() || undefined})
                    setSortExprOpen(false)
                  }}
                >
                  <span className="font-medium text-fg">自定义打分排序（sortExpr）</span>
                  <input
                    autoFocus
                    value={sortExprText}
                    onChange={e => setSortExprText(e.target.value)}
                    placeholder="如 change_pct * 0.6 + turnover * 0.4"
                    aria-label="打分排序公式"
                    className="field h-7 px-2 font-mono text-[11.5px]"
                  />
                  <span className="text-[11px] text-muted">优先于表头列排序；留空保存即恢复按列排序</span>
                  <span className="flex justify-end gap-1.5">
                    <button type="button" onClick={() => setSortExprOpen(false)} className="btn h-7 px-2.5 text-[11.5px]">取消</button>
                    <button type="submit" className="btn btn-pri h-7 px-3 text-[11.5px]">应用</button>
                  </span>
                </form>
              </Popover>

              <Segmented<ActiveViewKey>
                ariaLabel="选股结果视图"
                size="sm"
                value={activeView}
                onChange={setActiveView}
                options={[
                  {value: 'table', label: '表格结果', count: result?.matchedCount},
                  {value: 'kline', label: 'K线网格墙'},
                  {value: 'group', label: '板块聚合', count: result?.groups?.length},
                  {value: 'study', label: '历史研究'},
                ]}
              />

              <div className="flex items-center gap-0.5 border-l border-inner pl-1.5">
                {activeView === 'table' && (
                  <Popover
                    open={colPickerOpen}
                    onOpenChange={setColPickerOpen}
                    className="w-[340px]"
                    trigger={
                      <button type="button" aria-label="列配置" title="6 大域动态列显隐" className="ib size-7 rounded-ctl text-muted hover:bg-hover hover:text-fg">
                        <Columns3 className="size-3.5" />
                      </button>
                    }
                  >
                    <div className="flex max-h-[340px] flex-col gap-2.5 overflow-y-auto text-[11.5px]">
                      <div className="flex items-center justify-between">
                        <span className="font-semibold text-fg">6 大域动态列显隐</span>
                        <button
                          type="button"
                          onClick={() => {
                            const reset: ColumnVisibilityState = {}
                            for (const c of SCREENER_TABLE_COLUMNS) reset[c.id] = Boolean(c.defaultVisible)
                            setColumnVisibility(reset)
                          }}
                          className="text-[11px] text-accent hover:underline"
                        >
                          恢复默认
                        </button>
                      </div>
                      {colsByDomain.map(([domain, list]) => (
                        <div key={domain} className="flex flex-col gap-1">
                          <div className="text-[11px] font-medium text-faint">{DOMAIN_LABELS[domain] ?? domain}</div>
                          <div className="flex flex-wrap gap-1">
                            {list.map(c => {
                              const active = columnVisibility[c.id] !== false
                              return (
                                <button
                                  key={c.id}
                                  type="button"
                                  onClick={() =>
                                    setColumnVisibility(prev => ({...prev, [c.id]: !active}))
                                  }
                                  className={cn(
                                    'rounded-ctl border px-2 py-0.5 text-[11px] transition-colors',
                                    active
                                      ? 'border-sel-line bg-row-on font-medium text-fg'
                                      : 'border-line bg-panel text-muted hover:bg-hover',
                                  )}
                                >
                                  {c.label}
                                </button>
                              )
                            })}
                          </div>
                        </div>
                      ))}
                    </div>
                  </Popover>
                )}

                <button
                  type="button"
                  disabled={rows.length === 0 || resultStale}
                  onClick={() => {
                    const target = selectedCodes.size > 0 ? [...selectedCodes] : rows.map(r => r.code)
                    commitSpec({...spec, scope: {kind: 'codes', codes: target}})
                    showToast(`已将 ${target.length} 只标的设为本轮筛选母集`)
                  }}
                  aria-label="设为筛选范围"
                  title={
                    selectedCodes.size > 0
                      ? `将已选 ${selectedCodes.size} 只标的设为下轮筛选范围`
                      : '将当前命中标的设为下轮筛选范围'
                  }
                  className="ib size-7 rounded-ctl text-muted hover:bg-hover hover:text-fg disabled:opacity-40"
                >
                  <Filter className="size-3.5" />
                </button>

                <button
                  type="button"
                  disabled={rows.length === 0 || Boolean(result?.truncated) || resultStale}
                  onClick={() => {
                    if (result?.truncated) {
                      showToast(`命中 ${result.matchedCount} 只，仅返回前 ${rows.length} 只（已截断），请先收紧条件再固化`, {tone: 'error'})
                      return
                    }
                    setSolidifySnap({
                      name: spec.name,
                      asOf: result?.asOf ?? '',
                      items: rows.map(r => ({code: normalizeCode(r.code), name: r.name, price: r.price ?? undefined})),
                    })
                    setPickerMode('solidify')
                  }}
                  aria-label="固化快照到自选"
                  title={
                    resultStale
                      ? '结果尚未对应当前条件，等更新完成后再固化'
                      : result?.truncated
                        ? `命中 ${result.matchedCount} 只但仅返回前 ${rows.length} 只，请收紧条件后再全量固化`
                        : '将全部命中名单固化为静态自选快照（不随条件变动）'
                  }
                  className="inline-flex h-7 items-center gap-1 whitespace-nowrap rounded-ctl px-1.5 text-[11px] text-muted hover:bg-hover hover:text-fg disabled:opacity-40"
                >
                  <BookmarkPlus className="size-3.5 shrink-0" />
                  <span className="@max-[1020px]:hidden">固化快照</span>
                </button>

                <button
                  type="button"
                  disabled={rows.length === 0}
                  onClick={() =>
                    exportScreenerRows(
                      selectedCodes.size > 0 ? rows.filter(r => selectedCodes.has(r.code)) : rows,
                      selectedCodes.size > 0 ? '已选标的' : result?.truncated ? `当前返回的 ${rows.length} 只` : '全部命中',
                    )
                  }
                  aria-label="复制 TSV"
                  title={selectedCodes.size > 0 ? `复制已选 ${selectedCodes.size} 行 TSV` : '复制当前结果 TSV'}
                  className="ib size-7 rounded-ctl text-muted hover:bg-hover hover:text-fg disabled:opacity-40"
                >
                  <Copy className="size-3.5" />
                </button>
              </div>
            </div>
          </div>

          <div className={cn('flex min-h-0 flex-1 flex-col transition-opacity', resultStale && 'opacity-55')} aria-busy={resultStale}>
            {/* 4 大视图主体（同源消费 FilterOutput） */}
            {activeView === 'table' && (
              <ScreenerDataTable
                rows={rows}
                loading={ws.running}
                spec={spec}
                availableWidth={sideVisible && rootWidth > 260 ? rootWidth - 232 : rootWidth}
                columnVisibility={columnVisibility}
                selectedCodes={selectedCodes}
                markedCodes={markedCodes}
                followedSet={followedSet}
                activeCode={selCode}
                boardMembers={ws.boardState?.members}
                targetDate={result?.targetDate}
                bottleneckRecovery={bottleneckRecovery}
                onSort={colKey => {
                  const nextDir = spec.sortBy === colKey && spec.sortDir === 'desc' ? 'asc' : 'desc'
                  const nextSpec: ScreenSpecWire = {...spec, sortExpr: undefined, sortBy: colKey, sortDir: nextDir}
                  if (!sortScreenerLocal(nextSpec)) {
                    commitSpec(nextSpec)
                  }
                }}
                onToggleSelect={code =>
                  setSelectedCodes(prev => {
                    const next = new Set(prev)
                    if (next.has(code)) next.delete(code)
                    else next.add(code)
                    return next
                  })
                }
                onToggleSelectAll={() =>
                  setSelectedCodes(prev =>
                    prev.size === rows.length && rows.length > 0 ? new Set() : new Set(rows.map(r => r.code)),
                  )
                }
                onPickRow={pickStock}
                onContextMenuRow={(e, row) => {
                  e.preventDefault()
                  e.stopPropagation()
                  setRowMenu({x: e.clientX, y: e.clientY, row})
                }}
              />
            )}

            {activeView === 'kline' && (
              <ScreenerKlineWallView
                rows={rows}
                activeCode={selCode}
                boardMembers={ws.boardState?.members}
                targetDate={result?.targetDate}
                refreshKey={`${result?.targetDate ?? ''}|${result?.fetchedAt ?? ''}`}
                onPickRow={pickStock}
              />
            )}

            {activeView === 'group' && (
              <ScreenerGroupView
                groupBy={spec.groupBy || 'industry'}
                groups={result?.groups ?? []}
                totalMatched={result?.matchedCount ?? 0}
                onChangeGroupBy={nextGroupBy => commitSpec({...spec, groupBy: nextGroupBy})}
                onDrillDownGroup={handleDrillDownGroup}
                onOpenGroupSamples={handleOpenGroupSamples}
                onJumpLeader={(code, name) => jumpToStockBar(code, name)}
              />
            )}

            {activeView === 'study' && (
              <ScreenerStudyView
                spec={spec}
                study={ws.study}
                studying={ws.studying}
                studyError={ws.studyError}
                validation={studyValidation}
                onRunStudy={opts => void runScreenerStudy(spec, opts)}
                onJumpHit={(code, name, day) => jumpToStockBar(code, name, day)}
              />
            )}
          </div>
        </div>
      </div>

      {/* 批量加自选 / 固化弹窗 */}
      <BulkWatchlistPicker
        open={pickerMode !== null}
        onClose={() => {
          setPickerMode(null)
          setSolidifySnap(null)
          setSinglePickStock(null)
        }}
        items={pickerItems}
        defaultNewGroupName={
          pickerMode === 'solidify'
            ? `${solidifySnap?.name || spec.name}-${(solidifySnap?.asOf || result?.asOf || '').slice(0, 10) || '快照'}`
            : spec.name
        }
        title={
          pickerMode === 'solidify'
            ? `固化当前命中（${pickerItems.length} 只）到静态自选分组`
            : pickerMode === 'single'
              ? `将「${singlePickStock?.name ?? ''}」加入自选分组`
              : `将选中的 ${pickerItems.length} 只标的加入自选分组`
        }
      />

      {/* 自定义指标编辑器（保存后同步目录与超级图表） */}
      <CustomIndicatorDialog
        open={customDialog.open}
        onOpenChange={open => setCustomDialog(prev => ({...prev, open}))}
        initialSpec={customDialog.initial}
        onValidate={async (rawFormula, editorSpec) => {
          const api = backend()
          if (!api.ValidateCustomIndicatorDraft) {
            return {
              valid: Boolean(editorSpec.glossary.summary.trim()),
              errors: editorSpec.glossary.summary.trim() ? [] : ['术语解释 summary 必填'],
              warnings: [],
              minBars: 1,
              references: editorSpec.outputs
                .filter(o => o.type !== 'none')
                .map(o => `custom.${editorSpec.id}.${o.key}`),
            }
          }
          const res = await api.ValidateCustomIndicatorDraft(rawFormula, editorCustomSpecToBackend(editorSpec))
          return {
            valid: res.validation.valid,
            errors: [...(res.parseErrors ?? []), ...(res.validation.errors ?? [])],
            warnings: [...(res.parseWarnings ?? []), ...(res.validation.warnings ?? [])],
            minBars: res.validation.minBars || 1,
            references: res.validation.references ?? [],
          }
        }}
        onSave={async editorSpec => {
          const saved = await persistCustomIndicator(editorSpec)
          resetScreenerQueries()
          await ensureScreenerCatalog(true)
          showToast(`已保存自定义指标「${saved.name}」，可在条件库「自定义指标」与超级图表直接使用`)
        }}
      />

      {/* 行右键菜单 */}
      {rowMenu && (
        <StockContextMenu
          x={rowMenu.x}
          y={rowMenu.y}
          stock={{code: normalizeCode(rowMenu.row.code), name: rowMenu.row.name, price: rowMenu.row.price}}
          groups={watchGroups}
          isFollowed={followedSet.has(normalizeCode(rowMenu.row.code).toLowerCase())}
          selectedCount={selectedCodes.size}
          isMarked={markedCodes.has(normalizeCode(rowMenu.row.code))}
          superchartStudies={usedStudies}
          superchartTriggerDate={rowMenu.row.hit_evidence?.[0]?.triggerDate || undefined}
          onLinkCanvas={() => jumpToStockBar(rowMenu.row.code, rowMenu.row.name)}
          onToggleMark={() => {
            const norm = normalizeCode(rowMenu.row.code)
            setMarkedCodes(prev => {
              const next = new Set(prev)
              if (next.has(norm)) next.delete(norm)
              else next.add(norm)
              return next
            })
          }}
          onBulkAddSelected={() => setPickerMode('selected')}
          onOpenNewGroupPicker={() => {
            setSinglePickStock(rowMenu.row)
            setPickerMode('single')
          }}
          onExportRow={() => exportScreenerRows([rowMenu.row], rowMenu.row.name)}
          onExportTable={() => exportScreenerRows(rows, '全部命中')}
          onClose={() => setRowMenu(null)}
        />
      )}

      {/* 入池 / 出池事件右键菜单：与结果行同一套个股菜单，打开超级图表时挂载当前策略用到的指标并定位事件日 */}
      {eventMenu && (
        <StockContextMenu
          x={eventMenu.x}
          y={eventMenu.y}
          stock={{code: normalizeCode(eventMenu.ev.code), name: eventMenu.ev.name, price: eventMenu.ev.price ?? undefined}}
          groups={watchGroups}
          isFollowed={followedSet.has(normalizeCode(eventMenu.ev.code).toLowerCase())}
          superchartStudies={usedStudies}
          superchartTriggerDate={eventMenu.ev.tradeDate || undefined}
          onLinkCanvas={() => jumpToStockBar(eventMenu.ev.code, eventMenu.ev.name, eventMenu.ev.tradeDate || null)}
          onClose={() => setEventMenu(null)}
        />
      )}

      {/* 动态板块右键菜单 */}
      {boardMenu && (
        <DynamicBoardContextMenu
          x={boardMenu.x}
          y={boardMenu.y}
          boardName={boardMenu.board.name}
          onEdit={() => openBoardInScreener(boardMenu.board)}
          onSolidify={async () => {
            const targetBoard = boardMenu.board
            try {
              const snap = await fetchSolidifySnapshot(targetBoard)
              setSolidifySnap(snap)
              setPickerMode('solidify')
            } catch (err) {
              showToast(String(err instanceof Error ? err.message : err), {tone: 'error'})
            }
          }}
          onRefresh={() => void refreshDynamicBoards(true)}
          onDelete={() => void handleDeleteBoard(boardMenu.board.id, boardMenu.board.name)}
          onClose={() => setBoardMenu(null)}
        />
      )}
    </div>
  )
}
