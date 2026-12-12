import {z} from 'zod'
import {app, type AppState, type ChatMessage} from '../core/appState'
import {backend, type AiSessionMessage, type AiSessionMeta, type AiSessionResp} from '../core/backend'
import {defineCommand} from '../core/commands'
import {createStore} from '../core/store'
import {showToast} from '../core/toast'
// 切会话前要收掉还在流的那一轮（R-WB-200 缺陷 2）：chatClient 也引用本文件的会话 id 函数，
// 两边只在命令运行时互相调用，不在模块初始化时取值，循环引用不产生初始化顺序问题。
import {closeAcpSession, stopCurrentChat} from './chatClient'
import {clearSendQueue, undoBusy} from './sendQueue'
import {clock} from '../lib/format.ts'
import {
  defaultTitle, fromWireMessages, localStamp, msText, newSessionId, sessionOpenChanges, shortSessionId, toWireMessages, turnSessionId, undoEmptiedRow,
} from './sessionModel'

// 侧栏会话（R-WB-153）：用户要的是「可诊断」——出问题时挑出那一次对话，拿到一个 id，
// 顺着它还原当时的推理、工具调用、耗时与输出。所以这一层只管四件事：
//   1. 一个稳定、可见、可复制的会话 id（一段对话从头到尾同一个）；
//   2. 每轮结束把这轮连同推理/工具/耗时写进 Go 的 ai_assistant_sessions；
//   3. 能列出、切换、改名、置顶、删除历史会话。
// 会话内容的唯一真相源是 Go 的库；localStorage 不存第二份。后端没有这几条绑定时
// （浏览器 mock / 旧 exe）退化成「本次运行的内存会话」，界面上写明，不假装已经落盘。

export interface SessionSave {
  status: 'idle' | 'saving' | 'saved' | 'error'
  /** 最近一次写成功/失败的时刻 HH:MM:SS */
  at?: string
  error?: string
}

export interface SessionState {
  list: AiSessionMeta[]
  listStatus: 'idle' | 'loading' | 'ready' | 'error'
  listError?: string
  /** 当前会话 id；null = 还没开始对话 */
  current: string | null
  /** 当前会话在列表里的标题（空串＝未命名） */
  title: string
  /** 正在把某个会话的消息从库里读回来 */
  loading: boolean
  loadError?: string
  save: SessionSave
  /** disk = Go 的 ai_assistant_sessions；memory = 本次运行的内存（后端没有绑定） */
  store: 'disk' | 'memory'
  /** 刚点「新会话」、还一句话没说（R-WB-194）：列表顶部显示「新会话（未命名）」草稿行；
   *  首句发出后转正式；没说过话就切走＝丢弃，不留下幽灵会话。 */
  draft: boolean
}

export const aiSessions = createStore<SessionState>({
  list: [],
  listStatus: 'idle',
  current: null,
  title: '',
  loading: false,
  save: {status: 'idle'},
  store: 'disk',
  draft: false,
})

const LIST_LIMIT = 50
/** 内存会话（后端没有会话库时用），key 是会话 id。 */
const memory = new Map<string, {messages: AiSessionMessage[]; title: string; updatedAt: string; pinned: boolean}>()

/** 本次运行由我们新建的会话 id：只有它们才自动写默认标题，重启后读到的一律不覆盖用户标题。 */
const created = new Set<string>()

let idSeq = 0
let switching = false
let cleared: {id: string | null; messages: ChatMessage[]} | null = null
/** 撤销撤空后的待删除会话：保存失败时保留，下一次保存先重试删除。 */
const emptiedRows = new Set<string>()
let lastMessages = app.get().messages

function patch(p: Partial<SessionState>): void {
  aiSessions.set(s => ({...s, ...p}))
}

function errText(e: unknown): string {
  const m = (e as Error)?.message
  return m ? m : String(e)
}

interface SessionApi {
  list(keyword: string, limit: number): Promise<AiSessionMeta[]>
  get(id: string): Promise<AiSessionResp>
  save(id: string, messages: AiSessionMessage[]): Promise<void>
  rename(id: string, title: string): Promise<void>
  pin(id: string, pinned: boolean): Promise<void>
  remove(id: string): Promise<void>
}

/** 后端绑定收成一份；缺任何一条必要绑定就整层退到内存（半套接口比没有更难说清）。
 *  改名/置顶/删除三条单列：旧宿主可能只少其中一条，缺哪个就报哪条，其余照用。 */
