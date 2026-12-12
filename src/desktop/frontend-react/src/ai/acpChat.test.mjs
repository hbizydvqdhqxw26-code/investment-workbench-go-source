import assert from 'node:assert/strict'
import test from 'node:test'
import {
  ACP_UNAVAILABLE,
  ACP_UNDO_UNSUPPORTED,
  acpPrompt,
  assertUndoSupported,
  acpSessionId,
  createAcpController,
  engineAgentId,
  engineUnavailable,
  normalizeEngine,
} from './acpChat.ts'
import {acpPermissionState, answerPermission, startAcpPermissionBridge} from '../core/acpPermission.ts'

// 运行：node --experimental-strip-types --test src/ai/acpChat.test.mjs
// 侧栏 ACP 路由的 6 条行为：空 aiConfigs 照发、refs 进 prompt、停止调 CancelACPChat、
// 换引擎/断开调 CloseACPSession、ACP 撤销报中文、acp:permission 经同一权限桥回传决策。

const AGENTS = [
  {ID: 'codex', Name: 'Codex CLI', RegistryID: 'codex-acp', Argv: ['codex-acp'], Stage: 'declared'},
  {ID: 'claude', Name: 'Claude Code', RegistryID: 'claude-code-acp', Argv: ['claude-code-acp'], Stage: 'declared'},
]

/** 与 mockBackend 同口径的假宿主：ACPChatStream 里先发一条 acp:permission。 */
function fakeHost({withPermission = false} = {}) {
  const calls = []
  let permissionCb = null
  return {
    calls,
    ListACPAgents: async () => AGENTS,
    async ACPChatStream(turnId, sessionId, agentId, launch, prompt) {
      calls.push(['stream', turnId, sessionId, agentId, launch, prompt])
      if (withPermission) {
        permissionCb?.({requestId: `perm-${turnId}`, uiId: sessionId, title: '写入 scripts/x.py', options: [
          {id: 'allow-once', name: '允许本次', kind: 'allow_once'},
          {id: 'reject-once', name: '拒绝', kind: 'reject_once'},
        ]})
      }
    },
    async CancelACPChat(sessionId) { calls.push(['cancel', sessionId]) },
    async CloseACPSession(sessionId) { calls.push(['close', sessionId]) },
    OnACPPermission(cb) { permissionCb = cb; return () => { permissionCb = null } },
    async RespondACPPermission(requestId, choice, optionId) { calls.push(['respond', requestId, choice, optionId]); return true },
  }
}

const REF = {key: 'wb_timeline', title: '盘中实况轴', asOf: '14:48', asOfDate: '2026-11-27', fetchedAt: null,
  snapshot: {events: [{at: '2026-11-27T14:48:00+08:00', text: '尾盘情绪回暖', entities: ['BK1036'], snapshot: {emotion: 62}}]}}

test('引擎值：acp:<id> 解析出 Agent，其余一律回内置模型', () => {
  assert.equal(engineAgentId('acp:codex'), 'codex')
  assert.equal(engineAgentId('eino'), null)
  assert.equal(engineAgentId('acp:'), null)
  assert.equal(normalizeEngine('acp: claude '), 'acp:claude')
  assert.equal(normalizeEngine('whatever'), 'eino')
  assert.equal(acpSessionId('s1', 'codex'), 's1::acp:codex')
})

test('① ACP 模式发送不看 aiConfigs / ChatStream：只要有 ACPChatStream 就发，launch 取自 ListACPAgents', async () => {
  const host = fakeHost()
  // 没有任何内置模型连接、也没有 ChatStream 绑定
  assert.equal(engineUnavailable('acp:codex', {ACPChatStream: host.ACPChatStream}, 'EINO-MISSING'), null)
  assert.equal(engineUnavailable('acp:codex', {}, 'EINO-MISSING'), ACP_UNAVAILABLE, 'ACP 模式缺 ACPChatStream 报 ACP 的原因')
  assert.equal(engineUnavailable('eino', {ACPChatStream: host.ACPChatStream}, 'EINO-MISSING'), 'EINO-MISSING', '内置模型仍只看 ChatStream')
  const acp = createAcpController(() => host)
  const b = await acp.send('turn-1', 'sess-A', 'codex', '看看主线', [])
  assert.deepEqual(b, {sessionId: 'sess-A::acp:codex', agentId: 'codex'})
  assert.deepEqual(host.calls, [['stream', 'turn-1', 'sess-A::acp:codex', 'codex', {Argv: ['codex-acp']}, '看看主线']])
  await assert.rejects(createAcpController(() => ({})).send('t', 's', 'codex', 'x', []), new RegExp(ACP_UNAVAILABLE.slice(0, 10)))
})

