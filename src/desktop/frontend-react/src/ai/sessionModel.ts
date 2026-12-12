import type {AiMode, ChatAcpEvent, ChatAgentTrace, ChatFetch, ChatMessage, ChatPlan, ChatRef, ChatStage, ChatTiming} from '../core/appState'
import type {AiSessionMessage, ModelMessage} from '../core/backend'
import {planOfWire, wireOfPlan} from './planGateModel.ts'

// 会话的纯规则（R-WB-153）：id 怎么起、raw 文件名怎么对、默认标题怎么取、消息在界面与库之间怎么换算。
// 这里不碰后端、不碰界面，方便 node 直接跑（sessionModel.test.mjs）。
//
// 「一个会话 id 对应一份 raw 日志」是这一卡的全部意义：用户报 id，我们要能开到
// `<数据目录>/logs/sidebar_<短id>_<sha6>.md`。文件名规则照抄 Go 的 chatRawFileName
// （backend/app_ai_chat_transcript.go:383–401），改一处就得两处一起改。

/** 会话 id 前缀：与旧侧栏的 `chat…` 同族，一眼认得出是侧栏会话。 */
const ID_PREFIX = 'chat'

/** raw 文件名规则里被保留的字符（Go 侧同样只留这些） */
const SAFE = /[0-9a-zA-Z_-]/

/** 短 id：raw 文件名里那一段。Go 取前 12 个安全字符；一个都没有时改用 id 的 sha256 前 12 位。 */
export function shortSessionId(id: string, sha256Hex = ''): string {
  const kept: string[] = []
  for (const ch of id.trim()) {
    if (SAFE.test(ch) && kept.length < 12) kept.push(ch)
  }
  if (kept.length) return kept.join('')
  // 没有可用字符时才落到哈希（与 Go 同一分支）；哈希未算出时给空串，调用方写「未知」
  return sha256Hex.slice(0, 12)
}

/** raw 文件名：`sidebar_<短id>_<sha6>.md`。sha6 = 整个 id 的 sha256 前 6 位（十六进制小写）。 */
export function sessionFileName(id: string, sha256Hex: string): string {
  return `sidebar_${shortSessionId(id, sha256Hex)}_${sha256Hex.slice(0, 6)}.md`
}

/** 新会话 id：`chat` + base36 时间戳 + 两位序号。
 *  时间戳在前保证同分钟内也按创建先后排；前 12 个字符就是 raw 文件名的短 id，
 *  人读得出来是「什么时候开的会话」，机器也认得出是同一个。 */
export function newSessionId(now: number, seq: number): string {
  return `${ID_PREFIX}${now.toString(36)}${(seq % 36).toString(36)}`
}

/** 同一段对话继续用同一个 id 的条件（卡面判据 1/2）：模型连接没换。
 *  返回空串表示「要另起一个」——换连接＝Go 侧上下文不通用，新会话的 raw 也从新文件开始。 */
export function turnSessionId(current: string, prev: {id: string; config: number} | null, config: number): string {
  if (prev && prev.config !== config) return ''
  return current
}

/** 切到另一个会话算不算一次实际变化（R-WB-023）：派发层在 run() 之后才求值 changed，
 *  那时 current 已经切过去了；用切换前的 current 与目标比——目标就是当前会话时不算变化，
 *  操作页不该多一条。
 */
export function sessionOpenChanges(prevCurrent: string | null, targetId: string): boolean {
  return prevCurrent !== targetId
}

/** 界面从「有消息」变成「一条不剩」的那一下，库里对应的会话行要不要跟着走（R-WB-260）：
 *  撤销撤空＝回到第一条之前，那一行要删——撤到空和「新建后没说过话」是同一种状态，不该占一行；
 *  清空对话、删消息也会把界面清空，但它们不是撤销，旧会话留在历史里。 */
export function undoEmptiedRow(undoInFlight: boolean, from: string | null): string | null {
  return undoInFlight && from ? from : null
}

/** 一次落库要做什么：有消息照常写；空会话不写（Go 侧写空数组也直接返回，不建行）；
 *  只有撤销刚刚撤空（emptiedId 指到那一行）时才动库——删掉那一行，让库与界面一样是 0 条。 */
export function persistAction(messageCount: number, emptiedId: string | null): 'write' | 'skip' | 'delete' {
  if (messageCount > 0) return 'write'
  return emptiedId ? 'delete' : 'skip'
}

/** 默认标题（卡面第 6 条：首条提问前 12–20 字）：压成一行、去掉首尾空白，
 *  取前 18 个字。不去标点、不改写，用户当时问的是什么就留什么。 */
