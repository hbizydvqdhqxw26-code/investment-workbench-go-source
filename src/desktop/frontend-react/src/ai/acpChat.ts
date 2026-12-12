import type {ChatRef} from '../core/appState'
import type {ACPAgentDeclarationWire, ACPAgentProbeWire, ACPLaunchSpecWire} from '../core/workflowWire'

// 侧栏 ACP 引擎（Agent Client Protocol 外部代理）的纯逻辑：引擎值解析、prompt 组装、会话生命周期。
// 后端由调用方注入（chatClient 传 backend()），node 下可直接单测。
// 口径（与 app_acp.go 对齐）：
//   · 流式事件仍走 ai:chat（Go 按 turnID 打 ID），所以这里只管发起 / 取消 / 关闭；
//   · ACP 模式只认 ACPChatStream，不看内置模型连接（aiConfigs）与 ChatStream；
//   · 一个侧栏会话 + 一个 Agent = 一个 ACP 会话（子进程）；换 Agent、回 Eino、清空、新开、切会话都先关旧的。

export type ChatEngine = 'eino' | `acp:${string}`
export const EINO_ENGINE: ChatEngine = 'eino'

export const ACP_UNDO_UNSUPPORTED = 'ACP 会话暂不支持回卷上下文，请直接新开会话或重新提问'
export const ACP_UNAVAILABLE = '当前桌面程序尚未接入 ACP 对话（ACPChatStream），请更新桌面程序或切回内置模型。'

export interface AcpApi {
  ListACPAgents?(): Promise<ACPAgentDeclarationWire[] | null>
  ProbeACPAgents?(): Promise<ACPAgentProbeWire[] | null>
  ACPChatStream?(turnId: string, sessionId: string, agentId: string, launch: ACPLaunchSpecWire, prompt: string): Promise<void>
  CancelACPChat?(sessionId: string): Promise<void>
  CloseACPSession?(sessionId: string): Promise<void>
}

export interface AcpAgentOption extends ACPAgentDeclarationWire {
  /** undefined = 旧宿主未探活；true/false = ProbeACPAgents 实测可执行文件是否在本机就绪 */
  available?: boolean
  executablePath?: string
  reason?: string
}

export interface AcpBinding {
  sessionId: string
  agentId: string
}

/** 'acp:codex' → 'codex'；内置模型或格式不对返回 null。 */
export function engineAgentId(engine: string | null | undefined): string | null {
  const m = /^acp:(.+)$/.exec(String(engine ?? '').trim())
  return m ? m[1].trim() || null : null
}

export function normalizeEngine(engine: string | null | undefined): ChatEngine {
  const id = engineAgentId(engine)
  return id ? `acp:${id}` : EINO_ENGINE
}

export const isAcpEngine = (engine: string | null | undefined) => engineAgentId(engine) != null

/** 撤销最后一轮前的引擎检查：ACP 的上下文在外部 Agent 进程里，前端无法回卷，直接报中文，不伪造撤销。 */
export function assertUndoSupported(engine: string | null | undefined): void {
  if (isAcpEngine(engine)) throw new Error(ACP_UNDO_UNSUPPORTED)
}

/** 侧栏会话 id + Agent → ACP 会话 id（同一侧栏会话换 Agent 必须另起子进程）。 */
export function acpSessionId(uiSessionId: string, agentId: string): string {
  return `${uiSessionId}::acp:${agentId}`
}

/**
 * 发给 ACP 的 prompt：用户原话 + 冻结关注项（标题、时点、快照 JSON 原样）。
 * ACP 会话自己保留上下文，所以只带这一轮；关注项的快照就是当时冻结的读数，不在前端换算。
 */
export function acpPrompt(text: string, refs: readonly ChatRef[]): string {
  const body = text.trim()
  if (!refs.length) return body
  const blocks = refs.map(r => {
    const when = r.asOf ? `（时点 ${r.asOfDate ? `${r.asOfDate} ` : ''}${r.asOf}）` : r.fetchedAt ? `（取于 ${r.fetchedAt}）` : ''
    const snap = r.snapshotMissing ? '快照未随会话保存' : r.snapshot == null ? '无快照' : JSON.stringify(r.snapshot)
    return `### ${r.title}${when}\n${snap}`
  })
  return `${body}\n\n【用户附带的冻结上下文（观澜界面快照，JSON 原样）】\n${blocks.join('\n\n')}`
}

/** 发送前的就绪判定：ACP 只看 ACPChatStream；内置模型只看 ChatStream（连接是否配置由 startChat 另报）。 */
export function engineUnavailable(engine: string, api: AcpApi & {ChatStream?: unknown}, einoUnavailable: string): string | null {
  if (isAcpEngine(engine)) return api.ACPChatStream ? null : ACP_UNAVAILABLE
  return api.ChatStream ? null : einoUnavailable
}

export function launchFor(agentId: string, agents: readonly ACPAgentDeclarationWire[]): ACPLaunchSpecWire {
  const a = agents.find(x => x.ID === agentId)
  return {Argv: a ? [...a.Argv] : []}
}

export function createAcpController(api: () => AcpApi) {
  let active: AcpBinding | null = null
  let agents: AcpAgentOption[] = []

  async function loadAgents(): Promise<AcpAgentOption[]> {
    const probe = api().ProbeACPAgents
    if (probe) {
      const probed = (await probe()) ?? []
      agents = probed.map(p => ({
        ID: p.id,
        Name: p.name,
        RegistryID: p.registry_id ?? '',
        Argv: [...(p.argv ?? [])],
        Stage: p.stage,
        available: p.available,
        executablePath: p.executable_path,
        reason: p.reason,
      }))
      return agents
    }
    const list = api().ListACPAgents
    if (!list) return agents
    agents = (await list()) ?? []
    return agents
  }

  return {
    active: () => active,
    agents: () => agents,
    loadAgents,
    /** 发起一轮：不看 aiConfigs；返回这一轮用的 ACP 会话。 */
    async send(turnId: string, uiSessionId: string, agentId: string, text: string, refs: readonly ChatRef[]): Promise<AcpBinding> {
      const stream = api().ACPChatStream
      if (!stream) throw new Error(ACP_UNAVAILABLE)
      const sessionId = acpSessionId(uiSessionId, agentId)
      // 同一侧栏会话换了 Agent：旧子进程先关
      if (active && active.sessionId !== sessionId) await this.close()
      if (!agents.length) await loadAgents().catch(() => agents)
      active = {sessionId, agentId}
      await stream(turnId, sessionId, agentId, launchFor(agentId, agents), acpPrompt(text, refs))
      return {sessionId, agentId}
    },
    /** 停止在流的一轮：协议级 session/cancel，不关子进程。 */
    async cancel(): Promise<boolean> {
      const cancel = api().CancelACPChat
      if (!active || !cancel) return false
      await cancel(active.sessionId)
      return true
    },
    /** 关掉当前 ACP 会话与子进程树；没有活跃会话时什么都不做。 */
    async close(): Promise<string | null> {
      const prev = active
      active = null
      const close = api().CloseACPSession
      if (!prev || !close) return null
      await close(prev.sessionId)
      return prev.sessionId
    },
    /** 换引擎：从 ACP 换到别的 Agent 或回内置模型时关旧会话。返回被关掉的会话 id。 */
    async switchEngine(next: string): Promise<string | null> {
      const nextAgent = engineAgentId(next)
      if (active && active.agentId === nextAgent) return null
      return this.close()
    },
  }
}

export type AcpController = ReturnType<typeof createAcpController>
