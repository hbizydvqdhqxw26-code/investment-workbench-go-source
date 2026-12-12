/** 本轮实时步骤的纯处理（R-WB-190 环节 4）：`type:"step"` 事件与 reasoning 里的 `[STEP]` 行。
 *
 *  放在无运行时依赖的模块里是为了能被单测直接 import（本仓单测走 node --experimental-strip-types，
 *  turnBridge.ts 带着 backend/commands 的运行时 import，node 直接 import 不到）。
 *  turnBridge.ts 只是把这些函数接到 store 与事件上。
 *
 *  另一半是子代理轨迹（R-WB-245）：tool / agent_step / agent_result 事件带执行身份
 *  （agentCallId、parent），同一 callId 的一串事件合并成一行，子代理的工具与阶段各自归块。
 */

import type {ChatAgentTrace, ChatFetch, ChatMessage} from '../core/appState'

const STEP_LINE = /^[ \t]*\[step\][ \t]?(.*)$/i
/** 一条消息最多记多少条轨迹：状态条只显示最新一条，轨迹给诊断用，不无限长。 */
export const MAX_STEPS = 20
/** 一条消息的主代理工具行与子代理块上限：只挡失控增长，展示仍看全部。 */
export const MAX_FETCH_ROWS = 60
export const MAX_AGENT_BLOCKS = 12

/** step 事件里的一行状态：认 delta（Go 的字段名），也认 text（旧后端两种都发过）。 */
export function stepFromEvent(ev: {delta?: unknown; text?: unknown} | null | undefined): string | null {
  if (!ev) return null
  const raw = typeof ev.delta === 'string' && ev.delta.trim() ? ev.delta : ev.text
  const text = typeof raw === 'string' ? raw.trim() : ''
  return text || null
}

/** 推理文本里最新一条 `[STEP]` 行（去掉前缀与首尾空白）；没有就返回 null，不编状态。 */
export function stepLineOf(text: string | null | undefined): string | null {
  const lines = String(text ?? '').split('\n')
  for (let i = lines.length - 1; i >= 0; i--) {
    const m = STEP_LINE.exec(lines[i])
    if (!m) continue
    const body = m[1].trim()
    if (body) return body
  }
  return null
}

/** 展示用推理文本：去掉 `[STEP]` 英文前缀（内容保留），别让生硬的标记出现在「推理过程」里。 */
export function stripStepMarks(text: string | null | undefined): string {
  return String(text ?? '').replace(/^[ \t]*\[step\][ \t]?/gim, '')
}

/** 轨迹追加：同一行不重复记；超过上限丢最旧的。 */
export function appendStep(steps: string[] | null | undefined, step: string): string[] {
  const s = String(step ?? '').trim()
  const cur = Array.isArray(steps) ? steps : []
  if (!s || cur.includes(s)) return cur
  const next = [...cur, s]
  return next.length > MAX_STEPS ? next.slice(next.length - MAX_STEPS) : next
}

// ---------------------------------------------------------------- 子代理轨迹（R-WB-245）

/** 一次工具/子代理事件里用得上的字段（Go 的 ai:chat 原样带执行身份）。 */
export interface TraceEventLike {
  type?: unknown
  name?: unknown
  status?: unknown
  asOf?: unknown
  ms?: unknown
  callId?: unknown
  agent?: unknown
  agentCallId?: unknown
  parent?: unknown
  delta?: unknown
  text?: unknown
  args?: unknown
  result?: unknown
  resultRef?: unknown
  /** Go 的失败原因（app_ai_chat_adk.go 的 tool 事件 error）：工具墙失败项原样显示。 */
  error?: unknown
}

/** 一条消息上的轨迹状态：主代理平铺工具行 + 子代理块。 */
export interface TraceState {
  fetches?: ChatFetch[]
  agents?: ChatAgentTrace[]
}

