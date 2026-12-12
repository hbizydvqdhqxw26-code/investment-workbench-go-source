import type {AiPlanEvent, PlanGateRecord, PlanGateState} from '../core/backend'
import type {AiMode, ChatPlan} from '../core/appState'

// 计划批准闸的纯逻辑（R-WB-155 / WB-PLAN-GATE-FE）：事件 → 卡片、卡片 → 决定载荷、状态 → 文案。
// 不碰 store、不碰后端：桥（ai/planGate.ts）、卡片（ai/PlanCard.tsx）、单测共用这一份。
//
// 契约（Go app_ai_plan.go 头注释 + backend/agent/agent_plan_gate_default.go 的 PlanGatePayload）：
//   ai:plan 事件：{id, type:'plan'|'plan_state', sessionId, runId, state, plan[], approvedSteps[],
//                  planPath, checkpointId, expiresAt, note?}
//   PlanGateDecide(runID, decision, steps, note)，五种决定；
//   PlanGateStatus(sessionID) → (record, bool)。
// 步骤是**原文**：展示、勾选、回传都逐字用它，不做 trim/改写（只在「改后再批」里由用户自己改）。

export type PlanDecision = 'execute_all' | 'approve_steps' | 'edit' | 'reject' | 'stop'

export const DECISIONS: PlanDecision[] = ['execute_all', 'approve_steps', 'edit', 'reject', 'stop']

export interface PlanCard extends ChatPlan {
  /** 卡片状态：只有 Go 的状态枚举能上来；落库读回时由 planOfWire 校验 */
  state: PlanGateState
  /** 计划步骤原文（顺序即执行顺序） */
  plan: string[]
  /** 已批准执行的步骤；空 = 还没决定 */
  approvedSteps: string[]
  /** 执行期进度（R-WB-190 环节 5）：当前第几步（1-based）；没有就是 undefined，不拿 0 顶 */
  currentStep?: number
  /** 已完成的步骤序号（1-based）；后端没给就是 undefined */
  completedSteps?: number[]
  note: string
  planPath: string
  checkpointId: string
  expiresAt: string
}

const STATES: PlanGateState[] = ['pending', 'approved', 'executing', 'completed', 'rejected', 'canceled', 'expired']

export function isState(v: unknown): v is PlanGateState {
  return typeof v === 'string' && (STATES as string[]).includes(v)
}

/** 1-based 步骤序号：只认正整数；0/负数/小数/非数字一律当「没给」。 */
function stepNoOf(v: unknown): number | undefined {
  const n = typeof v === 'number' ? v : Number(v)
  return Number.isInteger(n) && n > 0 ? n : undefined
}

/** 已完成步骤序号：只留正整数，排序去重；空数组也返回 undefined（与「没给」同义）。 */
function stepNosOf(v: unknown): number[] | undefined {
  if (!Array.isArray(v)) return undefined
  const out = [...new Set(v.map(stepNoOf).filter((n): n is number => n != null))].sort((a, b) => a - b)
  return out.length ? out : undefined
}

/** 步骤原文：只认字符串、去掉空串，内容一个字符都不改。 */
export function stepsOf(v: unknown): string[] {
  if (!Array.isArray(v)) return []
  const out: string[] = []
  for (const x of v) {
    if (typeof x !== 'string') continue
    if (!x.trim()) continue
    out.push(x)
  }
  return out
}

/** 事件 / 记录 → 卡片。缺 id 或缺步骤都不成卡片（不成卡片就不出，不拿空壳占位）。 */
export function cardOfEvent(ev: AiPlanEvent | null | undefined): PlanCard | null {
  if (!ev || typeof ev !== 'object') return null
  const runId = String((ev as {runId?: unknown}).runId ?? (ev as {id?: unknown}).id ?? '').trim()
  if (!runId) return null
  const plan = stepsOf((ev as {plan?: unknown}).plan)
  if (!plan.length) return null
  const state = isState((ev as {state?: unknown}).state) ? (ev as {state: PlanGateState}).state : 'pending'
  return {
    sessionId: String((ev as {sessionId?: unknown}).sessionId ?? ''),
    runId,
    state,
    plan,
    approvedSteps: stepsOf((ev as {approvedSteps?: unknown}).approvedSteps),
    currentStep: stepNoOf((ev as {currentStep?: unknown}).currentStep),
    completedSteps: stepNosOf((ev as {completedSteps?: unknown}).completedSteps),
    note: typeof (ev as {note?: unknown}).note === 'string' ? (ev as {note: string}).note : '',
    planPath: typeof (ev as {planPath?: unknown}).planPath === 'string' ? (ev as {planPath: string}).planPath : '',
    checkpointId: typeof (ev as {checkpointId?: unknown}).checkpointId === 'string' ? (ev as {checkpointId: string}).checkpointId : '',
    expiresAt: typeof (ev as {expiresAt?: unknown}).expiresAt === 'string' ? (ev as {expiresAt: string}).expiresAt : '',
  }
}

