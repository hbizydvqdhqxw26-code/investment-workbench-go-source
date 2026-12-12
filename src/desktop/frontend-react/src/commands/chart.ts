import {z} from 'zod'
import {activeLayout, app, panelSymbol, type PanelInstance} from '../core/appState'
import {MAX_ANNOTATIONS, annotationsOf, newAnnotationId, type Annotation} from '../core/annotations'
import {defineCommand} from '../core/commands'
import {findPanel, stage, updatePanel} from '../core/stage'
import {clearCursorSync, setCursorSync} from '../core/uiState'
import {localStamp} from '../lib/format'
import {daykPan, daykPanning} from '../panels/dayk/PanSwitch'
import {selectionOf} from '../panels/dayk/indicators'
import {periodOf, type Period} from '../panels/dayk/period'
import {showHistoricalReceipt} from '../panels/dayk/HistoricalControls'
import {peekDayK, requestedAdjust, type DayKBar} from '../panels/dayk/projection'
import {studiesFromLegacyIndicators} from '../panels/klineTemplate/registry'
import {SLOTS, peekMinute, slotIndex} from '../panels/minute/projection'
import {mergePanelParams} from './panelParams'

// 盘面指向与图上表达（WB-CHART-ANNOTATION，规格《盘面指向与图上表达》FR-01～04/07/09）。
//
// 口径：
//   · **标注是面板状态**：存 `PanelInstance.params.annotations`，随布局存档、进撤销栈；
//     每条记落笔时的标的 `code` 与周期 `klt`，只在同标的、同周期时显示（规格 §5、§6）。
//     结构与读取在 core/annotations.ts（WB-STAGE3 把 annotationsOf 下沉，解与面板投影的模块环）。
//   · **坐标由程序校验**（FR-04）：分时时刻必须在该图实际格位里，日K 日期必须是已加载的某根，
//     价格在已加载区间最高最低 ±50% 以内（自定）；失败整条不落，错误写清哪一项、合法范围。
//   · **光标同步是视图状态**（FR-07）：不存档、不进撤销，`time` 只作用分时、`day` 只作用日K。
//   · 本卡没有用户手画工具，命令落笔一律 `by:'ai'`；字段留给以后的手画（规格 §10 不做工具栏）。
//   · 容器解析走 core/stage.ts 的 findPanel、写回走 updatePanel：展台里的真组件同样可用这些命令（FR-03），
//     但写的是展台那一份 panels，不碰用户画布。

export type {Annotation}
export {MAX_ANNOTATIONS, annotationsFor, annotationsOf} from '../core/annotations'

function panelOf(id: string, type: 'dayk' | 'minute'): PanelInstance {
  const p = findPanel(id)
  if (!p) throw new Error(`没有容器 ${id}`)
  const label = type === 'dayk' ? '日K' : '分时'
  if (p.type !== type) throw new Error(`容器 ${id} 是「${p.type ?? '空白容器'}」，这条命令只作用${label}容器`)
  return p
}

function symbolOf(panel: PanelInstance) {
  const sym = panelSymbol(panel, app.get())
  if (!sym) throw new Error(`容器 ${panel.id} 还没有标的，先给它一只证券再标注`)
  return sym
}

function kltOf(panel: PanelInstance): Period {
  return periodOf(panel.params?.klt)
}

/** 容器自己的 K 线（同标的、同口径、同周期：与本图 feed 同一份缓存；没取到就拒绝标注）。 */
function barsOf(panel: PanelInstance): DayKBar[] {
  const sym = symbolOf(panel)
  const klt = kltOf(panel)
  const feed = peekDayK(sym.code, requestedAdjust(sym, panel.params?.adjust, klt), klt)
  const bars = feed.data?.bars ?? []
  if (!bars.length) throw new Error(`容器 ${panel.id}（${sym.name || sym.code}）还没取到 K 线，先等图出来再标注`)
  return bars
}

