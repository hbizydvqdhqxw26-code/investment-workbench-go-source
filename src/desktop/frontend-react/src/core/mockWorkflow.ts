import type {
  ACPAgentDeclarationWire,
  TimelineEventWire,
  TimelineNoteWire,
  WorkflowNodeRunWire,
  WorkflowNodeWire,
  WorkflowRunBranchRequestWire,
  WorkflowRunRequestWire,
  WorkflowRunWire,
  WorkflowSolidifyRequestWire,
  WorkflowSolidifyResultWire,
  WorkflowWire,
} from './workflowWire'

// 浏览器离线开发 / 组件开发台用的工作流宿主：语义对齐 Go backend/workflow（runner/solidify/store）的公开行为，
// 数据确定、可注入时钟与调度器，node 下可单测。只服务 mockBackend，不进 Wails 实机。

export interface MockWorkflowOptions {
  now?: () => Date
  /** 节点推进的调度器；单测传同步执行。 */
  schedule?: (fn: () => void, ms: number) => void
  stepMs?: number
}

const pad = (n: number) => String(n).padStart(2, '0')
const isoLocal = (d: Date) =>
  `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}+08:00`

export const MOCK_REVIEW_DAY = '2026-11-27'

export function mockDailyReviewWorkflow(): WorkflowWire {
  return {id: 'daily-review', title: '每日复盘', nodes: [
    {id: 'close', kind: 'trigger', title: '发起收盘复盘'},
    {id: 'pools', kind: 'data', title: '目标交易日四池', data: 'market.daily_pools', depends_on: ['close']},
    {id: 'ladder', kind: 'script', title: '连板梯队统计', script_id: 'ladder_stats', depends_on: ['pools']},
    {id: 'analysis', kind: 'agent', title: '复盘分析', prompt: '根据本交易日已验证的数据写复盘，逐条标出缺口和证据。', depends_on: ['pools', 'ladder']},
    {id: 'probe', kind: 'agent', title: '探索：量能换维度', prompt: '把今日涨停按成交额分层再看一遍', depends_on: ['pools'], temporary: true},
    {id: 'report', kind: 'output', title: '写入每日报告', output: 'report', depends_on: ['ladder', 'analysis']},
  ]}
}

const SAMPLE_OUTPUT: Record<string, (day: string) => unknown> = {
  pools: () => ({limit_up: 63, broken: 17, limit_down: 4, max_streak: 6}),
  ladder: () => ({markdown: '## 连板梯队\n6 板 1 家、4 板 2 家，高度板未断；[半导体](board:BK1036) 占梯队一半。', drill_targets: [{kind: 'board', bk: 'BK1036', name: '半导体'}]}),
  analysis: () => ({markdown: '## 主线与情绪\n情绪温度 62，赚钱效应集中在 [贵州茅台](stock:sh600519) 所在白酒与半导体两条线；炸板率 21% 属常态。', drill_targets: [{kind: 'stock', code: 'sh600519', name: '贵州茅台'}, {kind: 'board', bk: 'BK1036', name: '半导体'}]}),
  probe: () => ({markdown: '## 量能分层\n成交额前 20% 的涨停贡献了 70% 的封单。', candidate: true}),
}

export const MOCK_ACP_AGENTS: ACPAgentDeclarationWire[] = [
  {ID: 'codex', Name: 'Codex CLI', RegistryID: 'codex-acp', Argv: ['codex-acp'], Stage: 'declared'},
  {ID: 'deepseek', Name: 'DeepSeek Harness', RegistryID: '', Argv: ['dsh', 'acp'], Stage: 'declared'},
  {ID: 'hermes', Name: 'Hermes Agent', RegistryID: '', Argv: ['hermes-acp'], Stage: 'declared'},
  {ID: 'antigravity', Name: 'Antigravity', RegistryID: 'antigravity-acp', Argv: ['agy', 'acp'], Stage: 'declared'},
  {ID: 'claude', Name: 'Claude Code', RegistryID: 'claude-acp', Argv: ['claude-agent-acp'], Stage: 'declared'},
]