export function defaultTitle(text: string, limit = 18): string {
  const flat = text.replace(/\s+/g, ' ').trim()
  const runes = [...flat]
  return runes.length > limit ? runes.slice(0, limit).join('') : flat
}

/** 本机时间戳 "YYYY-MM-DD HH:MM:SS"：与 Go 侧 raw 日志里写的时区口径一致（都是本机时间）。
 *  不能用 toISOString——那是 UTC，界面读回来会差时区，跟 raw 日志对不上。实现归 lib/format（R-WB-204）。 */
export {localStamp} from '../lib/format.ts'

/** 库里 timeline 键的口径：本应用写入的版本号。读到没有这个版本号的 timeline（旧侧栏或别的写方）就不解释。 */
export const TIMELINE_V = 1

/** 关注项保存标题，历史引用可带数据时点。 */
export interface WireRef {
  key: string
  title: string
  asOf: string | null
  asOfDate?: string | null
  fetchedAt: string | null
}

interface TimelineV1 {
  v: number
  modelMessages?: ModelMessage[]
  timing?: ChatTiming
  status?: 'error' | 'cancelled'
  refs?: WireRef[]
  /** 结构化阶段（R-WB-264）：seq/title/summary 与执行日志逐字相同，at 是标记时正文长度。 */
  stages?: ChatStage[]
  /** 本轮的子代理块（R-WB-245）：读回后对话流里的手风琴块与实时看到的一致。 */
  agents?: ChatAgentTrace[]
  /** 本轮收到的 ACP 原始更新事件：读回后仍可展开核对。 */
  acpEvents?: ChatAcpEvent[]
  /** 这一轮关联的计划卡（R-WB-284 D3b）：切回历史会话时原样恢复，不退化成空白或只剩正文。 */
  plan?: ChatPlan
  /** 这一轮用的发送模式（R-WB-284 D6）：身份行读回后仍能写「自动 / 计划…」，不认识的值照原样留着、界面不翻译 */
  mode?: AiMode
}

function parseTimeline(raw: unknown): TimelineV1 | null {
  let v: unknown = raw
  if (typeof v === 'string') {
    try { v = JSON.parse(v) } catch { return null }
  }
  if (!v || typeof v !== 'object' || Array.isArray(v)) return null
  const t = v as TimelineV1
  return typeof t.v === 'number' && t.v === TIMELINE_V ? t : null
}

function parseTools(raw: unknown): ChatFetch[] | undefined {
  let v: unknown = raw
  if (typeof v === 'string') {
    try { v = JSON.parse(v) } catch { return undefined }
  }
  if (!Array.isArray(v)) return undefined
  const out: ChatFetch[] = []
  for (const item of v) {
    if (!item || typeof item !== 'object') continue
    const f = item as Partial<ChatFetch>
    if (typeof f.name !== 'string' || !f.name) continue
    out.push({
      name: f.name,
      status: typeof f.status === 'string' ? f.status : '',
      ...(typeof f.args === 'string' && f.args ? {args: f.args} : {}),
      ...(typeof f.result === 'string' && f.result ? {result: f.result} : {}),
      ...(typeof f.resultRef === 'string' && f.resultRef ? {resultRef: f.resultRef} : {}),
      ...(typeof f.asOf === 'string' && f.asOf ? {asOf: f.asOf} : {}),
      ...(typeof f.ms === 'number' && Number.isFinite(f.ms) ? {ms: f.ms} : {}),
      ...(typeof f.error === 'string' && f.error ? {error: f.error} : {}),
      // 执行身份（R-WB-245）：同 callId 合并与子代理归块的依据，读回时逐字段保留
      ...(typeof f.callId === 'string' && f.callId ? {callId: f.callId} : {}),
      ...(typeof f.agent === 'string' && f.agent ? {agent: f.agent} : {}),
      ...(typeof f.agentCallId === 'string' && f.agentCallId ? {agentCallId: f.agentCallId} : {}),
      ...(typeof f.parent === 'string' && f.parent ? {parent: f.parent} : {}),
    })
  }
  return out.length ? out : undefined
}