/** 价格合法区间：已加载 K 线最低价的 50% 到最高价的 150%（自定，规格待定 2）。 */
export function priceRange(bars: DayKBar[]): {low: number; high: number; min: number; max: number} {
  let low = Infinity
  let high = -Infinity
  for (const b of bars) {
    if (Number.isFinite(b.low)) low = Math.min(low, b.low)
    if (Number.isFinite(b.high)) high = Math.max(high, b.high)
  }
  return {low, high, min: low * 0.5, max: high * 1.5}
}

function checkPrice(price: number, bars: DayKBar[], label: string): void {
  const r = priceRange(bars)
  if (!(price >= r.min && price <= r.max)) {
    throw new Error(`${label} ${price} 超出可标注范围 ${r.min.toFixed(2)}–${r.max.toFixed(2)}（已加载 K 线最低 ${r.low}、最高 ${r.high} 的 ±50%）`)
  }
}

/** 写回容器参数：空列表直接删键（无标注的容器存档里不出现 annotations，规格 §3.7）。
 *  展台容器由 updatePanel 写回展台那一份 panels，不落用户画布（FR-03）。 */
function writeAnnotations(panel: PanelInstance, list: Annotation[]): void {
  const params = {...(panel.params ?? {})}
  if (list.length) params.annotations = list
  else delete params.annotations
  updatePanel({...panel, params})
}

/** 加一条：超上限先丢最早的（结果里带 dropped，模型能知道哪条被挤掉）。 */
function append(panel: PanelInstance, item: Annotation): {prev: unknown; dropped: string | null} {
  const all = annotationsOf(panel)
  const prev = panel.params?.annotations
  const next = [...all, item]
  let dropped: string | null = null
  while (next.length > MAX_ANNOTATIONS) dropped = next.shift()?.id ?? null
  writeAnnotations(panel, next)
  return {prev, dropped}
}

/** 撤销一条标注：把参数里的 annotations 恢复成落笔前的样子（原来没有就删键）。 */
function restore(panelId: string, prev: unknown): void {
  const panel = findPanel(panelId)
  if (!panel) return
  const params = {...(panel.params ?? {})}
  if (Array.isArray(prev) && prev.length) params.annotations = prev
  else delete params.annotations
  updatePanel({...panel, params})
}

/** 分时容器实际有的时刻：与本图同一份数据，不硬用 241 格（停牌、半日市缺的格位按不存在处理）。 */
function minuteSlotsOf(panel: PanelInstance): string[] {
  const sym = symbolOf(panel)
  const feed = peekMinute(sym.code)
  if (!feed.data) throw new Error(`容器 ${panel.id}（${sym.name || sym.code}）还没取到分时，先等图出来再标注`)
  const has = new Set<number>()
  for (const point of feed.data.points) {
    const idx = slotIndex(point.t)
    if (idx != null) has.add(idx)
  }
  if (!has.size) throw new Error(`容器 ${panel.id} 的分时里没有任何有效时刻，暂不能标注`)
  return SLOTS.filter((_, i) => has.has(i))
}

const HHMM = /^([01]\d|2[0-3]):[0-5]\d$/
const DAY = /^\d{4}-\d{2}-\d{2}$/

