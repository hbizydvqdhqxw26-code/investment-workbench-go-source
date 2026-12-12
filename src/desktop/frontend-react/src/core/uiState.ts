import {localStamp} from '../lib/format'
import {canvasSpace, readCanvasViewport} from './canvasSpace'
import {GRID, activeLayout, app, panelLink, panelSector, panelSymbol} from './appState'
import {libraryCollapsed} from './library'
import {maximize} from './maximize'
import {getPanelDef, toPacket} from './panels'
import {stage, stageClosed} from './stage'
import {createStore} from './store'

// 界面状态（规范 v3 §1 第 3 条）：模型「看屏幕」的主要方式，比截图准、省 token。

/** 不进命令表的瞬时界面状态：指针停在哪个容器、当前选中的容器。
 *  点选组件填哪一格不由它决定（复盘版：数组里第一个空白容器，见 core/library.ts firstBlank）。 */
export const pointer = createStore<{hoverPanel: string | null; peekPanel: string | null; selectedPanel: string | null}>(
  {hoverPanel: null, peekPanel: null, selectedPanel: null},
)

/** 选中画布上一格（空值 = 取消选中）。界面动作也走一条命令，模型调同一份。 */
export function selectPanel(id: string | null): void {
  pointer.set(s => (s.selectedPanel === id ? s : {...s, selectedPanel: id}))
}

/** 表格行标记（FR-06，WB-CHART-ANNOTATION）：独立于联动选中的视图状态，按（归一后的）代码匹配。
 *  不存档、不进布局；换掉这张表的标记就被下一轮 markRows 整份替换。 */
export interface RowMarkState {codes: string[]; note?: string; at: string}
export const rowMarks = createStore<Record<string, RowMarkState>>({})

export function markRowsOf(panelId: string): RowMarkState | null {
  return rowMarks.get()[panelId] ?? null
}

export function setRowMarks(panelId: string, next: RowMarkState | null): void {
  rowMarks.set(s => {
    const copy = {...s}
    if (next) copy[panelId] = next
    else delete copy[panelId]
    return copy
  })
}

/** 标记行的呈现：首格左边一条强调色竖条（inset 阴影不占布局），与联动选中的整行底色各说各话。
 *  四个表格视图共用这一处，别各画各的。 */
export const ROW_MARK_CLASS = '[&>td:first-child]:shadow-[inset_2px_0_0_var(--color-accent)]'

/** 光标同步（FR-07）：视图状态，不存档、不进撤销。`time` 只作用分时类、`day` 只作用日K，
 *  不跨周期换算；用户移动鼠标即退出（各视图自己清）。`nonce` 让同一时刻再调一次也能触发重放。 */
export interface CursorSyncState {time: string | null; day: string | null; nonce: number}
export const cursorSync = createStore<CursorSyncState>({time: null, day: null, nonce: 0})

export function setCursorSync(next: {time?: string | null; day?: string | null}): void {
  cursorSync.set(s => ({
    time: next.time !== undefined ? next.time : s.time,
    day: next.day !== undefined ? next.day : s.day,
    nonce: s.nonce + 1,
  }))
}

export function clearCursorSync(): void {
  const s = cursorSync.get()
  if (s.time == null && s.day == null) return
  cursorSync.set({time: null, day: null, nonce: s.nonce + 1})
}

/** 图表的可见窗口（FR-05 快照口径）：DayKView 把 dataZoom 的 start/end 写进来，
 *  dayk 的 getSnapshot 据此导出「当前可见窗口」以及其上的指标值；不存档、不进撤销。 */
export interface ChartViewState {start: number; end: number}
export const chartView = createStore<Record<string, ChartViewState>>({})

export function setChartView(panelId: string, view: ChartViewState | null): void {
  chartView.set(s => {
    const prev = s[panelId]
    if (!view) {
      if (!prev) return s
      const next = {...s}
      delete next[panelId]
      return next
    }
    if (prev && prev.start === view.start && prev.end === view.end) return s
    return {...s, [panelId]: view}
  })
}

export function chartViewOf(panelId: string): ChartViewState | null {
  return chartView.get()[panelId] ?? null
}

/** 展台窗口（FR-04）：位置/大小/最小化纳入 store 快照（getUiState 读给模型），
 *  随本机视图状态持久化；x/y 为 null 时由 StageHost 按画布位置自动落。 */
export interface StageWindowState {x: number | null; y: number | null; w: number; h: number; minimized: boolean}
const STAGE_VIEW_KEY = 'wb.stageView.v1'