/** 库里的子代理块：agentCallId 必须非空；状态只认 done，其余按进行中（不编「已完成」）。 */
function parseAgents(raw: unknown): ChatAgentTrace[] | undefined {
  if (!Array.isArray(raw)) return undefined
  const out: ChatAgentTrace[] = []
  for (const item of raw) {
    if (!item || typeof item !== 'object') continue
    const a = item as Partial<ChatAgentTrace>
    if (typeof a.agentCallId !== 'string' || !a.agentCallId) continue
    out.push({
      agentCallId: a.agentCallId,
      status: a.status === 'done' ? 'done' : 'running',
      fetches: parseTools(a.fetches) ?? [],
      ...(typeof a.agent === 'string' && a.agent ? {agent: a.agent} : {}),
      ...(typeof a.parent === 'string' && a.parent ? {parent: a.parent} : {}),
      ...(typeof a.goal === 'string' && a.goal ? {goal: a.goal} : {}),
      ...(typeof a.step === 'string' && a.step ? {step: a.step} : {}),
      ...(typeof a.result === 'string' && a.result ? {result: a.result} : {}),
      ...(typeof a.startedAt === 'number' && Number.isFinite(a.startedAt) ? {startedAt: a.startedAt} : {}),
      ...(typeof a.endedAt === 'number' && Number.isFinite(a.endedAt) ? {endedAt: a.endedAt} : {}),
      ...(typeof a.ms === 'number' && Number.isFinite(a.ms) ? {ms: a.ms} : {}),
    })
  }
  return out.length ? out : undefined
}

/** 库里的阶段列表：形状不对的条目跳过（seq 必须是数字、title 必须非空），不编阶段。 */
export function parseStages(raw: unknown): ChatStage[] | undefined {
  if (!Array.isArray(raw)) return undefined
  const out: ChatStage[] = []
  for (const item of raw) {
    if (!item || typeof item !== 'object') continue
    const st = item as Partial<ChatStage>
    if (typeof st.seq !== 'number' || !Number.isFinite(st.seq)) continue
    if (typeof st.title !== 'string' || !st.title.trim()) continue
    out.push({
      seq: st.seq,
      title: st.title.trim(),
      ...(typeof st.summary === 'string' && st.summary.trim() ? {summary: st.summary.trim()} : {}),
      ...(typeof st.at === 'number' && Number.isFinite(st.at) ? {at: st.at} : {}),
    })
  }
  return out.length ? out : undefined
}

/** 库里的 ACP 原始事件：kind 非空才保留。 */
function parseAcpEvents(raw: unknown): ChatAcpEvent[] | undefined {
  if (!Array.isArray(raw)) return undefined
  const out: ChatAcpEvent[] = []
  for (const item of raw) {
    if (!item || typeof item !== 'object') continue
    const e = item as Partial<ChatAcpEvent>
    if (typeof e.kind !== 'string' || !e.kind.trim()) continue
    out.push({
      kind: e.kind.trim(),
      text: typeof e.text === 'string' ? e.text : '',
      ...(e.payload !== undefined ? {payload: e.payload} : {}),
    })
  }
  return out.length ? out : undefined
}

/** 界面消息 → 库里的一条。`time` 存完整时间（界面只显示 HH:MM，读回时要能还原）；取不到整轮耗时不写。 */
export function toWireMessage(m: ChatMessage): AiSessionMessage {
  const timeline: TimelineV1 = {v: TIMELINE_V}
  if (m.modelMessages?.length) timeline.modelMessages = m.modelMessages
  if (m.timing) timeline.timing = m.timing
  if (m.status === 'error' || m.status === 'cancelled') timeline.status = m.status
  if (m.refs.length) {
    timeline.refs = m.refs.map(r => ({
      key: r.key,
      title: r.title,
      asOf: r.asOf ?? null,
      asOfDate: r.asOfDate ?? null,
      fetchedAt: r.fetchedAt ?? null,
    }))
  }
  if (m.stages?.length) timeline.stages = m.stages
  if (m.agents?.length) timeline.agents = m.agents
  if (m.acpEvents?.length) timeline.acpEvents = m.acpEvents
  if (m.mode) timeline.mode = m.mode
  // 只落能读回来的卡（状态枚举 + 步骤原文都要在）；读回时 planOfWire 用同一份校验
  const plan = m.plan ? planOfWire(m.plan) : null
  if (plan) timeline.plan = wireOfPlan(plan)
  const out: AiSessionMessage = {
    role: m.role === 'user' ? 'user' : 'assistant',
    content: m.text,
  }
  if (m.model) out.modelName = m.model
  if (m.reasoning) out.reasoning = m.reasoning
  const full = fullTimeOf(m.sentAt ?? m.timing?.startedAt ?? '')
  if (full) out.time = full
  if (m.fetches?.length) out.toolCalls = m.fetches
  if (timeline.modelMessages || timeline.refs || timeline.status || timeline.timing || timeline.stages || timeline.agents || timeline.acpEvents || timeline.plan || timeline.mode) out.timeline = timeline
  return out
}

