import {receiveResearchTool} from '../research/researchResults'
import {app, appendMessageDelta, patchMessage, type ChatJudgment, type ChatMessage, type ChatRef} from '../core/appState'
import {AI_EXECUTOR_UNAVAILABLE, backend} from '../core/backend'
import {chatRetryPlan} from '../core/retry'
import {activeAiConfigId, aiConfigs, loadAiConfigs, noteConnHealth} from './aiConfigs'
import {chatTurns} from './refBlocks'
import {chatTimeContext} from './chatTime'
import {showToast} from '../core/toast'
import {aiSessions, ensureSessionId, mintSessionId, persistCurrent, sessionIdForTurn} from './session'
import {localStamp} from './sessionModel'
import {drainSendQueue, holdSendQueue, pauseSendQueue, releaseSendQueue, sendToComposer, undoBusy} from './sendQueue'
import {undoKeepOf} from './sendQueueModel'
import {chatErrorText} from './aiConfigForm'
import {finishToolTrace, stripStepMarks} from './stepTrace'
import {handleReasoningStep, handleStepEvent, handleTraceEvent, recordActiveStep} from './turnBridge'
import {terminalOf} from './stopTerminal'
import {createChatStreamBuffer, trimStreamSuffix} from './streamBuffer'
import {assertUndoSupported, createAcpController, engineAgentId, engineUnavailable, normalizeEngine} from './acpChat'
// 用户选择的关注对象附在对应提问里，模型调用与 Key 由 Go 后端管理。

let unsubscribe: (() => void) | null = null
let currentId: string | null = null
let currentReasoning: string | null = null
// 一段对话一个会话 id（R-WB-153）：id 由 ai/session.ts 持有，这里只记「这一轮属于哪个连接」。
let session: {id: string; config: number} | null = null
let stopping: string | null = null
// 本轮计时：发送时刻与首个增量到达时刻。事件没到就留 null，界面写「未记录」，不拿 0 顶。
let turnStart: number | null = null
let firstTokenAt: number | null = null
// 当前这一轮走的是不是 ACP：停止 / 收尾要调对应的取消接口（CancelACPChat 而不是 CancelChat）
let turnIsAcp = false

/** 侧栏 ACP 会话（子进程）生命周期；流式事件仍走 ai:chat，与内置模型共用一套收尾。 */
export const acpChat = createAcpController(() => backend())

// 高频正文/推理增量共用一个 50ms 合帧窗口；终态和换轮前必须 flush，避免丢尾字。
const streamBuffer = createChatStreamBuffer((id, chunk) => {
  if (chunk.text) appendMessageDelta(id, chunk.text)
  if (chunk.reasoning !== undefined) {
    patchMessage(id, {reasoning: stripStepMarks(chunk.reasoning)})
    handleReasoningStep(id, chunk.reasoning)
  }
})

export function resetChatSession(): void {
  session = null
  streamBuffer.reset()
  clearContextMeter()
}

/** 会话换了：上一条会话的用量不再代表这一条，环先收起来；新用量等 Go 的 context 事件。 */
function clearContextMeter(): void {
  if (app.get().contextMeter) app.set(s => ({...s, contextMeter: undefined}))
}

export async function stopChat(): Promise<void> {
  const id = currentId
  if (id && turnIsAcp) {
    stopping = id
    try { await acpChat.cancel() } catch (e) {
      if (stopping === id) stopping = null
      showToast(String((e as Error)?.message ?? e), {tone: 'error'})
    }
    return
  }
  const cancel = backend().CancelChat
  if (!id || !cancel) return
  stopping = id
  try { await cancel(id) }
  catch (e) {
    if (stopping === id) stopping = null
    showToast(String((e as Error)?.message ?? e), {tone: 'error'})
  }
}

