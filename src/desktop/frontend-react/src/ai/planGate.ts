import {z} from 'zod'
import {AI_EXECUTOR_UNAVAILABLE, backend, type AiPlanEvent, type PlanGateRecord} from '../core/backend'
import {app, patchMessage} from '../core/appState'
import {defineCommand, execute} from '../core/commands'
import {createStore} from '../core/store'
import {showToast} from '../core/toast'
import {aiSessions, ensureSessionsLoaded} from './session'
import {
  applyEvent, cardOfRecord, decisionPayload, eventForSession, parseStatusResult, wireOfPlan,
  type DecisionPayload, type PlanCard, type PlanDecision,
} from './planGateModel'

// 计划批准闸的桥（R-WB-155 / WB-PLAN-GATE-FE）：
//   Go 的 ai:plan → 卡片状态（按 runId / sessionId 丢旧事件、不串卡）；
//   打开侧栏或换会话 → PlanGateStatus 恢复现场；
//   用户五选一 → 命令 ai.planDecide → Go 的 PlanGateDecide → Go 再回一条 plan_state。
//
// 闸关着（GO_STOCK_PLAN_GATE 未开）时没有事件，卡片区不渲染——与现在完全一样。
// 计划决定由用户发起。

export interface PlanGateState {
  /** 当前要显示的那张卡；null = 没有 */
  card: PlanCard | null
  /** 正在提交的决定（按钮置灰用）；null = 空闲 */
  busy: PlanDecision | null
  /** 上一次提交失败的原因（卡片里显示，不吞） */
  error: string | null
  /** 这张卡是怎么来的：事件 / 恢复现场。诊断用 */
  from: 'event' | 'status' | null
}

export const planGate = createStore<PlanGateState>({card: null, busy: null, error: null, from: null})

/** 用户当场收起过的卡：历史回放不再把同一张卡自己冒出来（卡本身仍留在消息里落库）。 */
const dismissed = new Set<string>()

export function planDismissed(runId: string): boolean {
  return dismissed.has(String(runId ?? ''))
}

/** 把卡片挂到产生它的那条 AI 消息上（R-WB-284 D3b）：持久化时随 timeline 落库。
 *  同 runId 已挂过的原位更新；第一次挂到最近的 AI 消息（计划事件属于当前这一轮）。 */
function attachToMessage(card: PlanCard | null): void {
  if (!card) return
  const msgs = app.get().messages
  let idx = -1
  for (let i = msgs.length - 1; i >= 0; i--) {
    if (msgs[i].plan?.runId === card.runId) { idx = i; break }
  }
  if (idx < 0) {
    for (let i = msgs.length - 1; i >= 0; i--) {
      if (msgs[i].role === 'ai') { idx = i; break }
    }
  }
  if (idx >= 0) patchMessage(msgs[idx].id, {plan: wireOfPlan(card)})
}

let started = false

/** 订阅一次 ai:plan。旧宿主没有事件时是空订阅，不影响别的功能。 */
export function startPlanGateBridge(): void {
  if (started) return
  started = true
  const b = backend()
  if (!b.OnAiPlan || !b.PlanGateDecide) return
  b.OnAiPlan((ev: AiPlanEvent) => {
    const sid = aiSessions.get().current
    // 换会话后另一段的计划不串进来（事件没带 sessionId 时不作判断）
    if (!eventForSession(ev, sid)) return
    const cur = planGate.get()
    const next = applyEvent(cur.card, ev)
    if (next === cur.card) return
    planGate.set({...cur, card: next, error: null, from: 'event'})
    attachToMessage(next)
  })
}

/** 打开侧栏/换会话时用 PlanGateStatus 恢复现场；没有绑定、没有计划、没有会话 id 都安静地什么都不做。 */
export async function refreshPlanGate(sessionId?: string | null): Promise<void> {
  const b = backend()
  const sid = (sessionId ?? aiSessions.get().current ?? '').trim()
  if (!b.PlanGateStatus || !sid) return
  try {
    const raw = await b.PlanGateStatus(sid)
    const card = parseStatusResult(raw)
    const cur = planGate.get()
    // 事件已经送来过同一份：以事件为准，不用恢复的结果覆盖（事件带 note/更细的时点）
    if (card && cur.card && cur.card.runId === card.runId) return
    planGate.set({...cur, card, error: null, from: card ? 'status' : cur.from})
    // 恢复出来的现场也挂到这一轮：之后切走/重开时历史卡仍在（D3b）
    if (card) attachToMessage(card)
  } catch {
    // 恢复失败不拦人：闸关着/旧宿主本来就取不到；真出问题时用户仍能从对话里看到计划
  }
}