/** Go 的 PlanGateRecord（PlanGateStatus / PlanGateDecide 的返回）→ 卡片；没有 plan 就当没有。 */
export function cardOfRecord(rec: unknown): PlanCard | null {
  if (!rec || typeof rec !== 'object') return null
  const r = rec as PlanGateRecord
  const runId = String(r.runId ?? '').trim()
  const plan = stepsOf(r.plan)
  if (!runId || !plan.length) return null
  const state = isState(r.state) ? r.state : 'pending'
  return {
    sessionId: String(r.sessionId ?? ''),
    runId,
    state,
    plan,
    approvedSteps: stepsOf(r.approvedSteps),
    currentStep: stepNoOf(r.currentStep),
    completedSteps: stepNosOf(r.completedSteps),
    note: typeof r.note === 'string' ? r.note : '',
    planPath: String(r.planPath ?? ''),
    checkpointId: String(r.checkpointId ?? ''),
    expiresAt: String(r.expiresAt ?? ''),
  }
}

/**
 * 会话库里读回的计划卡（R-WB-284 D3b）：字段与 PlanCard 相同，state 必须是 Go 的状态枚举
 * （认不出就不当卡片显示——不拿「待批准」冒充一个未知终态）；缺 runId 或缺步骤也不成卡。
 */
export function planOfWire(raw: unknown): PlanCard | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null
  const r = raw as Partial<ChatPlan>
  const runId = String(r.runId ?? '').trim()
  const plan = stepsOf(r.plan)
  if (!runId || !plan.length || !isState(r.state)) return null
  const currentStep = stepNoOf(r.currentStep)
  const completedSteps = stepNosOf(r.completedSteps)
  return {
    sessionId: String(r.sessionId ?? ''),
    runId,
    state: r.state,
    plan,
    approvedSteps: stepsOf(r.approvedSteps),
    ...(currentStep != null ? {currentStep} : {}),
    ...(completedSteps ? {completedSteps} : {}),
    note: typeof r.note === 'string' ? r.note : '',
    planPath: typeof r.planPath === 'string' ? r.planPath : '',
    checkpointId: typeof r.checkpointId === 'string' ? r.checkpointId : '',
    expiresAt: typeof r.expiresAt === 'string' ? r.expiresAt : '',
  }
}

/** 卡片 → 落库形状（只留 ChatPlan 的字段，不把界面态带进库）。 */
export function wireOfPlan(card: PlanCard): ChatPlan {
  return {
    sessionId: card.sessionId,
    runId: card.runId,
    state: card.state,
    plan: [...card.plan],
    approvedSteps: [...card.approvedSteps],
    ...(card.currentStep != null ? {currentStep: card.currentStep} : {}),
    ...(card.completedSteps ? {completedSteps: [...card.completedSteps]} : {}),
    note: card.note,
    planPath: card.planPath,
    checkpointId: card.checkpointId,
    expiresAt: card.expiresAt,
  }
}

/** 会话里最后一张落库的计划卡：切换会话/重开后用它把历史卡原样摆回来。
 *  skip 给出用户当场收起过的 runId（收起是界面动作，不再自己冒出来）。 */
export function lastPlanOfMessages(
  messages: readonly {plan?: ChatPlan}[] | null | undefined,
  skip?: (runId: string) => boolean,
): PlanCard | null {
  const list = Array.isArray(messages) ? messages : []
  for (let i = list.length - 1; i >= 0; i--) {
    const raw = list[i]?.plan
    if (!raw || skip?.(raw.runId)) continue
    const card = planOfWire(raw)
    if (card) return card
  }
  return null
}

