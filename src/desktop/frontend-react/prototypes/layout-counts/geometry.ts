// 逐数量布局实验（R-WB-034）：纯几何，不依赖 src。
//
// 坐标全是 12×24 网格单位；像素只在渲染和量尺寸时换算。
// 拆分方向用固定的名义格宽比 3:1（1366×768 下实测 12 列约等于 3 倍 24 行），
// 这样同一序列在不同窗口下几何完全一致，只是像素尺寸不同——对比的是版式，不是窗口。
//
// 已确认项（需求正本 R-WB-034 / 工作台逐数量布局实验_2026-11-08.md）：
//   - 只有一个「添加一格」动作，没有目标/方向/模式选择；
//   - 第 1 格铺满，第 2 格上下均分；
//   - 三格候选 A 右上、B 右下、C 右侧通高，均未定，靠实测选。
// 本文件里的「策略」「结构」都只是候选，不是生产实现。
//
// v2（2026-11-08）：1–9 格；像素公式与生产 Canvas.tsx 一致（行高取整、下限 14）；
// 同数量结构优先复用生产模板，4 格起同形只算一种；内容可用性与几何失败分开判定。
// v3（2026-11-08，R-WB-040）：S2 5/7 目标改为上 2×6 + 下 3×4、上 3×4 + 下 4×3；
// 每次添加把新格固定在本排最右，旧格补位可左移，不再让新格落进中间。

export const COLS = 12
export const ROWS = 24
/** 实验范围 1–9，对齐既有 grid9 模板；不是产品上限。 */
export const MAX_CELLS = 9

export type Rect = {x: number; y: number; w: number; h: number}
export type Size = {w: number; h: number}
export type Candidate = 'A' | 'B' | 'C'
export type Strategy = 'S1' | 'S2'
export type Comp = 'dayk' | 'orderbook' | 'watchlist'

export type Placed = {id: string; comp: Comp; rect: Rect}

/** 组件按加入顺序轮换，保证各候选、各策略用的是同一组组件与同一落位顺序。 */
export const COMPS: Comp[] = ['dayk', 'orderbook', 'watchlist']

export const COMP_META: Record<Comp, {title: string; minW: number; minH: number; tightW?: number}> = {
  // 日K 声明的最小宽是 300，但 1366 下 325px 时标题行（前复权/大数字）已经和图例相碰；
  // 340 是原型实测的观察阈值，只用来标「临界」，不改组件声明，也不改现役 300 下限。
  dayk: {title: '日K', minW: 300, minH: 260, tightW: 340},
  orderbook: {title: '盘口', minW: 200, minH: 200},
  watchlist: {title: '自选', minW: 200, minH: 160},
}

/** small = 低于组件声明的最小尺寸；tight = 高于最小但已在实测临界内。 */
export type Fit = 'ok' | 'tight' | 'small'

export const FIT_LABEL: Record<Fit, string> = {ok: '可读', tight: '临界', small: '偏小'}
const FIT_RANK: Record<Fit, number> = {ok: 0, tight: 1, small: 2}

export function fitOf(comp: Comp, px: {width: number; height: number}): Fit {
  const m = COMP_META[comp]
  if (px.width < m.minW || px.height < m.minH) return 'small'
  if (m.tightW && px.width < m.tightW) return 'tight'
  return 'ok'
}

export const CANDIDATES: {id: Candidate; label: string; hint: string}[] = [
  {id: 'A', label: 'A 右上', hint: '第 3 格落在右上：上排两格等宽，下排整幅。'},
  {id: 'B', label: 'B 右下', hint: '第 3 格落在右下：上排整幅，下排两格等宽。'},
  {id: 'C', label: 'C 右侧通高', hint: '第 3 格占右侧通高：左列上下两格。'},
]

