// 逐数量布局原型（R-WB-034）：独立可交互对照页，不改生产 src、不接命令层布局实现。
//
// 页面只做一件事：点「添加一格」——没有目标格、没有方向/模式选择。
// 候选 A/B/C、后续策略 S1/S2、同数量结构都是待实测的候选，不是需求。
// 换位与空白只在画布上取样，不改添加序列与移动量。
//
// v2：1–9 格；画布样本用冻结版实测矩形（1366 默认 742×720、1920 默认 1152×1032）；
// 同数量结构先列生产模板，再补纯添加序列，同形只算一种；几何失败与内容不可用分开显示。

import {useEffect, useMemo, useRef, useState} from 'react'
import {app, blankLinks, type PanelInstance} from '../../src/core/appState'
import {getPanelDef} from '../../src/core/panels'
import '../../src/panels'
import '../../src/commands'
import {GRID_TEMPLATES} from '../../src/commands/canvas'
import {
  addPlaced,
  allStructures,
  BLANK_MODES,
  CANDIDATES,
  CANVAS_SAMPLES,
  COMP_META,
  COMPS,
  FIT_LABEL,
  fitOf,
  isBlankAt,
  makeMove,
  MAX_CELLS,
  pxRect,
  rotateComp,
  selfCheck,
  shapeKey,
  signed,
  STRATEGIES,
  structureCheck,
  structuresFor,
  worstFit,
  type BlankMode,
  type Candidate,
  type CellFit,
  type Comp,
  type Move,
  type Placed,
  type Rect,
  type Size,
  type Strategy,
  type Structure,
} from './geometry'

const PROTO_LAYOUT = 'proto-layout-counts'

/** 九格用同一组现役组件轮换：日K、盘口、自选、日K、盘口、自选…… */
const PANELS: Record<string, PanelInstance> = Object.fromEntries(
  Array.from({length: MAX_CELLS}, (_, i) => {
    const id = `c${i + 1}`
    return [id, {id, type: COMPS[i % COMPS.length] as Comp, link: '1'} satisfies PanelInstance] as [string, PanelInstance]
  }),
)

/** 换位时按组件类型取同一份面板定义，避免为每种组合再造实例。 */
const PANEL_BY_COMP = Object.fromEntries(COMPS.map((c, i) => [c, PANELS[`c${i + 1}`]])) as Record<Comp, PanelInstance>

// 组件读 panelSymbol：种一份只属于原型的布局与联动组，九个格都跟随贵州茅台。
const SEED_LINKS = blankLinks()
SEED_LINKS['1'] = {symbol: {code: 'sh600519', name: '贵州茅台', type: 'stock'}, sector: null}

app.set(s => ({
  ...s,
  page: 'board' as const,
  activeLayout: PROTO_LAYOUT,
  layouts: [
    {
      id: PROTO_LAYOUT,
      title: '逐数量布局原型',
      items: Object.keys(PANELS).map((id, i) => ({i: id, x: 0, y: i * 4, w: 12, h: 4})),
      links: SEED_LINKS,
    },
  ],
  panels: PANELS,
  composerRefs: [],
}))

type Step = {
  n: number
  added: Placed
  moves: Move[]
  before: Placed[]
  canvas: Size
  undone: boolean
}

type ViewCell = {id: string; base: Comp; comp: Comp; rect: Rect; blank: boolean}

type View = {
  id: string
  label: string
  detail: string
  ids: string[]
  baseComps: Comp[]
  rects: Rect[]
  n: number
}

const EASE = 'cubic-bezier(.23,1,.32,1)'
const CELL_TRANSITION = `left .22s ${EASE}, top .22s ${EASE}, width .22s ${EASE}, height .22s ${EASE}`

