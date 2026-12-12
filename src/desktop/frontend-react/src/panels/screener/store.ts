import {
  backend,
  type DynamicBoardEventWire,
  type DynamicBoardStateWire,
  type DynamicBoardSummaryWire,
  type DynamicBoardTickReportWire,
  type DynamicBoardUpdateEventWire,
  type ScreenDraftProposalWire,
  type ScreenSpecDraftValidationWire,
  type ScreenSpecWire,
  type ScreenerCatalogWire,
  type ScreenerResultWire,
  type ScreenerStudyRequestWire,
  type StudyResultWire,
} from '../../core/backend'
import {LIVE_SCREENER_FEED_PREFIX} from '../../core/datasetSync'
import {queryClient} from '../../core/queryClient'
import {createStore} from '../../core/store'
import {normalizeCode, shortError} from '../../lib/format'
import {screenSpecFingerprint, sortScreenerRowsLocal} from './model'

// 统一选股筛选器 + 动态板块共享状态：
// 三处互通（自选栏动态板块、板块页动态板块 Tab、选股器页/画布组件）共用同一份状态与刷新源。

export interface DynamicBoardsState {
  specs: ScreenSpecWire[]
  summaries: DynamicBoardSummaryWire[]
  catalog: ScreenerCatalogWire | null
  loading: boolean
  summaryLoading: boolean
  error: string | null
  loadedAt: number
  updateSeq: number
}

export const dynamicBoardsStore = createStore<DynamicBoardsState>({
  specs: [],
  summaries: [],
  catalog: null,
  loading: false,
  summaryLoading: false,
  error: null,
  loadedAt: 0,
  updateSeq: 0,
})

/** Tick 只推送本轮参与的板块；按保存顺序合并，保留本轮未调度的 close 摘要。 */
export function mergeDynamicBoardSummaries(
  current: DynamicBoardSummaryWire[],
  incoming: DynamicBoardSummaryWire[],
  specs: ScreenSpecWire[],
): DynamicBoardSummaryWire[] {
  const byId = new Map(current.map(summary => [summary.id, summary]))
  for (const summary of incoming) byId.set(summary.id, summary)
  return specs.flatMap(spec => {
    const summary = byId.get(spec.id)
    return summary ? [summary] : []
  })
}

/** 选股器工作区当前正在编辑/查看的动态板块 ID 或草稿规范（支持从自选栏/板块页/键盘精灵直跳）。 */
export interface ScreenerWorkspaceState {
  activeBoardId: string | null
  draft: ScreenSpecWire | null
  result: ScreenerResultWire | null
  running: boolean
  error: string | null
  study: StudyResultWire | null
  studying: boolean
  studyError: string | null
  boardState: DynamicBoardStateWire | null
  boardEvents: DynamicBoardEventWire[]
  allBoardEvents: DynamicBoardEventWire[]
  boardStateLoading: boolean
  ticking: boolean
  lastTickReport: DynamicBoardTickReportWire | null
}

export const DEFAULT_SCREEN_SPEC: ScreenSpecWire = {
  id: '',
  name: '放量活跃筛选',
  description: '',
  scope: {kind: 'all'},
  mode: 'live',
  excludeSt: true,
  exclude: {excludeSt: true, excludeSuspended: true},
  rules: [
    {id: 'r_chg', field: 'change_pct', op: '>=', value: 3, enabled: true},
    {id: 'r_turn', field: 'turnover', op: '>=', value: 3, enabled: true},
  ],
  sortBy: 'change_pct',
  sortDir: 'desc',
  groupBy: 'industry',
  limit: 500,
}

export const screenerWorkspace = createStore<ScreenerWorkspaceState>({
  activeBoardId: null,
  draft: null,
  result: null,
  running: false,
  error: null,
  study: null,
  studying: false,
  studyError: null,
  boardState: null,
  boardEvents: [],
  allBoardEvents: [],
  boardStateLoading: false,
  ticking: false,
  lastTickReport: null,
})