defineCommand({
  id: 'chart.markRange',
  title: '在分时图上框出一段时间并写注文。from/to 用 HH:MM，必须在这张图已有的时刻里（09:30–11:30、13:01–15:00）；标注是面板状态，随布局存档、一次撤销即消失',
  params: z.object({
    panelId: z.string().describe('分时容器的 id（ui.getState 的 panels[].id）'),
    from: z.string().describe('区间起点，HH:MM，如 10:20'),
    to: z.string().describe('区间终点，HH:MM，如 10:50；须晚于 from'),
    note: z.string().max(120).optional().describe('注文，画在区间上；窄容器里会截断'),
  }),
  risk: 'edit',
  describe({from, to, note}) {
    return `在分时上框出 ${from}–${to}` + (note ? `，注「${note}」` : '')
  },
  run({panelId, from, to, note}) {
    const panel = panelOf(panelId, 'minute')
    const sym = symbolOf(panel)
    if (!HHMM.test(from) || !HHMM.test(to)) {
      throw new Error(`时刻要写成 HH:MM（如 10:20）：收到 from=${JSON.stringify(from)}、to=${JSON.stringify(to)}`)
    }
    const slots = minuteSlotsOf(panel)
    if (!slots.includes(from)) {
      throw new Error(`from=${from} 不是该图的时刻（这张分时实际有 ${slots[0]}–${slots[slots.length - 1]}；午休 11:30–13:00 没有格位）`)
    }
    if (!slots.includes(to)) {
      throw new Error(`to=${to} 不是该图的时刻（这张分时实际有 ${slots[0]}–${slots[slots.length - 1]}；午休 11:30–13:00 没有格位）`)
    }
    if (slotIndex(from)! >= slotIndex(to)!) throw new Error(`from=${from} 必须早于 to=${to}`)
    const item: Annotation = {
      id: newAnnotationId(), kind: 'range', from, to, note,
      by: 'ai', at: localStamp(), code: sym.code, klt: 'min',
    }
    const {prev, dropped} = append(panel, item)
    return {panelId, id: item.id, prev, dropped}
  },
  undo({panelId, prev}) {
    restore(panelId, prev)
  },
})

defineCommand({
  id: 'chart.drawLevel',
  title: '在日K图上画一条水平价位线并写注文。价格须在已加载 K 线最低/最高的 ±50% 内；标注是面板状态，随布局存档、可撤销',
  params: z.object({
    panelId: z.string().describe('日K容器的 id'),
    price: z.number().positive().describe('价位，如 12.30'),
    note: z.string().max(120).optional().describe('注文，写在线端'),
  }),
  risk: 'edit',
  describe({price, note}) {
    return `在日K上画价位线 ${price}` + (note ? `，注「${note}」` : '')
  },
  run({panelId, price, note}) {
    const panel = panelOf(panelId, 'dayk')
    const sym = symbolOf(panel)
    const bars = barsOf(panel)
    checkPrice(price, bars, '价格')
    const item: Annotation = {
      id: newAnnotationId(), kind: 'level', price, note,
      by: 'ai', at: localStamp(), code: sym.code, klt: kltOf(panel),
    }
    const {prev, dropped} = append(panel, item)
    return {panelId, id: item.id, prev, dropped}
  },
  undo({panelId, prev}) {
    restore(panelId, prev)
  },
})

defineCommand({
  id: 'chart.drawSegment',
  title: '在日K图上把两个点连成一条线（如两个高点）。两端的 day 都必须是已加载的某根 K（YYYY-MM-DD），价格须在最低/最高的 ±50% 内；标注是面板状态、可撤销',
  params: z.object({
    panelId: z.string().describe('日K容器的 id'),
    from: z.object({day: z.string().describe('YYYY-MM-DD，须是已加载的某根 K'), price: z.number().positive()}),
    to: z.object({day: z.string().describe('YYYY-MM-DD，须是已加载的某根 K'), price: z.number().positive()}),
    note: z.string().max(120).optional(),
  }),
  risk: 'edit',
  describe({from, to}) {
    return `在日K上连线 ${from.day} ${from.price} → ${to.day} ${to.price}`
  },
  run({panelId, from, to, note}) {
    const panel = panelOf(panelId, 'dayk')
    const sym = symbolOf(panel)
    const bars = barsOf(panel)
    const days = new Set(bars.map(b => b.day))
    for (const [label, point] of [['from', from], ['to', to]] as const) {
      if (!DAY.test(point.day)) throw new Error(`${label}.day 要写成 YYYY-MM-DD（如 2026-11-07）：收到 ${JSON.stringify(point.day)}`)
      if (!days.has(point.day)) {
        throw new Error(`${label}.day ${point.day} 不是已加载的 K 线（已加载 ${bars[0].day}–${bars[bars.length - 1].day}，共 ${bars.length} 根）`)
      }
      checkPrice(point.price, bars, `${label}.price`)
    }
    const item: Annotation = {
      id: newAnnotationId(), kind: 'segment',
      from: {t: from.day, price: from.price}, to: {t: to.day, price: to.price}, note,
      by: 'ai', at: localStamp(), code: sym.code, klt: kltOf(panel),
    }
    const {prev, dropped} = append(panel, item)
    return {panelId, id: item.id, prev, dropped}
  },
  undo({panelId, prev}) {
    restore(panelId, prev)
  },
})