test('② 发给 ACPChatStream 的 prompt 带用户原话 + 冻结关注项（实况轴芯片快照 JSON 原样）', async () => {
  const host = fakeHost()
  const acp = createAcpController(() => host)
  await acp.send('turn-2', 'sess-A', 'codex', '  结合实况说说尾盘  ', [REF, {key: 'k2', title: '画布 · 连板天梯', asOf: null, fetchedAt: '15:02', snapshot: null}])
  const prompt = host.calls[0][5]
  assert.match(prompt, /^结合实况说说尾盘\n\n【用户附带的冻结上下文/)
  assert.match(prompt, /### 盘中实况轴（时点 2026-11-27 14:48）/)
  assert.ok(prompt.includes(JSON.stringify(REF.snapshot)), '快照 JSON 原样进 prompt')
  assert.match(prompt, /### 画布 · 连板天梯（取于 15:02）\n无快照/)
  assert.equal(acpPrompt('只有原话', []), '只有原话')
  assert.match(acpPrompt('x', [{...REF, snapshot: undefined, snapshotMissing: true}]), /快照未随会话保存/)
})

test('③ 停止在流的一轮调 CancelACPChat(当前 ACP 会话)，不关子进程；没活跃会话不调', async () => {
  const host = fakeHost()
  const acp = createAcpController(() => host)
  assert.equal(await acp.cancel(), false)
  await acp.send('turn-3', 'sess-B', 'claude', 'hi', [])
  assert.equal(await acp.cancel(), true)
  assert.deepEqual(host.calls.slice(1), [['cancel', 'sess-B::acp:claude']])
  assert.deepEqual(acp.active(), {sessionId: 'sess-B::acp:claude', agentId: 'claude'}, '取消不等于断开')
})

test('④ 换 Agent / 回内置模型 / 断开 / 同会话换 Agent 发送：都对旧 ACP 会话调 CloseACPSession', async () => {
  const host = fakeHost()
  const acp = createAcpController(() => host)
  await acp.send('t1', 'sess-C', 'codex', 'a', [])
  assert.equal(await acp.switchEngine('acp:codex'), null, '同一个 Agent 不关')
  assert.equal(await acp.switchEngine('acp:claude'), 'sess-C::acp:codex', '换 Agent 关旧会话')
  await acp.send('t2', 'sess-C', 'claude', 'b', [])
  assert.equal(await acp.switchEngine('eino'), 'sess-C::acp:claude', '切回内置模型关旧会话')
  await acp.send('t3', 'sess-D', 'codex', 'c', [])
  await acp.send('t4', 'sess-D', 'claude', 'd', [])
  assert.equal(await acp.close(), 'sess-D::acp:claude', '断开 / 清空 / 新开会话')
  assert.equal(await acp.close(), null, '没有活跃会话时不重复关')
  assert.deepEqual(host.calls.filter(c => c[0] === 'close'), [
    ['close', 'sess-C::acp:codex'],
    ['close', 'sess-C::acp:claude'],
    ['close', 'sess-D::acp:codex'],
    ['close', 'sess-D::acp:claude'],
  ])
  assert.equal(acp.active(), null)
})

test('⑤ ACP 模式撤销：明说不支持回卷（中文），不伪造', () => {
  assert.equal(ACP_UNDO_UNSUPPORTED, 'ACP 会话暂不支持回卷上下文，请直接新开会话或重新提问')
  assert.match(ACP_UNDO_UNSUPPORTED, /[一-龥]/)
})

test('⑥ ACP 轮次里的 acp:permission 经全局权限桥排队，显式允许回传 allow_once、关窗回传 reject', async () => {
  const host = fakeHost({withPermission: true})
  const stop = startAcpPermissionBridge(host, 10_000)
  const acp = createAcpController(() => host)
  await acp.send('t5', 'sess-E', 'codex', '写个脚本', [])
  assert.equal(acpPermissionState.get().queue[0].uiId, 'sess-E::acp:codex', '权限请求带着 ACP 会话 id 进同一个确认层')
  answerPermission('allow')
  await acp.send('t6', 'sess-E', 'codex', '再写一个', [])
  answerPermission('dismiss')
  await new Promise(r => setTimeout(r, 0))
  assert.deepEqual(host.calls.filter(c => c[0] === 'respond'), [
    ['respond', 'perm-t5', 'allow_once', 'allow-once'],
    ['respond', 'perm-t6', 'reject', 'reject-once'],
  ])
  stop()
})

test('⑦ loadAgents 优先调 ProbeACPAgents 并保留 available / executablePath 状态', async () => {
  const acp = createAcpController(() => ({
    ProbeACPAgents: async () => [
      {id: 'hermes', name: 'Hermes Agent', argv: ['hermes-acp'], stage: 'declared', available: true, executable_path: 'C:\\hermes-acp.exe'},
      {id: 'codex', name: 'Codex CLI', argv: ['codex-acp'], stage: 'declared', available: false, reason: 'ACP Agent executable not found'},
    ],
    ListACPAgents: async () => { throw new Error('should not fall back when ProbeACPAgents exists') },
  }))
  const list = await acp.loadAgents()
  assert.equal(list.length, 2)
  assert.equal(list[0].ID, 'hermes')
  assert.equal(list[0].available, true)
  assert.equal(list[1].ID, 'codex')
  assert.equal(list[1].available, false)
})