let catalogPromise: Promise<ScreenerCatalogWire | null> | null = null

export async function ensureScreenerCatalog(force = false): Promise<ScreenerCatalogWire | null> {
  const cur = dynamicBoardsStore.get().catalog
  if (cur && !force) return cur
  if (!catalogPromise || force) {
    catalogPromise = (async () => {
      try {
        const be = backend()
        if (!be.GetScreenerCatalog) return null
        const cat = await be.GetScreenerCatalog()
        dynamicBoardsStore.set(s => ({...s, catalog: cat}))
        return cat
      } catch {
        return null
      } finally {
        catalogPromise = null
      }
    })()
  }
  return catalogPromise
}

export async function refreshDynamicBoards(withSummaries = true): Promise<void> {
  const be = backend()
  if (!be.ListDynamicBoards) return
  dynamicBoardsStore.set(s => ({...s, loading: true, summaryLoading: withSummaries, error: null}))
  try {
    const specs = await be.ListDynamicBoards()
    // 仅在返回有效数组时覆盖，瞬时故障不清空用户已有板块列表
    if (Array.isArray(specs)) {
      dynamicBoardsStore.set(s => ({...s, specs, loading: false, loadedAt: Date.now()}))
    } else {
      dynamicBoardsStore.set(s => ({...s, loading: false}))
    }
    if (withSummaries && be.EvaluateDynamicBoardSummaries) {
      const summaries = await be.EvaluateDynamicBoardSummaries()
      if (Array.isArray(summaries)) {
        dynamicBoardsStore.set(s => ({...s, summaries, summaryLoading: false, loadedAt: Date.now()}))
      } else {
        dynamicBoardsStore.set(s => ({...s, summaryLoading: false}))
      }
    } else {
      dynamicBoardsStore.set(s => ({...s, summaryLoading: false}))
    }
  } catch (err) {
    dynamicBoardsStore.set(s => ({...s, loading: false, summaryLoading: false, error: shortError(err, 120)}))
  }
}

type BoardDetailSnapshot = {
  state: DynamicBoardStateWire | null
  events: DynamicBoardEventWire[]
}

const SCREENER_QUERY_PREFIX = ['screener'] as const
const screenerResultKey = (fp: string) => ['screener', 'result', fp] as const
const screenerDetailKey = (boardId: string) => ['screener', 'detail', boardId] as const

export function resetScreenerQueries(): void {
  queryClient.removeQueries({queryKey: SCREENER_QUERY_PREFIX})
}

function storeScreenerResult(spec: ScreenSpecWire, res: ScreenerResultWire): void {
  if (res.error || res.dataStatus === 'unavailable') return
  const fp = screenSpecFingerprint(spec)
  if (!fp) return
  queryClient.setQueryData(screenerResultKey(fp), res)
}

export async function saveDynamicBoardSpec(spec: ScreenSpecWire): Promise<ScreenSpecWire> {
  const be = backend()
  if (!be.SaveDynamicBoard) throw new Error('当前后端不支持保存动态板块')
  const saved = await be.SaveDynamicBoard(spec)
  resetScreenerQueries()
  await refreshDynamicBoards(true)
  return saved
}

export async function deleteDynamicBoardById(id: string): Promise<void> {
  const be = backend()
  if (!be.DeleteDynamicBoard) throw new Error('当前后端不支持删除动态板块')
  await be.DeleteDynamicBoard(id)
  resetScreenerQueries()
  if (screenerWorkspace.get().activeBoardId === id) {
    screenerWorkspace.set(s => ({...s, activeBoardId: null, boardState: null, boardEvents: []}))
  }
  await refreshDynamicBoards(true)
}

let boardStateSeq = 0