function api(): SessionApi | null {
  const b = backend()
  const {ListAiAssistantSessions: list, GetAiAssistantSession: get, SaveAiAssistantSession: save} = b
  if (!list || !get || !save) return null
  return {
    list: async (kw, limit) => (await list(kw, limit)) ?? [],
    get: async id => (await get(id)) ?? {messages: [], sessionId: id},
    save: (id, messages) => save(id, messages),
    rename: (id, title) => b.RenameAiAssistantSession
      ? b.RenameAiAssistantSession(id, title)
      : Promise.reject(new Error('当前后端还没有会话改名接口（RenameAiAssistantSession）')),
    pin: (id, pinned) => b.SetAiAssistantSessionPinned
      ? b.SetAiAssistantSessionPinned(id, pinned)
      : Promise.reject(new Error('当前后端还没有会话置顶接口（SetAiAssistantSessionPinned）')),
    remove: id => b.DeleteAiAssistantSession
      ? b.DeleteAiAssistantSession(id)
      : Promise.reject(new Error('当前后端还没有会话删除接口（DeleteAiAssistantSession）')),
  }
}

/** 后端有没有会话库；界面据此写「已落库」还是「只在内存」。 */
export function sessionStoreKind(): 'disk' | 'memory' {
  return api() ? 'disk' : 'memory'
}

function titleOf(id: string): string {
  return aiSessions.get().list.find(m => m.sessionId === id)?.title ?? ''
}

/** 把 current 指到某个 id，并把与「这个会话」绑定的瞬时状态一起重置。 */
function setCurrent(id: string | null): void {
  patch({current: id, title: id ? titleOf(id) : '', loadError: undefined})
  lastMessages = app.get().messages
  cleared = null
}

/** 新起一个会话 id 并设为当前（不碰消息；调用方决定清不清空界面）。 */
export function mintSessionId(): string {
  idSeq += 1
  const id = newSessionId(Date.now(), idSeq)
  created.add(id)
  setCurrent(id)
  return id
}

/** 发消息前要的会话 id：已经有就用它，没有就现开一个。 */
export function ensureSessionId(): string {
  return aiSessions.get().current ?? mintSessionId()
}

/** 这一轮该用哪个 id；返回空串表示换了模型连接、要另起一个（卡面口径：一段对话一个 id）。 */
export function sessionIdForTurn(config: number, prev: {id: string; config: number} | null): string {
  return turnSessionId(aiSessions.get().current ?? '', prev, config)
}

// —— 列表 ——

export async function refreshSessions(keyword = ''): Promise<void> {
  const store = sessionStoreKind()
  patch({store})
  if (store === 'memory') {
    const list = [...memory.entries()]
      .map(([sessionId, v]) => ({sessionId, title: v.title, updatedAt: v.updatedAt, pinned: v.pinned}))
      .sort((a, b) => Number(b.pinned) - Number(a.pinned) || (a.updatedAt < b.updatedAt ? 1 : -1))
    patch({list, listStatus: 'ready', listError: undefined})
    return
  }
  patch({listStatus: 'loading', listError: undefined})
  try {
    const list = await api()!.list(keyword, LIST_LIMIT)
    patch({list, listStatus: 'ready'})
  } catch (e) {
    patch({listStatus: 'error', listError: errText(e)})
  }
}

let listOnce: Promise<void> | null = null
/** 侧栏第一次打开时拉一次列表；失败不阻塞界面。 */
export function ensureSessionsLoaded(): void {
  if (aiSessions.get().listStatus === 'ready' || aiSessions.get().listStatus === 'loading') return
  listOnce ??= refreshSessions()
}

// —— 落库 ——

let chain: Promise<void> = Promise.resolve()

/** 一轮结束（成功/失败/停止）写一次。排队写：前一份没写完不并发写同一行。 */
export function persistCurrent(requireSaved = false): Promise<void> {
  chain = chain.then(doPersist, doPersist)
  // 自动保存把失败留在可见状态；显式撤销需要把持久化失败交回操作入口。
  return requireSaved ? chain : chain.catch(() => {})
}