/** 提交一条决定：调 Go，成功后按返回的记录就地更新卡片（权威状态另有 plan_state 事件）。 */
async function submitDecide(payload: DecisionPayload): Promise<PlanGateRecord | null> {
  const b = backend()
  if (!b.PlanGateDecide) throw new Error(AI_EXECUTOR_UNAVAILABLE)
  const rec = await b.PlanGateDecide(payload.runID, payload.decision, payload.steps, payload.note)
  const cur = planGate.get()
  if (cur.card && cur.card.runId === payload.runID) {
    const next = cardOfRecord(rec)
    planGate.set({...cur, card: next ?? cur.card, busy: null, error: null})
    attachToMessage(next)
  }
  return rec ?? null
}

/** 界面上点某个决定：校验 → 命令 →（命令里）后端。失败写进卡片，不弹一个只有「确定」的窗。 */
export async function decidePlan(
  decision: PlanDecision,
  opts: {selected?: string[]; edited?: string[]; note?: string} = {},
): Promise<void> {
  const card = planGate.get().card
  if (!card) return
  let payload: DecisionPayload
  try {
    payload = decisionPayload(card, decision, opts)
  } catch (e) {
    planGate.set({...planGate.get(), error: String((e as Error)?.message ?? e)})
    return
  }
  planGate.set({...planGate.get(), busy: decision, error: null})
  // 与模型、按钮同一条入口：校验过的载荷交给注册命令 ai.planDecide
  // （载荷里的 runID 是 Go 绑定的参数名，命令表用 runId，这里转一次）
  const r = await execute('ai.planDecide', {
    runId: payload.runID, decision: payload.decision, steps: payload.steps, note: payload.note,
  }, 'user')
  if (!r.ok) {
    const msg = r.error ?? '计划决定没有提交'
    showToast(msg, {tone: 'error'})
    planGate.set({...planGate.get(), busy: null, error: msg})
    return
  }
  planGate.set({...planGate.get(), busy: null})

}

/** 收起已决的卡（拒绝/停止/过期后它会标着状态留着，这里手动清掉）。
 *  传入 runId 时连历史回放一起收起（历史卡不在 planGate 里，只靠 dismissed 记账）。 */
export function dismissPlanRun(runId?: string): void {
  const cur = planGate.get().card
  const id = String(runId ?? cur?.runId ?? '').trim()
  if (id) dismissed.add(id)
  if (cur && (!runId || cur.runId === runId)) planGate.set({card: null, busy: null, error: null, from: null})
}

/** 收起当前卡（PlanGateCard 的 X 按钮；历史卡走 dismissPlanRun(card.runId)）。 */
export function dismissPlan(): void {
  const cur = planGate.get().card
  if (cur) dismissed.add(cur.runId)
  planGate.set({card: null, busy: null, error: null, from: null})
}

// —— 命令 ——

defineCommand({
  id: 'ai.planDecide',
  title: '对模型出的多步计划做决定：整体执行 / 逐条批准（只带勾选的步骤原文）/ 改后再批（带改后的完整计划）/ 拒绝（零执行）/ 停止（取消挂起，checkpoint 保留到过期）',
  params: z.object({
    runId: z.string().min(1).describe('计划所属的 runId（ai:plan 事件的 id）'),
    decision: z.enum(['execute_all', 'approve_steps', 'edit', 'reject', 'stop']).describe('五种决定之一'),
    steps: z.array(z.string()).optional().describe('approve_steps：勾选的步骤原文；edit：改后的完整计划；其余忽略'),
    note: z.string().optional().describe('可选说明，随决定一起交给 Go'),
  }),
  risk: 'edit',
  describe({decision}: {decision: string}) {
    const label: Record<string, string> = {
      execute_all: '整体执行计划', approve_steps: '逐条批准计划', edit: '改后再批计划', reject: '拒绝计划', stop: '停止挂起的计划',
    }
    return label[decision] ?? '计划决定'
  },
  async run({runId, decision, steps, note}: {runId: string; decision: string; steps?: string[]; note?: string}) {
    const card = planGate.get().card
    const usable = card && card.runId === runId ? card : null
    // 有卡片时走同一份校验（步骤必须来自 plan[]）；卡片已被别的 run 取代时也照样提交，由 Go 判 runId
    const payload = usable
      ? decisionPayload(usable, decision as PlanDecision, {selected: steps, edited: steps, note})
      : {runID: runId, decision: decision as PlanDecision, steps: steps ?? [], note: (note ?? '').trim()}
    const rec = await submitDecide(payload)
    return rec
  },
})

defineCommand({
  id: 'ai.planRefresh',
  title: '重新取本会话当前的计划（走 PlanGateStatus）：打开侧栏、换会话、或者怀疑卡片过期时用',
  params: z.object({sessionId: z.string().optional().describe('会话 id；不传用当前对话的会话')}),
  risk: 'read',
  describe: () => '刷新计划卡',
  async run({sessionId}: {sessionId?: string}) {
    if (!backend().PlanGateStatus) throw new Error(AI_EXECUTOR_UNAVAILABLE)
    await ensureSessionsLoaded()
    await refreshPlanGate(sessionId)
    return {card: planGate.get().card}
  },
})
