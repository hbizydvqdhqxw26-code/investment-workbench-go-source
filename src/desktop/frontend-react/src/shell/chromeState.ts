// 窗口 chrome 的纯规则（R-WB-175 / WB-WINDOW-CHROME）：状态 JSON 的解析与几何比较。
// 不引 React、不碰 window，node --experimental-strip-types 直接跑（chromeState.test.mjs）。
//
// 与 Go 侧共用的是**字段名与文件位置**（CONTRACT §1/§2 的绑定与 window-chrome.json 结构），
// 校验口径不是同一份：Go 有自己的兜底范围（320×240，防手改坏文件）和更宽的版本容忍度
// （version ≤ 0 补成 1、其它未知版本照字段读）；这边是 UI 下限（640×400）与严格模式
// （version 不是 1、或尺寸小于 UI 下限，一律当坏状态、不采用也不回写）。两边各管一头，别互相套。

export interface Geom {
  x: number
  y: number
  width: number
  height: number
}

export interface ChromeState {
  version: 1
  /** 关闭/保存时是否最大化 */
  max: boolean
  /** 最近一次正常态的外框几何；最大化期间不更新 */
  normal: Geom
}

// UI 可用的正常态下限（自定）：再小放不下左侧导航 200 与画布一列，界面本身就没法用了。
// Go 侧另有自己的兜底范围（window_chrome_state.go 的 320×240，管的是「别被手改的文件开成一条缝」），
// 两边不是同一对数：那边防坏文件，这边管界面可用。读到小于这里的值按坏状态处理，不拿来摆窗口。
export const MIN_WIDTH = 640
export const MIN_HEIGHT = 400

export function defaultChrome(): ChromeState {
  return {version: 1, max: false, normal: {x: 100, y: 100, width: 1412, height: 834}}
}

function finite(v: unknown): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? Math.round(v) : null
}

/** 解析 Go 给的整份 JSON。任何一处不认识就返回 null——不猜、不采用半份。
 *  未知 version 也返回 null：往后加字段要另起一条路，不按 1 硬读。 */
export function parseChromeState(raw: string | null | undefined): ChromeState | null {
  if (!raw) return null
  let o: unknown
  try {
    o = JSON.parse(raw)
  } catch {
    return null
  }
  if (!o || typeof o !== 'object') return null
  const c = o as Record<string, unknown>
  if (c.version !== 1) return null
  if (typeof c.max !== 'boolean') return null
  const n = c.normal
  if (!n || typeof n !== 'object') return null
  const g = n as Record<string, unknown>
  const x = finite(g.x)
  const y = finite(g.y)
  const width = finite(g.width)
  const height = finite(g.height)
  if (x === null || y === null || width === null || height === null) return null
  if (width < MIN_WIDTH || height < MIN_HEIGHT) return null
  return {version: 1, max: c.max, normal: {x, y, width, height}}
}

export function chromeStateJson(s: ChromeState): string {
  return JSON.stringify({version: 1, max: s.max, normal: s.normal})
}

/** 位置与尺寸取整后逐项比。容差默认 1px：Wails 报的是 DPI 换算后的整数，
 *  同一个位置来回读会有 ±1 的抖动，按「变了」写盘只会白写。 */
export function sameGeom(a: Geom | null | undefined, b: Geom | null | undefined, tol = 1): boolean {
  if (!a || !b) return false
  return (
    Math.abs(a.x - b.x) <= tol &&
    Math.abs(a.y - b.y) <= tol &&
    Math.abs(a.width - b.width) <= tol &&
    Math.abs(a.height - b.height) <= tol
  )
}

export function geomOf(pos: {x: number; y: number}, size: {w: number; h: number}): Geom {
  return {x: Math.round(pos.x), y: Math.round(pos.y), width: Math.round(size.w), height: Math.round(size.h)}
}

/** 正常态才画那圈 1px 描边：没有 Wails 运行时（浏览器预览）不画，最大化/全屏也不画 */
export function showsOutline(available: boolean, max: boolean): boolean {
  return available && !max
}

/** Wails 运行时的窗口开关（只取这一条规则用到的字段） */
export interface ResizeFlags {
  enableResize?: boolean
  resizeEdge?: string
  defaultCursor?: string | null
}

/** 最大化时关掉边框缩放热区，还原时打开。
 *
 *  只关 enableResize 不够：Wails 的 mousedown 先看 `flags.resizeEdge`（不看 enableResize），
 *  一旦它非空就把这次点击当成缩放（`WailsInvoke("resize:"+edge)` + preventDefault），
 *  而 resizeEdge 只有 mousemove 那条路会清 —— 那条路在 enableResize=false 时直接 return。
 *  于是「光标最后一次停在边线上 → 最大化」之后，每次点击都会被当成缩放：点击被吞、窗口被打回还原。
 *  所以任何时候都把它清掉；还原后 mousemove 会按指针位置重新设。 */
export function applyResizeFlags(flags: ResizeFlags, on: boolean): void {
  flags.enableResize = on
  flags.resizeEdge = undefined
}

/** 这个点算不算「顶栏空白」（Wails 拖动区的判据，与运行时 dragTest 同一口径）。
 *  双击最大化只在这种地方生效：页签（双击重命名）、按钮、搜索框都是 no-drag，不该被双击切换窗口。 */
export function isDragTarget(value: string | null | undefined): boolean {
  return (value ?? '').trim() === 'drag'
}