export const STRATEGIES: {id: Strategy; label: string; hint: string}[] = [
  {
    id: 'S1',
    label: 'S1 局部平衡拆分',
    hint: '每次把面积最大的一格按较长边对半拆开；并列取最上、最左。旧格动得少，但格子会越来越不等。',
  },
  {
    id: 'S2',
    label: 'S2 行列递进',
    hint: '4 格起按 2×2 → 上 2 下 3 → 3×2 → 上 3 下 4 → 4×2 → 3×3 铺开；新格固定落在被扩展一排的最右，旧格补位可左移。',
  },
]

/** 换位样本：只改画布上哪个组件显示在哪一格，不改添加序列与几何。 */
export function rotateComp(comp: Comp, rotation: number): Comp {
  const r = ((rotation % COMPS.length) + COMPS.length) % COMPS.length
  return COMPS[(COMPS.indexOf(comp) + r) % COMPS.length]
}

export type BlankMode = 'none' | 'first' | 'last' | 'all'

export const BLANK_MODES: {id: BlankMode; label: string}[] = [
  {id: 'none', label: '无'},
  {id: 'first', label: '首格'},
  {id: 'last', label: '末格'},
  {id: 'all', label: '全部'},
]

export function isBlankAt(index: number, count: number, mode: BlankMode): boolean {
  if (mode === 'all') return true
  if (mode === 'first') return index === 0
  if (mode === 'last') return count > 0 && index === count - 1
  return false
}

const FULL: Rect = {x: 0, y: 0, w: COLS, h: ROWS}
const TOP_BOTTOM: Rect[] = [
  {x: 0, y: 0, w: COLS, h: 12},
  {x: 0, y: 12, w: COLS, h: 12},
]

/** 三格候选，数组顺序 = 格号顺序（c1、c2、c3），不是阅读顺序。 */
function three(candidate: Candidate): Rect[] {
  if (candidate === 'A') {
    return [
      {x: 0, y: 0, w: 6, h: 12}, // c1 左上
      {x: 0, y: 12, w: 12, h: 12}, // c2 下排整幅
      {x: 6, y: 0, w: 6, h: 12}, // c3 右上
    ]
  }
  if (candidate === 'B') {
    return [
      {x: 0, y: 0, w: 12, h: 12}, // c1 上排整幅
      {x: 0, y: 12, w: 6, h: 12}, // c2 左下
      {x: 6, y: 12, w: 6, h: 12}, // c3 右下
    ]
  }
  return [
    {x: 0, y: 0, w: 6, h: 12}, // c1 左上
    {x: 0, y: 12, w: 6, h: 12}, // c2 左下
    {x: 6, y: 0, w: 6, h: 24}, // c3 右侧通高
  ]
}

/** S2 的静态目标形状（4 格起）。顺序是阅读顺序（上排从左到右，再下排）。 */
function s2Targets(n: number): Rect[] {
  if (n === 4) {
    return [
      {x: 0, y: 0, w: 6, h: 12},
      {x: 6, y: 0, w: 6, h: 12},
      {x: 0, y: 12, w: 6, h: 12},
      {x: 6, y: 12, w: 6, h: 12},
    ]
  }
  if (n === 5) {
    return [
      {x: 0, y: 0, w: 6, h: 12},
      {x: 6, y: 0, w: 6, h: 12},
      {x: 0, y: 12, w: 4, h: 12},
      {x: 4, y: 12, w: 4, h: 12},
      {x: 8, y: 12, w: 4, h: 12},
    ]
  }
  if (n === 6) {
    return [
      {x: 0, y: 0, w: 4, h: 12},
      {x: 4, y: 0, w: 4, h: 12},
      {x: 8, y: 0, w: 4, h: 12},
      {x: 0, y: 12, w: 4, h: 12},
      {x: 4, y: 12, w: 4, h: 12},
      {x: 8, y: 12, w: 4, h: 12},
    ]
  }
  if (n === 7) {
    return [
      {x: 0, y: 0, w: 4, h: 12},
      {x: 4, y: 0, w: 4, h: 12},
      {x: 8, y: 0, w: 4, h: 12},
      {x: 0, y: 12, w: 3, h: 12},
      {x: 3, y: 12, w: 3, h: 12},
      {x: 6, y: 12, w: 3, h: 12},
      {x: 9, y: 12, w: 3, h: 12},
    ]
  }
  if (n === 8) {
    return [
      {x: 0, y: 0, w: 3, h: 12},
      {x: 3, y: 0, w: 3, h: 12},
      {x: 6, y: 0, w: 3, h: 12},
      {x: 9, y: 0, w: 3, h: 12},
      {x: 0, y: 12, w: 3, h: 12},
      {x: 3, y: 12, w: 3, h: 12},
      {x: 6, y: 12, w: 3, h: 12},
      {x: 9, y: 12, w: 3, h: 12},
    ]
  }
  return [
    {x: 0, y: 0, w: 4, h: 8},
    {x: 4, y: 0, w: 4, h: 8},
    {x: 8, y: 0, w: 4, h: 8},
    {x: 0, y: 8, w: 4, h: 8},
    {x: 4, y: 8, w: 4, h: 8},
    {x: 8, y: 8, w: 4, h: 8},
    {x: 0, y: 16, w: 4, h: 8},
    {x: 4, y: 16, w: 4, h: 8},
    {x: 8, y: 16, w: 4, h: 8},
  ]
}