/**
 * 事件落到卡片上。
 * - `plan`：新计划 → 换成这张卡（同 run 重发也取最新那份）。
 * - `plan_state`：只认**同一 runId**；别的 run 的状态事件是旧事件，丢掉（不串卡）。
 *   状态事件可能只带进度（没有 plan[]）：原位更新状态与 currentStep / completedSteps，
 *   **步骤原文始终保留卡片上已有的那份**（不清 steps，R-WB-190）。
 * - 没有卡片时收到 `plan_state`：丢掉——没看见步骤就画不出卡，恢复现场走 PlanGateStatus。
 */
export function applyEvent(card: PlanCard | null, ev: AiPlanEvent | null | undefined): PlanCard | null {
  if (!ev || typeof ev !== 'object') return card
  const runId = String((ev as {runId?: unknown}).runId ?? (ev as {id?: unknown}).id ?? '').trim()
  if (!runId) return card
  if (ev.type === 'plan') return cardOfEvent(ev) ?? card
  if (ev.type !== 'plan_state') return card
  if (!card || card.runId !== runId) return card
  const state = isState(ev.state) ? ev.state : card.state
  const approved = stepsOf(ev.approvedSteps)
  const current = stepNoOf(ev.currentStep)
  const completed = stepNosOf(ev.completedSteps)
  return {
    ...card,
    state,
    // 事件没带批准步骤时不拿空数组把已有记录冲掉（执行期状态事件通常只带进度）
    approvedSteps: approved.length ? approved : card.approvedSteps,
    // 完成时不再指认「当前步」：全部做完就没有「正在做的那一步」
    currentStep: state === 'completed' ? current : (current ?? card.currentStep),
    completedSteps: completed ?? card.completedSteps,
    note: typeof ev.note === 'string' && ev.note ? ev.note : card.note,
  }
}

/** 卡面验收里用的名字；与 `applyEvent` 是同一个函数（历史调用点仍用旧名）。 */
export const applyEventToCard = applyEvent

/** 单步状态（R-WB-190 环节 5）：已完成 / 正在执行 / 待执行 / 已跳过。序号 1-based。 */
export type StepStatus = 'done' | 'current' | 'todo' | 'skipped'

/**
 * 单步状态。逐条批准只执行子集时（R-WB-200 缺陷 3），没被批准的步骤是「已跳过」，
 * 与真正还没执行的『待执行』分开——卡上已有批准记录（approvedSteps 非空）才这么判；
 * 还没决定、整体执行、拒绝/停止都不产生「跳过」。
 */
export function stepStatusOf(card: PlanCard, stepNo: number): StepStatus {
  const step = card.plan[stepNo - 1]
  if (card.approvedSteps.length > 0 && step != null && !card.approvedSteps.includes(step)) return 'skipped'
  if (card.completedSteps?.includes(stepNo)) return 'done'
  if (card.currentStep === stepNo) return 'current'
  return 'todo'
}

/**
 * 勾选（按步骤下标，0-based）→ 提交给 Go 的步骤原文（R-WB-200 缺陷 3）。
 * 下标与 plan[] 一一对应：文案相同的两步互不影响；回传仍按计划顺序，越界下标丢掉。
 */
export function selectedStepsOf(card: PlanCard, indexes: readonly number[]): string[] {
  const picked = new Set(indexes)
  return card.plan.filter((_, i) => picked.has(i))
}

/** 已完成步数：只数落在 1..total 的序号（越界序号不虚增）；后端没给 completedSteps 时返回 null（未知与零分开）。 */
function doneCountOf(card: PlanCard): number | null {
  if (!card.completedSteps) return null
  const total = card.plan.length
  return card.completedSteps.filter(n => n >= 1 && n <= total).length
}

/**
 * 头部徽章（R-WB-190）：执行中带 k/N；完成按实际执行的步数报 done/N——逐条批准只执行子集时
 * 如实显示 2/3，不拿原计划总数冒充；其余状态用 STATE_VIEW 的标签。
 */
export function planBadgeOf(card: PlanCard): {text: string; progress: boolean} {
  const total = card.plan.length
  if (card.state === 'executing' && card.currentStep && card.currentStep > 0) {
    return {text: `执行中 · ${Math.min(card.currentStep, total)}/${total}`, progress: true}
  }
  if (card.state === 'completed') {
    // 后端没发进度（旧 Go 不带 completedSteps）：沿用整卡口径；发了就按实际执行的步数报
    const done = doneCountOf(card)
    return {text: `已完成 · ${done ?? total}/${total}`, progress: true}
  }
  return {text: stateView(card.state).label, progress: false}
}