/** 只有完整时间才写进库（"2026-11-09T08:12:03" 或 "2026-11-09 08:12:03"）；
 *  界面的 HH:MM 补不出日期，硬拼一个「今天」就是把不知道写成知道。 */
function fullTimeOf(t: string): string {
  const s = t.trim()
  if (!s) return ''
  return /^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}/.test(s) ? s : ''
}

/** 库里的 一条 → 界面消息。id 用「载入序号」生成：同一份数据每次载入 id 相同，
 *  这样「切回旧会话再切走」不会产生两套 id。读不懂的 timeline 不解释（不猜耗时、不编引用）。 */
export function fromWireMessage(w: AiSessionMessage, seq: number): ChatMessage {
  const role = w.role === 'user' ? 'user' : 'ai'
  const t = parseTimeline(w.timeline)
  const refs: ChatRef[] = (t?.refs ?? []).map(r => ({
    key: r.key,
    title: r.title,
    asOf: r.asOf ?? null,
    asOfDate: r.asOfDate ?? null,
    fetchedAt: r.fetchedAt ?? null,
    snapshot: null,
    snapshotMissing: true,
  }))
  const time = (w.time ?? '').trim()
  const m: ChatMessage = {
    id: `s${seq}`,
    role,
    // 完整时间只显示 HH:MM；没有时间就是空串，界面不补「现在」
    time: /^\d{4}-\d{2}-\d{2}[ T]/.test(time) ? time.slice(11, 16) : time.slice(0, 5),
    text: typeof w.content === 'string' ? w.content : '',
    refs,
    status: t?.status === 'error' || t?.status === 'cancelled' ? t.status : 'done',
  }
  // 身份行要精确到秒（R-WB-284 D6）：库里存的是完整时间，读回时留一份原样时刻
  if (/^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}/.test(time)) m.sentAt = time
  if (typeof w.reasoning === 'string' && w.reasoning) m.reasoning = w.reasoning
  if (typeof w.modelName === 'string' && w.modelName.trim()) m.model = w.modelName.trim()
  if (typeof t?.mode === 'string' && t.mode.trim()) m.mode = t.mode.trim() as AiMode
  const fetches = parseTools(w.toolCalls)
  if (fetches) m.fetches = fetches
  if (Array.isArray(t?.modelMessages) && t.modelMessages.length
      && t.modelMessages.every(x => x && typeof x === 'object' && (x.role === 'assistant' || x.role === 'tool'))) {
    m.modelMessages = t.modelMessages
  }
  if (t?.timing) m.timing = t.timing
  const stages = parseStages(t?.stages)
  if (stages) m.stages = stages
  const agents = parseAgents(t?.agents)
  if (agents) m.agents = agents
  const acpEvents = parseAcpEvents(t?.acpEvents)
  if (acpEvents) m.acpEvents = acpEvents
  const plan = planOfWire(t?.plan)
  if (plan) m.plan = plan
  return m
}

/** 整份换算：载入与保存两边用同一套，测试里来回一遍验不丢字段。 */
export function toWireMessages(messages: readonly ChatMessage[]): AiSessionMessage[] {
  return messages.map(toWireMessage)
}

export function fromWireMessages(list: readonly AiSessionMessage[] | null | undefined): ChatMessage[] {
  if (!list?.length) return []
  return list.map((w, i) => fromWireMessage(w, i))
}

/** 耗时说人话：<1s 用毫秒，其余用秒。null = 这条事件没到，写「未记录」，不拿 0 顶。 */
export function msText(ms: number | null | undefined): string {
  if (ms == null || !Number.isFinite(ms) || ms < 0) return '未记录'
  if (ms < 1000) return `${Math.round(ms)}ms`
  const s = ms / 1000
  return `${s < 10 ? s.toFixed(1) : Math.round(s)}s`
}

/** 状态说人话（诊断要看这一轮是怎么结束的）。 */
export function statusText(status: ChatMessage['status']): string {
  switch (status) {
    case 'streaming': return '进行中'
    case 'done': return '完成'
    case 'error': return '失败'
    case 'cancelled': return '已停止'
    default: return ''
  }
}

/** 标题在列表里的显示：库里可能给很长（旧行 40 字），列表只留 18 个字，悬停看全文。 */
export function listTitle(title: string, id: string, limit = 18): string {
  const t = title.trim()
  if (!t) return `未命名（${shortSessionId(id) || id}）`
  const runes = [...t]
  return runes.length > limit ? runes.slice(0, limit).join('') + '…' : t
}