/**
 * 本次添加要扩展的排：上排格少就扩上排，否则扩下排（两排并列时扩下排）。
 * 返回该排最右的目标格，作为新容器的固定落点；旧格只补剩下的目标。
 */
function reservedTarget(placed: Placed[], targets: Rect[]): Rect {
  const top = placed.filter(p => p.rect.y === 0).length
  const bottom = placed.length - top
  const rowY = top < bottom ? Math.min(...targets.map(t => t.y)) : Math.max(...targets.map(t => t.y))
  const row = targets.filter(t => t.y === rowY)
  if (!row.length) throw new Error(`目标里没有 y=${rowY} 的排`)
  return row.reduce((a, b) => (b.x > a.x ? b : a))
}

function overlapArea(a: Rect, b: Rect): number {
  const w = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x)
  const h = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y)
  return w > 0 && h > 0 ? w * h : 0
}

/**
 * 旧格按「总重叠面积最大」落到目标格（n ≤ 9，位掩码 DP 直接枚举）。
 * v1 的贪心只允许正重叠，8→9 时上排第 4 格无处可去会抛错；这里允许零重叠目标，
 * 但总重叠最大，仍优先让旧格留在原位置。并列按格号/目标顺序，结果可复现。
 */
function assign(placed: Placed[], targets: Rect[]): {rects: Rect[]; free: Rect[]} {
  const n = placed.length
  const m = targets.length
  if (n > m) throw new Error(`旧格 ${n} 多于目标格 ${m}`)
  const ov = placed.map(p => targets.map(t => overlapArea(p.rect, t)))
  const size = 1 << m
  const NEG = -Infinity
  const best: number[][] = Array.from({length: n + 1}, () => new Array<number>(size).fill(NEG))
  const pick: number[][] = Array.from({length: n + 1}, () => new Array<number>(size).fill(-1))
  best[0][0] = 0
  for (let c = 0; c < n; c++) {
    for (let mask = 0; mask < size; mask++) {
      if (best[c][mask] === NEG) continue
      for (let j = 0; j < m; j++) {
        if (mask & (1 << j)) continue
        const nm = mask | (1 << j)
        const v = best[c][mask] + ov[c][j]
        // 严格大于：同一 mask 先到（目标序号小）者留，保证并列可复现
        if (v > best[c + 1][nm]) {
          best[c + 1][nm] = v
          pick[c + 1][nm] = j
        }
      }
    }
  }
  let bestMask = -1
  let bestVal = NEG
  for (let mask = 0; mask < size; mask++) {
    if (best[n][mask] > bestVal) {
      bestVal = best[n][mask]
      bestMask = mask
    }
  }
  if (bestMask < 0 || bestVal === NEG) throw new Error(`旧格无法落到目标格`)
  const map = new Array<number>(n)
  let mask = bestMask
  for (let c = n; c >= 1; c--) {
    const j = pick[c][mask]
    if (j < 0) throw new Error(`旧格 ${c} 的落点缺失`)
    map[c - 1] = j
    mask &= ~(1 << j)
  }
  return {
    rects: map.map(j => targets[j]),
    free: targets.filter((_, j) => !(bestMask & (1 << j))),
  }
}

