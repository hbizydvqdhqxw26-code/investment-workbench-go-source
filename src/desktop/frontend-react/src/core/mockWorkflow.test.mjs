import assert from 'node:assert/strict'
import test from 'node:test'
import {createMockWorkflowHost} from './mockWorkflow.ts'
import {parseReviewDoc} from './reviewDoc.ts'

// 运行：node --experimental-strip-types --test src/core/mockWorkflow.test.mjs
// 离线宿主与 Go runner 的公开语义对齐：整图跑常驻节点、临时节点只在分支里跑、固化把临时节点就地转成 script。

function host() {
  const queue = []
  const h = createMockWorkflowHost({now: () => new Date(2026, 10, 27, 15, 5, 0), schedule: fn => queue.push(fn), stepMs: 0})
  const drain = () => { while (queue.length) queue.shift()() }
  return {h, drain}
}

test('整图运行：只跑常驻节点，逐节点推送 workflow:run，结束后出报告', async () => {
  const {h, drain} = host()
  const events = []
  h.OnWorkflowRun(r => events.push(r.status))
  const run = await h.RunWorkflow({workflow_id: 'daily-review', day: '2026-11-27'})
  assert.equal(run.status, 'running')
  assert.ok(!('probe' in run.nodes), '临时节点不进整图运行')
  drain()
  const done = await h.GetWorkflowRun(run.id)
  assert.equal(done.status, 'succeeded')
  assert.ok(Object.values(done.nodes).every(n => n.status === 'succeeded'))
  assert.equal(events.at(-1), 'succeeded')
  const doc = parseReviewDoc(await h.GetDailyReviewDoc('2026-11-27'))
  assert.equal(doc.title, '2026-11-27 复盘')
  assert.ok(doc.sections.some(s => s.nodeId === 'analysis' && s.drills.length === 2))
})

test('分支运行 + 一键固化：上游复用、临时节点转实线 script', async () => {
  const {h, drain} = host()
  const base = await h.RunWorkflow({workflow_id: 'daily-review', day: '2026-11-27'})
  drain()
  await assert.rejects(h.SolidifyScriptNode({workflow_id: 'daily-review', node_id: 'probe', source_run_id: base.id}), /succeeded node/)
  const branch = await h.RunWorkflowBranch({workflow_id: 'daily-review', source_run_id: base.id, node_id: 'probe'})
  assert.equal(branch.parent_run_id, base.id)
  assert.equal(branch.branch_node_id, 'probe')
  assert.equal(branch.nodes.pools.reused, true)
  drain()
  const res = await h.SolidifyScriptNode({workflow_id: 'daily-review', node_id: 'probe', source_run_id: branch.id})
  const probe = res.workflow.nodes.find(n => n.id === 'probe')
  assert.equal(probe.kind, 'script')
  assert.equal(probe.temporary, undefined)
  assert.equal(probe.script_id, res.script_id)
  assert.deepEqual((await h.ListWorkflows())[0].nodes.find(n => n.id === 'probe').kind, 'script')
})

test('取消：运行中可取消，结束后再取消返回 false', async () => {
  const {h, drain} = host()
  const run = await h.RunWorkflow({workflow_id: 'daily-review'})
  assert.equal(await h.CancelWorkflowRun(run.id), true)
  drain()
  assert.equal((await h.GetWorkflowRun(run.id)).status, 'canceled')
  assert.equal(await h.CancelWorkflowRun(run.id), false)
  await assert.rejects(h.RunWorkflowBranch({workflow_id: 'daily-review', source_run_id: 'nope', node_id: 'probe'}))
})

test('实况轴：追加速记写当天并推 workflow:timeline，空正文拒绝', async () => {
  const {h} = host()
  const got = []
  const off = h.OnWorkflowTimeline(e => got.push(e))
  const ev = await h.AppendTimelineNote({text: ' @贵州茅台 再放量 ', entities: ['sh600519'], snapshot: {price: 1730}})
  assert.equal(ev.day, '2026-11-27')
  assert.equal(ev.at, '2026-11-27T15:05:00+08:00')
  assert.equal(ev.text, '@贵州茅台 再放量')
  assert.equal(got.length, 1)
  off()
  await assert.rejects(h.AppendTimelineNote({text: '  '}))
  assert.ok((await h.ListTimelineEvents('2026-11-27')).some(e => e.id === ev.id))
  await assert.rejects(h.GetDailyReviewDoc('2026-01-01'))
})
