import {sendToComposer} from '../core/composerDraft'
export {composerTake, sendToComposer} from '../core/composerDraft'
import {app, newId, type ChatRef} from '../core/appState'
import {execute} from '../core/commands'
import {createStore} from '../core/store'
import {showToast} from '../core/toast'
import {clock} from '../lib/format'
import {queuePush, queueRemove, type QueuedSend} from './sendQueueModel'

// 浅队列的 store 与出队（R-WB-260，方案 §3.2）：不进 Go 中间层，也不在模型循环里加调度。
// 入队与手发共用 commands/ai 的 ai.send：队列项带着入队时冻结的引用，
// 当前轮出现终态（done / cancelled）后按 FIFO 发出；error 暂停，等用户点「继续发送」。
// 切会话 / 新开会话 / 清空对话 → 清空队列（App 退出即丢：这是浅队列，不是收件箱）。

export const sendQueue = createStore<QueuedSend[]>([])
export const sendQueuePaused = createStore<{paused: boolean; reason: string}>({paused: false, reason: ''})

/** 撤销进行中：界面据此禁用 ↺ 并写「正在停止…」；出队也让路，不抢撤销正在做的回卷。 */
export const undoBusy = createStore<boolean>(false)

let draining = false
// hold 是撤销期间的让路计数：撤销会先停掉在流的一轮，那个 cancelled 终态不能顺手把队列发出去。
let hold = 0

export function holdSendQueue(): void {
  hold += 1
}

export function releaseSendQueue(): void {
  hold = Math.max(0, hold - 1)
}

/** 入队一条：文字、冻结引用都由调用方（ai.send）在按下那一刻取。 */
export function enqueueSend(input: {text: string; refs: ChatRef[]}): {ok: true; id: string} | {ok: false; error: string} {
  const item: QueuedSend = {id: newId('q'), text: input.text, refs: input.refs, at: clock()}
  const pushed = queuePush(sendQueue.get(), item)
  if (!pushed.ok) return pushed
  sendQueue.set(pushed.list)
  return {ok: true, id: item.id}
}

export function removeQueued(id: string): boolean {
  const r = queueRemove(sendQueue.get(), id)
  if (!r.removed) return false
  sendQueue.set(r.list)
  return true
}

/** 取回输入框编辑：从队列移除，文字与引用一起还给输入框。 */
export function takeBackQueued(id: string): boolean {
  const r = queueRemove(sendQueue.get(), id)
  if (!r.removed) return false
  sendQueue.set(r.list)
  const item = r.removed
  app.set(s => ({...s, composerRefs: item.refs.map(x => x.key)}))
  sendToComposer(item.text)
  return true
}

/** 当前轮以 error 结束：暂停出队并保留队列（避免连环报错），由用户点「继续发送」再发。 */
export function pauseSendQueue(reason: string): void {
  if (!sendQueue.get().length) return
  sendQueuePaused.set({paused: true, reason})
}

export function resumeSendQueue(): void {
  if (!sendQueuePaused.get().paused) return
  sendQueuePaused.set({paused: false, reason: ''})
  void drainSendQueue()
}

/** 切会话 / 新开会话 / 清空对话：队列清空，并把丢掉的条数说出来。 */
export function clearSendQueue(note: string): void {
  const n = sendQueue.get().length
  if (!n) return
  sendQueue.set([])
  sendQueuePaused.set({paused: false, reason: ''})
  showToast(`${note}：队列里还没发的 ${n} 条已清掉`, {tone: 'warn', ms: 6000})
}

/**
 * 当前轮进入终态后出队一条，走与手发完全相同的 ai.send（同一会话 id、入队时的引用）。
 * 同一时刻只有一轮在跑：还有消息在流式就不出队，等那个终态再来。
 */
export async function drainSendQueue(): Promise<void> {
  if (draining || hold > 0 || sendQueuePaused.get().paused) return
  if (app.get().messages.some(m => m.status === 'streaming')) return
  const next = sendQueue.get()[0]
  if (!next) return
  draining = true
  sendQueue.set(list => list.filter(x => x.id !== next.id))
  try {
    const r = await execute('ai.send', {text: next.text, refs: next.refs, queued: true})
    if (!r.ok) {
      // 没转正就失败（如恰好又有一轮在流）：这一条放回队首，队列保留，由用户继续或编辑。
      sendQueue.set(list => [next, ...list.filter(x => x.id !== next.id)])
      sendQueuePaused.set({paused: true, reason: r.error})
      showToast(`排队的一条没发出去：${r.error}`, {tone: 'error', ms: 6000})
    }
  } finally {
    draining = false
  }
}