/**
 * 切会话 / 新开会话 / 清空对话之前的收尾（R-WB-200 缺陷 2）：还在流的那一轮先取消，
 * 消息就地收成「已停止」，currentId 立刻清空——晚到的 delta / cancelled 事件因 id 不符被丢掉，
 * 不会串到刚切过去的新会话。没在流时什么都不做（返回 false）。
 * 返回是否真的收掉了一轮在流的回答。
 */
export async function stopCurrentChat(): Promise<boolean> {
  const id = currentId
  if (!id) return false
  const streaming = app.get().messages.some(m => m.id === id && m.status === 'streaming')
  // 先清 id 再等后端：等的时候旧事件已经进不来，新会话不会看到半截状态
  currentId = null
  currentReasoning = null
  stopping = null
  const cancel = turnIsAcp ? () => acpChat.cancel() : backend().CancelChat
  if (cancel) {
    try { await cancel(id) } catch {
      // 取消失败也按已停止收尾：界面不能再显示这一轮还在流；原因由 Go 侧日志留档
    }
  }
  if (streaming) finishTurn(id, 'cancelled')
  else { turnStart = null; firstTokenAt = null }
  // finishTurn 里的写是排队的；这里等它落完，旧会话的最后一轮不会写进新会话的 id
  await persistCurrent()
  return streaming
}

/** 首个增量到达：记一次首字耗时（R-WB-153 的「首字/生成」拆法）。 */
function markFirstToken(id: string): void {
  if (turnStart == null || firstTokenAt != null || id !== currentId) return
  firstTokenAt = Date.now()
  const cur = app.get().messages.find(m => m.id === id)
  if (!cur?.timing) return
  patchMessage(id, {timing: {...cur.timing, firstTokenMs: firstTokenAt - turnStart}})
}

/** 这一轮收尾：补上整轮耗时，并把这一轮写进会话库（成功/失败/停止都写，卡面第 5 条）。
 *  终态同时是浅队列的出队信号：done / cancelled 接着发下一条；error 暂停队列并保留，
 *  等用户修好点「继续发送」，避免连环报错。 */
function finishTurn(id: string, status: 'done' | 'error' | 'cancelled', text?: string): void {
  // 终态先到也不能丢还在合帧窗口里的正文与推理尾段。
  streamBuffer.flush()
  // 空态引导要按「这条连接跑通过没有」分档（R-WB-194）：只有整轮跑完才算通
  noteConnHealth(session?.config ?? null, status === 'done')
  const cur = app.get().messages.find(m => m.id === id)
  const totalMs = turnStart == null ? null : Date.now() - turnStart
  patchMessage(id, {
    ...finishToolTrace(cur, status),
    status,
    ...(text != null ? {text} : {}),
    ...(cur?.timing ? {timing: {...cur.timing, firstTokenMs: cur.timing.firstTokenMs, totalMs}} : {}),
  })
  turnStart = null
  firstTokenAt = null
  void persistCurrent()
  if (status === 'error') pauseSendQueue('上一轮失败')
  else void drainSendQueue()
}

