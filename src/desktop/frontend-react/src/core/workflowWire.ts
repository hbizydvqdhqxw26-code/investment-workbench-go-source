// 复盘工作流与 ACP 的前端线格式：与 Go 侧 backend/workflow/types.go、solidify.go、
// backend/acpclient/{catalog,launch,desktop_helpers}.go 的 JSON 字段一一对应（只做类型，不做换算）。

export type WorkflowNodeKind = 'trigger' | 'data' | 'script' | 'agent' | 'output'
export type WorkflowRunStatus = 'running' | 'succeeded' | 'failed' | 'canceled'
export type WorkflowOutputKind = 'report' | 'timeline'
export type WorkflowScriptLanguage = 'node' | 'python'

export interface WorkflowNodeWire {
  id: string
  kind: WorkflowNodeKind
  title?: string
  depends_on?: string[]
  config?: unknown
  data?: string
  script_id?: string
  prompt?: string
  output?: WorkflowOutputKind
  /** 临时探索分支：只在 RunWorkflowBranch 显式选中时运行 */
  temporary?: boolean
}

export interface WorkflowWire {
  id: string
  title: string
  nodes: WorkflowNodeWire[]
}

export interface WorkflowNodeInputWire {
  day: string
  trigger?: unknown
  config?: unknown
  upstream: Record<string, unknown>
}

export interface WorkflowScriptCandidateWire {
  language: WorkflowScriptLanguage
  body: string
}

export interface WorkflowNodeRunWire {
  definition: WorkflowNodeWire
  status: WorkflowRunStatus
  input: WorkflowNodeInputWire
  output?: unknown
  candidate?: WorkflowScriptCandidateWire
  started_at: string
  elapsed_ms: number
  reused?: boolean
  error?: string
}

export interface WorkflowRunWire {
  id: string
  workflow_id: string
  day: string
  parent_run_id?: string
  branch_node_id?: string
  status: WorkflowRunStatus
  started_at: string
  finished_at?: string
  input?: unknown
  nodes: Record<string, WorkflowNodeRunWire>
  error?: string
}

export interface WorkflowRunRequestWire {
  workflow_id: string
  day?: string
  input?: unknown
}

export interface WorkflowRunBranchRequestWire {
  workflow_id: string
  source_run_id: string
  node_id: string
}

export interface WorkflowSolidifyRequestWire {
  workflow_id: string
  node_id: string
  source_run_id: string
  script?: WorkflowScriptCandidateWire
}

export interface WorkflowSolidifyResultWire {
  workflow: WorkflowWire
  script_id: string
  output: unknown
}

export type TimelineKindWire = 'note' | 'workflow'

export interface TimelineNoteWire {
  text: string
  entities?: string[]
  snapshot?: unknown
}

export interface TimelineEventWire extends TimelineNoteWire {
  id: string
  day: string
  at: string
  kind: TimelineKindWire
  run_id?: string
  node_id?: string
}

/** acpclient.AgentDeclaration 没有 json 标签，Wails 按 Go 字段名原样序列化。 */
export interface ACPAgentDeclarationWire {
  ID: string
  Name: string
  RegistryID: string
  Argv: string[]
  Stage: string
}

/** acpclient.AgentProbeStatus（带小写 json 标签，ProbeACPAgents 返回）。 */
export interface ACPAgentProbeWire {
  id: string
  name: string
  registry_id?: string
  argv: string[]
  stage: string
  available: boolean
  executable_path?: string
  reason?: string
}

/** acpclient.LaunchSpec（同样无 json 标签）。 */
export interface ACPLaunchSpecWire {
  Argv: string[]
  CWD?: string
  Env?: Record<string, string>
  ProxyEnv?: Record<string, string>
}

export const WORKFLOW_EVENT_RUN = 'workflow:run'
export const WORKFLOW_EVENT_TIMELINE = 'workflow:timeline'
export const ACP_EVENT_PERMISSION = 'acp:permission'