/** 头部进度（R-WB-197）：已完成步数 / 总步数。后端没给 completedSteps 时 done 为 null（未知 ≠ 0）。 */
export function stepProgressOf(card: PlanCard): {done: number | null; total: number} {
  return {done: doneCountOf(card), total: card.plan.length}
}

export interface StepEntry {
  /** 原计划里的序号（1-based，与 Go 的 currentStep / completedSteps 同口径） */
  no: number
  /** 步骤原文 */
  text: string
}

/**
 * 完成态两栏（R-WB-197 Queue 式）：已执行的一栏、未执行的一栏，各自保原序号与原文。
 * - 后端给了 completedSteps：按它分（落在 1..total 之外的序号不虚增）；
 * - 没给（旧后端）：有批准子集就按子集分，没有就都算已执行——「不报进度」不等于「一步没执行」。
 */
export function stepBucketsOf(card: PlanCard): {done: StepEntry[]; undone: StepEntry[]} {
  const done: StepEntry[] = []
  const undone: StepEntry[] = []
  const approved = card.approvedSteps.length ? new Set(card.approvedSteps) : null
  card.plan.forEach((text, i) => {
    const no = i + 1
    const executed = card.completedSteps
      ? card.completedSteps.includes(no)
      : approved ? approved.has(text) : true
    ;(executed ? done : undone).push({no, text})
  })
  return {done, undone}
}

/**
 * 卡片上那句话。完成态按实际执行的步数报（R-WB-190 补正）：逐条批准只执行子集时
 * 不说「全部步骤已执行完毕」，并写明还有几步未执行；未执行的步骤在列表里保持 ○。
 * 其余状态用 STATE_VIEW 的固定文案。
 */
export function planDetailOf(card: PlanCard): string {
  if (card.state !== 'completed') return stateView(card.state).detail
  const total = card.plan.length
  const done = doneCountOf(card)
  if (done == null || done >= total) return STATE_VIEW.completed.detail
  return `✓ 已执行的 ${done} 步已完成（${total - done} 步未执行）`
}

/**
 * PlanGateStatus 的返回形状：Go 是 `(PlanGateRecord, bool)`，Wails 打包方式不同版本不完全一样，
 * 所以这里三种都认：`[record, bool]`、`{record, found}`、裸 record；bool/found 为假 = 没有计划。
 */
export function parseStatusResult(raw: unknown): PlanCard | null {
  if (raw == null) return null
  if (Array.isArray(raw)) return raw[1] === false ? null : cardOfRecord(raw[0])
  if (typeof raw !== 'object') return null
  const o = raw as Record<string, unknown>
  if ('record' in o) return o.found === false ? null : cardOfRecord(o.record)
  if ('0' in o) return o['1'] === false ? null : cardOfRecord(o['0'])
  return cardOfRecord(o)
}

/** 事件是不是这一段的（换会话时不串卡）：事件没带 sessionId 时不作判断。 */
export function eventForSession(ev: AiPlanEvent | null | undefined, sessionId: string | null | undefined): boolean {
  const sid = typeof (ev as {sessionId?: unknown})?.sessionId === 'string' ? (ev as {sessionId: string}).sessionId : ''
  if (!sid || !sessionId) return true
  return sid === sessionId
}

export interface DecisionPayload {
  runID: string
  decision: PlanDecision
  steps: string[]
  note: string
}

/**
 * 卡片 + 用户选择 → PlanGateDecide 的参数。校验在这里一次做完（纯函数，单测与界面同一份）：
 * - execute_all / reject / stop：不带步骤（Go 侧忽略，也不该给）；
 * - approve_steps：只带勾选的、且**必须来自 plan[]** 的原文，按计划顺序、去重；一步没勾就报错；
 * - edit：带改后的完整计划（逐行 trim、丢空行），为空就报错。
 */