defineCommand({
  id: 'chart.clearAnnotations',
  title: '清空一个图表容器上的全部标注（面板状态，可撤销）',
  params: z.object({panelId: z.string()}),
  risk: 'edit',
  describe({panelId}) {
    return `清空容器 ${panelId} 的标注`
  },
  changed(_p, {count}: {count: number}) {
    return count > 0
  },
  run({panelId}) {
    const panel = findPanel(panelId)
    if (!panel) throw new Error(`没有容器 ${panelId}`)
    const prev = panel.params?.annotations
    const count = annotationsOf(panel).length
    if (!count) return {panelId, prev, count: 0}
    writeAnnotations(panel, [])
    return {panelId, prev, count}
  },
  undo({panelId, prev}) {
    restore(panelId, prev)
  },
})

defineCommand({
  id: 'chart.setPan',
  title: '日K拖动平移开关：缺省（on=true）价格区/量能区按住都平移，on=false 时价格区拖动框选（视图状态，不存档）',
  params: z.object({panelId: z.string(), on: z.boolean()}),
  risk: 'edit',
  describe({on}) {
    return on ? '打开日K拖动平移（价格区、量能区都可以拖）' : '切到日K框选（价格区拖动框选区间）'
  },
  // 比的是执行前的开关值（run 已把它改掉了，读当下会永远相等）
  changed({on}, {prev}: {prev: boolean}) {
    return prev !== on
  },
  run({panelId, on}) {
    panelOf(panelId, 'dayk')
    const prev = daykPanning(panelId)
    daykPan.set(s => ({...s, [panelId]: on}))
    return {panelId, prev}
  },
  undo({panelId, prev}) {
    daykPan.set(s => ({...s, [panelId]: prev}))
  },
})

defineCommand({
  id: 'chart.setIndicators',
  title: '切换日K的主图叠加与副图指标（FR-05）：main 从 MA/BOLL 里选（可都不选），sub 是 VOL/MACD/KDJ 之一或 null（同时最多一个副图）。'
    + '数值在投影层算一次，图上与 panel.getSnapshot 的 indicators/visible/cursor 同源；参数固定 MA(5/10/20/30/60)、BOLL(20,2)、MACD(12,26,9)、KDJ(9,3,3)、VOL 均量线 5/10',
  params: z.object({
    panelId: z.string().describe('日K容器的 id'),
    main: z.array(z.enum(['MA', 'BOLL'])).max(2).optional().describe('主图叠加：["MA"]、["BOLL"]、两者都给或 []（不叠加）；省略 = 保持当前'),
    sub: z.enum(['VOL', 'MACD', 'KDJ']).nullable().optional().describe('副图指标：VOL / MACD / KDJ，null = 不画副图；省略 = 保持当前'),
  }),
  risk: 'edit',
  describe({main, sub}: {main?: ('MA' | 'BOLL')[]; sub?: string | null}) {
    const bits = [main ? `主图 ${main.length ? main.join('+') : '不叠加'}` : '', sub !== undefined ? `副图 ${sub ?? '无'}` : ''].filter(Boolean)
    return `切换日K指标（${bits.join('，') || '保持当前'}）`
  },
  // 选择与执行前的容器参数相同：不记（R-WB-023）
  changed({main, sub}: {main?: ('MA' | 'BOLL')[]; sub?: string | null}, {prev}: {prev: unknown}) {
    const sel = selectionOf(prev)
    const sameMain = main === undefined || (main.length === sel.main.length && main.every((m, i) => m === sel.main[i]))
    const sameSub = sub === undefined || sub === sel.sub
    return !(sameMain && sameSub)
  },
  run({panelId, main, sub}) {
    const panel = panelOf(panelId, 'dayk')
    const prev = panel.params?.indicators
    const prevStudies = panel.params?.studies
    const now = selectionOf(prev)
    const next = {
      main: main ? [...new Set(main)] : now.main,
      sub: sub === undefined ? now.sub : sub,
    }
    const nextStudies = studiesFromLegacyIndicators(next)
    const params = mergePanelParams(panel.params ?? {}, {
      indicators: {main: next.main, sub: next.sub},
      studies: nextStudies,
    })
    updatePanel({...panel, params})
    return {panelId, prev, prevStudies, selection: next}
  },
  undo({panelId, prev, prevStudies}) {
    const panel = findPanel(panelId)
    if (!panel) return
    const params = {...(panel.params ?? {})}
    if (prev === undefined) delete params.indicators
    else params.indicators = prev
    if (prevStudies === undefined) delete params.studies
    else params.studies = prevStudies
    updatePanel({...panel, params})
  },
})