/** ?canvas=742x720 把画布固定成实测的生产矩形；不传则铺满本页剩余空间。 */
function parseCanvasQuery(): Size | null {
  const raw = new URLSearchParams(window.location.search).get('canvas') || ''
  const m = /^(\d+)x(\d+)$/i.exec(raw)
  if (!m) return null
  const w = Number(m[1])
  const h = Number(m[2])
  return w > 0 && h > 0 ? {w, h} : null
}
const QUERY_CANVAS = parseCanvasQuery()
const QUERY_RAW = new URLSearchParams(window.location.search).get('canvas') || ''
const QUERY_BAD = QUERY_RAW !== '' && !QUERY_CANVAS
const INITIAL_SAMPLE = QUERY_CANVAS ? CANVAS_SAMPLES.find(s => s.w === QUERY_CANVAS.w && s.h === QUERY_CANVAS.h) : undefined

function Cell({cell, size, fresh}: {cell: ViewCell; size: Size; fresh: boolean}) {
  const px = pxRect(cell.rect, size)
  const meta = COMP_META[cell.comp]
  const def = cell.blank ? null : getPanelDef(cell.comp)
  const panel = cell.blank ? null : PANEL_BY_COMP[cell.comp]
  const fit = cell.blank ? 'ok' : fitOf(cell.comp, px)
  const title = cell.blank ? '空白容器' : (def?.title ?? cell.comp)
  return (
    <div
      className={'absolute' + (fresh ? ' proto-cell-new' : '')}
      style={{left: px.left, top: px.top, width: px.width, height: px.height, transition: CELL_TRANSITION}}
    >
      <section
        className="panel"
        data-cell={cell.id}
        data-comp={cell.blank ? '' : cell.comp}
        data-blank={cell.blank ? '1' : '0'}
        aria-label={`${cell.id} ${title}`}
        title={
          cell.blank
            ? `${cell.id} · 空白容器 · ${cell.rect.w}×${cell.rect.h} @ ${cell.rect.x},${cell.rect.y} · ${Math.round(px.width)}×${Math.round(px.height)}px`
            : `${cell.id} · ${title} · ${cell.rect.w}×${cell.rect.h} @ ${cell.rect.x},${cell.rect.y} · ${Math.round(px.width)}×${Math.round(px.height)}px · 最小 ${meta.minW}×${meta.minH}`
        }
      >
        <header className="flex h-[38px] flex-none items-center justify-between gap-2 pr-2 pl-2.5">
          <div className="flex min-w-0 items-baseline gap-2 whitespace-nowrap">
            <span className="flex-none text-[13px] font-semibold">{title}</span>
            <span className="num truncate text-[11px] text-faint">
              {cell.id} · {cell.rect.w}×{cell.rect.h} @ {cell.rect.x},{cell.rect.y}
            </span>
          </div>
          {!cell.blank && fit !== 'ok' && (
            <span
              className="flex-none rounded-full bg-warn-bg px-1.5 text-[10.5px] leading-[18px] font-medium text-warn"
              title={
                fit === 'small'
                  ? `小于组件最小尺寸 ${meta.minW}×${meta.minH}px`
                  : `高于最小尺寸，但已到实测临界（日K 标题行与图例相碰，约 <${meta.tightW}px）`
              }
            >
              {FIT_LABEL[fit]}
            </span>
          )}
        </header>
        {cell.blank ? (
          // 与生产空白容器同文案、同「内容靠上，余高留底部」（PanelFrame.tsx）
          <div className="flex min-h-0 flex-1 flex-col items-start gap-1.5 overflow-hidden px-3.5 pt-1 pb-2">
            <p className="text-[13px] font-medium">空白容器</p>
            <p className="text-[12px] leading-relaxed text-muted">从左侧组件库拖进来，或在这里选一个组件</p>
          </div>
        ) : (
          <div className="flex min-h-0 flex-1 flex-col">
            {def && panel && <def.View panel={panel} />}
          </div>
        )}
      </section>
    </div>
  )
}