async function doPersist(): Promise<void> {
  // 删除义务属于原会话，跨切换和新消息保留；只有数据库确认成功才移除。
  for (const emptied of [...emptiedRows]) {
    await dropEmptiedSession(emptied)
    emptiedRows.delete(emptied)
  }
  const st = aiSessions.get()
  const id = st.current
  if (!id) return
  const messages = app.get().messages
  if (!messages.length) return
  const wire = toWireMessages(messages)
  const store = sessionStoreKind()
  patch({save: {status: 'saving'}, store})
  try {
    if (store === 'memory') {
      const prev = memory.get(id)
      memory.set(id, {messages: wire, title: prev?.title || deriveTitle(messages), updatedAt: nowStamp(), pinned: prev?.pinned ?? false})
    } else {
      const a = api()!
      await a.save(id, wire)
      // 标题只在「本次运行新建的会话」第一次写成功后自动取一次，之后用户改过的不再覆盖
      if (created.has(id)) {
        created.delete(id)
        const t = deriveTitle(messages)
        if (t) {
          try { await a.rename(id, t) } catch { /* 标题失败不影响内容已存 */ }
        }
      }
    }
    patch({save: {status: 'saved', at: clock(), ...(aiSessions.get().draft ? {draft: false} : {})}})
    void refreshSessions()
  } catch (e) {
    // 写失败要在界面上看得出来：存没存本身就是用户要的诊断信息（卡面第 5 条）
    patch({save: {status: 'error', at: clock(), error: errText(e)}})
    throw e
  }
}

/** 撤销撤空后把库里那一行删掉（R-WB-260「撤销是显式动作」）：界面 0 条，库也 0 条，
 *  整实例重启后它不会再冒出来。Go 的删除同时清 chat_memory，模型上下文也回到这条之前；
 *  raw 不动，撤销边界 `@@undo {"keep":0}` 是这次操作的只追加记录。 */
async function dropEmptiedSession(id: string): Promise<void> {
  const store = sessionStoreKind()
  patch({save: {status: 'saving'}, store})
  try {
    if (store === 'memory') memory.delete(id)
    else await api()!.remove(id)
    created.delete(id)
    patch({save: {status: 'saved', at: clock()}})
    void refreshSessions()
  } catch (e) {
    patch({save: {status: 'error', at: clock(), error: errText(e)}})
    throw e
  }
}

/** 默认标题：本轮会话里第一条用户提问（卡面第 6 条，12–20 字，取 18）。 */
function deriveTitle(messages: readonly ChatMessage[]): string {
  const first = messages.find(m => m.role === 'user' && m.text.trim())
  return first ? defaultTitle(first.text) : ''
}

function nowStamp(): string {
  return localStamp(new Date())
}

// —— 读取 / 切换 ——

async function loadInto(id: string): Promise<void> {
  switching = true
  // 切到别的会话＝放弃了还没说话的那份草稿（不建行、不写库，不留幽灵会话）
  patch({loading: true, loadError: undefined, ...(aiSessions.get().draft ? {draft: false} : {})})
  setCurrent(id)
  try {
    const store = sessionStoreKind()
    const raw = store === 'memory' ? memory.get(id)?.messages ?? [] : (await api()!.get(id)).messages
    app.set(s => ({...s, messages: fromWireMessages(raw), contextMeter: undefined}))
    patch({loading: false})
  } catch (e) {
    patch({loading: false, loadError: errText(e)})
  } finally {
    switching = false
    lastMessages = app.get().messages
  }
}

/** 界面快照：切走之前留一份，撤销时原样放回（不重新读库，读库会把「刚发的还没存的一轮」丢掉）。 */
interface Snap {current: string | null; messages: ChatMessage[]; title: string; meter: AppState['contextMeter']; draft: boolean}

function snapshot(): Snap {
  return {
    current: aiSessions.get().current, messages: app.get().messages, title: aiSessions.get().title,
    meter: app.get().contextMeter, draft: aiSessions.get().draft,
  }
}

function restore(s: Snap): void {
  switching = true
  try {
    patch({current: s.current, title: s.title, loading: false, loadError: undefined, draft: s.draft})
    app.set(x => ({...x, messages: s.messages, contextMeter: s.meter}))
    lastMessages = s.messages
  } finally {
    switching = false
  }
}