/** 按较长边对半拆；现有格留左/上半，新格拿右/下半。 */
function splitRect(r: Rect): [Rect, Rect] | null {
  const canV = r.w >= 2
  const canH = r.h >= 2
  if (!canV && !canH) return null
  const vertical = canV && (!canH || r.w * 3 >= r.h)
  if (vertical) {
    const a = Math.floor(r.w / 2)
    return [{...r, w: a}, {...r, x: r.x + a, w: r.w - a}]
  }
  const a = Math.floor(r.h / 2)
  return [{...r, h: a}, {...r, y: r.y + a, h: r.h - a}]
}

function largestIndex(placed: Placed[]): number {
  let k = 0
  for (let i = 1; i < placed.length; i++) {
    const a = placed[i].rect
    const b = placed[k].rect
    const areaA = a.w * a.h
    const areaB = b.w * b.h
    if (areaA > areaB || (areaA === areaB && (a.y < b.y || (a.y === b.y && a.x < b.x)))) k = i
  }
  return k
}

/** 加一格：返回新的落位数组（旧格保留 id 与组件，新格追加在末尾）。 */
export function addPlaced(placed: Placed[], candidate: Candidate, strategy: Strategy): Placed[] {
  if (placed.length >= MAX_CELLS) return placed
  const n = placed.length + 1
  const id = `c${n}`
  const comp = COMPS[(n - 1) % COMPS.length]

  if (n === 1) return [{id, comp, rect: {...FULL}}]
  if (n === 2) {
    return [
      {...placed[0], rect: {...TOP_BOTTOM[0]}},
      {id, comp, rect: {...TOP_BOTTOM[1]}},
    ]
  }
  if (n === 3) {
    const t = three(candidate)
    return [
      {...placed[0], rect: {...t[0]}},
      {...placed[1], rect: {...t[1]}},
      {id, comp, rect: {...t[2]}},
    ]
  }
  if (strategy === 'S1') {
    const next = placed.map(p => ({...p, rect: {...p.rect}}))
    const k = largestIndex(next)
    const halves = splitRect(next[k].rect)
    if (!halves) throw new Error(`第 ${n} 格没有可拆的格子`)
    next[k] = {...next[k], rect: halves[0]}
    next.push({id, comp, rect: halves[1]})
    return next
  }
  const targets = s2Targets(n)
  const reserved = reservedTarget(placed, targets)
  const {rects, free} = assign(placed, targets.filter(t => t !== reserved))
  if (free.length !== 0) throw new Error(`S2 第 ${n} 格旧格应补满其余目标，实际空 ${free.length}`)
  const next = placed.map((p, i) => ({...p, rect: {...rects[i]}}))
  next.push({id, comp, rect: {...reserved}})
  return next
}

/** 连续添加 n 次，等价于界面上连点 n 次「添加一格」。 */
export function seriesTo(candidate: Candidate, strategy: Strategy, n: number): Placed[] {
  let placed: Placed[] = []
  for (let i = 1; i <= Math.min(n, MAX_CELLS); i++) placed = addPlaced(placed, candidate, strategy)
  return placed
}

/** 与生产 Canvas.tsx 一致：colWidth=(w-8*13)/12，rowHeight=max(14, floor((h-8*25)/24))。 */
export function gridMetrics(size: Size) {
  const pad = 8
  const gap = 8
  const colW = size.w > 0 ? (size.w - gap * (COLS + 1)) / COLS : 0
  const rowH = size.h > 0 ? Math.max(14, Math.floor((size.h - gap * (ROWS + 1)) / ROWS)) : 0
  return {pad, gap, colW, rowH}
}

