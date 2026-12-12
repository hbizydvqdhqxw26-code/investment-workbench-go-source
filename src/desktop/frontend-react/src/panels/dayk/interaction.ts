// 日K 交互的纯逻辑（R-WB-057）：手势仲裁与像素 ↔ dataZoom 换算。
// 不 import 任何模块，`node --experimental-strip-types` 可直接跑单测（interaction.test.mjs）。
//
// 口径（用户 2026-11-17 改口径；沿用 R-WB-057 的手势机）：
// - 缺省拖动即平移：价格区、量能区按住拖动都平移；
// - 点上方的「框选」进入框选：价格区拖动框选区间，量能区按住仍是平移；
// - 再点一次回到拖动平移。
// 所以开关没点过 = 平移；只有显式关掉（false）才是框选。

/** 图上的三块区域：价格主图、量能副图、其余（坐标轴/图例/边距）。 */
export type DayKRegion = 'price' | 'volume' | 'other'

/** 一次按下到松开之间只做一件事：框选或平移，其余时间空闲。 */
export type DayKMode = 'idle' | 'brush' | 'pan'

export interface PlotBox {
  left: number
  right: number
  top: number
  bottom: number
}

/** 指针落在哪块绘图区（像素坐标，相对图表容器）。 */
export function regionAt(x: number, y: number, price: PlotBox, volume: PlotBox): DayKRegion {
  const inside = (b: PlotBox) => x >= b.left && x <= b.right && y >= b.top && y <= b.bottom
  if (inside(price)) return 'price'
  if (inside(volume)) return 'volume'
  return 'other'
}

export type GestureEvent =
  | {type: 'down'; panOn: boolean; region: DayKRegion}
  | {type: 'up'}
  | {type: 'cancel'}

/** 手势状态机：按下时按开关与区域决定框选还是平移；松开/取消一定回到空闲。
 *  已经在一个手势里时，新的按下不改变模式（防止第二根手指/重复事件把框选切成平移）。 */
export function reduceMode(mode: DayKMode, ev: GestureEvent): DayKMode {
  if (ev.type !== 'down') return 'idle'
  if (mode !== 'idle') return mode
  if (ev.region === 'other') return 'idle'
  if (ev.panOn) return 'pan'
  return ev.region === 'volume' ? 'pan' : 'brush'
}

export interface ZoomWindow {
  start: number
  end: number
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))

/** 框选像素区间 → dataZoom 百分比（category 轴按整幅 n 根均分）。
 *  **选区是在当前可见窗口里画的**：日K 默认只显示末 120 根（250 根时窗口约 52–100），
 *  滚轮缩放后窗口更窄；像素比例必须先换到窗口内、再按 `start + f*(end-start)` 复合回整份数据。
 *  直接把像素比例当整份百分比，会让「放大」跳到别的月份（主 Worker 2026-11-08 复现：
 *  默认窗口里选 06-17~07-17，旧实现放大到 01-14~03-09）。
 *  - 选区至少覆盖 1 根：1 根 = 100/n 个百分点（整份口径，与窗口无关）；
 *    极窄的选择以中心向两侧撑到 1 根，且不越出当前窗口；
 *  - 整段选择 = 当前窗口；超出绘图区的部分夹到窗口边上；
 *  - 窗口没有宽度、少于一根或绘图区没有宽度时，原样返回当前窗口（不制造非法窗口）。 */
export function brushToZoom(
  x0: number,
  x1: number,
  plot: Pick<PlotBox, 'left' | 'right'>,
  bars: number,
  win: ZoomWindow,
): ZoomWindow {
  const width = plot.right - plot.left
  const span = clamp(win.end - win.start, 0, 100)
  const base = clamp(win.start, 0, 100 - span)
  const current = {start: base, end: base + span}
  if (!(width > 0) || !(bars >= 1) || !(span > 0)) return current
  const minSpan = 100 / bars
  if (minSpan >= span) return current // 窗口本身不到一根 K，没有可放大的余地
  const at = (x: number) => clamp((x - plot.left) / width, 0, 1)
  const a0 = Math.min(at(x0), at(x1))
  const b0 = Math.max(at(x0), at(x1))
  const start = base + a0 * span
  const end = base + b0 * span
  if (end - start >= minSpan) return {start, end}
  const mid = (start + end) / 2
  const s = clamp(mid - minSpan / 2, base, base + span - minSpan)
  return {start: s, end: s + minSpan}
}

/** 拖动平移：抓图往右拖（dx > 0）看更早的数据，窗口整体左移，跨度不变，两端夹住。 */
export function panZoom(win: ZoomWindow, dx: number, plotWidth: number): ZoomWindow {
  const span = clamp(win.end - win.start, 0, 100)
  if (!(plotWidth > 0) || span <= 0) return win
  const shift = (dx / plotWidth) * span
  const start = clamp(win.start - shift, 0, 100 - span)
  return {start, end: start + span}
}