// —— 清空对话时的会话切换 ——
// ai.clearChat 在命令层（不在本卡可改范围内）只清消息不换 id：同一段时间线接着写会把旧内容覆盖掉。
// 这里盯着消息从「有」到「空」的那一下，换一个新 id；撤销把原数组放回来时再换回去，
// 一段话永远只对应一个 id。
app.subscribe(() => {
  const next = app.get().messages
  if (next === lastMessages) return
  const prev = lastMessages
  lastMessages = next
  if (switching) return
  // 草稿转正式：说到第一句话就不再是「新会话（未命名）」（R-WB-194）
  if (aiSessions.get().draft && next.length > 0) patch({draft: false})
  if (prev.length > 0 && next.length === 0) {
    const from = aiSessions.get().current
    mintSessionId()                       // 会清掉 cleared，所以先换 id 再记住「刚才那段属于谁」
    cleared = {id: from, messages: prev}
    // 撤销撤空：库里那一行跟着删；清空对话/删消息同样清空界面，但旧会话留在历史里（R-WB-260）
    const emptied = undoEmptiedRow(undoBusy.get(), from)
    if (emptied) emptiedRows.add(emptied)
    patch({save: {status: 'idle'}})
    return
  }
  if (cleared && next === cleared.messages) {
    const back = cleared.id
    cleared = null
    if (back) { setCurrent(back); patch({save: {status: 'idle'}}) }
    return
  }
  if (cleared) cleared = null
})

/** 把当前会话的 id 复制到剪贴板；剪贴板不可用（无权限 / 窗口没聚焦）时，
 *  退成「把会话条上那串 id 选中」，用户按 Ctrl+C 就能拿走，并如实说清走的是哪条路。 */
export async function copySessionId(): Promise<void> {
  const id = aiSessions.get().current
  if (!id) { showToast('还没有会话 id（先说一句话）', {tone: 'warn'}); return }
  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(id)
      showToast(`已复制会话 id：${id}`)
      return
    } catch {
      // 落到下面的选中兜底
    }
  }
  const el = document.querySelector<HTMLElement>('[data-session-id]')
  const sel = window.getSelection()
  if (el && sel) {
    const range = document.createRange()
    range.selectNodeContents(el)
    sel.removeAllRanges()
    sel.addRange(range)
    showToast('剪贴板不可用：会话 id 已选中，按 Ctrl+C 复制', {tone: 'warn'})
    return
  }
  showToast(`剪贴板不可用；会话 id：${id}`, {tone: 'warn'})
}

/** 会话在列表里的时间：只显示日期与时刻，库里给的是 "YYYY-MM-DD HH:MM:SS"。 */
export function listTime(updatedAt: string): string {
  const s = (updatedAt ?? '').trim()
  if (!s) return '时间未知'
  return s.length >= 16 ? s.slice(5, 16) : s
}

// —— 命令 ——
// 会话按钮经注册命令修改状态并提供撤销（规范 v3 §2）。

defineCommand({
  id: 'ai.session.new',
  title: '新开一个会话（当前会话已保存的内容留在列表里）',
  params: z.object({}),
  risk: 'edit',
  describe: () => '新开 AI 会话',
  changed(_p, r: Snap) { return r.current !== aiSessions.get().current || r.messages.length > 0 },
  async run() {
    const prev = snapshot()
    // 队列属于这一段对话：切走就丢（先把丢几条说出来），不让排队的一条发进新会话
    clearSendQueue('新开会话')
    await stopCurrentChat()          // 旧会话还在流：先取消并收尾，别让它的迟到的增量写进新会话
    await closeAcpSession()          // ACP 子进程属于旧会话：关掉，不带进新会话
    await persistCurrent()          // 先保住还没写进库的这一轮
    mintSessionId()
    app.set(s => ({...s, messages: [], contextMeter: undefined}))
    // 草稿态：还没说话，会话列表顶部先占一行「新会话（未命名）」
    patch({save: {status: 'idle'}, draft: true})
    return prev
  },
  undo(prev) { restore(prev) },
})

defineCommand({
  id: 'ai.session.open',
  title: '切到一个历史会话，把它当时的消息读回来',
  params: z.object({id: z.string().min(1)}),
  risk: 'edit',
  describe: ({id}: {id: string}) => `切到会话「${titleOf(id) || shortSessionId(id)}」`,
  // changed 在 run() 之后求值（core/commands.ts 派发顺序），那时 current 已经切过去了；
  // 用 run 返回的切换前快照比较，目标即当前会话时不算实际变化（R-WB-023）。
  changed({id}: {id: string}, prev: Snap) { return sessionOpenChanges(prev.current, id) },
  async run({id}) {
    const prev = snapshot()
    // 排队的一条只属于当前这段对话：切走就丢，不让它发进另一个会话
    clearSendQueue('切到别的会话')
    await stopCurrentChat()          // 旧会话还在流：先取消并收尾，避免新旧两轮流事件抢同一个 currentId
    await closeAcpSession()          // ACP 子进程属于旧会话：切走即关
    await persistCurrent()
    await loadInto(id)
    return prev
  },
  undo(prev) { restore(prev) },
})

