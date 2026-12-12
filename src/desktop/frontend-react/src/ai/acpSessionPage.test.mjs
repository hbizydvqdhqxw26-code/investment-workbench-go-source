import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import {fileURLToPath} from 'node:url'
import {ingestTrace, toolTraceOf} from './stepTrace.ts'
import {fromWireMessage, toWireMessage} from './sessionModel.ts'
import {toolWallOf} from './toolWallModel.ts'

// 运行：node --experimental-strip-types --test src/ai/acpSessionPage.test.mjs
// P5 前端验收：同一 callId 三次工具状态变化合并成一条记录、acpEvents 落库往返不丢、
// 复盘命令与页面彻底撤下工作流运行与画布入口。

const HERE = path.dirname(fileURLToPath(import.meta.url))
const SRC = path.resolve(HERE, '..')

test('工具调用按 callId 合并：ToolCall + 两次 ToolCallUpdate（running -> running -> ok）合并后只有一条工具记录', () => {
  let state = {}
  state = ingestTrace(state, {
    type: 'tool',
    callId: 'tc-merge-1',
    name: 'pool_snapshot',
    status: 'running',
    args: '{"day":"2026-11-27"}',
  })
  state = ingestTrace(state, {
    type: 'tool',
    callId: 'tc-merge-1',
    name: 'pool_snapshot',
    status: 'running',
    args: '{"day":"2026-11-27"}',
  })
  state = ingestTrace(state, {
    type: 'tool',
    callId: 'tc-merge-1',
    name: 'pool_snapshot',
    status: 'ok',
    args: '{"day":"2026-11-27"}',
    result: '{"zt":63,"zb":17}',
  })

  assert.equal(state.fetches.length, 1, '同一 callId 合并后必须只有一条记录')
  assert.equal(state.fetches[0].callId, 'tc-merge-1')
  assert.equal(state.fetches[0].name, 'pool_snapshot')
  assert.equal(state.fetches[0].status, 'ok')
  assert.equal(state.fetches[0].args, '{"day":"2026-11-27"}')
  assert.equal(state.fetches[0].result, '{"zt":63,"zb":17}')

  const wall = toolWallOf(toolTraceOf(state))
  assert.equal(wall.total, 1)
  assert.equal(wall.failures.length, 0)
  assert.equal(wall.groups[0].count, 1)
})

test('ACP 原始事件经 sessionModel 落库再读回不丢失', () => {
  const wire = toWireMessage({
    id: 'm1',
    role: 'ai',
    time: '15:02',
    sentAt: '2026-11-27 15:02:05',
    text: '复盘完成',
    refs: [],
    status: 'done',
    acpEvents: [
      {kind: 'plan', text: '计划更新（2 项）', payload: {sessionUpdate: 'plan', entries: [{content: 'A', status: 'completed'}]}},
      {kind: 'commands', text: '可用命令：/review', payload: {sessionUpdate: 'available_commands_update', availableCommands: []}},
    ],
  })
  const restored = fromWireMessage(wire, 1)
  assert.equal(restored.acpEvents?.length, 2)
  assert.equal(restored.acpEvents?.[0].kind, 'plan')
  assert.equal(restored.acpEvents?.[1].kind, 'commands')
  assert.deepEqual(restored.acpEvents?.[0].payload, {sessionUpdate: 'plan', entries: [{content: 'A', status: 'completed'}]})
})

test('复盘命令与页面彻底撤下工作流运行与画布入口', () => {
  const cmdSrc = fs.readFileSync(path.join(SRC, 'commands/fupan.ts'), 'utf8')
  for (const removed of ['fupan.run', 'fupan.runBranch', 'fupan.cancel', 'fupan.solidify', 'fupan.addBranch', 'fupan.setAgentRuntime']) {
    assert.ok(!cmdSrc.includes(`'${removed}'`), `命令表不应再注册 ${removed}`)
  }
  assert.match(cmdSrc, /'fupan\.setView'/)
  assert.match(cmdSrc, /'fupan\.selectDay'/)
  assert.ok(!cmdSrc.includes("'canvas'"), 'fupan.setView 不应再保留 canvas 视图')

  const pageSrc = fs.readFileSync(path.join(SRC, 'pages/FupanPage.tsx'), 'utf8')
  for (const forbidden of ['WorkflowCanvas', 'WorkflowInspector', 'fupan.run', '运行复盘工作流', '展开深挖']) {
    assert.ok(!pageSrc.includes(forbidden), `FupanPage 不应再包含 ${forbidden}`)
  }
  assert.ok(!fs.existsSync(path.join(SRC, 'workflow')), '前端 src/workflow 目录应已删除')
})