export function finishToolTrace(
  trace: TraceState | undefined,
  status: NonNullable<ChatMessage['status']>,
): TraceState {
  if (!trace || status === 'streaming') return {}
  const pendingStatus = status === 'cancelled' ? 'cancelled' : 'incomplete'
  const finish = (fetch: ChatFetch): ChatFetch =>
    fetch.status === 'running' ? {...fetch, status: pendingStatus} : fetch
  return {
    ...(trace.fetches ? {fetches: trace.fetches.map(finish)} : {}),
    ...(trace.agents ? {agents: trace.agents.map(agent => ({...agent, fetches: agent.fetches.map(finish)}))} : {}),
  }
}

function textOf(v: unknown): string {
  return typeof v === 'string' ? v.trim() : ''
}

function msOf(v: unknown): number | undefined {
  return typeof v === 'number' && Number.isFinite(v) && v > 0 ? v : undefined
}

/** 工具事件 → 一行工具记录；没有工具名返回 null（不是工具事件）。 */
export function toolFetchOf(ev: TraceEventLike): ChatFetch | null {
  const name = textOf(ev?.name)
  if (!name) return null
  const f: ChatFetch = {name, status: textOf(ev.status)}
  for (const key of ['args', 'result', 'resultRef'] as const) {
    if (typeof ev[key] === 'string' && ev[key]) f[key] = ev[key]
  }
  const asOf = textOf(ev.asOf)
  if (asOf) f.asOf = asOf
  const ms = msOf(ev.ms)
  if (ms != null) f.ms = ms
  const err = textOf(ev.error)
  if (err) f.error = err
  for (const key of ['callId', 'agent', 'agentCallId', 'parent'] as const) {
    const v = textOf(ev[key])
    if (v) f[key] = v
  }
  return f
}

/** 同一 callId（且同一 agentCallId）只占一行：后来的事件原位更新，不新增行；
 *  没有 callId 的旧事件按顺序追加（旧后端行为）。 */
export function upsertFetch(list: ChatFetch[] | null | undefined, f: ChatFetch): ChatFetch[] {
  const cur = Array.isArray(list) ? [...list] : []
  if (!f.callId) {
    cur.push(f)
    return cur.length > MAX_FETCH_ROWS ? cur.slice(cur.length - MAX_FETCH_ROWS) : cur
  }
  const key = `${f.agentCallId ?? ''}\u0000${f.callId}`
  const at = cur.findIndex(x => x.callId && `${x.agentCallId ?? ''}\u0000${x.callId}` === key)
  if (at < 0) {
    cur.push(f)
    return cur.length > MAX_FETCH_ROWS ? cur.slice(cur.length - MAX_FETCH_ROWS) : cur
  }
  const old = cur[at]
  // 结束态（ok/denied/error…）不被迟到的 running 盖回去；running 与空状态照常取新值
  const status = f.status && !(f.status === 'running' && old.status && old.status !== 'running')
    ? f.status
    : old.status
  cur[at] = {
    ...old,
    ...f,
    // running 事件不带结果状态/耗时：已有值不被空值盖掉
    status,
    ...(f.asOf || !old.asOf ? {} : {asOf: old.asOf}),
    ...(f.ms != null || old.ms == null ? {} : {ms: old.ms}),
  }
  return cur
}

/** 主代理 task 调用参数里的委派目标与子代理种类；解析不出就留空，不编。 */
function delegationOf(args: unknown): {goal: string; kind: string} {
  const raw = textOf(args)
  if (!raw) return {goal: '', kind: ''}
  try {
    const v = JSON.parse(raw) as {description?: unknown; subagent_type?: unknown}
    return {goal: textOf(v?.description), kind: textOf(v?.subagent_type)}
  } catch {
    return {goal: '', kind: ''}
  }
}

function cloneAgents(agents: ChatAgentTrace[] | null | undefined): ChatAgentTrace[] {
  return Array.isArray(agents) ? agents.map(a => ({...a, fetches: [...(a.fetches ?? [])]})) : []
}