function readStageWindow(): StageWindowState {
  const fallback: StageWindowState = {x: null, y: null, w: 720, h: 520, minimized: false}
  try {
    const raw = typeof localStorage === 'undefined' ? null : localStorage.getItem(STAGE_VIEW_KEY)
    const d = raw ? (JSON.parse(raw) as Partial<StageWindowState>) : null
    if (!d) return fallback
    const n = (v: unknown, dv: number | null) => (typeof v === 'number' && Number.isFinite(v) ? v : dv)
    return {
      x: n(d.x, null),
      y: n(d.y, null),
      w: Math.max(320, n(d.w, 720) ?? 720),
      h: Math.max(220, n(d.h, 520) ?? 520),
      minimized: d.minimized === true,
    }
  } catch {
    return fallback
  }
}

export const stageView = createStore<StageWindowState>(readStageWindow())

export function setStageView(patch: Partial<StageWindowState>): void {
  stageView.set(s => {
    const next = {...s, ...patch}
    try {
      if (typeof localStorage !== 'undefined') localStorage.setItem(STAGE_VIEW_KEY, JSON.stringify(next))
    } catch {
      // 存不下不影响窗口本身
    }
    return next
  })
}

/** 指而不挪（《AI展台》FR-01）：排队逐个点亮，同一时间只亮一处；出视野的目标记成边缘小标。 */
export interface PointRequest {panelId: string; note?: string}
export interface PointMarker {id: number; panelId: string; label: string; note?: string; dir: 'up' | 'down' | 'left' | 'right'}

export const pointQueue = createStore<PointRequest[]>([])
export const pointFlash = createStore<PointRequest | null>(null)
export const pointMarkers = createStore<PointMarker[]>([])

let pointSeq = 0

export function enqueuePoint(panelId: string, note?: string): void {
  pointQueue.set(q => [...q, {panelId, note}])
}

export function shiftPointQueue(): PointRequest | null {
  const q = pointQueue.get()
  if (!q.length) return null
  pointQueue.set(q.slice(1))
  return q[0] ?? null
}

export function addPointMarker(m: Omit<PointMarker, 'id'>): void {
  pointSeq += 1
  const id = pointSeq
  pointMarkers.set(list => [...list, {...m, id}])
}

export function removePointMarker(id: number): void {
  pointMarkers.set(list => list.filter(m => m.id !== id))
}

