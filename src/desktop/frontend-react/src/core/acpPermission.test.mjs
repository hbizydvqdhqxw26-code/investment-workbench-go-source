import assert from 'node:assert/strict'
import test from 'node:test'
import {acpPermissionState, answerPermission, enqueuePermission, permissionReply, resolvePermissionDisplay, startAcpPermissionBridge} from './acpPermission.ts'

// 运行：node --experimental-strip-types --test src/core/acpPermission.test.mjs
// 安全底线：关窗 / 超时 / 无交互 / 卸载一律回传拒绝或取消；只有显式「允许本次」才是 allow_once。

const REQ = {
  requestId: 'p1',
  uiId: 'chat-1',
  title: '写入 scripts/ladder.py',
  options: [
    {id: 'opt-allow', name: '允许本次', kind: 'allow_once'},
    {id: 'opt-always', name: '总是允许', kind: 'allow_always'},
    {id: 'opt-reject', name: '拒绝', kind: 'reject_once'},
  ],
}

function fakeBackend() {
  const calls = []
  let emit = null
  return {
    calls,
    push: req => emit(req),
    OnACPPermission(cb) { emit = cb; return () => { emit = null } },
    RespondACPPermission(requestId, choice, optionId) { calls.push({requestId, choice, optionId}); return Promise.resolve(true) },
  }
}

test('permissionReply：显式 allow → allow_once 选项；reject / 关窗 / 超时 → reject；cancel → cancel', () => {
  assert.deepEqual(permissionReply(REQ, 'allow'), {choice: 'allow_once', optionId: 'opt-allow'})
  assert.deepEqual(permissionReply(REQ, 'reject'), {choice: 'reject', optionId: 'opt-reject'})
  assert.deepEqual(permissionReply(REQ, 'dismiss'), {choice: 'reject', optionId: 'opt-reject'}, '关窗默认拒绝')
  assert.deepEqual(permissionReply(REQ, 'timeout'), {choice: 'reject', optionId: 'opt-reject'}, '超时默认拒绝')
  assert.deepEqual(permissionReply(REQ, 'cancel'), {choice: 'cancel', optionId: ''})
})

test('永不伪造放行：没有 allow_once 选项时点允许也退回拒绝；allow_always 不会被当成本次允许', () => {
  const onlyAlways = {...REQ, options: [REQ.options[1], REQ.options[2]]}
  assert.deepEqual(permissionReply(onlyAlways, 'allow'), {choice: 'reject', optionId: 'opt-reject'})
  const none = {...REQ, options: []}
  assert.deepEqual(permissionReply(none, 'allow'), {choice: 'reject', optionId: ''})
  assert.deepEqual(permissionReply(none, 'dismiss'), {choice: 'reject', optionId: ''})
})

test('桥接：无交互到点自动按拒绝回传并出队', async () => {
  const b = fakeBackend()
  const stop = startAcpPermissionBridge(b, 20)
  b.push(REQ)
  assert.equal(acpPermissionState.get().queue.length, 1)
  await new Promise(r => setTimeout(r, 50))
  assert.deepEqual(b.calls, [{requestId: 'p1', choice: 'reject', optionId: 'opt-reject'}])
  assert.equal(acpPermissionState.get().queue.length, 0)
  stop()
})

test('桥接：关窗（dismiss）回传 reject，显式允许回传 allow_once，显式拒绝回传 reject，取消回传 cancel', () => {
  const b = fakeBackend()
  const stop = startAcpPermissionBridge(b, 10_000)
  b.push(REQ)
  b.push({...REQ, requestId: 'p2'})
  b.push({...REQ, requestId: 'p3'})
  b.push({...REQ, requestId: 'p4'})
  b.push({...REQ, requestId: 'p4'})
  assert.equal(acpPermissionState.get().queue.length, 4, '同一请求重复到达只排一次')
  answerPermission('dismiss')
  answerPermission('allow')
  answerPermission('reject')
  answerPermission('cancel')
  assert.deepEqual(b.calls.map(c => [c.requestId, c.choice]), [['p1', 'reject'], ['p2', 'allow_once'], ['p3', 'reject'], ['p4', 'cancel']])
  assert.equal(answerPermission('allow'), null, '空队列不回传任何东西')
  stop()
})

test('桥接卸载：仍在等待的请求全部按 cancel 回传，不留悬挂', () => {
  const b = fakeBackend()
  const stop = startAcpPermissionBridge(b, 10_000)
  b.push({...REQ, requestId: 'u1'})
  b.push({...REQ, requestId: 'u2'})
  stop()
  assert.deepEqual(b.calls.map(c => [c.requestId, c.choice]), [['u1', 'cancel'], ['u2', 'cancel']])
  assert.equal(acpPermissionState.get().queue.length, 0)
})

test('旧宿主没有 acp:permission 绑定：桥接空转，入队请求也只会被拒绝', () => {
  const stop = startAcpPermissionBridge({})
  stop()
  enqueuePermission({...REQ, requestId: 'x1'}, 5)
  assert.deepEqual(answerPermission('dismiss'), {choice: 'reject', optionId: 'opt-reject'})
})

test('权限先到、工具后到：同 requestId 原位补齐标题与参数，不重复排队；展示层也按 toolCallId 兜底合并', () => {
  const b = fakeBackend()
  const stop = startAcpPermissionBridge(b, 10_000)
  b.push({...REQ, requestId: 'ooo-1', toolCallId: 't1', title: '', args: ''})
  assert.equal(acpPermissionState.get().queue.length, 1)
  assert.equal(acpPermissionState.get().queue[0].title, '')

  // 展示层在后端补齐前，若消息流已有同 callId 工具快照，也能按 toolCallId 合并出标题和参数
  const merged = resolvePermissionDisplay(acpPermissionState.get().queue[0], [
    {fetches: [{callId: 't1', name: '读取文件', args: '{"path":"a.txt"}'}]},
  ])
  assert.deepEqual(merged, {title: '读取文件', args: '{"path":"a.txt"}'})

  // 后端收到晚到的 tool_call 后用同 requestId 重推补齐：原位更新，队列仍为 1
  b.push({...REQ, requestId: 'ooo-1', toolCallId: 't1', title: '读取文件', args: '{"path":"a.txt"}'})
  assert.equal(acpPermissionState.get().queue.length, 1)
  assert.equal(acpPermissionState.get().queue[0].title, '读取文件')
  assert.equal(acpPermissionState.get().queue[0].args, '{"path":"a.txt"}')

  // 再次收到空更新不会倒退覆盖已有标题与参数
  b.push({...REQ, requestId: 'ooo-1', toolCallId: 't1', title: '', args: '{}'})
  assert.equal(acpPermissionState.get().queue[0].title, '读取文件')
  assert.equal(acpPermissionState.get().queue[0].args, '{"path":"a.txt"}')

  answerPermission('allow')
  assert.deepEqual(b.calls, [{requestId: 'ooo-1', choice: 'allow_once', optionId: 'opt-allow'}])
  assert.equal(acpPermissionState.get().queue.length, 0)
  stop()
})
