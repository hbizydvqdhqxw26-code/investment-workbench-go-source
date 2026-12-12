import type {ChatRef} from '../core/appState'

// 生成中的浅队列（R-WB-260，方案 §3.2）：队列项只在输入框上方排队，不是消息、不新增消息状态。
// 本文件只有纯规则（上限、入队/取回、撤销要保留到第几轮），node 单测直接 import；
// store 与出队发送在 ai/sendQueue.ts，界面在 Composer，发送链仍是 commands/ai 的 ai.send。

export interface QueuedSend {
  id: string
  text: string
  /** 入队时选定的关注项。 */
  refs: ChatRef[]
  /** 入队时刻 HH:MM:SS（显示用） */
  at: string
}

/** 队列上限（自定，方案 §9）：浅队列不是收件箱；满了明确报错，不悄悄丢最老的。 */
export const SEND_QUEUE_MAX = 5

/** 入队：超过上限返回原因，队列不动。 */
export function queuePush(
  list: readonly QueuedSend[],
  item: QueuedSend,
  max = SEND_QUEUE_MAX,
): {ok: true; list: QueuedSend[]} | {ok: false; error: string} {
  if (list.length >= max) return {ok: false, error: `排队最多 ${max} 条：先删一条，或等当前这轮结束再发`}
  return {ok: true, list: [...list, item]}
}

/** 按 id 取走一条（删除与「取回编辑」共用）；不在队列里时原样返回。 */
export function queueRemove(list: readonly QueuedSend[], id: string): {removed: QueuedSend | null; list: QueuedSend[]} {
  const removed = list.find(x => x.id === id) ?? null
  if (!removed) return {removed: null, list: [...list]}
  return {removed, list: list.filter(x => x.id !== id)}
}

/**
 * 撤销的目标与要保留的轮数：最后一条用户消息算目标，它之前有多少条 AI 消息就保留多少轮。
 * 每一轮对话在 raw 里恰好一条 AI 消息；批准计划后的续跑是只带 AI 气泡的一轮，也计在内。
 * 没有用户消息、或最后一条用户消息后面还没有回复时返回 null（没有可撤销的一轮）。
 */
export function undoKeepOf(messages: readonly {role: string}[]): {index: number; keep: number} | null {
  let index = -1
  for (let i = messages.length - 1; i >= 0; i--) {
    if (messages[i].role === 'user') {
      index = i
      break
    }
  }
  if (index < 0) return null
  let replied = false
  for (let i = index + 1; i < messages.length; i++) {
    if (messages[i].role === 'ai') {
      replied = true
      break
    }
  }
  if (!replied) return null
  let keep = 0
  for (let i = 0; i < index; i++) {
    if (messages[i].role === 'ai') keep += 1
  }
  return {index, keep}
}

/** 队列行的状态文案：等待出队 / 上一轮失败已暂停 / 正在发出（由界面判断是否要写「正在停止」）。 */
export function queueLineLabel(paused: boolean): string {
  return paused ? '上一轮失败，已暂停；点「继续发送」再发' : '当前这轮结束后按顺序发送'
}
