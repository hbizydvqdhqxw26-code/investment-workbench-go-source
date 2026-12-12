import {useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type MouseEvent as ReactMouseEvent, type ReactNode} from 'react'
import {
  ChevronDown, ChevronRight, PanelLeft, RefreshCw, Search, X,
} from 'lucide-react'
import {app, panelLink, panelSymbol} from '../../core/appState'
import {backend, type Group, type ScreenSpecWire, type StockBasic} from '../../core/backend'
import {execute, undo} from '../../core/commands'
import {showToast} from '../../core/toast'
import {useStore} from '../../core/store'
import {DYNAMIC_BOARD_FEED_PREFIX} from '../../core/datasetSync'
import {useFeed} from '../../core/feed'
import {SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {ROW_MARK_CLASS, rowMarks} from '../../core/uiState'
import type {PanelProps} from '../../core/panels'
import {FeedGate, PanelFoot} from '../../canvas/PanelStates'
import {ScrollArea} from '../../ui/ScrollArea'
import {FloatingSurface} from '../../ui/FloatingSurface'
import {cn} from '../../lib/cn'
import {asOfText, dirClass, fmtPct, normalizeCode, shortError} from '../../lib/format'
import {deleteDynamicBoardById, dynamicBoardsStore, fetchSolidifySnapshot, openBoardInScreener, openScopedDraftInScreener, refreshDynamicBoards} from '../screener/store'
import {BulkWatchlistPicker} from './BulkWatchlistPicker'
import {watchlistEmptyMessage} from '../screener/emptyState'
import {DynamicBoardContextMenu, StockContextMenu} from './StockContextMenu'
import {
  cellTone, colsFromKeys, formatCell, minColumnWidth, sortKeyAfterCols, sortRows, tableMinWidth, tableText, type WatchColumn,
} from './columns'
import {refreshWatchlist, useWatchlist, type WatchRow} from './projection'
import {dynamicBoardDisplayAsOf, screenerRowToWatchRow, type DynamicBoardMeta} from './screenerRow'
import {breadth, groupStats, rowsInGroup} from './rows'
import {
  watchPrefs,
} from './prefs'
import {toInternal} from './batch'
import {ColumnSettings} from './ColumnSettings'

// 自选（复盘版 WatchlistPanel 的逐项搬运）：左侧分组栏切组/新建分组，上方按代码或名称加自选，
// 默认表头与格式照复盘版 P0_DEFAULT，工具条「表头」可搜索/预设/拖动排序/整类增删；
// 表头点排序、拖列宽，行右键加分组/复制/导出/删除，点行把本容器所在联动组切到该只
// （同组盘口、日K 跟着换）。增删与分组变化都走命令，可撤销。

// 分组栏固定占左侧一列，与右侧自选表格始终左右并排，不再在窄容器下浮盖表格（需要更多表宽时点顶栏收起分组）。
const SIDE_W = 138

const GROUP_DOTS = [
  'var(--accent)', 'var(--link-fg)', 'var(--live)', 'var(--warn)',
  'var(--muted)', 'var(--faint)', 'var(--fg)', 'var(--flat)',
] as const

const BATCH_PLACEHOLDER = '粘贴代码或名称，每行一个，也可用逗号/空格分隔；从同花顺/东财整行复制也能认：\n600000\n平安银行\nsh601318\n贵州茅台 600519 1680.00 +2.1%'

function dotOf(groupId: number): string {
  return GROUP_DOTS[Math.abs(groupId) % GROUP_DOTS.length]
}

// 复盘版 onSearch：先 slice(0,12)，再转内部代码、丢掉转不出的（美股等），最后按代码去重。
function searchResults(list: StockBasic[]): StockBasic[] {
  const seen = new Set<string>()
  const out: StockBasic[] = []
  for (const s of (list ?? []).slice(0, 12)) {
    const code = toInternal(String(s.ts_code))
    if (!code || seen.has(code)) continue
    seen.add(code)
    out.push(s)
  }
  return out
}

interface RowMenu {
  x: number
  y: number
  row: WatchRow
}

interface GroupMenu {
  x: number
  y: number
  group: Group
}

interface BatchState {
  group: string
  text: string
  busy: boolean
  note: string | null
  error: boolean
}

interface ConfirmState {
  text: string
  run: () => void | Promise<void>
}

export function WatchlistView({
  panel,
  onSelectRow,
}: PanelProps & {onSelectRow?: (code: string, name?: string) => void}) {
  const feed = useWatchlist()
  const data = feed.data
  const prefs = useStore(watchPrefs, p => p)
  const groupId = useStore(app, s => Number(s.panels[panel.id]?.params?.groupId) || 0)
  const dynamicBoardId = useStore(app, s => String(s.panels[panel.id]?.params?.dynamicBoardId ?? '').trim())
  const dynState = useStore(dynamicBoardsStore, s => s)
  const [dynOpen, setDynOpen] = useState(true)
  const [dynData, setDynData] = useState<{rows: WatchRow[]; meta: DynamicBoardMeta | null}>({rows: [], meta: null})
  const [dynLoading, setDynLoading] = useState(false)
  const [dynErr, setDynErr] = useState<string | null>(null)
  const [dynReloadSeq, setDynReloadSeq] = useState(0)
  const dynForceRefreshRef = useRef(false)
  const dynLoadedBoardId = useRef<string | null>(null)
  const [dynMenu, setDynMenu] = useState<{x: number; y: number; board: ScreenSpecWire} | null>(null)
  const [solidifyTarget, setSolidifyTarget] = useState<{name: string; items: {code: string; name?: string; price?: number}[]} | null>(null)
  const [singlePickerRow, setSinglePickerRow] = useState<WatchRow | null>(null)
  const sel = useStore(app, s => panelSymbol(s.panels[panel.id] ?? panel, s)?.code ?? null)
  // 行标记（FR-06）：与联动选中并列的独立视图状态，按代码匹配，不存档；整份替换/清空走 table.markRows / table.clearMarks
  const marks = useStore(rowMarks, s => s[panel.id] ?? null)
  const marked = useMemo(() => new Set(marks?.codes ?? []), [marks])
  const link = panelLink(panel)
  const colsBtnRef = useRef<HTMLButtonElement>(null)
  const batchBtnRef = useRef<HTMLButtonElement>(null)
  const cols = useMemo(() => colsFromKeys(prefs.cols), [prefs.cols])
  const effectiveSortKey = sortKeyAfterCols(prefs.cols, prefs.sortKey)
  const colsId = `watchlist-columns-${panel.id}`
  const closeCols = useCallback((restoreFocus = false) => {
    setColsOpen(false)
    if (restoreFocus) requestAnimationFrame(() => colsBtnRef.current?.focus())
  }, [])

  const tableRef = useRef<HTMLTableElement>(null)

  const [kw, setKw] = useState('')
  const [search, setSearch] = useState<{query: string; rows: StockBasic[] | null; error: string | null} | null>(null)
  const [searchAttempt, setSearchAttempt] = useState(0)
  const currentSearch = search?.query === kw.trim() ? search : null
  const results = currentSearch?.rows ?? []
  const [focused, setFocused] = useState(false)

  const [newGroup, setNewGroup] = useState('')
  const [composing, setComposing] = useState(false)

  const [colsOpen, setColsOpen] = useState(false)
  const [drag, setDrag] = useState<{key: string; w: number} | null>(null)
  const [menu, setMenu] = useState<RowMenu | null>(null)
  const [gmenu, setGmenu] = useState<GroupMenu | null>(null)
  const [batch, setBatch] = useState<BatchState | null>(null)
  const [confirm, setConfirm] = useState<ConfirmState | null>(null)

  function toggleCols() {
    if (colsOpen) closeCols()
    else setColsOpen(true)
  }

  // 搜索（复盘版 250ms 防抖 + Top 12）
  useEffect(() => {
    const q = kw.trim()
    if (!q) { setSearch(null); return }
    let dead = false
    const t = setTimeout(async () => {
      try {
        const res = await backend().GetStockList(q)
        if (!Array.isArray(res)) throw new Error('证券搜索没有返回列表')
        if (!dead) setSearch({query: q, rows: searchResults(res), error: null})
      } catch (error) {
        if (!dead) setSearch(prev => ({
          query: q, rows: prev?.query === q ? prev.rows : null, error: shortError(error, 120),
        }))
      }
    }, 250)
    return () => { dead = true; clearTimeout(t) }
  }, [kw, searchAttempt])

  const groups = useMemo(
    () => [...(data?.groups ?? [])].sort((a, b) => (a.sort ?? a.ID) - (b.sort ?? b.ID)),
    [data],
  )
  const followedSet = useMemo(
    () => new Set((data?.rows ?? []).map(r => normalizeCode(r.code).toLowerCase())),
    [data],
  )
  const activeDynBoard = useMemo(
    () => (dynamicBoardId ? dynState.specs.find(b => b.id === dynamicBoardId) ?? null : null),
    [dynamicBoardId, dynState.specs],
  )
  const dynSummaryMap = useMemo(
    () => new Map(dynState.summaries.map(s => [s.id, s])),
    [dynState.summaries],
  )

  useEffect(() => {
    if ((!dynState.specs.length || !dynState.summaries.length || Date.now() - dynState.loadedAt > 30_000) && !dynState.loading && !dynState.summaryLoading) {
      void refreshDynamicBoards(true)
    }
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!dynamicBoardId || !activeDynBoard) {
      dynLoadedBoardId.current = null
      dynForceRefreshRef.current = false
      setDynData({rows: [], meta: null})
      setDynErr(null)
      setDynLoading(false)
      return
    }
    const be = backend()
    if (!be.RunStockScreener) return
    let dead = false
    const forceRefresh = dynForceRefreshRef.current
    dynForceRefreshRef.current = false
    if (dynLoadedBoardId.current !== dynamicBoardId) {
      setDynData({rows: [], meta: null})
      setDynLoading(true)
    }
    setDynErr(null)
    be.RunStockScreener(forceRefresh ? {...activeDynBoard, forceRefresh: true} : activeDynBoard)
      .then(res => {
        if (dead) return
        dynLoadedBoardId.current = dynamicBoardId
        setDynData({
          rows: (res.rows ?? []).map(screenerRowToWatchRow),
          meta: {
            asOf: res.asOf || null,
            fetchedAt: res.fetchedAt || null,
            targetDate: res.targetDate || null,
            stale: Boolean(res.stale),
          },
        })
        setDynErr(res.error || null)
        setDynLoading(false)
      })
      .catch(err => {
        if (dead) return
        setDynErr(shortError(err, 120))
        setDynLoading(false)
      })
    return () => { dead = true }
  }, [dynamicBoardId, activeDynBoard, dynReloadSeq, dynState.updateSeq])

  // 动态板块盘中只靠后端重跑：后端提交新的全市场行情（quotes.market）时 datasetSync 唤醒这条 feed，
  // 重新请求一次筛选结果；前端不叠加报价。登记时结果刚取到，首轮不重复请求。
  const dynFeedKey = dynamicBoardId && (activeDynBoard?.mode || 'live') !== 'close' &&
    dynLoadedBoardId.current === dynamicBoardId && !dynLoading
    ? `${DYNAMIC_BOARD_FEED_PREFIX}${dynamicBoardId}` : null
  const loadDynBoard = useMemo(() => {
    let primed = false
    return async () => {
      if (!primed) {
        primed = true
        return {data: true}
      }
      setDynReloadSeq(n => n + 1)
      return {data: true}
    }
  }, [dynFeedKey])
  useFeed(dynFeedKey, loadDynBoard, () => pollMs(30000, 300000), SNAPSHOT_TIMEOUT_MS)

  const displayAsOf = dynamicBoardId ? dynamicBoardDisplayAsOf(dynData.meta) : feed.asOf
  const displayFetchedAt = dynamicBoardId ? (dynData.meta?.fetchedAt ?? null) : feed.fetchedAt

  const viewRows = useMemo(
    () => sortRows(
      dynamicBoardId ? dynData.rows : rowsInGroup(data?.rows ?? [], data?.memberships ?? [], groupId),
      effectiveSortKey,
      prefs.sortDir,
    ),
    [dynamicBoardId, dynData.rows, data, groupId, effectiveSortKey, prefs.sortDir],
  )
  const stats = useMemo(() => groupStats(data?.rows ?? [], data?.memberships ?? []), [data])
  const foot = useMemo(() => breadth(viewRows), [viewRows])

  // 面板内确认框仍由本组件处理；Body Portal 浮层的 Esc 统一由 FloatingSurface 托管。
  useEffect(() => {
    if (!confirm) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.stopPropagation()
      setConfirm(null)
    }
    document.addEventListener('keydown', onKey, true)
    return () => document.removeEventListener('keydown', onKey, true)
  }, [confirm])

  function widthOf(col: WatchColumn): number {
    if (drag && drag.key === col.key) return drag.w
    return Math.max(minColumnWidth(col), prefs.widths[col.key] || col.w)
  }

  // 复盘版：首次拖动先把当前「渲染宽度」冻结进偏好，否则表格会把腾出的空间再分给别的列。
  function freezeWidths() {
    const ths = tableRef.current?.querySelectorAll<HTMLTableCellElement>('thead th[data-key]') ?? []
    const widths = {...watchPrefs.get().widths}
    let dirty = false
    ths.forEach(th => {
      const k = th.dataset.key
      if (!k || widths[k]) return
      widths[k] = Math.round(th.getBoundingClientRect().width)
      dirty = true
    })
    if (dirty) void execute('watchlist.setWidth', {widths})
  }

  function pickGroup(id: number) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, groupId: id, dynamicBoardId: ''}})
  }

  function pickDynamicBoard(id: string) {
    const p = app.get().panels[panel.id] ?? panel
    void execute('panel.setParams', {panelId: panel.id, params: {...p.params, dynamicBoardId: id}})
  }

  function toggleSidebar() {
    void execute('watchlist.setSidebar', {open: !prefs.sidebar})
  }

  function sortBy(key: string) {
    void execute('watchlist.setSort', {key})
  }

  function publish(code: string, name?: string) {
    if (onSelectRow) {
      onSelectRow(code, name)
      return
    }
    // 复盘版：只有加入了联动组才联动；「不联动」时点行静默（不改容器自己的固定标的）
    if (link === 'none') return
    void execute('link.setSymbol', {link, panelId: panel.id, code, name})
  }

  async function addStock(code: string) {
    const query = kw
    const gid = groupId
    const r = await execute<{code: string; added: boolean; message: string}>(
      'watchlist.add',
      gid ? {code, groupId: gid} : {code},
    )
    if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
    setKw(value => value === query ? '' : value)
    setSearch(value => value?.query === query.trim() ? null : value)
    const gname = groups.find(g => g.ID === gid)?.name
    showToast(gid && gname ? `已加入「${gname}」` : '已加入自选')
    publish(code) // 复盘版加完即选中该只
  }

  function viewOnly(code: string, name: string) {
    // 复盘版点名称只联动、不加入自选（未加入联动组时静默）
    setKw('')
    setSearch(null)
    publish(code, name)
  }

  async function createGroup(e: FormEvent) {
    e.preventDefault()
    if (composing) return
    const name = newGroup.trim()
    if (!name) { showToast('先写分组名'); return }
    const r = await execute<{name: string; message: string; id?: number; warning?: string}>('watchlist.createGroup', {name})
    if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
    setNewGroup('')
    showToast(r.result.warning ?? `已建分组「${name}」`)
    if (r.result.id) pickGroup(r.result.id)
  }

  async function removeFromGroup(gid: number, row: WatchRow) {
    setMenu(null)
    const r = await execute('watchlist.removeFromGroup', {groupId: gid, code: row.code, name: row.name})
    if (r.ok) showToast('已从本组移出')
    else showToast(r.error, {tone: 'error'})
  }

  function writeClipboard(text: string, ok: string) {
    if (!navigator.clipboard) { showToast('复制失败', {tone: 'error'}); return }
    if (!text) { showToast('表头没有列', {tone: 'error'}); return }
    void navigator.clipboard.writeText(text)
      .then(() => showToast(ok))
      .catch(() => showToast('复制失败', {tone: 'error'}))
  }

  // 复盘版「数据导出」是写剪贴板（制表符文本，带表头），不是下载文件。
  // 本卡起表头按当前已选列走，不再是固定五列。
  function exportRow(row: WatchRow) {
    setMenu(null)
    writeClipboard(tableText([row], cols), `已导出 1 行（${cols.length} 列）`)
  }

  function copyTable() {
    setMenu(null)
    writeClipboard(tableText(viewRows, cols), `已复制 ${viewRows.length} 行（${cols.length} 列）`)
  }

  function removeRow(row: WatchRow) {
    setMenu(null)
    setConfirm({
      text: '删除 1 只自选？同时移出所有分组。',
      run: async () => {
        const r = await execute<{code: string}>('watchlist.remove', {code: row.code, name: row.name})
        if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
        showToast('已删除自选', {
          action: {
            label: '撤销',
            run: () => {
              void undo(r.seq).then(u => {
                if (!u.ok) showToast(u.error, {tone: 'error'})
              })
            },
          },
        })
      },
    })
  }

  function removeGroup(g: Group) {
    setGmenu(null)
    setConfirm({
      text: `删除分组「${g.name}」？股票仍保留在自选里。`,
      run: async () => {
        const r = await execute('watchlist.removeGroup', {groupId: g.ID, name: g.name})
        if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
        if (groupId === g.ID) pickGroup(0)
        // 复盘版删除分组成功不出提示；失败才报
      },
    })
  }

  async function runConfirm() {
    const c = confirm
    if (!c) return
    setConfirm(null)
    await c.run()
  }

  function openBatch() {
    if (batch) {
      setBatch(null)
      return
    }
    setMenu(null)
    setColsOpen(false)
    setBatch({
      group: groupId ? String(groupId) : '',
      text: '',
      busy: false,
      note: null,
      error: false,
    })
  }

  async function submitBatch() {
    if (!batch || batch.busy) return
    const text = batch.text
    if (!text.trim()) return
    const gid = Number(batch.group) || 0
    setBatch(b => (b ? {...b, busy: true, note: null, error: false} : b))
    const r = await execute<{added: number; failed: number; groupFailed?: number; total: number}>(
      'watchlist.batchAdd',
      gid ? {text, groupId: gid} : {text},
    )
    setBatch(b => {
      if (!b) return b
      if (!r.ok) return {...b, busy: false, note: r.error, error: true}
      const {added, failed, groupFailed} = r.result
      return {
        ...b,
        busy: false,
        note: ['加入 ' + added + ' 只', failed ? failed + ' 个未加入自选' : '', groupFailed ? groupFailed + ' 只未能加入分组' : ''].filter(Boolean).join('，'),
        error: !!(failed || groupFailed),
        text: failed || groupFailed ? b.text : '',
      }
    })
  }

  const sideVisible = prefs.sidebar
  const showDrop = focused && !!kw.trim()
  const activeGroup = groups.find(g => g.ID === groupId)

  const side = (
    <div className="flex h-full min-h-0 flex-none flex-col border-r border-inner bg-panel" style={{width: SIDE_W}}>
      {/* 分组列表与「+ 新建分组」同一列滚动（复盘版 .wl-side 行为） */}
      <div className="min-h-0 flex-1 overflow-auto p-1">
        <SideItem
          active={!dynamicBoardId && groupId === 0}
          name="全部"
          dot="var(--muted)"
          n={stats[0]?.n ?? 0}
          avg={stats[0]?.avg}
          onClick={() => pickGroup(0)}
        />
        {groups.map(g => (
          <SideItem
            key={g.ID}
            active={!dynamicBoardId && groupId === g.ID}
            name={g.name}
            dot={dotOf(g.ID)}
            n={stats[g.ID]?.n ?? 0}
            avg={stats[g.ID]?.avg}
            onClick={() => pickGroup(g.ID)}
            onMenu={e => {
              e.preventDefault()
              e.stopPropagation()
              setColsOpen(false)
              setGmenu({x: e.clientX, y: e.clientY, group: g})
            }}
          />
        ))}
        <form onSubmit={createGroup} className="pt-1">
          <input
            value={newGroup}
            onChange={e => setNewGroup(e.target.value)}
            onCompositionStart={() => setComposing(true)}
            onCompositionEnd={() => setComposing(false)}
            onKeyDown={e => { if (e.nativeEvent.isComposing) e.preventDefault() }}
            placeholder="+ 新建分组"
            aria-label="新建自选分组"
            className="field h-6 w-full !px-1.5 text-[11.5px]"
          />
        </form>

        {/* 动态板块分区（同花顺/糖葫芦式：家数 + 实时平均涨跌幅 + 新建直达选股器） */}
        <div className="mt-2 border-t border-inner pt-1.5">
          <div className="mb-0.5 flex items-center justify-between px-1">
            <button
              type="button"
              onClick={() => setDynOpen(v => !v)}
              className="flex items-center gap-0.5 text-[11px] font-medium text-muted hover:text-fg"
            >
              {dynOpen ? <ChevronDown size={11} /> : <ChevronRight size={11} />}
              <span>动态板块</span>
            </button>
            <button
              type="button"
              onClick={() => {
                openBoardInScreener(null)
                void execute('nav.go', {page: 'screener'})
              }}
              className="rounded px-1 py-[1px] text-[10.5px] text-accent hover:bg-hover"
              title="新建动态板块"
            >
              +新建
            </button>
          </div>
          {dynOpen && dynState.specs.map(b => {
            const sum = dynSummaryMap.get(b.id)
            return (
              <SideItem
                key={b.id}
                active={dynamicBoardId === b.id}
                name={b.name}
                dot="var(--accent)"
                n={sum?.matchedCount ?? 0}
                avg={sum?.avgChangePct ?? undefined}
                onClick={() => pickDynamicBoard(b.id)}
                onMenu={e => {
                  e.preventDefault()
                  e.stopPropagation()
                  setColsOpen(false)
                  setDynMenu({x: e.clientX, y: e.clientY, board: b})
                }}
              />
            )
          })}
        </div>
      </div>
    </div>
  )

  return (
    <div className="@container relative flex min-h-0 flex-1 flex-col">
      <div className="flex flex-none flex-wrap items-center gap-1 px-2 py-1.5">
        <button
          type="button"
          onClick={toggleSidebar}
          aria-label={sideVisible ? '收起分组' : '展开分组'}
          aria-pressed={sideVisible}
          title={sideVisible ? '收起分组' : '展开分组'}
          className="ib h-7 w-7 flex-none"
        >
          <PanelLeft size={14} />
        </button>
        <button
          type="button"
          onClick={() => {
            refreshWatchlist()
            void refreshDynamicBoards(true)
            if (dynamicBoardId) {
              dynForceRefreshRef.current = true
              setDynReloadSeq(n => n + 1)
            }
          }}
          aria-label="刷新分组与行情"
          title="刷新分组与行情"
          className="ib h-7 w-7 flex-none"
        >
          <RefreshCw size={13} />
        </button>
        <div className="relative min-w-0 flex-1 max-w-[190px]">
          <Search size={12} className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-faint" />
          <input
            value={kw}
            onChange={e => setKw(e.target.value)}
            onFocus={() => setFocused(true)}
            onBlur={() => setTimeout(() => setFocused(false), 120)}
            onKeyDown={e => {
              if (e.nativeEvent.isComposing) return
              if (e.key === 'Escape') { setKw(''); setSearch(null) }
            }}
            placeholder="代码/名称"
            aria-label="搜索代码或名称加入自选"
            className="field h-7 w-full !pl-6 text-[12px]"
          />
          {showDrop && (
            <div
              role="listbox"
              aria-label="搜索结果"
              className="absolute left-0 right-0 top-full z-30 mt-1 max-h-[260px] overflow-auto rounded-ctl border border-line bg-float p-1 shadow-float anim-float"
            >
              {currentSearch?.error ? (
                <div className="px-1.5 py-1 text-[11.5px] text-warn" role="status">
                  {results.length ? '本次搜索未更新，显示上次结果' : '证券搜索失败'}：{currentSearch.error}
                  <button type="button" className="ml-1 underline" onMouseDown={e => e.preventDefault()}
                    onClick={() => setSearchAttempt(n => n + 1)}>重试</button>
                </div>
              ) : results.length === 0 && (
                <div className="px-1.5 py-1 text-[11.5px] text-faint" role="status">
                  {currentSearch?.rows ? '未找到匹配证券' : '正在搜索…'}
                </div>
              )}
              {results.map(s => {
                const code = toInternal(String(s.ts_code))
                return (
                  <div key={s.ts_code} className="flex h-7 items-center gap-1.5 rounded-[6px] px-1.5 hover:bg-hover">
                    <button
                      type="button"
                      className="min-w-0 flex-1 truncate text-left text-[12px]"
                      onMouseDown={e => e.preventDefault()}
                      onClick={() => viewOnly(code, s.name)}
                    >
                      {s.name}
                      <span className="num ml-1.5 text-[10.5px] text-faint">{code}</span>
                    </button>
                    <button
                      type="button"
                      className="chip h-5 flex-none px-1.5 text-[10.5px]"
                      onMouseDown={e => e.preventDefault()}
                      onClick={() => void addStock(code)}
                    >
                      +自选
                    </button>
                  </div>
                )
              })}
            </div>
          )}
        </div>
        <button
          ref={colsBtnRef}
          type="button"
          onClick={toggleCols}
          aria-label="表头设置"
          aria-haspopup="dialog"
          aria-expanded={colsOpen}
          aria-controls={colsOpen ? colsId : undefined}
          title="表头设置"
          className={cn('btn h-7 flex-none px-2 text-[11.5px]', colsOpen && 'bg-row-on')}
        >
          表头
        </button>
        {dynamicBoardId && activeDynBoard ? (
          <button
            type="button"
            className="btn h-7 flex-none px-2 text-[11.5px]"
            onClick={() => {
              openBoardInScreener(activeDynBoard)
              void execute('nav.go', {page: 'screener'})
            }}
            title="去选股器修改该动态板块的筛选条件"
          >
            编辑条件
          </button>
        ) : (
          <button ref={batchBtnRef} type="button" className="btn h-7 flex-none px-2 text-[11.5px]" onClick={openBatch}>批量</button>
        )}
        <span className="num hidden min-w-0 truncate pl-1 text-[10.5px] text-faint @min-[380px]:inline">
          {displayAsOf ? asOfText(displayAsOf, displayFetchedAt) : ''}
        </span>
      </div>

      {/* 动态板块仅在出错时给一行轻提示；左侧固定分组与动态板块平级切换，不再加「返回自选/批量」嵌套条 */}
      {dynamicBoardId && dynErr && (
        <div className="flex-none border-y border-inner bg-warn-bg px-2.5 py-1 text-[11px] text-warn">
          {dynErr}
        </div>
      )}

      {/* 行标记注文（FR-06）：表头旁一行，与表内左边的强调色竖条对应；没标记就不占位 */}
      {marks && (
        <div data-wb-rownote className="flex flex-none items-baseline gap-1.5 px-3 pb-1 text-[11px] text-accent">
          <span className="truncate">标记 {marks.codes.length} 只{marks.note ? `：${marks.note}` : ''}</span>
        </div>
      )}

      <div className="relative flex min-h-0 flex-1">
        {sideVisible && side}
        <div className="flex min-w-0 flex-1 flex-col">
          <FeedGate feed={feed} loading="正在取自选…">
            {w => (
              <ScrollArea
                rootClassName="[container-type:inline-size]"
                onScroll={() => { setMenu(null) }}
              >
                {cols.length === 0 ? (
                  <div className="px-3.5 py-3 text-[12px] leading-relaxed text-muted">
                    表头里一列都没有，点「表头」加回来。
                    <button
                      type="button"
                      className="btn ml-2 h-7 px-2 text-[11.5px]"
                      onClick={() => setColsOpen(true)}
                    >
                      表头
                    </button>
                  </div>
                ) : (
                  <>
                    {/* 主列：名称——任何宽度都保留（其余列按宽度依次让位） */}
                    <table ref={tableRef} className="tbl wl-table" style={{minWidth: tableMinWidth(prefs.widths, cols)}}>
                      <colgroup>
                        {cols.map(c => <col key={c.key} style={{width: widthOf(c)}} />)}
                      </colgroup>
                      <thead className="sticky top-0 z-(--z-sticky) bg-panel">
                        <tr>
                          {cols.map(c => {
                            const sorted = effectiveSortKey === c.key
                            return (
                              <th
                                key={c.key}
                                data-key={c.key}
                                data-align={c.align}
                                aria-sort={sorted ? (prefs.sortDir === 1 ? 'ascending' : 'descending') : 'none'}
                                style={{position: 'relative'}}
                              >
                                <button
                                  type="button"
                                  onClick={() => sortBy(c.key)}
                                  title={`按${c.title}排序`}
                                  className={cn('flex w-full items-center gap-1', c.align === 'left' ? 'justify-start' : 'justify-end')}
                                >
                                  <span className="truncate">{c.title}</span>
                                  {sorted && <span className="text-[9px] text-faint">{prefs.sortDir === 1 ? '▲' : '▼'}</span>}
                                </button>
                                <span
                                  role="separator"
                                  aria-orientation="vertical"
                                  aria-label={`调整${c.title}列宽`}
                                  title="拖动改列宽，双击恢复默认"
                                  onPointerDown={e => {
                                    e.preventDefault()
                                    e.stopPropagation()
                                    freezeWidths()
                                    const startX = e.clientX
                                    const startW = watchPrefs.get().widths[c.key] || c.w
                                    // 数字列拖不出它的声明宽度（省略就是把数字看错）；名称列守 64
                                    const minW = minColumnWidth(c)
                                    let finalW = startW
                                    const move = (ev: PointerEvent) => {
                                      finalW = Math.round(Math.max(minW, Math.min(420, startW + ev.clientX - startX)))
                                      setDrag({key: c.key, w: finalW})
                                    }
                                    const up = () => {
                                      window.removeEventListener('pointermove', move)
                                      window.removeEventListener('pointerup', up)
                                      setDrag(null)
                                      if (finalW !== startW) void execute('watchlist.setWidth', {widths: {[c.key]: finalW}})
                                    }
                                    window.addEventListener('pointermove', move)
                                    window.addEventListener('pointerup', up)
                                  }}
                                  onDoubleClick={e => { e.preventDefault(); e.stopPropagation(); void execute('watchlist.setWidth', {widths: {[c.key]: null}}) }}
                                  className="absolute right-0 top-1/2 h-4 w-[10px] -translate-y-1/2 cursor-col-resize rounded-full hover:bg-field-line"
                                />
                              </th>
                            )
                          })}
                        </tr>
                      </thead>
                      <tbody>
                        {viewRows.map(r => {
                          const on = !!sel && String(sel).toLowerCase() === r.code
                          const rowMarked = marked.has(normalizeCode(r.code))
                          return (
                            <tr
                              key={r.code}
                              aria-selected={on}
                              data-wb-mark={rowMarked ? 'true' : undefined}
                              className={cn(rowMarked && ROW_MARK_CLASS)}
                              title="点击联动到同组图表"
                              onClick={() => publish(r.code, r.name)}
                              onContextMenu={e => {
                                e.preventDefault()
                                e.stopPropagation()
                                setColsOpen(false)
                                setMenu({x: e.clientX, y: e.clientY, row: r})
                              }}
                            >
                              {cols.map(c => {
                                const v = c.value(r)
                                if (c.key === 'name') {
                                  return (
                                    <td key={c.key} data-key={c.key} data-align="left" className="text-left" data-superchart-code={r.code} data-superchart-name={r.name}>
                                      <div className="flex min-w-0 flex-col justify-center leading-tight">
                                        <span className="truncate font-medium" title={r.name || r.code}>{r.name || r.code}</span>
                                        <span className="num truncate text-[10px] text-faint">{r.code}</span>
                                      </div>
                                    </td>
                                  )
                                }
                                return (
                                  <td
                                    key={c.key}
                                    data-key={c.key}
                                    data-align={c.align}
                                    className={cn(
                                      c.kind !== 'text' && 'num',
                                      c.align === 'left' && 'text-left',
                                      c.key === 'amount' && 'wl-amt',
                                      c.tone ? cellTone(c, v) : '',
                                    )}
                                  >
                                    {formatCell(c, v)}
                                  </td>
                                )
                              })}
                            </tr>
                          )
                        })}
                      </tbody>
                    </table>
                    {viewRows.length === 0 && (
                      <p className="px-3.5 py-3 text-[12px] leading-relaxed text-muted">
                        {watchlistEmptyMessage(dynamicBoardId, activeDynBoard?.name ?? dynamicBoardId, dynLoading, w.rows.length > 0)}
                      </p>
                    )}
                  </>
                )}
              </ScrollArea>
            )}
          </FeedGate>
        </div>
      </div>

      <PanelFoot
        left={data ? (
          <>
            {dynamicBoardId && activeDynBoard && (
              <span className="text-accent">{activeDynBoard.name} · </span>
            )}
            <span>{dynLoading && dynamicBoardId ? '计算中…' : `${viewRows.length} 只`}</span>
            <span className="text-up"> · 涨 {foot.up /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */}</span>
            <span className="text-down"> · 跌 {foot.down /* 非方向色：上涨/下跌家数（计数，不是单只涨跌） */}</span>
            <span className="text-flat"> · 平 {foot.flat}</span>
            <span className={foot.avg == null ? '' : dirClass(foot.avg)}> · 均 {foot.avg == null ? '—' : fmtPct(foot.avg)}</span>
          </>
        ) : ''}
        right={data ? `${asOfText(displayAsOf, displayFetchedAt)} · ${dynamicBoardId ? `${dynData.meta?.stale ? '历史回退 · ' : ''}动态板块（右键左侧板块名可编辑/固化）` : (data.providers.length ? data.providers.join(' · ') : '来源未知')}` : ''}
      />

      {colsOpen && (
        <ColumnSettings
          id={colsId}
          anchor={colsBtnRef.current}
          cols={prefs.cols}
          preset={prefs.preset}
          customPresets={prefs.customPresets}
          sidebar={prefs.sidebar}
          onApply={(next, nextPreset) => void execute('watchlist.setColumns', {columns: next, preset: nextPreset})}
          onSavePreset={(name, next) => {
            void execute<{name: string}>('watchlist.savePreset', {name, columns: next}).then(r => {
              if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
              showToast(`已存为预设「${r.result.name}」`)
            })
          }}
          onToggleSidebar={toggleSidebar}
          onClose={closeCols}
        />
      )}

      {/* 统一个股行右键菜单（自动适配固定自选分组 vs 动态板块） */}
      {menu && (
        <StockContextMenu
          x={menu.x}
          y={menu.y}
          stock={{code: menu.row.code, name: menu.row.name, price: menu.row.price}}
          groups={groups}
          isFollowed={followedSet.has(normalizeCode(menu.row.code).toLowerCase())}
          activeGroupId={!dynamicBoardId && groupId !== 0 ? groupId : 0}
          isMarked={marked.has(normalizeCode(menu.row.code))}
          onLinkCanvas={() => {
            if (link === 'none') { showToast('本格未加入联动组'); return }
            publish(menu.row.code, menu.row.name)
            showToast('已联动到同组图表')
          }}
          onOpenNewGroupPicker={() => setSinglePickerRow(menu.row)}
          onToggleMark={() => {
            const norm = normalizeCode(menu.row.code)
            const curCodes = marks?.codes ?? []
            const nextCodes = marked.has(norm) ? curCodes.filter(c => c !== norm) : [...curCodes, norm]
            if (nextCodes.length) {
              void execute('table.markRows', {panelId: panel.id, codes: nextCodes, note: marks?.note || '手动标记'})
            } else {
              void execute('table.clearMarks', {panelId: panel.id})
            }
          }}
          onExportRow={() => exportRow(menu.row)}
          onExportTable={copyTable}
          onRemoveFromGroup={() => void removeFromGroup(groupId, menu.row)}
          onRemoveWatchlist={() => removeRow(menu.row)}
          onClose={() => setMenu(null)}
        />
      )}

      {/* 左侧动态板块条目右键菜单（编辑条件 / 固化为固定分组 / 刷新 / 删除） */}
      {dynMenu && (
        <DynamicBoardContextMenu
          x={dynMenu.x}
          y={dynMenu.y}
          boardName={dynMenu.board.name}
          onEdit={() => {
            openBoardInScreener(dynMenu.board)
            void execute('nav.go', {page: 'screener'})
          }}
          onSolidify={async () => {
            try {
              const snap = await fetchSolidifySnapshot(dynMenu.board)
              setSolidifyTarget({name: snap.name, items: snap.items})
            } catch (err) {
              showToast(shortError(err, 120), {tone: 'error'})
            }
          }}
          onRefresh={() => {
            void refreshDynamicBoards(true)
            if (dynamicBoardId === dynMenu.board.id) {
              dynForceRefreshRef.current = true
              setDynReloadSeq(n => n + 1)
            }
          }}
          onDelete={() => {
            const target = dynMenu.board
            setConfirm({
              text: `删除动态板块「${target.name}」？`,
              run: async () => {
                try {
                  await deleteDynamicBoardById(target.id)
                  if (dynamicBoardId === target.id) pickGroup(0)
                  showToast(`已删除动态板块「${target.name}」`)
                } catch (err) {
                  showToast(shortError(err, 120), {tone: 'error'})
                }
              },
            })
          }}
          onClose={() => setDynMenu(null)}
        />
      )}

      {/* 分组右键：本卡只搬「删除分组」（改名/调色/上下移见回执的打磨候选） */}
      {gmenu && (
        <FloatingSurface
          open
          onClose={() => setGmenu(null)}
          anchorPoint={{x: gmenu.x, y: gmenu.y}}
          offsetPx={2}
          role="menu"
          ariaLabel={`分组「${gmenu.group.name}」的操作`}
          className="w-[170px] rounded-ctl border border-line bg-float p-1 text-[12px] shadow-float anim-float"
        >
          <div className="truncate px-2 pb-0.5 pt-1 text-[11px] text-faint">{gmenu.group.name}</div>
          <MenuItem
            onClick={() => {
              const g = gmenu.group
              setGmenu(null)
              openScopedDraftInScreener({kind: 'group', value: String(g.ID)}, `${g.name} · 筛选`)
              void execute('nav.go', {page: 'screener'})
            }}
          >
            在选股器中筛选本组
          </MenuItem>
          <MenuItem danger onClick={() => removeGroup(gmenu.group)}>删除分组</MenuItem>
        </FloatingSurface>
      )}

      {/* 批量加入（复盘版抽屉：粘贴多行/整行，可选目标分组） */}
      {batch && (
        <FloatingSurface
          open
          onClose={() => setBatch(null)}
          anchorRef={batchBtnRef}
          placement="bottom-end"
          offsetPx={4}
          role="dialog"
          ariaLabel="批量加入自选"
          onContextMenu={e => e.preventDefault()}
          className="w-[300px] overflow-y-auto rounded-ctl border border-line bg-float p-2 shadow-float anim-float"
        >
            <div className="mb-1.5 flex items-center justify-between px-0.5">
              <span className="text-[12px] font-medium">批量加入自选</span>
              <button type="button" className="ib h-6 w-6" onClick={() => setBatch(null)} aria-label="关闭批量加入">
                <X size={13} />
              </button>
            </div>
            <textarea
              autoFocus
              value={batch.text}
              onChange={e => setBatch(b => (b ? {...b, text: e.target.value} : b))}
              placeholder={BATCH_PLACEHOLDER}
              aria-label="要加入的代码或名称"
              className="field h-[120px] w-full resize-none !py-1.5 text-[11.5px] leading-[17px]"
            />
            <div className="mt-1.5 flex items-center gap-1.5">
              <select
                value={batch.group}
                onChange={e => setBatch(b => (b ? {...b, group: e.target.value} : b))}
                aria-label="加入哪个分组"
                className="field h-7 min-w-0 flex-1 !px-1.5 text-[11.5px]"
              >
                <option value="">只加自选</option>
                {groups.map(g => <option key={g.ID} value={g.ID}>{g.name}</option>)}
              </select>
              <button
                type="button"
                className="btn btn-pri h-7 flex-none px-2.5 text-[11.5px]"
                disabled={batch.busy || !batch.text.trim()}
                onClick={() => void submitBatch()}
              >
                {batch.busy ? '加入中…' : '加入'}
              </button>
            </div>
            {batch.note && (
              <p className={cn('mt-1.5 text-[11px]', batch.error ? 'text-[var(--red)]' : 'text-muted')}>{batch.note}</p>
            )}
        </FloatingSurface>
      )}

      {/* 删除确认（面板内，盖住容器内容） */}
      {confirm && (
        <div className="absolute inset-0 z-40 flex items-center justify-center bg-black/30 p-4">
          <div role="alertdialog" aria-modal="true" className="w-full max-w-[300px] rounded-panel border border-line bg-panel p-3 shadow-float anim-pop">
            <p className="text-[12.5px] leading-relaxed">{confirm.text}</p>
            <div className="mt-3 flex justify-end gap-1.5">
              <button type="button" autoFocus className="btn h-7 px-2.5 text-[12px]" onClick={() => setConfirm(null)}>取消</button>
              <button type="button" className="btn h-7 px-2.5 text-[12px] text-[var(--red)]" onClick={() => void runConfirm()}>确定</button>
            </div>
          </div>
        </div>
      )}

      {/* 当前分组（无障碍 + 供验收脚本读；视觉上就是左侧栏的选中态） */}
      <span className="sr-only" data-watchlist-group={groupId}>{activeGroup?.name ?? '全部'}</span>
      {activeGroup === undefined && groupId !== 0 && (
        <span className="sr-only" data-watchlist-group-missing="true" />
      )}
      <BulkWatchlistPicker
        open={solidifyTarget !== null}
        items={solidifyTarget?.items ?? []}
        title={`固化动态板块「${solidifyTarget?.name ?? ''}」为固定分组`}
        defaultNewGroupName={solidifyTarget?.name ?? ''}
        onClose={() => setSolidifyTarget(null)}
      />
      <BulkWatchlistPicker
        open={singlePickerRow !== null}
        items={singlePickerRow ? [{code: singlePickerRow.code, name: singlePickerRow.name, price: singlePickerRow.price ?? undefined}] : []}
        title={`将「${singlePickerRow?.name ?? ''}」加入新分组`}
        onClose={() => setSinglePickerRow(null)}
      />
    </div>
  )
}