export async function loadDynamicBoardDetail(boardId: string | null, force = false): Promise<void> {
  const seq = ++boardStateSeq
  if (!boardId) {
    screenerWorkspace.set(s => ({...s, boardState: null, boardEvents: [], boardStateLoading: false}))
    return
  }
  if (!force) {
    const existing = queryClient.getQueryData<BoardDetailSnapshot>(screenerDetailKey(boardId))
    if (existing) {
      screenerWorkspace.set(s => ({
        ...s,
        boardState: existing.state,
        boardEvents: existing.events,
        boardStateLoading: false,
      }))
      return
    }
  }
  const be = backend()
  if (!be.GetDynamicBoardState && !be.ListDynamicBoardEvents) {
    screenerWorkspace.set(s => ({...s, boardState: null, boardEvents: [], boardStateLoading: false}))
    return
  }
  // 仅在切换到其他板块时清空旧板块成员与事件，防止回包前串台；同板块刷新保留现状避免标签闪烁
  screenerWorkspace.set(s => {
    const sameBoard = s.boardState?.boardId === boardId
    return {
      ...s,
      boardState: sameBoard ? s.boardState : null,
      boardEvents: sameBoard ? s.boardEvents : [],
      boardStateLoading: true,
    }
  })
  try {
    const [state, events] = await Promise.all([
      be.GetDynamicBoardState ? be.GetDynamicBoardState(boardId).catch(() => null) : Promise.resolve(null),
      be.ListDynamicBoardEvents ? be.ListDynamicBoardEvents(boardId, 40).catch(() => []) : Promise.resolve([]),
    ])
    const normEvents = Array.isArray(events) ? events : []
    queryClient.setQueryData<BoardDetailSnapshot>(screenerDetailKey(boardId), {state, events: normEvents})
    if (seq !== boardStateSeq || screenerWorkspace.get().activeBoardId !== boardId) return
    screenerWorkspace.set(s => ({
      ...s,
      boardState: state,
      boardEvents: normEvents,
      boardStateLoading: false,
    }))
  } catch {
    if (seq !== boardStateSeq || screenerWorkspace.get().activeBoardId !== boardId) return
    screenerWorkspace.set(s => ({...s, boardStateLoading: false}))
  }
}

let allEventsSeq = 0

export async function loadAllDynamicBoardEvents(limit = 60): Promise<void> {
  const seq = ++allEventsSeq
  const be = backend()
  if (!be.ListDynamicBoardEvents) return
  try {
    const events = await be.ListDynamicBoardEvents('', limit)
    if (seq !== allEventsSeq) return
    screenerWorkspace.set(s => ({...s, allBoardEvents: Array.isArray(events) ? events : []}))
  } catch {
    // 静默保留上次事件流
  }
}

export async function triggerDynamicBoardTick(): Promise<DynamicBoardTickReportWire | null> {
  const be = backend()
  if (!be.RunDynamicBoardTick) return null
  screenerWorkspace.set(s => ({...s, ticking: true}))
  try {
    const report = await be.RunDynamicBoardTick()
    resetScreenerQueries()
    screenerWorkspace.set(s => ({...s, ticking: false, lastTickReport: report}))
    await refreshDynamicBoards(true)
    void loadAllDynamicBoardEvents()
    const activeId = screenerWorkspace.get().activeBoardId
    if (activeId) void loadDynamicBoardDetail(activeId, true)
    return report
  } catch {
    screenerWorkspace.set(s => ({...s, ticking: false}))
    return null
  }
}

export interface SolidifySnapshot {
  name: string
  asOf: string
  items: {code: string; name: string; price?: number}[]
}