export function createMockWorkflowHost(opts: MockWorkflowOptions = {}) {
  const now = opts.now ?? (() => new Date())
  const schedule = opts.schedule ?? ((fn, ms) => { setTimeout(fn, ms) })
  const stepMs = opts.stepMs ?? 260
  const workflows = new Map<string, WorkflowWire>([['daily-review', mockDailyReviewWorkflow()]])
  const runs = new Map<string, WorkflowRunWire>()
  const reports = new Map<string, string>()
  const timeline = new Map<string, TimelineEventWire[]>()
  const runListeners = new Set<(r: WorkflowRunWire) => void>()
  const timelineListeners = new Set<(e: TimelineEventWire) => void>()
  let seq = 0
  const clone = <T,>(v: T): T => JSON.parse(JSON.stringify(v)) as T
  const emitRun = (r: WorkflowRunWire) => runListeners.forEach(fn => fn(clone(r)))
  const emitTimeline = (e: TimelineEventWire) => timelineListeners.forEach(fn => fn(clone(e)))
  const today = () => isoLocal(now()).slice(0, 10)

  reports.set(MOCK_REVIEW_DAY, [
    `# ${MOCK_REVIEW_DAY} 复盘`,
    '',
    '<!-- guanlan-source {"run_id":"seed-1","node_id":"ladder","drill_targets":[{"kind":"board","bk":"BK1036","name":"半导体"}]} -->',
    '',
    '## 连板梯队',
    '6 板 1 家、4 板 2 家，高度板未断；[半导体](board:BK1036) 占梯队一半。',
    '',
    '<!-- guanlan-source {"run_id":"seed-1","node_id":"analysis","drill_targets":[{"kind":"stock","code":"sh600519","name":"贵州茅台"},{"kind":"board","bk":"BK1036","name":"半导体"}]} -->',
    '',
    '## 主线与情绪',
    '情绪温度 62，赚钱效应集中在 [贵州茅台](stock:sh600519) 所在白酒与半导体两条线；炸板率 21% 属常态。',
    '',
  ].join('\n'))

  timeline.set(MOCK_REVIEW_DAY, [
    {id: 'tl-seed-1', day: MOCK_REVIEW_DAY, at: `${MOCK_REVIEW_DAY}T09:42:00+08:00`, kind: 'note', text: '@贵州茅台 放量突破', entities: ['sh600519'], snapshot: {price: 1720.5, emotion: 58}},
    {id: 'tl-seed-2', day: MOCK_REVIEW_DAY, at: `${MOCK_REVIEW_DAY}T10:15:00+08:00`, kind: 'workflow', text: '半导体板块异动：5 分钟涨幅 2.1%', entities: ['BK1036'], run_id: 'seed', node_id: 'monitor'},
    {id: 'tl-seed-3', day: MOCK_REVIEW_DAY, at: `${MOCK_REVIEW_DAY}T13:24:00+08:00`, kind: 'note', text: '午后高位股分歧，@半导体 回封', entities: ['BK1036'], snapshot: {emotion: 61}},
    {id: 'tl-seed-4', day: MOCK_REVIEW_DAY, at: `${MOCK_REVIEW_DAY}T14:48:00+08:00`, kind: 'note', text: '尾盘情绪回暖，涨停 63 家', entities: [], snapshot: {emotion: 62}},
  ])

  function getWorkflow(id: string): WorkflowWire {
    const wf = workflows.get(id)
    if (!wf) throw new Error(`workflow ${id} not found`)
    return wf
  }

  function downstreamOf(wf: WorkflowWire, start: string): Set<string> {
    const out = new Set([start])
    let grew = true
    while (grew) {
      grew = false
      for (const n of wf.nodes) {
        if (out.has(n.id) || n.temporary) continue
        if ((n.depends_on ?? []).some(d => out.has(d))) { out.add(n.id); grew = true }
      }
    }
    return out
  }

  function nodeRun(def: WorkflowNodeWire, day: string, status: WorkflowNodeRunWire['status']): WorkflowNodeRunWire {
    return {definition: clone(def), status, input: {day, upstream: {}}, started_at: isoLocal(now()), elapsed_ms: 0}
  }

  function writeReport(run: WorkflowRunWire, def: WorkflowNodeWire) {
    const parts = [`# ${run.day} 复盘`]
    for (const dep of def.depends_on ?? []) {
      const up = run.nodes[dep]?.output as {markdown?: string; drill_targets?: unknown[]} | undefined
      const meta = JSON.stringify({run_id: run.id, node_id: dep, ...(up?.drill_targets ? {drill_targets: up.drill_targets} : {})})
      parts.push('', `<!-- guanlan-source ${meta} -->`, '', up?.markdown ?? '    ' + JSON.stringify(up ?? null))
    }
    reports.set(run.day, parts.join('\n') + '\n')
  }

  function advance(runId: string, order: string[]) {
    const run = runs.get(runId)
    if (!run || run.status !== 'running') return
    const next = order.find(id => run.nodes[id]?.status === 'running')
    if (!next) return
    const nr = run.nodes[next]
    nr.status = 'succeeded'
    nr.elapsed_ms = 40 + (next.length * 37) % 400
    nr.output = SAMPLE_OUTPUT[next]?.(run.day) ?? {ok: true}
    if (nr.definition.kind === 'agent' && nr.definition.temporary) {
      nr.candidate = {language: 'python', body: 'import json,sys\nd=json.load(sys.stdin)\nprint(json.dumps({"ok":True}))\n'}
    }
    if (nr.definition.kind === 'output' && nr.definition.output === 'report') writeReport(run, nr.definition)
    if (order.every(id => run.nodes[id]?.status !== 'running')) {
      run.status = 'succeeded'
      run.finished_at = isoLocal(now())
    }
    emitRun(run)
    if (run.status === 'running') schedule(() => advance(runId, order), stepMs)
  }

  function start(wf: WorkflowWire, day: string, selected: Set<string>, reuse: WorkflowRunWire | null, branchNode?: string): WorkflowRunWire {
    const id = `run-${++seq}`
    const nodes: Record<string, WorkflowNodeRunWire> = {}
    const order = wf.nodes.map(n => n.id).filter(n => selected.has(n))
    for (const n of wf.nodes) {
      if (selected.has(n.id)) nodes[n.id] = nodeRun(n, day, 'running')
      else if (reuse?.nodes[n.id] && reuse.nodes[n.id].status === 'succeeded') nodes[n.id] = {...clone(reuse.nodes[n.id]), reused: true}
    }
    const run: WorkflowRunWire = {
      id, workflow_id: wf.id, day, status: 'running', started_at: isoLocal(now()), nodes,
      ...(reuse ? {parent_run_id: reuse.id} : {}), ...(branchNode ? {branch_node_id: branchNode} : {}),
    }
    runs.set(id, run)
    emitRun(run)
    schedule(() => advance(id, order), stepMs)
    return clone(run)
  }

  return {
    ListWorkflows: async (): Promise<WorkflowWire[]> => clone([...workflows.values()]),
    SaveWorkflow: async (definition: WorkflowWire): Promise<void> => {
      if (!definition.id?.trim()) throw new Error('workflow id is required')
      workflows.set(definition.id, clone(definition))
    },
    RunWorkflow: async (req: WorkflowRunRequestWire): Promise<WorkflowRunWire> => {
      const wf = getWorkflow(req.workflow_id)
      return start(wf, req.day || today(), new Set(wf.nodes.filter(n => !n.temporary).map(n => n.id)), null)
    },
    RunWorkflowBranch: async (req: WorkflowRunBranchRequestWire): Promise<WorkflowRunWire> => {
      const wf = getWorkflow(req.workflow_id)
      const src = runs.get(req.source_run_id)
      if (!src || src.workflow_id !== wf.id) throw new Error(`run ${req.source_run_id} not found`)
      if (src.status === 'running') throw new Error('source run is still running')
      if (!wf.nodes.some(n => n.id === req.node_id)) throw new Error(`node ${req.node_id} not found`)
      return start(wf, src.day, downstreamOf(wf, req.node_id), src, req.node_id)
    },
    CancelWorkflowRun: async (runId: string): Promise<boolean> => {
      const run = runs.get(runId)
      if (!run || run.status !== 'running') return false
      run.status = 'canceled'
      run.finished_at = isoLocal(now())
      for (const nr of Object.values(run.nodes)) if (nr.status === 'running') nr.status = 'canceled'
      emitRun(run)
      return true
    },
    GetWorkflowRun: async (runId: string): Promise<WorkflowRunWire> => {
      const run = runs.get(runId)
      if (!run) throw new Error(`run ${runId} not found`)
      return clone(run)
    },
    SolidifyScriptNode: async (req: WorkflowSolidifyRequestWire): Promise<WorkflowSolidifyResultWire> => {
      const wf = getWorkflow(req.workflow_id)
      const src = runs.get(req.source_run_id)
      const sample = src?.nodes[req.node_id]
      const node = wf.nodes.find(n => n.id === req.node_id)
      if (!src || src.workflow_id !== wf.id || src.status === 'running' || !sample || sample.status !== 'succeeded' || !node) {
        throw new Error('solidify needs a finished source run with a succeeded node')
      }
      const script = req.script ?? sample.candidate
      if (!script) throw new Error('node has no script candidate')
      const scriptId = `${req.node_id}_${++seq}`
      const next: WorkflowWire = {...wf, nodes: wf.nodes.map(n => (n.id === req.node_id
        ? {id: n.id, kind: 'script', title: n.title, depends_on: n.depends_on, script_id: scriptId}
        : n))}
      workflows.set(wf.id, next)
      return {workflow: clone(next), script_id: scriptId, output: clone(sample.output ?? null)}
    },
    ListTimelineEvents: async (day: string): Promise<TimelineEventWire[]> => clone(timeline.get(day) ?? []),
    AppendTimelineNote: async (note: TimelineNoteWire): Promise<TimelineEventWire> => {
      if (!note.text?.trim()) throw new Error('timeline note is empty')
      const at = isoLocal(now())
      const day = at.slice(0, 10)
      const event: TimelineEventWire = {id: `tl-${++seq}`, day, at, kind: 'note', text: note.text.trim(), entities: note.entities ?? [], snapshot: note.snapshot ?? null}
      timeline.set(day, [...(timeline.get(day) ?? []), event])
      emitTimeline(event)
      return clone(event)
    },
    GetDailyReviewDoc: async (day: string): Promise<string> => {
      const doc = reports.get(day)
      if (doc == null) throw new Error(`no report for ${day}`)
      return doc
    },
    OnWorkflowRun(cb: (r: WorkflowRunWire) => void): () => void {
      runListeners.add(cb)
      return () => { runListeners.delete(cb) }
    },
    OnWorkflowTimeline(cb: (e: TimelineEventWire) => void): () => void {
      timelineListeners.add(cb)
      return () => { timelineListeners.delete(cb) }
    },
  }
}

export type MockWorkflowHost = ReturnType<typeof createMockWorkflowHost>