function moveParts(m: Move): string[] {
  const parts: string[] = []
  if (m.dx) parts.push(`x ${signed(m.dx)} 格`)
  if (m.dy) parts.push(`y ${signed(m.dy)} 格`)
  if (m.dw) parts.push(`宽 ${signed(m.dw)} 格`)
  if (m.dh) parts.push(`高 ${signed(m.dh)} 格`)
  return parts
}

function moveTitle(m: Move): string {
  const px = `像素：Δx ${Math.round(m.pxDx)} · Δy ${Math.round(m.pxDy)} · Δw ${Math.round(m.pxDw)} · Δh ${Math.round(m.pxDh)}`
  return `${px}（当时画布 ${m.canvas.w}×${m.canvas.h}）`
}

function fitText(c: CellFit): string {
  return `${Math.round(c.width)}×${Math.round(c.height)} ${FIT_LABEL[c.fit]}`
}

export function Prototype() {
  const [candidate, setCandidate] = useState<Candidate>('A')
  const [strategy, setStrategy] = useState<Strategy>('S1')
  const [placed, setPlaced] = useState<Placed[]>([])
  const [steps, setSteps] = useState<Step[]>([])
  const [past, setPast] = useState<Placed[][]>([])
  const [canvas, setCanvas] = useState<Size>({w: 0, h: 0})
  const [fresh, setFresh] = useState<string | null>(null)
  const [note, setNote] = useState(QUERY_BAD ? 'canvas 参数格式为「宽x高」（如 742x720）；926/1336 是已作废的估算值' : '')
  const [rotation, setRotation] = useState(0)
  const [blank, setBlank] = useState<BlankMode>('none')
  const [sampleId, setSampleId] = useState<string>(
    INITIAL_SAMPLE ? INITIAL_SAMPLE.id : QUERY_CANVAS ? 'custom' : 'fit',
  )
  const [custom, setCustom] = useState<Size | null>(QUERY_CANVAS)
  const [count, setCount] = useState(3)
  const [previewId, setPreviewId] = useState<string | null>(null)
  const boxRef = useRef<HTMLDivElement>(null)
  const check = useMemo(() => selfCheck(GRID_TEMPLATES), [])
  const all = useMemo(() => allStructures(GRID_TEMPLATES), [])

  useEffect(() => {
    const el = boxRef.current
    if (!el) return
    const ro = new ResizeObserver(([e]) =>
      setCanvas({w: Math.round(e.contentRect.width), h: Math.round(e.contentRect.height)}),
    )
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  useEffect(() => {
    if (!fresh) return
    const t = window.setTimeout(() => setFresh(null), 260)
    return () => window.clearTimeout(t)
  }, [fresh])

  const resetWith = (msg: string) => {
    setPlaced([])
    setSteps([])
    setPast([])
    setFresh(null)
    setPreviewId(null)
    setNote(msg)
  }

  const add = () => {
    if (placed.length >= MAX_CELLS) return
    setPreviewId(null)
    const before = placed
    const next = addPlaced(before, candidate, strategy)
    const added = next[next.length - 1]
    const moves = before.map(b => makeMove(b, next.find(x => x.id === b.id)!, canvas))
    setPast(p => [...p, before])
    setPlaced(next)
    setSteps(s => [...s, {n: next.length, added, moves, before, canvas, undone: false}])
    setFresh(added.id)
    setNote('')
    setCount(next.length)
  }

  const undo = () => {
    if (!past.length) return
    setPreviewId(null)
    const prev = past[past.length - 1]
    setPast(p => p.slice(0, -1))
    setPlaced(prev)
    setFresh(null)
    if (prev.length) setCount(prev.length)
    setSteps(s => {
      let k = -1
      for (let i = s.length - 1; i >= 0; i--) if (!s[i].undone) { k = i; break }
      return k < 0 ? s : s.map((x, i) => (i === k ? {...x, undone: true} : x))
    })
  }

  const chooseCandidate = (c: Candidate) => {
    if (c === candidate) return
    setCandidate(c)
    resetWith(placed.length ? `切换候选 ${c}，序列已重置` : '')
  }

  const chooseStrategy = (s: Strategy) => {
    if (s === strategy) return
    setStrategy(s)
    resetWith(placed.length ? `切换策略 ${s}，序列已重置` : '')
  }

  /** 自动化取证用：等价于连点 N 次「添加一格」，一步不跳。 */
  const runSeries = (c: Candidate, s: Strategy, n: number) => {
    let p: Placed[] = []
    const st: Step[] = []
    const ps: Placed[][] = []
    for (let i = 1; i <= Math.min(n, MAX_CELLS); i++) {
      const before = p
      const next = addPlaced(before, c, s)
      ps.push(before)
      st.push({
        n: next.length,
        added: next[next.length - 1],
        moves: before.map(b => makeMove(b, next.find(x => x.id === b.id)!, canvas)),
        before,
        canvas,
        undone: false,
      })
      p = next
    }
    setCandidate(c)
    setStrategy(s)
    setPlaced(p)
    setPast(ps)
    setSteps(st)
    setFresh(null)
    setNote('')
    setPreviewId(null)
    if (p.length) setCount(p.length)
  }

  const applyCanvas = (w: number, h: number) => {
    if (!(w > 0) || !(h > 0)) {
      setSampleId('fit')
      return
    }
    const match = CANVAS_SAMPLES.find(s => s.w === w && s.h === h)
    if (match) {
      setSampleId(match.id)
      return
    }
    setCustom({w, h})
    setSampleId('custom')
  }

  const preview = previewId ? all.find(s => s.id === previewId) ?? null : null
  const sample = CANVAS_SAMPLES.find(s => s.id === sampleId)
  const fixed = sample ? {w: sample.w, h: sample.h} : sampleId === 'custom' && custom ? custom : null

  const view: View = preview
    ? {
        id: preview.id,
        label: preview.label,
        detail: preview.detail,
        ids: preview.cells.map((_, i) => `p${i + 1}`),
        // 对照结构按 日K → 盘口 → 自选 的顺序填组件，换位样本再循环
        baseComps: preview.cells.map((_, i) => COMPS[i % COMPS.length]),
        rects: preview.cells,
        n: preview.n,
      }
    : {
        id: 'live',
        label: '当前序列',
        detail: `${CANDIDATES.find(c => c.id === candidate)!.label} · ${STRATEGIES.find(s => s.id === strategy)!.label}`,
        ids: placed.map(p => p.id),
        baseComps: placed.map(p => p.comp),
        rects: placed.map(p => p.rect),
        n: placed.length,
      }

  const cells: ViewCell[] = view.rects.map((rect, i) => {
    const base = view.baseComps[i]
    return {
      id: view.ids[i],
      base,
      comp: rotateComp(base, rotation),
      rect,
      blank: isBlankAt(i, view.rects.length, blank),
    }
  })

  const viewCells = view.rects.map((rect, i) => ({id: view.ids[i], rect}))
  const worst = viewCells.length
    ? (Object.fromEntries(COMPS.map(c => [c, worstFit(c, viewCells, canvas)])) as Record<Comp, CellFit>)
    : null

  const structures = useMemo(() => structuresFor(count, GRID_TEMPLATES), [count])
  const structureChecks = useMemo(
    () => structures.map(s => ({s, c: structureCheck(s, canvas)})),
    [structures, canvas],
  )
  const liveShape = placed.length ? shapeKey(placed.map(p => p.rect)) : ''

  const state = () => ({
    candidate,
    strategy,
    rotation,
    blank,
    sampleId,
    canvas,
    placed,
    steps,
    display: cells,
    preview: preview ? {id: preview.id, label: preview.label, n: preview.n, cells: preview.cells} : null,
    check,
    structures: structureChecks.map(({s, c}) => ({...s, check: c})),
  })

  // 取证脚本的入口；每次渲染更新闭包，脚本拿到的是当前状态。
  useEffect(() => {
    window.__layoutCounts = {
      add,
      undo,
      reset: () => resetWith(''),
      chooseCandidate,
      chooseStrategy,
      run: runSeries,
      setRotation,
      setBlank,
      setCanvas: applyCanvas,
      preview: (id: string | null) => {
        const s = id ? all.find(x => x.id === id) : null
        if (s) setCount(s.n)
        setPreviewId(id)
      },
      structures: (n: number) => structuresFor(n, GRID_TEMPLATES).map(s => ({...s, check: structureCheck(s, canvas)})),
      state,
      selfCheck,
    }
  })

  const cand = CANDIDATES.find(c => c.id === candidate)!
  const strat = STRATEGIES.find(s => s.id === strategy)!

  return (
    <div className="flex h-full flex-col bg-bg text-fg">
      <header className="flex h-12 flex-none items-center gap-3 border-b border-line bg-panel px-3">
        <div className="flex items-baseline gap-2 whitespace-nowrap">
          <span className="text-[13px] font-semibold">逐数量布局原型</span>
          <span className="text-[11px] text-faint">纯添加 · 12×24 · 同组组件 · 1–9 格</span>
        </div>
        <div className="mx-1 h-5 w-px bg-line" />
        <span className="text-[11.5px] text-muted">三格候选</span>
        <div className="seg" role="group" aria-label="三格候选">
          {CANDIDATES.map(c => (
            <button key={c.id} type="button" aria-pressed={c.id === candidate} title={c.hint} onClick={() => chooseCandidate(c.id)}>
              {c.label}
            </button>
          ))}
        </div>
        <span className="text-[11.5px] text-muted">后续策略</span>
        <div className="seg" role="group" aria-label="后续策略">
          {STRATEGIES.map(s => (
            <button key={s.id} type="button" aria-pressed={s.id === strategy} title={s.hint} onClick={() => chooseStrategy(s.id)}>
              {s.label}
            </button>
          ))}
        </div>
        <div className="ml-auto flex items-center gap-2">
          <span className="num text-[11px] text-faint">画布 {canvas.w}×{canvas.h}</span>
          <button className="btn disabled:pointer-events-none disabled:opacity-40" type="button" onClick={undo} disabled={!past.length}>
            撤销第 {placed.length} 格
          </button>
          <button
            className="btn disabled:pointer-events-none disabled:opacity-40"
            type="button"
            onClick={() => resetWith('')}
            disabled={!placed.length && !steps.length}
          >
            重置序列
          </button>
          <button
            className="btn border-btn bg-btn text-btn-fg disabled:pointer-events-none disabled:opacity-40"
            type="button"
            onClick={add}
            disabled={placed.length >= MAX_CELLS}
          >
            ＋ 添加一格
          </button>
        </div>
      </header>

      <div className="flex min-h-0 flex-1">
        <aside className="flex w-[360px] flex-none flex-col border-r border-line bg-panel">
          <div className="flex-none border-b border-line px-3 py-2.5">
            <p className="text-[12.5px] font-medium">
              {preview ? `对照 ${view.n} 格 · ${preview.label}` : `当前 ${placed.length} 格 · ${cand.label} · ${strat.label}`}
            </p>
            <p className="mt-1 text-[11px] leading-relaxed text-faint">
              {preview ? preview.detail : cand.hint}
            </p>
            {!preview && <p className="mt-0.5 text-[11px] leading-relaxed text-faint">{strat.hint}</p>}
            {note && <p className="mt-1 text-[11px] text-warn">{note}</p>}
          </div>

          <div className="flex flex-none flex-col gap-1.5 border-b border-line px-3 py-2">
            <div className="flex items-center gap-1.5">
              <label className="flex min-w-0 flex-1 items-center gap-1.5 text-[11px] text-muted">
                <span className="flex-none">画布样本</span>
                <select
                  aria-label="画布样本"
                  className="min-w-0 flex-1 rounded-[6px] border border-line bg-panel px-1.5 py-1 text-[11px] text-fg"
                  value={sampleId}
                  onChange={e => setSampleId(e.target.value)}
                >
                  <option value="fit">本页自适应</option>
                  {CANVAS_SAMPLES.map(s => (
                    <option key={s.id} value={s.id} title={s.state}>
                      {s.label} {s.w}×{s.h}
                    </option>
                  ))}
                  {custom && !CANVAS_SAMPLES.some(s => s.w === custom.w && s.h === custom.h) && (
                    <option value="custom">自定义 {custom.w}×{custom.h}</option>
                  )}
                </select>
              </label>
              <button
                className="btn flex-none"
                type="button"
                onClick={() => setRotation(r => (r + 1) % COMPS.length)}
                title="只改画布上组件的显示位置（日K→盘口→自选），不改添加序列、几何与移动量"
              >
                换位 ×{rotation}
              </button>
            </div>
            <p className="truncate text-[10.5px] text-faint" title={sample ? sample.state : '不固定，随本页剩余空间'}>
              {sample ? `${sample.state} · 实测` : '不固定，随本页剩余空间'}
            </p>
            <div className="flex items-center gap-1.5">
              <span className="flex-none text-[11px] text-muted">空白样本</span>
              <div className="seg" role="group" aria-label="空白容器样本">
                {BLANK_MODES.map(m => (
                  <button key={m.id} type="button" aria-pressed={m.id === blank} onClick={() => setBlank(m.id)}>
                    {m.label}
                  </button>
                ))}
              </div>
              <span className="text-[10.5px] text-faint">只改展示</span>
            </div>
          </div>

          {preview && (
            <div className="flex flex-none items-center gap-2 border-b border-line bg-tile px-3 py-1.5">
              <p className="min-w-0 flex-1 text-[11px] text-muted">
                对照视图不记录步骤；换位/空白仍可叠加取样。
              </p>
              <button className="btn flex-none" type="button" onClick={() => setPreviewId(null)}>
                返回序列
              </button>
            </div>
          )}

          <div className="min-h-0 flex-1 overflow-auto px-3 py-2">
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-[11.5px] font-medium text-muted">同数量结构（模板优先）</h2>
              <div className="seg" role="group" aria-label="结构格数">
                {Array.from({length: MAX_CELLS}, (_, i) => i + 1).map(n => (
                  <button
                    key={n}
                    type="button"
                    aria-pressed={n === count}
                    onClick={() => {
                      setCount(n)
                      setPreviewId(null)
                    }}
                  >
                    {n}
                  </button>
                ))}
              </div>
            </div>
            <p className="mt-1 text-[10.5px] leading-relaxed text-faint">
              {count} 格共 {structures.length} 种结构；4 格起同形只算一种（4 格以后 A/B/C 只差格号）。
            </p>
            <ol className="mt-1 max-h-[228px] space-y-1 overflow-auto pr-0.5">
              {structureChecks.map(({s, c}) => {
                const selected = previewId === s.id
                const current = !preview && liveShape !== '' && shapeKey(s.cells) === liveShape
                const otherBad = COMPS.slice(1).filter(comp => c.worst[comp].fit !== 'ok')
                return (
                  <li key={s.id}>
                    <button
                      type="button"
                      aria-pressed={selected}
                      onClick={() => setPreviewId(selected ? null : s.id)}
                      className={
                        'w-full rounded-[7px] border px-2 py-1.5 text-left ' +
                        (selected ? 'border-btn bg-tile' : 'border-line-soft hover:bg-tile')
                      }
                      title={
                        `${s.label}（${s.n} 格 · ${s.detail}）\n` +
                        s.cells.map((r, i) => `p${i + 1} ${r.w}×${r.h} @ ${r.x},${r.y}`).join(' · ') +
                        `\n几何：${c.geometryOk ? 'OK' : '失败（' + c.problems.join('、') + '）'}` +
                        `\n最窄 ${Math.round(c.minW)}×${Math.round(c.minH)}px` +
                        `\n内容最差：${COMPS.map(comp => `${COMP_META[comp].title} ${fitText(c.worst[comp])}`).join(' · ')}`
                      }
                    >
                      <span className="flex items-baseline justify-between gap-2">
                        <span className="truncate text-[11.5px]">{s.label}</span>
                        <span className="num flex-none text-[10px] text-faint">{s.n} 格</span>
                      </span>
                      <span className="mt-0.5 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[10.5px]">
                        <span className={c.geometryOk ? 'text-faint' : 'text-warn'}>
                          {c.geometryOk ? '几何 OK' : '几何失败'}
                        </span>
                        <span className="num text-faint">最窄 {Math.round(c.minW)}px</span>
                        <span className={c.worst.dayk.fit === 'ok' ? 'text-faint' : 'text-warn'}>
                          日K {fitText(c.worst.dayk)}
                        </span>
                        {otherBad.map(comp => (
                          <span key={comp} className="text-warn">
                            {COMP_META[comp].title} {fitText(c.worst[comp])}
                          </span>
                        ))}
                        {current && <span className="rounded-full bg-tile px-1.5 text-[10px] text-muted">当前</span>}
                      </span>
                    </button>
                  </li>
                )
              })}
            </ol>

            <h2 className="mt-3 text-[11.5px] font-medium text-muted">{preview ? '对照几何' : '当前几何'}</h2>
            <table className="mt-1 w-full text-[11px]">
              <thead className="text-faint">
                <tr className="text-left">
                  <th className="py-1 font-normal">格 · 显示</th>
                  <th className="py-1 font-normal">网格</th>
                  <th className="py-1 font-normal">像素</th>
                  <th className="py-1 text-right font-normal">状态</th>
                </tr>
              </thead>
              <tbody>
                {cells.map(cell => {
                  const px = pxRect(cell.rect, canvas)
                  const fit = cell.blank ? 'ok' : fitOf(cell.comp, px)
                  return (
                    <tr key={cell.id} className="border-t border-row-line align-top">
                      <td className="num py-1 pr-1 whitespace-nowrap">
                        {cell.id} · {cell.blank ? '空白' : COMP_META[cell.comp].title}
                      </td>
                      <td className="num py-1 pr-1 whitespace-nowrap">
                        {cell.rect.x},{cell.rect.y} · {cell.rect.w}×{cell.rect.h}
                      </td>
                      <td className="num py-1 pr-1 whitespace-nowrap">
                        {Math.round(px.width)}×{Math.round(px.height)}
                      </td>
                      <td className={'num py-1 text-right whitespace-nowrap ' + (cell.blank || fit === 'ok' ? 'text-faint' : 'text-warn')}>
                        {cell.blank ? '—' : FIT_LABEL[fit]}
                      </td>
                    </tr>
                  )
                })}
                {!cells.length && (
                  <tr>
                    <td colSpan={4} className="py-2 text-faint">
                      还没有格子。点右上「＋ 添加一格」。
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
            {cells.length > 0 && worst && (
              <p className="mt-1 text-[10.5px] leading-relaxed">
                <span className="text-faint">最差落位（换位后也会轮到）：</span>
                {COMPS.map((comp, i) => (
                  <span key={comp} className={worst[comp].fit === 'ok' ? 'text-faint' : 'text-warn'}>
                    {i > 0 && ' · '}
                    {COMP_META[comp].title} {worst[comp].id} {fitText(worst[comp])}
                  </span>
                ))}
              </p>
            )}

            {!preview && (
              <>
                <h2 className="mt-3 text-[11.5px] font-medium text-muted">步骤记录（每步旧格移动量）</h2>
                <p className="mt-0.5 text-[10.5px] text-faint">换位/空白只改画布显示，不影响下面的序列与移动量。</p>
                <ol className="mt-1 space-y-1.5">
                  {[...steps].reverse().map(st => {
                    const moved = st.moves.filter(m => m.dx || m.dy || m.dw || m.dh)
                    const addedMeta = COMP_META[st.added.comp]
                    return (
                      <li key={st.n} className={'rounded-[7px] border border-line-soft px-2 py-1.5 ' + (st.undone ? 'opacity-55' : '')}>
                        <p className={'text-[11.5px] ' + (st.undone ? 'line-through' : '')}>
                          第 {st.n} 格 · {addedMeta.title} · {st.added.rect.w}×{st.added.rect.h} @ {st.added.rect.x},{st.added.rect.y}
                          {st.undone && <span className="ml-1.5 rounded-full bg-tile px-1.5 text-[10px] text-faint no-underline">已撤销</span>}
                        </p>
                        {moved.length ? (
                          <ul className="mt-0.5 space-y-0.5">
                            {moved.map(m => (
                              <li key={m.id} className="text-[11px] text-muted" title={moveTitle(m)}>
                                <span className="num">
                                  {m.id} {COMP_META[m.comp].title} {m.from.w}×{m.from.h} → {m.to.w}×{m.to.h}
                                </span>
                                <span className="text-faint">（{moveParts(m).join('、')}）</span>
                              </li>
                            ))}
                          </ul>
                        ) : (
                          <p className="mt-0.5 text-[11px] text-faint">旧格未动</p>
                        )}
                        {st.moves.length > moved.length && (
                          <p className="mt-0.5 text-[10.5px] text-faint">其余 {st.moves.length - moved.length} 格未动</p>
                        )}
                      </li>
                    )
                  })}
                  {!steps.length && <li className="text-[11px] text-faint">添加后在这里记录每一步动了哪些旧格。</li>}
                </ol>
              </>
            )}
          </div>

          <footer className="flex-none border-t border-line px-3 py-2 text-[10.5px] leading-relaxed text-faint">
            自检 序列 {check.seriesPass}/{check.seriesTotal} · 结构 {check.structurePass}/{check.structureTotal} ·{' '}
            {check.appendOk ? '新格右缘正常' : '新格右缘异常'} · {check.undoOk ? '撤销一致' : '撤销不一致'} ·{' '}
            {check.rotationOk ? '换位正常' : '换位异常'}
            <br />
            日K 340px 为原型临界，生产 300px 未改；画布 {canvas.w}×{canvas.h}
            {sample ? ` 实测` : `（本页）`}。
          </footer>
        </aside>

        <div className="min-h-0 min-w-0 flex-1 overflow-auto bg-bg">
          <main
            ref={boxRef}
            className="relative bg-bg"
            style={fixed ? {width: fixed.w, height: fixed.h} : {width: '100%', height: '100%'}}
          >
            {cells.map(cell => (
              <Cell key={cell.id} cell={cell} size={canvas} fresh={fresh === cell.id} />
            ))}
            {!cells.length && (
              <p className="absolute top-3 left-4 text-[11.5px] text-faint">
                空画布 · 第 1 格会铺满 12×24。只有一个「添加一格」动作，没有目标或方向选择。
              </p>
            )}
          </main>
        </div>
      </div>
    </div>
  )
}

declare global {
  interface Window {
    __layoutCounts?: {
      add: () => void
      undo: () => void
      reset: () => void
      chooseCandidate: (c: Candidate) => void
      chooseStrategy: (s: Strategy) => void
      run: (c: Candidate, s: Strategy, n: number) => void
      setRotation: (r: number) => void
      setBlank: (b: BlankMode) => void
      setCanvas: (w: number, h: number) => void
      preview: (id: string | null) => void
      structures: (n: number) => (Structure & {check: ReturnType<typeof structureCheck>})[]
      state: () => unknown
      selfCheck: typeof selfCheck
    }
  }
}