/** 统一动态板块固化快照拉取与截断守卫（自选栏与选股页右键共用，杜绝截断漏存或跨板块串台）。 */
export async function fetchSolidifySnapshot(spec: ScreenSpecWire): Promise<SolidifySnapshot> {
  const be = backend()
  if (!be.RunStockScreener) {
    throw new Error('当前后端不支持选股筛选器')
  }
  const res = await be.RunStockScreener({...spec, forceRefresh: false})
  if (res.error) {
    throw new Error(res.error)
  }
  if (res.truncated) {
    throw new Error(
      `「${spec.name}」命中 ${res.matchedCount} 只，仅返回前 ${res.rows?.length ?? 0} 只（已截断），请先收紧条件再全量固化`,
    )
  }
  const items = (res.rows ?? []).map(r => ({
    code: normalizeCode(r.code),
    name: r.name,
    price: r.price ?? undefined,
  }))
  if (!items.length) {
    throw new Error(`「${spec.name}」当前命中 0 只`)
  }
  return {name: spec.name, asOf: res.asOf ?? '', items}
}

export async function validateScreenSpecDraft(
  spec: ScreenSpecWire,
): Promise<ScreenSpecDraftValidationWire | null> {
  const be = backend()
  if (!be.ValidateScreenSpecDraft) return null
  return be.ValidateScreenSpecDraft(spec)
}

export async function proposeScreenDraft(
  aiConfigID: number,
  query: string,
  currentSpec: ScreenSpecWire,
): Promise<ScreenDraftProposalWire | null> {
  const be = backend()
  if (!be.ProposeScreenDraft) return null
  return be.ProposeScreenDraft(aiConfigID, query, currentSpec)
}

let runSeq = 0
let runningTimer: ReturnType<typeof setTimeout> | null = null
let debounceTimer: ReturnType<typeof setTimeout> | null = null

function clearRunningTimer(): void {
  if (runningTimer !== null) {
    clearTimeout(runningTimer)
    runningTimer = null
  }
}

function clearDebounceTimer(): void {
  if (debounceTimer !== null) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
}

/** 未截断结果直接本地排序（0ms、无后端 RPC、无顶部加载闪烁）。 */
export function sortScreenerLocal(nextSpec: ScreenSpecWire): boolean {
  const cur = screenerWorkspace.get()
  const res = cur.result
  if (!res || res.truncated || !res.rows?.length || nextSpec.sortExpr?.trim()) {
    return false
  }
  ++runSeq
  clearRunningTimer()
  clearDebounceTimer()
  const sortedRows = sortScreenerRowsLocal(
    res.rows,
    nextSpec.sortBy || 'change_pct',
    nextSpec.sortDir === 'asc' ? 'asc' : 'desc',
  )
  const nextResult: ScreenerResultWire = {...res, spec: nextSpec, rows: sortedRows}
  storeScreenerResult(nextSpec, nextResult)
  screenerWorkspace.set(s => ({
    ...s,
    draft: nextSpec,
    result: nextResult,
    running: false,
  }))
  return true
}

export async function runScreenerSpec(spec: ScreenSpecWire, forceRefresh = false): Promise<ScreenerResultWire | null> {
  const be = backend()
  if (!be.RunStockScreener) {
    screenerWorkspace.set(s => ({...s, running: false, error: '当前后端不支持选股筛选器'}))
    return null
  }
  clearRunningTimer()
  clearDebounceTimer()
  if (forceRefresh) {
    resetScreenerQueries()
  } else {
    const fp = screenSpecFingerprint(spec)
    const existing = fp ? queryClient.getQueryData<ScreenerResultWire>(screenerResultKey(fp)) : undefined
    if (existing) {
      ++runSeq
      screenerWorkspace.set(s => ({...s, draft: spec, result: existing, running: false, error: existing.error || null}))
      return existing
    }
  }
  const seq = ++runSeq
  const reqSpec: ScreenSpecWire = {...spec, forceRefresh}
  if (forceRefresh) {
    screenerWorkspace.set(s => ({...s, draft: spec, running: true, error: null}))
  } else {
    // 常规切换/改条件延迟 180ms 才显“筛选中…”，避免 <180ms 的本地筛选触发顶栏刷新闪烁
    screenerWorkspace.set(s => ({...s, draft: spec, error: null}))
    runningTimer = setTimeout(() => {
      runningTimer = null
      if (seq === runSeq) {
        screenerWorkspace.set(s => ({...s, running: true}))
      }
    }, 180)
    await new Promise<void>(resolve => {
      debounceTimer = setTimeout(() => {
        debounceTimer = null
        resolve()
      }, 120)
    })
    if (seq !== runSeq) return null
  }
  try {
    const res = await be.RunStockScreener(reqSpec)
    if (seq !== runSeq) return null
    clearRunningTimer()
    storeScreenerResult(spec, res)
    screenerWorkspace.set(s => ({...s, draft: spec, result: res, running: false, error: res.error || null}))
    if (forceRefresh) {
      void refreshDynamicBoards(true)
    }
    return res
  } catch (err) {
    if (seq !== runSeq) return null
    clearRunningTimer()
    screenerWorkspace.set(s => ({...s, running: false, error: shortError(err, 160)}))
    return null
  }
}