/** 找或建一个子代理块。agentCallId 是块的唯一键：同名子代理并行也是两块。 */
function ensureAgent(blocks: ChatAgentTrace[], id: string, at: number | undefined,
                     patch: {agent?: string; parent?: string} = {}): ChatAgentTrace {
  let block = blocks.find(x => x.agentCallId === id)
  if (!block) {
    block = {agentCallId: id, status: 'running', fetches: []}
    if (at != null) block.startedAt = at
    blocks.push(block)
    if (blocks.length > MAX_AGENT_BLOCKS) blocks.splice(0, blocks.length - MAX_AGENT_BLOCKS)
  }
  if (patch.agent) block.agent = patch.agent
  if (patch.parent) block.parent = patch.parent
  return block
}

const AGENT_EVENT_TYPES = new Set(['agent_step', 'agent_delta', 'agent_result', 'agent_usage'])

/**
 * 一条 ai:chat 事件 → 新的轨迹状态。不认识的类型原样返回（返回同一个对象，调用方可据此跳过 patch）。
 *
 * 归属只看执行身份，不看工具名：
 *   - 主代理事件（parent 为空）的工具进 fetches；
 *   - 子代理事件（parent 非空）的工具进对应 agentCallId 的块，不混进主代理平铺行；
 *   - 主代理的 task 调用按 callId 建块，记下 description 作目标，子代理随后的 agent_step 补上名字。
 */
export function ingestTrace(state: TraceState | null | undefined, ev: TraceEventLike | null | undefined, at?: number): TraceState {
  if (!ev || typeof ev !== 'object') return state ?? {}
  const type = textOf(ev.type)
  const rootFetches = Array.isArray(state?.fetches) ? state!.fetches : []
  if (type === 'tool') {
    const f = toolFetchOf(ev)
    if (!f) return state ?? {}
    const childId = textOf(ev.parent) ? textOf(ev.agentCallId) : ''
    if (childId) {
      const agents = cloneAgents(state?.agents)
      const block = ensureAgent(agents, childId, at, {agent: textOf(ev.agent), parent: textOf(ev.parent)})
      block.fetches = upsertFetch(block.fetches, f)
      return {fetches: rootFetches, agents}
    }
    const fetches = upsertFetch(rootFetches, f)
    if (f.name !== 'task' || !f.callId) return {fetches, agents: state?.agents}
    // 委派：块的唯一键就是这次 task 调用的 callId；目标取参数里的 description
    const agents = cloneAgents(state?.agents)
    const block = ensureAgent(agents, f.callId, at)
    if (!block.parent && f.agentCallId) block.parent = f.agentCallId
    const {goal, kind} = delegationOf(ev.args)
    if (goal) block.goal = goal
    if (kind && !block.agent) block.agent = kind
    return {fetches, agents}
  }
  if (!AGENT_EVENT_TYPES.has(type)) return state ?? {}
  const id = textOf(ev.agentCallId)
  if (!id) return state ?? {}
  const agents = cloneAgents(state?.agents)
  const block = ensureAgent(agents, id, at, {agent: textOf(ev.agent), parent: textOf(ev.parent)})
  if (type === 'agent_step') {
    const step = stepFromEvent(ev as {delta?: unknown; text?: unknown})
    if (step) block.step = step
    block.status = 'running'
  }
  if (type === 'agent_result') {
    const text = textOf(ev.text)
    if (text) block.result = text
    block.status = 'done'
    if (at != null) {
      block.endedAt = at
      if (block.startedAt != null && at >= block.startedAt) block.ms = at - block.startedAt
    }
  }
  return {fetches: rootFetches, agents}
}

// ---------------------------------------------------------------- 一轮的工具口径（R-WB-249 / R-WB-204）

/** 一行「这轮调用过什么工具」：结构化事件给的，或从步骤行里认出来的。 */
export interface ToolLine {
  args?: string
  result?: string
  resultRef?: string
  /** 工具原名；显示名由画的一方用 toolLabels 映射，这里不翻。 */
  name: string
  /** 结构化事件带的状态（ok / error …）；步骤行只认得出「调用过 / 有返回」，没有状态就是空串。 */
  status: string
  /** 结构化事件带的时点与耗时；步骤行认出来的没有这两项。 */
  asOf?: string
  ms?: number
  /** 失败原因（Go 的 tool 事件 error）；没有就不写，不编。 */
  error?: string
  /** 出处：event = Go 的 tool 事件；step = 步骤/推理里的调用行。 */
  from: 'event' | 'step'
}