export function decisionPayload(
  card: PlanCard,
  decision: PlanDecision,
  opts: {selected?: string[]; edited?: string[]; note?: string} = {},
): DecisionPayload {
  const note = (opts.note ?? '').trim()
  if (decision === 'execute_all' || decision === 'reject' || decision === 'stop') {
    return {runID: card.runId, decision, steps: [], note}
  }
  if (decision === 'approve_steps') {
    const picked = new Set(opts.selected ?? [])
    const steps = card.plan.filter(s => picked.has(s))
    if (!steps.length) throw new Error('逐条批准至少要勾选一步（只带勾选的步骤原文）')
    return {runID: card.runId, decision, steps, note}
  }
  // edit：改后的完整计划
  const steps = (opts.edited ?? []).map(s => String(s).trim()).filter(Boolean)
  if (!steps.length) throw new Error('改后再批要给改后的完整计划，不能为空')
  return {runID: card.runId, decision: 'edit', steps, note}
}

export type StateTone = 'pending' | 'ok' | 'bad' | 'muted'

export interface StateView {
  /** 卡片上的短标签 */
  label: string
  /** 一句话说明（决策后的卡用） */
  detail: string
  tone: StateTone
  /** 还能不能做决定 */
  actionable: boolean
}

export const STATE_VIEW: Record<PlanGateState, StateView> = {
  pending: {label: '待批准', detail: '模型停下等你批：整体执行、逐条批准、改后再批、拒绝或停止。', tone: 'pending', actionable: true},
  approved: {label: '已批准', detail: '已批准，正在从断点执行计划…', tone: 'ok', actionable: false},
  executing: {label: '执行中', detail: '正在按批准的步骤执行，卡片会逐步打勾。', tone: 'ok', actionable: false},
  completed: {label: '已完成', detail: '✓ 计划全部步骤已执行完毕', tone: 'ok', actionable: false},
  rejected: {label: '已拒绝', detail: '已拒绝：这份计划一步都没有执行。', tone: 'bad', actionable: false},
  canceled: {label: '已停止', detail: '已停止：挂起已取消，checkpoint 保留到过期。', tone: 'muted', actionable: false},
  expired: {label: '已过期', detail: '已过期：等待超时，checkpoint 已删，这份计划不能再批。', tone: 'muted', actionable: false},
}

export function stateView(state: PlanGateState): StateView {
  return STATE_VIEW[state] ?? STATE_VIEW.pending
}

/** 剩余等待时间（毫秒）；过期时点解不出或已过返回 null，界面不编倒计时。 */
export function remainingMs(expiresAt: string, now: number): number | null {
  const t = Date.parse(expiresAt)
  if (!Number.isFinite(t)) return null
  const left = t - now
  return left > 0 ? left : null
}

/**
 * 计划原文路径 → 相对路径（R-WB-189）：计划卡上只露 `agent-plans/<sessionId>/<runId>.md`，
 * 本机盘符与目录不进卡片；完整路径由调用方放进 title。
 *
 * 只做截取，不猜：先把 `\` 统一成 `/`，没有 `agent-plans/` 段时原样返回，
 * 让界面如实显示后端给的东西，而不是编一个看起来更短的名字。
 */
export function shortPlanPath(planPath: string): string {
  const p = String(planPath ?? '').replace(/\\/g, '/').trim()
  const i = p.lastIndexOf('agent-plans/')
  return i >= 0 ? p.slice(i) : p
}

// —— 侧栏发送模式的纯数据（R-WB-189）——
// 放在这个文件是为了能被单测直接 import（本文件只有 type import，node --experimental-strip-types 能跑；
// chatClient.ts 的运行时 import 没有扩展名，node 直接 import 不到）。第 6 参的换算只此一处，
// 界面（ai/Composer.tsx）与发送（ai/chatClient.ts）都从这里取，别处不再写第二套对应关系。
//
// 取值是 Router 定的跨仓契约：auto→"auto"、fast→"react"、plan→"plan_execute"、deep→"deepagents"。

export interface AiModeMeta {
  id: AiMode
  label: string
  /** 菜单里的一句话说明：这个模式会怎么处理这一轮 */
}

/**
 * 菜单露出的四项。旧值 `normal`（上一版「普通 / 计划」两态留下的）不列：它和显式的
 * 「快速」落到同一种普通对话，摆出来就是假选项；它仍能发送，只是按普通（空串）走。
 */
export const AI_MODES: AiModeMeta[] = [
  {id: 'auto', label: '自动'},
  {id: 'fast', label: '快速'},
  {id: 'plan', label: '计划'},
  {id: 'deep', label: '深研'},
]