/** 网格 → 像素；与画布的 8px 边距、8px 格间距一致。 */
export function pxRect(r: Rect, size: Size) {
  const {pad, gap, colW, rowH} = gridMetrics(size)
  return {
    left: pad + r.x * (colW + gap),
    top: pad + r.y * (rowH + gap),
    width: r.w * colW + (r.w - 1) * gap,
    height: r.h * rowH + (r.h - 1) * gap,
    colW,
    rowH,
  }
}

export type Move = {
  id: string
  comp: Comp
  from: Rect
  to: Rect
  dx: number
  dy: number
  dw: number
  dh: number
  pxDx: number
  pxDy: number
  pxDw: number
  pxDh: number
  canvas: Size
}

export function makeMove(before: Placed, after: Placed, size: Size): Move {
  const a = before.rect
  const b = after.rect
  const {gap, colW, rowH} = gridMetrics(size)
  const dx = b.x - a.x
  const dy = b.y - a.y
  const dw = b.w - a.w
  const dh = b.h - a.h
  return {
    id: before.id,
    comp: before.comp,
    from: a,
    to: b,
    dx,
    dy,
    dw,
    dh,
    // 相邻两格之间还有一个 gap，位移按「列宽 + 间距」算
    pxDx: dx * (colW + gap),
    pxDy: dy * (rowH + gap),
    pxDw: dw * (colW + gap),
    pxDh: dh * (rowH + gap),
    canvas: size,
  }
}

export type StateCheck = {
  series: string
  n: number
  cells: number
  coverage: number
  overlapArea: number
  outOfBounds: number
  ints: boolean
  ok: boolean
  problems: string[]
}

function rectArea(r: Rect): number {
  return r.w * r.h
}

/** 单状态的硬阈值：格数、铺满 12×24、无重叠、无越界、整数格。 */
export function checkPlaced(placed: Placed[], series: string, n: number): StateCheck {
  const problems: string[] = []
  const coverage = placed.reduce((s, p) => s + rectArea(p.rect), 0)
  let overlap = 0
  let out = 0
  for (let i = 0; i < placed.length; i++) {
    const a = placed[i].rect
    if (a.x < 0 || a.y < 0 || a.x + a.w > COLS || a.y + a.h > ROWS) out++
    for (let j = i + 1; j < placed.length; j++) overlap += overlapArea(a, placed[j].rect)
  }
  const ints = placed.every(p => [p.rect.x, p.rect.y, p.rect.w, p.rect.h].every(Number.isInteger))
  if (placed.length !== n) problems.push(`格数 ${placed.length} ≠ ${n}`)
  if (coverage !== COLS * ROWS) problems.push(`覆盖 ${coverage} ≠ ${COLS * ROWS}`)
  if (overlap) problems.push(`重叠 ${overlap}`)
  if (out) problems.push(`越界 ${out}`)
  if (!ints) problems.push('非整数格')
  return {series, n, cells: placed.length, coverage, overlapArea: overlap, outOfBounds: out, ints, ok: problems.length === 0, problems}
}

/** 阅读顺序：上排从左到右，再下排。结构展示与模板顺序都用它。 */
export function readingOrder(cells: Rect[]): Rect[] {
  return [...cells].sort((a, b) => a.y - b.y || a.x - b.x)
}

export function shapeKey(cells: Rect[]): string {
  return readingOrder(cells)
    .map(r => `${r.x},${r.y},${r.w},${r.h}`)
    .join(';')
}

export type TemplateLike = {key: string; title: string; cells: number[][]}

export type Structure = {
  id: string
  label: string
  detail: string
  source: 'template' | 'sequence'
  n: number
  cells: Rect[]
  templateKey?: string
  candidate?: Candidate
  strategy?: Strategy
}

/**
 * 同一数量的结构集：先收生产模板（同数量），再补纯添加序列；
 * 形状（不看格号）相同只保留第一个——4 格起 A/B/C 同形不会重复计数。
 */
