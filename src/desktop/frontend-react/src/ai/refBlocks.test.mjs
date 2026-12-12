import assert from 'node:assert/strict'
import test from 'node:test'
import {chatTurns} from './refBlocks.ts'

const legacyRef = {
  key: 'layout-container-id',
  title: '日K · 贵州茅台 (sh600519)',
  asOf: '2026-11-12 15:00:00',
  fetchedAt: '2026-11-12 15:05:00',
  snapshot: {quote: 1479, rawMarker: 'snapshot-value', state: 'ui.getState'},
}

const message = (id, role, text, status = 'done', refs = []) => ({id, role, text, status, refs, time: ''})

test('all completed history reaches the provider, with focus titles at their respective user turns', () => {
  const history = Array.from({length: 28}, (_, i) => message(
    String(i), i % 2 ? 'ai' : 'user', '消息 ' + i, 'done', i === 0 ? [legacyRef] : [],
  ))
  const turns = chatTurns(history, 'next', '今天怎么看？', [
    {...legacyRef, title: '分时 · 贵州茅台 (sh600519)'},
    {...legacyRef, title: '全市场情绪'},
  ])
  assert.equal(turns.length, 29)
  assert.deepEqual(turns[0], {role: 'user', content: '消息 0\n\n【用户选定的关注项】\n- 日K · 贵州茅台 (sh600519)'})
  assert.deepEqual(turns[1], {role: 'assistant', content: '消息 1'})
  assert.deepEqual(turns.at(-1), {
    role: 'user',
    content: '今天怎么看？\n\n【用户选定的关注项】\n- 分时 · 贵州茅台 (sh600519)\n- 全市场情绪',
  })
  assert.doesNotMatch(JSON.stringify(turns), /layout-container-id|2026-11-12|1479|snapshot-value|ui\.getState/)
})

test('retry omits its own reply, subsequent messages, and unsuccessful replies', () => {
  const history = [
    message('first', 'user', '先复盘'),
    message('error', 'ai', '接口报错', 'error'),
    message('stop', 'ai', '停止生成', 'cancelled'),
    message('blank', 'ai', ''),
    message('reply', 'ai', '当前回复占位', 'streaming'),
    message('later', 'user', '之后再说'),
  ]
  assert.deepEqual(chatTurns(history, 'reply', '继续复盘', []), [
    {role: 'user', content: '先复盘'},
    {role: 'user', content: '继续复盘'},
  ])
})


test('tool receipts survive session storage and reach follow-up separately from model prose', async () => {
  const {toolFetchOf, upsertFetch} = await import('./stepTrace.ts')
  const {toWireMessage, fromWireMessage} = await import('./sessionModel.ts')
  const receipt = {name: 'board_members', args: '{"code":"BK0475","view":"summary"}',
    result: '{"status":"ok","data":{"up":40,"flat":2,"fetched":42}}',
    resultRef: 'sha256:' + 'a'.repeat(64)}
  let fetches = upsertFetch([], toolFetchOf({...receipt, type: 'tool', status: 'ok', callId: 'bank'}))
  fetches = upsertFetch(fetches, toolFetchOf({name: 'board_members', status: 'running', callId: 'bank'}))
  const saved = JSON.parse(JSON.stringify(toWireMessage({...message('bank-reply', 'ai', '银行40涨2平'), fetches})))
  const restored = fromWireMessage(saved, 0)
  assert.equal(restored.fetches[0].status, 'ok')
  const turns = chatTurns([restored], 'next', '那平盘的是哪些？', [])
  assert.deepEqual(turns[0].toolResults, [receipt])
  assert.equal(turns[0].content, '银行40涨2平')
  assert.equal(turns[1].content, '那平盘的是哪些？')
  assert.doesNotMatch(turns.map(x => x.content).join(''), /sha256|BK0475/)
  assert.equal(chatTurns([message('old', 'ai', '旧答复')], 'next', '继续', [])[0].toolResults, undefined)
  assert.equal(chatTurns([{...restored,status:'cancelled'}], 'next', '重来', []).length, 1)
})

test('native Eino tool messages survive save/reopen and reach the next turn unchanged', async () => {
  const {toWireMessage, fromWireMessage} = await import('./sessionModel.ts')
  const modelMessages = [
    {role: 'assistant', content: '', tool_calls: [{id: 'load-1', type: 'function', function: {name: 'skill', arguments: '{"skill":"sample"}'}}]},
    {role: 'tool', tool_call_id: 'load-1', tool_name: 'skill', content: 'original skill body v1'},
    {role: 'assistant', content: '', tool_calls: [{id: 'file-2', type: 'function', function: {name: 'read_file', arguments: '{"file_path":"references/input.txt"}'}}]},
    {role: 'tool', tool_call_id: 'file-2', tool_name: 'read_file', content: 'actual input 13 29'},
    {role: 'assistant', content: '42', extra: {provider_field: 'preserved'}},
  ]
  const saved = JSON.parse(JSON.stringify(toWireMessage({...message('answer', 'ai', '42'), modelMessages})))
  const reopened = fromWireMessage(saved, 1)
  assert.deepEqual(reopened.modelMessages, modelMessages)
  const turns = chatTurns([message('question', 'user', 'use sample'), reopened], 'next', 'continue', [])
  assert.deepEqual(turns[1].messages, modelMessages)
  assert.equal(turns.length, 3)
  assert.equal(turns[2].content, 'continue')
  assert.equal(turns.filter(x => x.messages).length, 1)
  assert.equal(chatTurns([{...reopened, status: 'error'}], 'next', 'retry', []).length, 1)
  assert.equal(chatTurns([{...reopened, status: 'cancelled'}], 'next', 'retry', []).length, 1)
  assert.equal(chatTurns([{...reopened, text: ''}], 'next', 'continue', [])[0].messages.length, 5)
})