function ensureSubscribed(): void {
  if (unsubscribe) return
  unsubscribe = backend().OnAiChat(e => {
    if (!e || e.id !== currentId) return
    switch (e.type) {
      case 'start':
        // 这一轮用的模型（Go 的 start 事件带 model）：身份行显示简名，并随消息落库（R-WB-284 D6）
        if (typeof e.model === 'string' && e.model.trim()) patchMessage(e.id, {model: e.model.trim()})
        break
      case 'history':
        if (Array.isArray(e.messages)) patchMessage(e.id, {modelMessages: e.messages})
        break
      case 'delta':
        markFirstToken(e.id)
        streamBuffer.appendText(e.id, e.text)
        break
      case 'reasoning': {
        markFirstToken(e.id)
        const all = (currentReasoning ?? '') + e.text
        currentReasoning = all
        // 推理也合帧：保留完整累计文本用于步骤识别，50ms 只提交一次展示更新。
        streamBuffer.appendReasoning(e.id, all)
        break
      }
      case 'retry_reset': {
        // 单步流式中断自动重试前，先刷出缓冲，再精确撤回该失败尝试已吐出的本步尾部文本与推理。
        streamBuffer.flush()
        const cur = app.get().messages.find(m => m.id === e.id)
        if (cur) {
          const nextText = trimStreamSuffix(cur.text, e.text)
          let nextReasoning = cur.reasoning
          if (currentReasoning != null && e.reasoning) {
            currentReasoning = trimStreamSuffix(currentReasoning, e.reasoning)
            nextReasoning = stripStepMarks(currentReasoning) || undefined
          }
          patchMessage(e.id, {text: nextText, reasoning: nextReasoning})
        }
        const n = typeof e.attempt === 'number' && e.attempt > 0 ? e.attempt : 1
        recordActiveStep(e.id, `流式中断，正在自动重试（第 ${n} 次）…`)
        break
      }
      case 'step':
        // 计划推进 / 委派子代理的一行实时状态（R-WB-190）：写进 activeStep，轨迹去重追加
        markFirstToken(e.id)
        handleStepEvent(e.id, e)
        break
      case 'mark_step': {
        // 结构化阶段（R-WB-264）：Go 已把同一条事件写进执行日志，这里只挂到当前回复上；
        // at 记标记到达时正文已收到的长度，分隔线据此插在正文中间（读回时按存下的 at 还原同一位置）。
        markFirstToken(e.id)
        const title = typeof e.title === 'string' ? e.title.trim() : ''
        const cur = app.get().messages.find(m => m.id === e.id)
        if (cur && typeof e.seq === 'number' && Number.isFinite(e.seq) && title) {
          const stage = {
            seq: e.seq,
            title,
            ...(typeof e.summary === 'string' && e.summary.trim() ? {summary: e.summary.trim()} : {}),
            at: cur.text.length,
          }
          patchMessage(e.id, {stages: [...(cur.stages ?? []), stage]})
        }
        break
      }
      case 'judgment_candidate': {
        // 候选判断卡（STAGE4）：只挂到当前回复上渲染；冻结/丢弃是用户动作，这里不自动入账。
        markFirstToken(e.id)
        const cur = app.get().messages.find(m => m.id === e.id)
        const candidateId = typeof e.candidateId === 'string' ? e.candidateId : ''
        if (cur && candidateId) {
          const j: ChatJudgment = {
            candidateId,
            target: String(e.target ?? ''),
            ...(e.targetName ? {targetName: e.targetName} : {}),
            thesis: String(e.thesis ?? ''),
            invalidation: String(e.invalidation ?? ''),
            propositionKind: String(e.propositionKind ?? ''),
            proposition: String(e.proposition ?? ''),
            threshold: Number(e.threshold ?? 0),
            p: Number(e.p ?? 0),
            asOf: String(e.asOf ?? ''),
            settleDate: String(e.settleDate ?? ''),
            ...(Array.isArray(e.evidenceRefs) && e.evidenceRefs.length ? {evidenceRefs: e.evidenceRefs.map(String)} : {}),
            status: String(e.status ?? 'candidate'),
          }
          const prev = cur.judgments ?? []
          // 同一 candidateId 只留一条：重放/重连不重复出卡。
          patchMessage(e.id, {judgments: [...prev.filter(x => x.candidateId !== candidateId), j]})
        }
        break
      }
      case 'tool':
        receiveResearchTool(e)
        handleTraceEvent(e.id, e)
        break
      case 'agent_step':
      case 'agent_delta':
      case 'agent_result':
      case 'agent_usage':
        // 工具与子代理事件（R-WB-245）：同一 callId 原位更新成一行；子代理的调用与阶段
        // 按 agentCallId 归块，不混进主代理平铺行。纯规则在 stepTrace.ingestTrace。
        handleTraceEvent(e.id, e)
        break
      case 'context':
        // 余量环只认 Go 给的三个数（R-WB-052），前端不自算；compressing 只表示「正在优化」。
        app.set(s => ({...s, contextMeter: {used: e.used, limit: e.limit, compressing: e.compressing}}))
        // ACP 用量更新可能带费用或 size=0（余量环不画），同步留一条原始事件保证不丢信息。
        if (typeof e.acpKind === 'string' && e.acpKind) {
          const cur = app.get().messages.find(m => m.id === e.id)
          if (cur) {
            const text = typeof e.text === 'string' && e.text.trim() ? e.text.trim() : `上下文用量：${e.used} / ${e.limit}`
            patchMessage(e.id, {acpEvents: [...(cur.acpEvents ?? []), {kind: e.acpKind, text, payload: e.payload}]})
          }
        }
        break
      case 'acp_event': {
        // ACP 原始更新事件：绝不误改 streaming 状态、不切碎正文，原样追加到当前回复的原始事件列表。
        const cur = app.get().messages.find(m => m.id === e.id)
        const kind = typeof e.acpKind === 'string' && e.acpKind.trim() ? e.acpKind.trim() : 'unknown'
        if (cur) {
          const text = typeof e.text === 'string' ? e.text.trim() : ''
          patchMessage(e.id, {acpEvents: [...(cur.acpEvents ?? []), {kind, text, payload: e.payload}]})
        }
        break
      }
      case 'error': {
        if (terminalOf('error', e.id, currentId, stopping) === 'cancelled') {
          // 用户按了停止：这一轮按「已停止」收，不把原始错误（如 context canceled）露给用户，
          // 也不暂停队列——排队的那条在当前轮结束后按顺序发出（R-WB-260）。
          currentId = null
          stopping = null
          finishTurn(e.id, 'cancelled')
          break
        }
        // 服务的 JSON 原文翻译成人话（R-WB-194）：模型名不支持时给出可用列表，并带回一键修正
        const ex = chatErrorText(e.error)
        if (ex.fix) patchMessage(e.id, {connFix: {current: ex.fix.current, models: ex.fix.supported}})
        // 先清 currentId 再收尾：收尾会触发队列出队，新的一轮要能占住 currentId
        currentId = null
        finishTurn(e.id, 'error', ex.text)
        break
      }
      case 'done':
        currentId = null
        if (stopping === e.id) stopping = null
        finishTurn(e.id, 'done')
        break
      case 'cancelled':
        currentId = null
        if (stopping === e.id) stopping = null
        finishTurn(e.id, 'cancelled')
        break
    }
  })
}