export function structuresFor(n: number, templates: TemplateLike[]): Structure[] {
  const out: Structure[] = []
  const seen = new Set<string>()
  for (const t of templates) {
    if (t.cells.length !== n) continue
    const cells = readingOrder(t.cells.map(([x, y, w, h]) => ({x, y, w, h})))
    const key = shapeKey(cells)
    if (seen.has(key)) continue
    seen.add(key)
    out.push({id: `tpl-${t.key}`, label: t.title, detail: `模板 ${t.key}`, source: 'template', n, cells, templateKey: t.key})
  }
  for (const c of CANDIDATES) {
    for (const s of STRATEGIES) {
      const cells = readingOrder(seriesTo(c.id, s.id, n).map(p => p.rect))
      const key = shapeKey(cells)
      if (seen.has(key)) continue
      seen.add(key)
      const detail = n <= 3 ? `纯添加 · 候选 ${c.id}` : `纯添加 · 候选 ${c.id} 起（4 格起与其它候选同形）`
      const label = n <= 3 ? `纯添加 · 候选 ${c.id}` : `纯添加 ${s.id} 续接`
      out.push({id: `seq-${c.id}-${s.id}-${n}`, label, detail, source: 'sequence', n, cells, candidate: c.id, strategy: s.id})
    }
  }
  return out
}

export function allStructures(templates: TemplateLike[]): Structure[] {
  const out: Structure[] = []
  for (let n = 1; n <= MAX_CELLS; n++) out.push(...structuresFor(n, templates))
  return out
}

export type CellFit = {index: number; id: string; width: number; height: number; fit: Fit}

/** 某组件在所有格子里的最差落位——换位后每个格子都会轮到它。 */
export function worstFit(comp: Comp, cells: {id: string; rect: Rect}[], size: Size): CellFit {
  let worst: CellFit | null = null
  for (let i = 0; i < cells.length; i++) {
    const px = pxRect(cells[i].rect, size)
    const fit = fitOf(comp, px)
    const cur: CellFit = {index: i, id: cells[i].id, width: px.width, height: px.height, fit}
    if (!worst) {
      worst = cur
      continue
    }
    const rank = FIT_RANK[fit]
    const worstRank = FIT_RANK[worst.fit]
    if (rank > worstRank || (rank === worstRank && (px.width < worst.width || (px.width === worst.width && px.height < worst.height)))) {
      worst = cur
    }
  }
  if (!worst) throw new Error('worstFit 需要至少一个格子')
  return worst
}

export type StructureCheck = {
  n: number
  cells: number
  coverage: number
  overlapArea: number
  outOfBounds: number
  ints: boolean
  geometryOk: boolean
  problems: string[]
  minW: number
  minH: number
  worst: Record<Comp, CellFit>
}

/**
 * 结构检查：几何失败（不铺满/重叠/越界/非整数）与内容不可用（组件最差落位偏小）
 * 分成两栏，互不遮盖。
 */
export function structureCheck(s: Structure, size: Size): StructureCheck {
  const problems: string[] = []
  const coverage = s.cells.reduce((sum, r) => sum + rectArea(r), 0)
  let overlap = 0
  let out = 0
  for (let i = 0; i < s.cells.length; i++) {
    const a = s.cells[i]
    if (a.x < 0 || a.y < 0 || a.x + a.w > COLS || a.y + a.h > ROWS) out++
    for (let j = i + 1; j < s.cells.length; j++) overlap += overlapArea(a, s.cells[j])
  }
  const ints = s.cells.every(r => [r.x, r.y, r.w, r.h].every(Number.isInteger))
  if (s.cells.length !== s.n) problems.push(`格数 ${s.cells.length} ≠ ${s.n}`)
  if (coverage !== COLS * ROWS) problems.push(`覆盖 ${coverage} ≠ ${COLS * ROWS}`)
  if (overlap) problems.push(`重叠 ${overlap}`)
  if (out) problems.push(`越界 ${out}`)
  if (!ints) problems.push('非整数格')
  const ids = s.cells.map((rect, i) => ({id: `p${i + 1}`, rect}))
  const px = s.cells.map(r => pxRect(r, size))
  const worst = Object.fromEntries(COMPS.map(c => [c, worstFit(c, ids, size)])) as Record<Comp, CellFit>
  return {
    n: s.n,
    cells: s.cells.length,
    coverage,
    overlapArea: overlap,
    outOfBounds: out,
    ints,
    geometryOk: problems.length === 0,
    problems,
    minW: Math.min(...px.map(p => p.width)),
    minH: Math.min(...px.map(p => p.height)),
    worst,
  }
}