/** 步骤行里的工具调用与返回：自建层把工具调用写成推理行（agent_api.go 的 `[STEP]🔧 调用工具：X(args)`），
 *  只有 ADK 层才发结构化 tool 事件。同一轮的两处显示都从 toolTraceOf 取，避免一处说「调用过」
 *  另一处说「这一轮没有工具调用」。 */
const STEP_TOOL_CALL = /调用工具[：:]\s*([A-Za-z_][\w.]*)\s*(?:[(（]([^)）]*)[)）])?/u
const STEP_TOOL_RESULT = /✅\s*([A-Za-z_][\w.]*)\s*返回结果/u

/**
 * 一轮的工具行（R-WB-249）：结构化 tool 事件优先——那是同一份执行记录；
 * 没有事件时从步骤行里认调用与返回（自建层只有推理行），按行去重，不拿整行文字冒充工具。
 * 返回行把同名最近一条调用标成已返回；只有返回没有调用的，补一行已返回的，不丢证据。
 */
export function toolTraceOf(input: {fetches?: ChatFetch[]; steps?: string[]} | null | undefined): ToolLine[] {
  const fetches = Array.isArray(input?.fetches) ? input.fetches! : []
  if (fetches.length) {
    return fetches.map(f => ({
      name: f.name,
      status: f.status ?? '',
      ...(f.asOf ? {asOf: f.asOf} : {}),
      ...(f.ms != null ? {ms: f.ms} : {}),
      ...(f.error ? {error: f.error} : {}),
      ...(f.args ? {args: f.args} : {}),
      ...(f.result ? {result: f.result} : {}),
      ...(f.resultRef ? {resultRef: f.resultRef} : {}),
      from: 'event' as const,
    }))
  }
  const out: ToolLine[] = []
  const seen = new Set<string>()
  for (const raw of Array.isArray(input?.steps) ? input!.steps! : []) {
    const line = String(raw ?? '')
    if (seen.has(line)) continue
    const call = STEP_TOOL_CALL.exec(line)
    if (call) {
      seen.add(line)
      out.push({name: call[1], status: '', from: 'step'})
      continue
    }
    const ret = STEP_TOOL_RESULT.exec(line)
    if (!ret) continue
    seen.add(line)
    let at = -1
    for (let i = out.length - 1; i >= 0; i--) {
      if (out[i].name === ret[1] && !out[i].status) { at = i; break }
    }
    if (at >= 0) out[at] = {...out[at], status: 'ok'}
    else if (!out.some(x => x.name === ret[1])) out.push({name: ret[1], status: 'ok', from: 'step'})
  }
  return out
}

/** 这一轮是不是计划轮、出了几步：认 Go 写在步骤/正文里的 `📋 已生成 N 步执行计划`
 *  （backend/agent/agent_adk_execution.go:284）。计划卡只活在当前轮，历史消息只能看这一行；
 *  两处都只是把已经显示出来的同一句话读成步数，不新造状态。认不出就是 null。 */
export function planStepsInTurn(input: {text?: string; steps?: string[]} | null | undefined): number | null {
  const raw = `${input?.text ?? ''}\n${(input?.steps ?? []).join('\n')}`
  const m = /已生成\s*(\d+)\s*步执行计划/.exec(raw)
  const n = m ? Number(m[1]) : 0
  return Number.isInteger(n) && n > 0 ? n : null
}

/** 子代理块头一行：名称 · 目标 · 状态 · 工具数 · 耗时；缺的字段不写「未知」。 */
export function agentHeadline(a: ChatAgentTrace): string {
  const parts = [a.agent || '子代理']
  if (a.goal) parts.push(a.goal)
  parts.push(a.status === 'done' ? '完成' : '进行中')
  if (a.fetches.length) parts.push(`${a.fetches.length} 个工具`)
  if (a.ms != null) parts.push(a.ms < 1000 ? `${Math.round(a.ms)}ms` : `${(a.ms / 1000).toFixed(a.ms < 10000 ? 1 : 0)}s`)
  return parts.join(' · ')
}