defineCommand({
  id: 'chart.syncCursor',
  title: '把几张图的十字光标对到同一时刻：time=HH:MM 只作用分时类（同日分时同刻），day=YYYY-MM-DD 只作用日K；不跨周期换算，用户移动鼠标即退出。视图状态，不存档、不进撤销',
  params: z.object({
    time: z.string().optional().describe('分时时刻 HH:MM，如 10:35；只作用分时容器'),
    day: z.string().optional().describe('日K日期 YYYY-MM-DD，如 2026-11-07；只作用日K容器'),
  }),
  risk: 'read',
  view: true,
  log: false,
  changed({time, day}) {
    return !!(time || day)
  },
  run({time, day}) {
    if (!time && !day) return clearCursorSync()
    if (time && !HHMM.test(time)) throw new Error(`time 要写成 HH:MM（如 10:35）：收到 ${JSON.stringify(time)}`)
    if (day && !DAY.test(day)) throw new Error(`day 要写成 YYYY-MM-DD（如 2026-11-07）：收到 ${JSON.stringify(day)}`)
    // 校验落在画布/展台上真有这类图（否则命令「成功」了却什么都没发生）
    const s = app.get()
    const own = activeLayout(s).items
    const types: (string | null | undefined)[] = own.map(it => s.panels[it.i]?.type)
    const st = stage.get()
    if (st) types.push(...st.items.map(it => st.panels[it.i]?.type))
    if (time && !types.includes('minute')) throw new Error('画布上没有分时容器，time 无处可停')
    if (day && !types.includes('dayk')) throw new Error('画布上没有日K容器，day 无处可停')
    if (time && slotIndex(time) == null) throw new Error(`time=${time} 不是分时的时刻（09:30–11:30、13:01–15:00）`)
    setCursorSync({time: time ?? null, day: day ?? null})
    return {time: time ?? null, day: day ?? null}
  },
})

defineCommand({
  id: 'chart.openHistorical',
  title: '在日K容器里打开一份历史K线结果（historical_bars 的原始数据包）：已有同代码的日K就切过去，没有就新建一格',
  params: z.object({
    result: z.string().min(1).describe('historical_bars 返回的数据包原文（JSON）'),
    resultRef: z.string().optional().describe('后端给的结果引用（sha256:…），用于回读核对'),
  }),
  risk: 'edit',
  // 原始数据包可能很长：不进操作记录；新建容器那一步由 canvas.addPanel 自己记
  view: true,
  log: false,
  describe() {
    return '在日K打开历史K线'
  },
  async run({result, resultRef}) {
    return {panelId: await showHistoricalReceipt(result, resultRef)}
  },
})