export type AppendStep = {
  candidate: Candidate
  n: number
  id: string
  rect: Rect
  expected: Rect
  rightEdge: boolean
  noRightMove: boolean
  matches: boolean
  moves: {id: string; dx: number; dy: number; dw: number; dh: number}[]
}

function sameRect(a: Rect, b: Rect): boolean {
  return a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h
}

/** R-WB-040 的显式期望：新格必须落在本次扩展排的最右。 */
function expectedAppend(candidate: Candidate, n: number): Rect {
  if (n === 1) return {...FULL}
  if (n === 2) return {...TOP_BOTTOM[1]}
  if (n === 3) return {...three(candidate)[2]}
  if (n === 4) return candidate === 'B' ? {x: 6, y: 0, w: 6, h: 12} : {x: 6, y: 12, w: 6, h: 12}
  if (n === 5) return {x: 8, y: 12, w: 4, h: 12}
  if (n === 6) return {x: 8, y: 0, w: 4, h: 12}
  if (n === 7) return {x: 9, y: 12, w: 3, h: 12}
  if (n === 8) return {x: 9, y: 0, w: 3, h: 12}
  return {x: 8, y: 16, w: 4, h: 8}
}

export type SelfCheck = {
  seriesTotal: number
  seriesPass: number
  states: StateCheck[]
  structureTotal: number
  structurePass: number
  structureStates: StructureCheck[]
  undoOk: boolean
  undoDetail: string
  rotationOk: boolean
  rotationDetail: string
  appendOk: boolean
  appendDetail: string
  appendSteps: AppendStep[]
}

/** 跑全部序列（3 候选 × 2 策略 × 1..9 格）、全部同数量结构，再验撤销与换位。 */
export function selfCheck(templates: TemplateLike[]): SelfCheck {
  const states: StateCheck[] = []
  for (const c of ['A', 'B', 'C'] as Candidate[]) {
    for (const s of ['S1', 'S2'] as Strategy[]) {
      let placed: Placed[] = []
      for (let n = 1; n <= MAX_CELLS; n++) {
        placed = addPlaced(placed, c, s)
        states.push(checkPlaced(placed, `${c}/${s}`, n))
      }
    }
  }

  const structures = allStructures(templates)
  const structureStates = structures.map(s => structureCheck(s, {w: 1152, h: 1032}))

  // 一步撤销：A/S1 加到 8 格记下，再添第 9 格后恢复快照，逐格比对
  let placed: Placed[] = []
  for (let n = 1; n <= 8; n++) placed = addPlaced(placed, 'A', 'S1')
  const eight = JSON.stringify(placed)
  const nine = addPlaced(placed, 'A', 'S1')
  const back = placed
  const undoOk = JSON.stringify(back) === eight && nine.length === 9
  const undoDetail = undoOk
    ? '第 9 格撤销后与第 8 格逐格一致'
    : `撤销后不一致：nine=${nine.length} eight=${eight}`

  // 换位只改组件标签：三种换位后的组件多重集与几何都不变
  const base = seriesTo('A', 'S1', 6)
  const baseComps = base.map(p => p.comp).sort().join(',')
  const baseRects = JSON.stringify(base.map(p => p.rect))
  const rotationOk = [0, 1, 2].every(r => {
    const shown = base.map(p => rotateComp(p.comp, r)).sort().join(',')
    return shown === baseComps && JSON.stringify(base.map(p => p.rect)) === baseRects
  })
  const rotationDetail = rotationOk ? '换位 ×0/1/2 组件多重集与几何不变' : '换位改变了组件集或几何'

  // R-WB-040：逐步核对 3 个候选的 S2 序列，新格必须落在本次扩展排的最右。
  const appendSteps: AppendStep[] = []
  for (const c of CANDIDATES) {
    let p: Placed[] = []
    for (let n = 1; n <= MAX_CELLS; n++) {
      const before = p
      p = addPlaced(before, c.id, 'S2')
      const added = p[p.length - 1]
      const expected = expectedAppend(c.id, n)
      const moves = before.map(b => {
        const a = p.find(x => x.id === b.id)!
        return {id: b.id, dx: a.rect.x - b.rect.x, dy: a.rect.y - b.rect.y, dw: a.rect.w - b.rect.w, dh: a.rect.h - b.rect.h}
      })
      appendSteps.push({
        candidate: c.id,
        n,
        id: added.id,
        rect: added.rect,
        expected,
        rightEdge: added.rect.x + added.rect.w === COLS,
        // 4→8 旧格只允许左移；9 新增第三行，允许重排
        noRightMove: n === 9 || moves.every(m => m.dx <= 0),
        matches: sameRect(added.rect, expected),
        moves,
      })
    }
  }
  const appendBad = appendSteps.filter(s => !s.matches || !s.rightEdge || !s.noRightMove)
  const appendOk = appendBad.length === 0
  const appendDetail = appendOk
    ? '3 候选 × S2 1–9 步，新格均在扩展排最右，4→8 旧格不右移'
    : `新格/旧格异常：${appendBad.map(s => `${s.candidate}/${s.n}`).join('、')}`

  return {
    seriesTotal: states.length,
    seriesPass: states.filter(x => x.ok).length,
    states,
    structureTotal: structureStates.length,
    structurePass: structureStates.filter(x => x.geometryOk).length,
    structureStates,
    undoOk,
    undoDetail,
    rotationOk,
    rotationDetail,
    appendOk,
    appendDetail,
    appendSteps,
  }
}

