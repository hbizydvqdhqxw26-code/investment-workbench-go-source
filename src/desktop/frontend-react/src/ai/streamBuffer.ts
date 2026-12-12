// AI 流式输入的合帧缓冲：高频 delta 在一个短窗口内只提交一次，终态前必须 flush。
// 推理文本由调用方传累计版本，正文传增量；切换轮次时先把旧轮尾字提交，绝不混批。

export const CHAT_STREAM_FLUSH_MS = 50

/** 撤回单步断流重试前已吐出的尾部碎片（tombstone）：只剥精确匹配的尾部，不动前序已完成步骤。 */
export function trimStreamSuffix(current: string, dropped?: string): string {
  if (!dropped || !current.endsWith(dropped)) return current
  return current.slice(0, current.length - dropped.length)
}

export interface ChatStreamChunk {
  text: string
  reasoning?: string
}

export function createChatStreamBuffer(commit: (id: string, chunk: ChatStreamChunk) => void) {
  let pendingId: string | null = null
  let text = ''
  let reasoning: string | undefined
  let timer: ReturnType<typeof setTimeout> | null = null

  const flush = () => {
    if (timer) clearTimeout(timer)
    timer = null
    const id = pendingId
    const chunk: ChatStreamChunk = {text, reasoning}
    pendingId = null
    text = ''
    reasoning = undefined
    if (id && (chunk.text || chunk.reasoning !== undefined)) commit(id, chunk)
  }

  const prepare = (id: string) => {
    if (pendingId && pendingId !== id) flush()
    pendingId = id
  }

  const schedule = () => {
    timer ??= setTimeout(flush, CHAT_STREAM_FLUSH_MS)
  }

  return {
    appendText(id: string, delta: string) {
      if (!delta) return
      prepare(id)
      text += delta
      schedule()
    },
    appendReasoning(id: string, all: string) {
      prepare(id)
      reasoning = all
      schedule()
    },
    flush,
    reset() {
      if (timer) clearTimeout(timer)
      timer = null
      pendingId = null
      text = ''
      reasoning = undefined
    },
  }
}
