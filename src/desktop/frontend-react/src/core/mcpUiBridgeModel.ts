export interface MCPUIExecRequestLike {
  callId: string
  commandId: string
  params?: Record<string, unknown>
}

export type ExecResultLike = {ok: true; result: unknown} | {ok: false; error: string}

export interface McpUiBridgeDeps {
  subscribe: (cb: (req: MCPUIExecRequestLike) => void) => () => void
  runCommand: (commandId: string, params: unknown) => Promise<ExecResultLike>
  complete: (callId: string, resultJSON: string, errMsg: string) => Promise<void> | void
}

const MAX_RESULT_JSON_CHARS = 512 * 1024

function serializeResult(result: unknown): {json: string; err: string} {
  try {
    const raw = JSON.stringify(result ?? null)
    if (raw.length > MAX_RESULT_JSON_CHARS) {
      return {json: '', err: '界面命令返回体过大，已拒绝经 MCP 管道传出'}
    }
    return {json: raw, err: ''}
  } catch (e) {
    return {json: '', err: `界面命令返回值不可序列化：${String((e as Error)?.message ?? e)}`}
  }
}

export function bindMcpUiBridge(deps: McpUiBridgeDeps): () => void {
  return deps.subscribe(req => {
    const callId = typeof req?.callId === 'string' ? req.callId.trim() : ''
    const commandId = typeof req?.commandId === 'string' ? req.commandId.trim() : ''
    if (!callId) return
    void (async () => {
      if (!commandId) {
        await deps.complete(callId, '', '缺少命令 ID')
        return
      }
      try {
        const res = await deps.runCommand(commandId, req.params ?? {})
        if (!res.ok) {
          await deps.complete(callId, '', res.error || '命令执行失败')
          return
        }
        const packed = serializeResult(res.result)
        await deps.complete(callId, packed.json, packed.err)
      } catch (e) {
        await deps.complete(callId, '', String((e as Error)?.message ?? e))
      }
    })()
  })
}