export function openBoardInScreener(spec: ScreenSpecWire | null): void {
  const next: ScreenSpecWire = spec
    ? {
        ...spec,
        excludeSt: Boolean(spec.excludeSt || spec.exclude?.excludeSt),
        exclude: {
          ...(spec.exclude ?? {}),
          excludeSt: Boolean(spec.excludeSt || spec.exclude?.excludeSt),
          excludeBoards: [...(spec.exclude?.excludeBoards ?? [])],
        },
        rules: (spec.rules ?? []).map(r => ({...r})),
        ruleGroups: spec.ruleGroups?.map(g => ({...g, rules: g.rules.map(r => ({...r}))})),
      }
    : {
        ...DEFAULT_SCREEN_SPEC,
        id: '',
        name: '新建动态板块',
        exclude: {...DEFAULT_SCREEN_SPEC.exclude},
        rules: DEFAULT_SCREEN_SPEC.rules.map(r => ({...r})),
      }
  const nextId = spec?.id || null
  const cur = screenerWorkspace.get()
  // 重复点击当前已选中且条件未改动的动态板块时直接忽略，不清空入池状态也不重复触发筛选
  if (
    nextId &&
    nextId === cur.activeBoardId &&
    cur.result &&
    !cur.running &&
    screenSpecFingerprint(cur.draft) === screenSpecFingerprint(next)
  ) {
    return
  }
  clearScreenerStudy()
  const existingDetail = nextId ? queryClient.getQueryData<BoardDetailSnapshot>(screenerDetailKey(nextId)) : undefined
  screenerWorkspace.set(s => ({
    ...s,
    activeBoardId: nextId,
    draft: next,
    boardState: existingDetail?.state ?? null,
    boardEvents: existingDetail?.events ?? [],
  }))
  void runScreenerSpec(next, false)
  if (!existingDetail) {
    void loadDynamicBoardDetail(nextId)
  }
}

/**
 * 「筛本组 / 筛本板块」：以指定范围新开一份选股草案（不带条件、不排雷，先看到范围内全部标的，再按需加条件）。
 * 只改工作区草案，不新建也不覆盖已存动态板块；调用方负责切到选股页。
 */
export function openScopedDraftInScreener(scope: ScreenSpecWire['scope'], name: string): void {
  openBoardInScreener({
    ...DEFAULT_SCREEN_SPEC,
    id: '',
    name,
    scope,
    excludeSt: false,
    exclude: {},
    rules: [],
    ruleGroups: undefined,
  })
}

let studySeq = 0

