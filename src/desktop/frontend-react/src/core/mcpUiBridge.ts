import {backend} from './backend'
import {execute} from './commands'
import {bindMcpUiBridge} from './mcpUiBridgeModel'

let stopBridge: (() => void) | null = null

/** 桌面界面 MCP 桥接：收到 Go 命名管道转来的 mcp:ui:exec 后走统一 execute(..., 'ai') 并回传结果。 */
export function startMcpUiBridge(): () => void {
  if (stopBridge) return stopBridge
  const b = backend()
  if (!b.OnMCPUIExec || !b.CompleteMCPUIExec) {
    return () => {}
  }
  stopBridge = bindMcpUiBridge({
    subscribe: cb => b.OnMCPUIExec!(cb),
    runCommand: (commandId, params) => execute(commandId, params, 'ai'),
    complete: (callId, resultJSON, errMsg) => b.CompleteMCPUIExec!(callId, resultJSON, errMsg),
  })
  return stopBridge
}