defineCommand({
  id: 'ai.session.rename',
  title: '改会话标题（空标题＝清除自定义，回退到首条提问）',
  params: z.object({id: z.string().min(1), title: z.string().max(40)}),
  risk: 'edit',
  describe: ({title}: {title: string}) => `把会话标题改为「${title.trim() || '（清除）'}」`,
  async run({id, title}) {
    const before = titleOf(id)
    const t = title.trim()
    const a = api()
    if (!a) {
      const row = memory.get(id)
      if (row) memory.set(id, {...row, title: t})
    } else {
      await a.rename(id, t)
    }
    await refreshSessions()
    if (aiSessions.get().current === id) patch({title: t})
    return {id, before}
  },
  async undo({id, before}) {
    const a = api()
    if (!a) {
      const row = memory.get(id)
      if (row) memory.set(id, {...row, title: before})
    } else {
      await a.rename(id, before)
    }
    await refreshSessions()
    if (aiSessions.get().current === id) patch({title: before})
  },
})

defineCommand({
  id: 'ai.session.pin',
  title: '置顶 / 取消置顶一个会话（置顶的排在列表最前）',
  params: z.object({id: z.string().min(1), pinned: z.boolean()}),
  risk: 'edit',
  describe: ({pinned}: {pinned: boolean}) => (pinned ? '置顶会话' : '取消置顶'),
  async run({id, pinned}) {
    const a = api()
    if (!a) {
      const row = memory.get(id)
      if (row) memory.set(id, {...row, pinned})
    } else {
      await a.pin(id, pinned)
    }
    await refreshSessions()
    return {id}
  },
  async undo({id}) {
    const a = api()
    if (!a) {
      const row = memory.get(id)
      if (row) memory.set(id, {...row, pinned: !row.pinned})
    } else {
      await a.pin(id, !(aiSessions.get().list.find(m => m.sessionId === id)?.pinned ?? false))
    }
    await refreshSessions()
  },
})

defineCommand({
  id: 'ai.session.delete',
  title: '删除一个会话（连同它的对话记忆）；撤销会把消息原样写回去',
  params: z.object({id: z.string().min(1)}),
  risk: 'edit',
  describe: ({id}: {id: string}) => `删除会话「${titleOf(id) || shortSessionId(id)}」`,
  async run({id}) {
    const a = api()
    const meta = aiSessions.get().list.find(m => m.sessionId === id)
    const messages: AiSessionMessage[] = a ? (await a.get(id)).messages ?? [] : memory.get(id)?.messages ?? []
    if (a) await a.remove(id)
    else memory.delete(id)
    // 删掉的正是当前会话：界面上这段对话已经没有归处，换一个新会话，别让下一句写进已删的行
    if (aiSessions.get().current === id) {
      clearSendQueue('删掉了当前会话')
      mintSessionId()
      app.set(s => ({...s, messages: [], contextMeter: undefined}))
      patch({save: {status: 'idle'}})
    }
    await refreshSessions()
    return {id, messages, title: meta?.title ?? '', pinned: meta?.pinned ?? false}
  },
  async undo({id, messages, title, pinned}) {
    const a = api()
    if (!a) {
      memory.set(id, {messages, title, updatedAt: nowStamp(), pinned})
    } else {
      await a.save(id, messages)
      if (title) await a.rename(id, title)
      if (pinned) await a.pin(id, true)
    }
    await refreshSessions()
  },
})

defineCommand({
  id: 'ai.session.refresh',
  title: '重新读取会话列表',
  params: z.object({}),
  risk: 'read',
  run() { return refreshSessions() },
})

defineCommand({
  id: 'ai.session.copyId',
  title: '复制当前会话 id',
  params: z.object({}),
  risk: 'read',
  view: true,
  run() { return copySessionId() },
})

/** 给界面用的：当前会话一行字（id / 状态 / 耗时口径都从这里取，视图不自己拼）。 */
export function sessionLine(): string {
  const s = aiSessions.get()
  if (!s.current) return '还没有会话'
  return `${s.current}${s.title ? ' · ' + s.title : ''}`
}

/** 耗时一行：首字 / 整轮；没记录就照写「未记录」。 */
export function timingLine(t: ChatMessage['timing']): string {
  if (!t) return '耗时：未记录（这一轮没有计时）'
  return `首字 ${msText(t.firstTokenMs)} · 整轮 ${msText(t.totalMs)}`
}