export function getUiState() {
  const s = app.get()
  const layout = activeLayout(s)
  const onCanvas = s.page === 'board'
  // 画布空间与容器清单用同一份矩形算：空位 = 压紧后内容最低处以下、没被任何容器占着的整宽区域。
  // 空白容器（type 为空）也占格子，所以它不会被算成空位——「容器在、组件空」与「格子空」是两回事。
  const space = canvasSpace(layout.items, GRID.cols, GRID.rows)
  const panels = layout.items.map(it => {
    const p = s.panels[it.i]
    const def = p && p.type ? getPanelDef(p.type) : undefined
    // 未知与真实空不能互换（WB-030）：state 把三种情况分开——
    //   blank   = 空白容器（type 为 null，还没放组件，有 params 槽）
    //   unknown = 类型未注册（旧档/新版本组件），渲染层按坏格处理
    //   missing = 格子在、容器实例不在（不该出现，出现了要能看出来）
    const state = !p ? 'missing' : !p.type ? 'blank' : def ? 'ok' : 'unknown'
    return {
      id: it.i,
      type: p ? p.type : 'unknown',
      title: !p ? '未知组件' : !p.type ? '空白容器' : (def?.title ?? p.type),
      state,
      params: p?.params ?? {},
      grid: {x: it.x, y: it.y, w: it.w, h: it.h},
      link: p ? panelLink(p) : null,
      symbol: p ? panelSymbol(p, s) : null,
      sector: p ? panelSector(p, s) : null,
      referenced: s.composerRefs.includes(it.i),
      /** 解读槽（panel.setNote 写入）；by = user / ai */
      note: p?.note ?? null,
      snapshot: p && def ? toPacket(def.snapshot(p)) : null,
    }
  })
  return {
    // 与包内 fetched_at 同一写法（本地全日期）；不用 UTC 的 ISO，免得模型把 06:10 读成 22:10
    time: localStamp(),
    page: s.page,
    theme: s.theme,
    // 侧栏常驻（R-WB-194）：open=false 是收起成窄条，不是不存在；mode/width 让模型读得准
    aiSidebar: {open: s.aiOpen, mode: s.aiOpen ? 'expanded' : 'rail', width: s.aiWidth, tab: s.aiTab},
    layout: {
      id: layout.id,
      title: layout.title,
      available: s.layouts.map(l => ({id: l.id, title: l.title})),
      visible: onCanvas,
      /** 本布局的四组联动标的（换布局就换一组） */
      links: Object.fromEntries(Object.entries(layout.links).map(([id, g]) => [id, {symbol: g.symbol, sector: g.sector}])),
    },
    /** 画布空间（R-WB-194 更正，R-WB-212 起按压缩后的事实）：画布用库的纵向压紧，
     *  容器都升到撞上别人为止，空位只剩内容最低处以下的整宽区域——不再报合并后的空格矩形
     *  （那种「空 N 格」不等于放得下组件，R-WB-211 的现场就是被它带偏的）。 */
    canvas: {
      visible: onCanvas,
      cols: space.cols,
      /** 网格现在几行：至少 24（初始可视高），容器落得更低就向下长 */
      rows: space.rows,
      /** 压缩后内容占到的最下一行；画布上没有容器时为 0 */
      contentRows: space.contentRows,
      occupiedCells: space.occupiedCells,
      /** 压缩后内容之下、初始可视区以内还剩几行整宽（0 = 可视区已铺满）；
       *  判断「放得下几个」要按组件缺省宽高除一下，别拿行数当空位数 */
      freeRowsInView: space.freeRowsInView,
      /** 格子里有容器但组件空（type 为空）——不是空位 */
      blankPanels: panels.filter(p => p.state === 'blank').map(p => p.id),
      /** 容器类型未注册 */
      unknownPanels: panels.filter(p => p.state === 'unknown').map(p => p.id),
      /** 格子在、容器实例不在 */
      missingPanels: panels.filter(p => p.state === 'missing').map(p => p.id),
      /** 屏幕上现在滚到哪；算不出时 {ok:false, unknown:'原因'}，不填 0 */
      viewport: readCanvasViewport(space.rows, GRID.rows),
    },
    panels,
    selection: s.selection,
    /** 当前整窗放大的容器 id；null = 没开。放大器只改 UI，不改布局（WB-PORT-10）。 */
    maximizedPanelId: maximize.get().panelId,
    pointer: pointer.get().hoverPanel,
    /** 当前选中的容器（高亮用；点选组件不按它挑落点） */
    selectedPanel: pointer.get().selectedPanel,
    /** 组件库收起状态：只按存档里的开关（卡 1：照复盘版，不按窗口宽度推断） */
    library: {collapsed: libraryCollapsed(layout)},
    composerRefs: s.composerRefs,
    /** 「AI 动我的画布」档位（FR-07）：模型据此选做法（讲解走 panel.point / 展台） */
    /** 各图当前可见窗口（dataZoom 百分比）：dayk 快照的「当前可见窗口」读取同一份 */
    chartView: chartView.get(),
    /** AI 展台（不存档的临时布局）：开着时报内容，关着时报最近一次定义还在不在（消息里可重开） */
    stage: stageSummary(),
  }
}

function stageSummary() {
  const st = stage.get()
  if (!st) {
    const closed = stageClosed.get()
    return {
      open: false,
      lastClosed: closed ? {title: closed.title, cells: closed.cells.length, messageId: closed.messageId ?? null} : null,
    }
  }
  return {
    open: true,
    id: st.id,
    title: st.title,
    createdBy: st.createdBy,
    messageId: st.messageId ?? null,
    openedAt: st.openedAt,
    /** 展台窗口（位置/大小/最小化）：与界面上的浮窗同一份状态 */
    window: stageView.get(),
    links: Object.fromEntries(Object.entries(st.links).map(([g, v]) => [g, {symbol: v.symbol?.code ?? null}])),
    panels: st.items.map(it => {
      const p = st.panels[it.i]
      const def = p?.type ? getPanelDef(p.type) : undefined
      return {
        id: it.i,
        type: p?.type ?? null,
        title: def?.title ?? p?.type ?? '空白容器',
        symbol: p ? panelSymbol(p, app.get()) : null,
        link: p ? panelLink(p) : null,
        grid: {x: it.x, y: it.y, w: it.w, h: it.h},
        note: p?.note ?? null,
        snapshot: p && def ? toPacket(def.snapshot(p)) : null,
      }
    }),
  }
}

export type UiState = ReturnType<typeof getUiState>