/**
 * 发送一条消息：placeholderId 是已经插入对话的空 AI 消息，流式内容写进它。
 * 失败时把原因写进同一条消息，不额外造一条错误消息。
 *
 */
export async function startChat(placeholderId: string, text: string, refs: ChatRef[], history: ChatMessage[]): Promise<void> {
  ensureSubscribed()
  // 换轮之前先交旧轮尾字；旧事件仍按 id 丢弃，不会混进新消息。
  streamBuffer.flush()
  // 上一条还在流式：它的迟到事件会被 id 丢掉，所以直接在消息上写明
  if (currentId && currentId !== placeholderId) {
    patchMessage(currentId, {status: 'error', text: '已被新的消息取代'})
  }
  currentId = placeholderId
  currentReasoning = null
  stopping = null
  // 计时从「按下发送」算起；整轮耗时在 done/error/cancelled 补，事件没到就留 null
  turnStart = Date.now()
  firstTokenAt = null
  const startedAt = localStamp(new Date())
  const list = app.get().messages
  const at = list.findIndex(m => m.id === placeholderId)
  const asked = at > 0 ? list[at - 1] : undefined
  if (asked?.role === 'user') patchMessage(asked.id, {sentAt: startedAt})
  patchMessage(placeholderId, {sentAt: startedAt, timing: {startedAt, firstTokenMs: null, totalMs: null}})

  // ACP 模式：只认 ACPChatStream，不读内置模型连接（aiConfigs 为空也照发）
  const agentId = engineAgentId(app.get().aiEngine)
  turnIsAcp = agentId != null
  if (agentId) {
    try {
      await acpChat.send(placeholderId, ensureSessionId(), agentId, text, refs)
    } catch (e) {
      if (currentId !== placeholderId) return
      currentId = null
      if (stopping === placeholderId) {
        stopping = null
        finishTurn(placeholderId, 'cancelled')
      } else {
        finishTurn(placeholderId, 'error', '发送失败：' + String((e as Error)?.message ?? e))
      }
    }
    return
  }

  if (!aiConfigs.get().loaded) await loadAiConfigs()
  if (currentId !== placeholderId || stopping === placeholderId) {
    if (currentId === placeholderId) currentId = null
    patchMessage(placeholderId, {status: 'cancelled'})
    return
  }
  const cfgId = activeAiConfigId()
  if (cfgId == null) {
    currentId = null
    finishTurn(placeholderId, 'error', '还没有可用的模型连接。到左侧「AI 接入」添一条（接口地址 + 模型名 + API Key），保存后回来重试。')
    return
  }

  try {
    const api = backend()
    // 会话 id 归 ai/session.ts：同一段对话沿用当前 id，换了模型连接才另起一个（原行为）。
    const sid = sessionIdForTurn(cfgId, session) || mintSessionId()
    if (!session || session.id !== sid) {
      session = {id: sid, config: cfgId}
      clearContextMeter()
    }
    session.config = cfgId
    if (!api.ChatStream) throw new Error(AI_EXECUTOR_UNAVAILABLE)
    await api.ChatStream(placeholderId, cfgId, chatTimeContext(), chatTurns(history, placeholderId, text, refs))
  } catch (e) {
    if (currentId !== placeholderId) return
    currentId = null
    if (stopping === placeholderId) {
      stopping = null
      finishTurn(placeholderId, 'cancelled')
    } else {
      finishTurn(placeholderId, 'error', '发送失败：' + String((e as Error)?.message ?? e))
    }
  }
}

