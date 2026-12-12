import {app, patchMessage} from '../core/appState'
import {backend} from '../core/backend'
import {execute} from '../core/commands'
import {appendStep, ingestTrace, stepFromEvent, stepLineOf, type TraceEventLike} from './stepTrace'

// 助手一轮工具循环的起止（Go 事件 wb:turn，WB-038）。轮次一结束，这一轮没提交的 AI 布局编辑
// 就整份回到编辑前，自动保存随之放行——模型超时、出错、侧栏被关，都不能把事务和自动保存一直占着。
// 收尾仍走命令 edit.endTurn（与 window.__wbTurnEnd 同一条路径），以 source='user' 调用，不进模型确认。
// 老 exe / 预览没有这条事件时是空订阅，不影响别的功能。
//
// 另一半职责（R-WB-190 环节 4）：把这一轮「正在做什么」写进消息——计划推进一步、委派子代理，
// 都能在流式气泡顶上看一眼，不用展开「推理过程」。事件来自 ai:chat，由 chatClient 的订阅转进来。

let started = false

export function startTurnBridge(): void {
  if (started) return
  started = true
  backend().OnWorkbenchTurn(e => {
    if (!e || e.phase !== 'end') return
    void execute('edit.endTurn', {turnId: e.turn_id ?? ''}, 'user')
  })
}

/** 把一行实时状态写进这条消息：activeStep 显示最新一行，steps 去重追加成轨迹。 */
export function recordActiveStep(id: string, step: string): boolean {
  const msg = app.get().messages.find(m => m.id === id)
  if (!msg) return false
  patchMessage(id, {activeStep: step, steps: appendStep(msg.steps, step)})
  return true
}

/** Go 直接发的 `type:"step"` 事件（字段 delta，旧后端也可能叫 text）。空串不写。 */
export function handleStepEvent(id: string, ev: {delta?: unknown; text?: unknown} | null | undefined): boolean {
  const step = stepFromEvent(ev)
  return step ? recordActiveStep(id, step) : false
}

/** 兜底：后端没发 step 事件时，从累计的推理文本里认最新一条 `[STEP]` 行。 */
export function handleReasoningStep(id: string, reasoning: string | null | undefined): boolean {
  const step = stepLineOf(reasoning)
  return step ? recordActiveStep(id, step) : false
}

/** 工具与子代理事件 → 消息上的轨迹（R-WB-245）：同一 callId 合并成一行，
 *  子代理的工具与阶段归各自的 agentCallId 块，不混进主代理平铺行。 */
export function handleTraceEvent(id: string, ev: TraceEventLike, at: number = Date.now()): boolean {
  const msg = app.get().messages.find(m => m.id === id)
  if (!msg) return false
  const before = {fetches: msg.fetches, agents: msg.agents}
  const next = ingestTrace(before, ev, at)
  if (next === before) return false
  patchMessage(id, {
    ...(next.fetches ? {fetches: next.fetches} : {}),
    ...(next.agents ? {agents: next.agents} : {}),
  })
  return true
}
