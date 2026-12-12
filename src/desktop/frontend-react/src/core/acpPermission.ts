import {createStore} from './store.ts'
import type {ACPPermissionPromptEvent} from './backend'

// ACP 权限请求（acp:permission）的前端闸门：整窗一个确认层，按到达顺序排队。
// 安全口径（不得放宽）：只有用户显式点「允许本次」才回传 allow_once；
// 关窗、Esc、超时、卸载、换请求一律回传拒绝/取消，绝不静默放行。

export type PermissionChoice = 'allow_once' | 'reject' | 'cancel'
/** 用户显式点选 = allow / reject；其余全是「没有明确同意」的收场方式。 */
export type PermissionAction = 'allow' | 'reject' | 'dismiss' | 'timeout' | 'cancel'

/** 前端等待用户的上限：到点按拒绝回传，避免 Agent 一直挂着等（Go 侧另有 ctx 取消兜底）。 */
export const ACP_PERMISSION_TIMEOUT_MS = 60_000

export interface PermissionReply {
  choice: PermissionChoice
  optionId: string
}

const pick = (req: ACPPermissionPromptEvent, kinds: string[]) =>
  req.options.find(o => kinds.includes(o.kind))?.id ?? ''

/** 把一次用户动作翻成回传给 RespondACPPermission 的 (choice, optionId)。纯函数。 */
export function permissionReply(req: ACPPermissionPromptEvent, action: PermissionAction): PermissionReply {
  if (action === 'allow') {
    const optionId = pick(req, ['allow_once'])
    // 没有 allow_once 选项时不能伪造放行：退回拒绝
    return optionId ? {choice: 'allow_once', optionId} : {choice: 'reject', optionId: pick(req, ['reject_once', 'reject_always'])}
  }
  if (action === 'cancel') return {choice: 'cancel', optionId: ''}
  // reject / dismiss / timeout：都按拒绝回传
  return {choice: 'reject', optionId: pick(req, ['reject_once', 'reject_always'])}
}

export interface PermissionState {
  queue: ACPPermissionPromptEvent[]
}

export const acpPermissionState = createStore<PermissionState>({queue: []})

type Responder = (requestId: string, choice: string, optionId: string) => Promise<boolean>

let responder: Responder | null = null
const timers = new Map<string, ReturnType<typeof setTimeout>>()

function clearTimer(id: string) {
  const t = timers.get(id)
  if (t) clearTimeout(t)
  timers.delete(id)
}

/** 对队首（或指定）请求作答并出队；返回实际回传的结果（无请求时 null）。 */
export function answerPermission(action: PermissionAction, requestId?: string): PermissionReply | null {
  const {queue} = acpPermissionState.get()
  const req = requestId ? queue.find(r => r.requestId === requestId) : queue[0]
  if (!req) return null
  clearTimer(req.requestId)
  acpPermissionState.set(s => ({queue: s.queue.filter(r => r.requestId !== req.requestId)}))
  const reply = permissionReply(req, action)
  void responder?.(req.requestId, reply.choice, reply.optionId).catch(() => false)
  return reply
}

export function enqueuePermission(req: ACPPermissionPromptEvent, timeoutMs = ACP_PERMISSION_TIMEOUT_MS): void {
  const existing = acpPermissionState.get().queue.find(r => r.requestId === req.requestId)
  if (existing) {
    // 同一 requestId 的后续补齐（例如 tool_call 晚于 request_permission 到达）：原位合入标题与参数，不重复排队、不重置超时。
    acpPermissionState.set(s => ({
      queue: s.queue.map(r => r.requestId !== req.requestId ? r : {
        ...r,
        title: req.title || r.title,
        args: (req.args && req.args !== '{}') ? req.args : r.args,
        toolCallId: req.toolCallId || r.toolCallId,
        options: req.options?.length ? req.options : r.options,
      }),
    }))
    return
  }
  acpPermissionState.set(s => ({queue: [...s.queue, req]}))
  timers.set(req.requestId, setTimeout(() => answerPermission('timeout', req.requestId), timeoutMs))
}

/** 展示层按 toolCallId 兜底合并标题与参数：即使权限请求先于工具快照到达，也能显示完整上下文。 */
export function resolvePermissionDisplay(
  req: ACPPermissionPromptEvent,
  messages: readonly {fetches?: readonly {callId?: string; name?: string; args?: string}[]}[],
): {title: string; args: string} {
  let title = req.title?.trim() ?? ''
  let args = req.args?.trim() ?? ''
  const needArgs = !args || args === '{}'
  if ((!title || needArgs) && req.toolCallId) {
    for (let i = messages.length - 1; i >= 0; i--) {
      const fetches = messages[i]?.fetches
      if (!fetches?.length) continue
      const hit = fetches.find(f => f.callId === req.toolCallId)
      if (!hit) continue
      if (!title && hit.name?.trim()) title = hit.name.trim()
      if (needArgs && hit.args?.trim() && hit.args.trim() !== '{}') args = hit.args.trim()
      break
    }
  }
  return {title, args}
}

/**
 * 接上后端：订阅 acp:permission，作答走 RespondACPPermission。
 * 返回的清理函数会把仍在等待的请求全部按「取消」回传，不留悬挂。
 */
export function startAcpPermissionBridge(b: {
  OnACPPermission?(cb: (req: ACPPermissionPromptEvent) => void): () => void
  RespondACPPermission?: Responder
}, timeoutMs = ACP_PERMISSION_TIMEOUT_MS): () => void {
  if (!b.OnACPPermission || !b.RespondACPPermission) return () => {}
  responder = b.RespondACPPermission
  const off = b.OnACPPermission(req => enqueuePermission(req, timeoutMs))
  return () => {
    off()
    while (acpPermissionState.get().queue.length) answerPermission('cancel')
    responder = null
  }
}