function SideItem({active, name, dot, n, avg, onClick, onMenu}: {
  active: boolean
  name: string
  dot?: string
  n: number
  avg: number | undefined
  onClick: () => void
  onMenu?: (e: ReactMouseEvent<HTMLButtonElement>) => void
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      onContextMenu={onMenu}
      aria-current={active ? 'true' : undefined}
      className={cn(
        'flex h-7 w-full items-center gap-1.5 rounded-[6px] px-1.5 text-left text-[12px]',
        active ? 'bg-row-on font-medium text-fg' : 'text-muted hover:bg-hover',
      )}
    >
      {dot
        ? <span className="h-1.5 w-1.5 flex-none rounded-full" style={{background: dot}} />
        : <span className="h-1.5 w-1.5 flex-none" />}
      <span className="min-w-0 flex-1 truncate">{name}</span>
      <span className="num flex-none text-[10.5px] text-faint">{n}</span>
      <span className={cn('num w-10 flex-none text-right text-[10.5px]', dirClass(avg ?? null))}>{avg == null ? '—' : fmtPct(avg)}</span>
    </button>
  )
}

function MenuItem({children, onClick, danger}: {
  children: ReactNode
  onClick: () => void
  danger?: boolean
}) {
  return (
    <button
      type="button"
      role="menuitem"
      onClick={onClick}
      className={cn(
        'flex h-7 w-full items-center gap-2 rounded-[6px] px-2 text-left hover:bg-hover',
        danger ? 'text-[var(--red)]' : 'text-fg',
      )}
    >
      {children}
    </button>
  )
}