export async function runScreenerStudy(
  spec: ScreenSpecWire,
  opts?: Partial<Omit<ScreenerStudyRequestWire, 'spec'>>,
): Promise<StudyResultWire | null> {
  const be = backend()
  if (!be.StudyStockScreener) {
    screenerWorkspace.set(s => ({...s, studying: false, studyError: '当前后端不支持历史命中验证'}))
    return null
  }
  const seq = ++studySeq
  screenerWorkspace.set(s => ({...s, studying: true, study: null, studyError: null}))
  try {
    const res = await be.StudyStockScreener({
      spec,
      cooldownDays: opts?.cooldownDays ?? 10,
      lookbackDays: opts?.lookbackDays ?? 120,
      horizons: opts?.horizons ?? [1, 3, 5, 10, 20],
      maxHits: opts?.maxHits ?? 100,
      startDate: opts?.startDate,
      endDate: opts?.endDate,
    })
    if (seq !== studySeq) return null
    screenerWorkspace.set(s => ({...s, study: res, studying: false, studyError: null}))
    return res
  } catch (err) {
    if (seq !== studySeq) return null
    screenerWorkspace.set(s => ({...s, studying: false, studyError: shortError(err, 180)}))
    return null
  }
}

export function clearScreenerStudy(): void {
  ++studySeq
  screenerWorkspace.set(s => ({...s, study: null, studying: false, studyError: null}))
}

/** 盘中草案的共享 feed key：后端提交新的全市场行情（quotes.market）时由 datasetSync 唤醒重跑；收盘口径草案不登记。 */
export function liveScreenerFeedKey(spec: ScreenSpecWire | null | undefined): string | null {
  if (!spec || (spec.mode || 'live') === 'close') return null
  const fp = screenSpecFingerprint(spec)
  return fp ? `${LIVE_SCREENER_FEED_PREFIX}${fp}` : null
}

/** 盘中草案 feed 的 loader：登记时界面上的结果刚由后端算出，首轮不重复重跑；之后每次唤醒时，
 *  草案仍是这份条件且没有在跑，就丢掉这份条件的缓存结果，由后端按最新行情重跑一次。 */
export function liveScreenerFeedLoader(key: string): () => Promise<{data: boolean}> {
  let primed = false
  return async () => {
    if (!primed) {
      primed = true
      return {data: true}
    }
    const ws = screenerWorkspace.get()
    if (ws.draft && !ws.running && liveScreenerFeedKey(ws.draft) === key) {
      queryClient.removeQueries({queryKey: screenerResultKey(screenSpecFingerprint(ws.draft)), exact: true})
      await runScreenerSpec(ws.draft, false)
    }
    return {data: true}
  }
}

/** 订阅后端动态板块状态机推送（dynamicBoard:update），兼容整轮 TickReport.boards[] 与单板 boardId 载荷。 */
export function subscribeDynamicBoardUpdates(): () => void {
  const be = backend()
  if (!be.OnDynamicBoardUpdate) return () => {}
  return be.OnDynamicBoardUpdate((ev: DynamicBoardUpdateEventWire) => {
    resetScreenerQueries()
    const current = dynamicBoardsStore.get()
    const incoming = ev?.summaries
    if (incoming?.length && current.specs.length && incoming.every(summary => current.specs.some(spec => spec.id === summary.id))) {
      dynamicBoardsStore.set(s => ({
        ...s,
        summaries: mergeDynamicBoardSummaries(s.summaries, incoming, s.specs),
        loadedAt: Date.now(),
        updateSeq: s.updateSeq + 1,
      }))
    } else {
      void refreshDynamicBoards(true)
      dynamicBoardsStore.set(s => ({...s, updateSeq: s.updateSeq + 1}))
    }
    void loadAllDynamicBoardEvents()
    const ws = screenerWorkspace.get()
    const activeId = ws.activeBoardId
    if (!activeId) return
    const matchesActive =
      ev?.boardId === activeId ||
      Boolean(ev?.boards?.some(b => b.boardId === activeId))
    if (matchesActive) {
      void loadDynamicBoardDetail(activeId, true)
      if (ws.draft && !ws.running) {
        void runScreenerSpec(ws.draft, false)
      }
    }
  })
}