/**
 * 失败后的手动重发（R-WB-225）：重发**这一轮**——同一个问题、同一组关注项、同一段上下文，
 * 不是把用户的话抄回输入框让人再按一次发送。
 *
 * 复用失败的那条 AI 消息做占位：不新增消息，对话形状不变，history 仍是它之前的那一段，
 * 所以两次请求体的 prompt 与 history 条数一致（判据 D）。
 *
 * 防重（判据 D 的并发半）：`retryInFlight` 在任何 await 之前同步置位，同一瞬间连点两次也只有一次发出去；
 * 置位后消息立刻转 streaming，按钮也就不再可点。
 *
 * 只有「最后一条、状态是 error、紧挨着一条用户消息」才重发：中途失败的那一轮后面若已有新的对话，
 * 重发它会改写已经发生的上下文，不如让用户重新提问。
 */
let retryInFlight: string | null = null

export async function retryTurn(aiId: string): Promise<boolean> {
  if (retryInFlight) return false
  // 发什么、上下文取到哪，全由 chatRetryPlan 决定——界面判断用的是同一份，不会出现「按钮能点、点了没反应」
  const plan = chatRetryPlan<ChatMessage, ChatRef>(app.get().messages, aiId)
  if (!plan) return false
  const why = engineUnavailable(app.get().aiEngine, backend(), AI_EXECUTOR_UNAVAILABLE)
  if (why) {
    showToast(why, {tone: 'error'})
    return false
  }
  retryInFlight = aiId
  try {
    const failed = app.get().messages.find(m => m.id === aiId)
    // 上一轮的残渣清掉：留着旧的错误正文、连接修正按钮和步骤轨迹，会出现「正在重试却还写着失败」。
    // 旧阶段也清掉：重发是新一轮正文，旧的 at 切在新正文上会错位；执行日志里的旧标记保留（append-only）。
    patchMessage(aiId, {
      status: 'streaming',
      text: '',
      connFix: undefined,
      retried: (failed?.retried ?? 0) + 1,
      activeStep: undefined,
      steps: undefined,
      fetches: undefined,
      agents: undefined,
      acpEvents: undefined,
      reasoning: undefined,
      stages: undefined,
      judgments: undefined,
      modelMessages: undefined,
    })
    await startChat(aiId, plan.text, plan.refs, plan.history)
  } finally {
    retryInFlight = null
  }
  return true
}

