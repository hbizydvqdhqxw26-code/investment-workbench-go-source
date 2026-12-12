import {backend} from './backend'
import {execute} from './commands'
import {getUiState, pointer, type UiState} from './uiState'
import {clock} from '../lib/format'

// 一键报问题（工具收拢 T7）：用户看到不对劲时按 Ctrl+Alt+R，把这一屏能取证的东西一次打包——
// 界面状态（ui.getState 的同一份）、最近操作记录（history.list 的同一份投影）、控制台错误、
// 光标下的容器 id 与文案、当前页面/布局/后端类型。用户口头描述经常对不上具体操作，
// 这份记录让开发者（和定位工具 T3）从「现象」直接走到「哪一个容器的哪一句文案」。
//
// 边界：前端拿不到的两件事由 Go 半补——写文件（数据目录 agent-feedback/，只追加）与窗口截图。
// 老 exe 没有 ReportUiIssue 绑定时，记录仍留在页面里（window.__wbReport.last()），如实提示未写入。
//
// 字段里 locate 是留给 T3（workbench_locate）的入口：容器 id / 类型 / 界面文案 / aria-label；
// 映射到 文件:行 由定位工具做，这里不猜。

export interface DiagEntry {
  time: string
  kind: 'error' | 'rejection' | 'console'
  message: string
  stack?: string
  source?: string
}

export interface FeedbackBundle {
  kind: 'ui'
  time: string
  at: string
  /** 后端类型：wails = 真机，mock = 浏览器预览 */
  backend: string
  page: string
  layout: {id: string; title: string}
  /** 调用方补的一句话（用户/模型/脚本）；没有就是空的 */
  note: {title: string; detail: string}
  /** 光标下的容器：id、类型、整格文字、命中元素的 aria-label */
  pointer: {panelId: string | null; panelType: string | null; title: string | null; text: string; ariaLabel: string}
  /** 当前焦点元素（用户刚点过哪儿，常是问题所在） */
  focus: {tag: string; ariaLabel: string; text: string}
  ui: UiState
  ops: unknown
  consoleErrors: DiagEntry[]
  /** 给 T3 的定位入口；与 pointer 一致，单列出来免得定位工具要懂 ui.getState 的结构 */
  locate: {panelId: string | null; panelType: string | null; title: string | null; uiText: string; ariaLabel: string}
  /** 截图由 Go 半存成同 id 的 .png；前端不伪造 */
  screenshot: null
}

const MAX_ERRORS = 40
const errors: DiagEntry[] = []
let started = false
let last: FeedbackBundle | null = null
const pos = {x: 0, y: 0}

function stamp(): string {
  return clock()
}

function push(kind: DiagEntry['kind'], message: string, stack?: string, source?: string): void {
  if (!message) return
  errors.push({time: stamp(), kind, message: message.slice(0, 2000), stack: stack?.slice(0, 4000), source})
  if (errors.length > MAX_ERRORS) errors.splice(0, errors.length - MAX_ERRORS)
}

/** 尽早调用一次（main.tsx 顶部）：之后页面里出现的报错都留在环形缓冲里，报问题一起带走。 */
export function startDiagCollector(): void {
  if (started || typeof window === 'undefined') return
  started = true
  const origError = console.error.bind(console)
  console.error = (...args: unknown[]) => {
    try {
      push('console', args.map(a => (a instanceof Error ? `${a.message}\n${a.stack ?? ''}` : typeof a === 'string' ? a : JSON.stringify(a))).join(' '))
    } catch {
      push('console', args.map(String).join(' '))
    }
    origError(...args)
  }
  window.addEventListener('error', e => {
    push('error', e.message || '脚本错误', e.error instanceof Error ? e.error.stack : undefined,
      e.filename ? `${e.filename}:${e.lineno}:${e.colno}` : undefined)
  })
  window.addEventListener('unhandledrejection', e => {
    const r = e.reason
    push('rejection', r instanceof Error ? r.message : String(r ?? '未处理的拒绝'), r instanceof Error ? r.stack : undefined)
  })
  window.addEventListener('pointermove', e => { pos.x = e.clientX; pos.y = e.clientY }, {passive: true})
}

/** 最近的控制台错误（新的在后）。 */
export function diagErrors(): DiagEntry[] {
  return errors.slice()
}

export function lastFeedback(): FeedbackBundle | null {
  return last
}

function clip(s: string | null | undefined, n = 300): string {
  return (s ?? '').replace(/\s+/g, ' ').trim().slice(0, n)
}

function hitUnderPointer() {
  const el = typeof document !== 'undefined' ? document.elementFromPoint(pos.x, pos.y) as HTMLElement | null : null
  const cell = el?.closest('[data-wb-item]') as HTMLElement | null
  const panelId = cell?.dataset.wbItem ?? null
  const host = el?.closest('[aria-label]') as HTMLElement | null
  return {
    panelId,
    text: clip(cell?.innerText),
    ariaLabel: clip(el?.getAttribute('aria-label') ?? host?.getAttribute('aria-label')),
  }
}

function focusInfo() {
  const el = typeof document !== 'undefined' ? document.activeElement as HTMLElement | null : null
  if (!el || el === document.body) return {tag: '', ariaLabel: '', text: ''}
  // 输入框读 value（innerText 对它们没有内容）；其它元素读可见文字
  const text = el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement ? el.value : el.innerText
  return {tag: el.tagName.toLowerCase(), ariaLabel: clip(el.getAttribute('aria-label')), text: clip(text)}
}

/** 打包一份记录。不改界面、不写文件；写文件由命令 ui.reportIssue 交给 Go 半。 */
export async function collectFeedback(note: {title?: string; detail?: string} = {}): Promise<FeedbackBundle> {
  const ui = getUiState()
  const hit = hitUnderPointer()
  // 光标不在容器上时退回应用自己记的悬停容器（键盘操作、容器刚移开也说得清）
  const panelId = hit.panelId ?? pointer.get().hoverPanel
  const panel = panelId ? ui.panels.find(p => p.id === panelId) : undefined
  let ops: unknown = null
  try {
    const r = await execute('history.list', {limit: 40}, 'user')
    ops = r.ok ? r.result : {error: r.error}
  } catch (e) {
    ops = {error: e instanceof Error ? e.message : String(e)}
  }
  const locate = {
    panelId,
    panelType: panel?.type ?? null,
    title: panel?.title ?? null,
    uiText: hit.text,
    ariaLabel: hit.ariaLabel,
  }
  const b: FeedbackBundle = {
    kind: 'ui',
    time: new Date().toISOString(),
    at: new Date().toLocaleString('zh-CN', {hour12: false}),
    backend: backend().kind,
    page: ui.page,
    layout: {id: ui.layout.id, title: ui.layout.title},
    note: {title: clip(note.title, 200), detail: clip(note.detail, 1000)},
    pointer: {panelId, panelType: locate.panelType, title: locate.title, text: locate.uiText, ariaLabel: locate.ariaLabel},
    focus: focusInfo(),
    ui,
    ops,
    consoleErrors: diagErrors(),
    locate,
    screenshot: null,
  }
  last = b
  return b
}

/** 交给 Go 半写盘；老 exe（或浏览器 mock）没有这个绑定时返回 null，调用方如实提示。 */
export async function saveFeedback(b: FeedbackBundle): Promise<string | null> {
  const fn = backend().ReportUiIssue
  if (!fn) return null
  return fn(JSON.stringify(b))
}