export function signed(n: number): string {
  return n > 0 ? `+${n}` : `${n}`
}

// ---------------------------------------------------------------------------
// 实测画布样本（2026-11-08，冻结版 4700d5d 独立预览量取）
//
// 来源：frontend-react/tmp/layout-counts/canvas-measure.json
// 量的是 main[aria-label^="画布 · "] 的 clientWidth/clientHeight。
// 1366 默认 742（不是 926：导航收起 56 + 组件库开 176 + AI 开 384），
// 1920 默认 1152（不是 1336）。926/1336 是旧估算，已作废，只留作历史说明。
// width/height 是实测值，不是由侧栏宽度推出来的；这里只挑代表状态，全表在 JSON。
// ---------------------------------------------------------------------------
export type CanvasSample = {id: string; label: string; w: number; h: number; state: string}

export const CANVAS_SAMPLES: CanvasSample[] = [
  {id: '1366-default', label: '1366 默认', w: 742, h: 720, state: '导航收起 56 · 组件库开 176 · AI 开 384'},
  {id: '1366-narrow', label: '1366 最窄', w: 598, h: 720, state: '导航展开 200 · 组件库开 176 · AI 开 384'},
  {id: '1366-ai-off', label: '1366 关 AI', w: 1134, h: 720, state: '导航收起 · 组件库开 · AI 关'},
  {id: '1366-lib-off', label: '1366 收库', w: 888, h: 720, state: '导航收起 · 组件库收 30 · AI 开'},
  {id: '1366-wide', label: '1366 全收', w: 1280, h: 720, state: '导航收起 · 组件库收 · AI 关'},
  {id: '1920-default', label: '1920 默认', w: 1152, h: 1032, state: '导航展开 200 · 组件库开 176 · AI 开 384'},
  {id: '1920-ai-off', label: '1920 关 AI', w: 1544, h: 1032, state: '导航展开 · 组件库开 · AI 关'},
  {id: '1920-wide', label: '1920 全收', w: 1834, h: 1032, state: '导航收起 · 组件库收 · AI 关'},
]