/**
 * 显式撤销最后一轮（方案 §3.4，三层原子回卷）：先 Go（停掉在流的那轮 → 回卷模型上下文 →
 * raw 追加撤销边界），成功后才裁界面、把原话放回输入框并整段写回会话库。
 * 任一步失败就抛错，界面一点没动——不留「界面撤了、模型还记着」的半截状态。
 *
 * 保留的轮数由 undoKeepOf 从界面消息算：最后一条用户消息之前有多少条 AI 消息，raw 里就保留几轮。
 * 撤销进行中占住队列（undoBusy + hold），在流那轮的 cancelled 终态不会顺手把排队的一条发出去。
 */
export async function undoLastTurn(): Promise<{keep: number}> {
  // ACP 会话的上下文在外部 Agent 进程里，前端无法回卷：明说，不伪造撤销
  assertUndoSupported(app.get().aiEngine)
  if (undoBusy.get()) throw new Error('上一次撤销还在进行中')
  const messages = app.get().messages
  const target = undoKeepOf(messages)
  if (!target) throw new Error('没有可撤销的一轮：消息里没有用户提问，或最后一条提问后面还没有回复')
  const sessionID = aiSessions.get().current ?? ''
  if (!sessionID) throw new Error('还没有会话 id：这一轮没有可回卷的会话记录')
  const api = backend()
  const rewind = api.RewindChatSession
  if (!rewind && !api.ChatStream) throw new Error(AI_EXECUTOR_UNAVAILABLE)
  if (!rewind) throw new Error('当前运行环境没有撤销轮次接口（RewindChatSession）：桌面端新版本可用；浏览器预览请直接重新提问')
  const user = messages[target.index]
  // 按 id 裁：Go 回卷期间事件可能给这些消息补状态，位置与条数不变，id 是稳的。
  const removed = new Set(messages.slice(target.index).map(m => m.id))
  undoBusy.set(true)
  holdSendQueue()
  try {
    try {
      await rewind(sessionID, target.keep)
    } catch (e) {
      throw new Error(`撤销没生效：${String((e as Error)?.message ?? e)}；这一轮仍在对话里`)
    }
    app.set(s => ({...s, messages: s.messages.filter(m => !removed.has(m.id)), composerRefs: user.refs.map(r => r.key)}))
    sendToComposer(user.text)
    try {
      await persistCurrent(true)
    } catch (e) {
      throw new Error(`对话已回卷，会话库清理尚未成功：${String((e as Error)?.message ?? e)}；下次保存将重试`)
    }
  } finally {
    releaseSendQueue()
    undoBusy.set(false)
  }
  void drainSendQueue()
  return {keep: target.keep}
}

/**
 * 换对话引擎（内置模型 ↔ ACP Agent）：在流的一轮先收掉，旧 ACP 会话关子进程，再切。
 * 返回被关掉的 ACP 会话 id（没有则 null）。
 */
export async function setChatEngine(next: string): Promise<string | null> {
  const engine = normalizeEngine(next)
  if (engine === normalizeEngine(app.get().aiEngine)) return null
  if (currentId) await stopCurrentChat()
  const closed = await acpChat.switchEngine(engine)
  app.set(s => ({...s, aiEngine: engine}))
  resetChatSession()
  return closed
}

/** 断开当前 ACP 会话（关子进程树）；在流的 ACP 一轮先收成「已停止」。新开 / 切会话 / 清空也走这里。 */
export async function closeAcpSession(): Promise<string | null> {
  if (currentId && turnIsAcp) await stopCurrentChat()
  return acpChat.close()
}
