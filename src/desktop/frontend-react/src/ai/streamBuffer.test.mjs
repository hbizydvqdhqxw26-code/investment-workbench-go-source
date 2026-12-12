import assert from 'node:assert/strict'
import test from 'node:test'
import {CHAT_STREAM_FLUSH_MS, createChatStreamBuffer, trimStreamSuffix} from './streamBuffer.ts'

// AI 流式渲染回归：高频增量先合并，终态前强制 flush，不能丢尾字或串到下一轮。
test('text and reasoning deltas share one timed commit and terminal flush preserves the tail', t => {
  t.mock.timers.enable({apis: ['setTimeout']})
  const commits = []
  const buffer = createChatStreamBuffer((id, chunk) => commits.push({id, ...chunk}))
  t.after(buffer.reset)

  for (let i = 0; i < 100; i++) buffer.appendText('m1', String(i % 10))
  buffer.appendReasoning('m1', '推理前半')
  buffer.appendReasoning('m1', '推理后半')
  assert.equal(commits.length, 0, '同一批事件不能逐个触发渲染')

  t.mock.timers.tick(CHAT_STREAM_FLUSH_MS - 1)
  assert.equal(commits.length, 0)
  t.mock.timers.tick(1)
  assert.equal(commits.length, 1, '100 次正文增量只提交一次')
  assert.equal(commits[0].id, 'm1')
  assert.equal(commits[0].text.length, 100)
  assert.equal(commits[0].reasoning, '推理后半', '推理是累计文本，只保留最新完整版本')

  buffer.appendText('m1', '尾字')
  buffer.appendReasoning('m1', '最终推理')
  buffer.flush()
  assert.equal(commits.length, 2, '终态前立即提交缓冲区')
  assert.deepEqual(commits[1], {id: 'm1', text: '尾字', reasoning: '最终推理'})
})

test('turn switches flush the old turn and reset cancels pending work', t => {
  t.mock.timers.enable({apis: ['setTimeout']})
  const commits = []
  const buffer = createChatStreamBuffer((id, chunk) => commits.push({id, ...chunk}))
  t.after(buffer.reset)

  buffer.appendText('old', '旧轮尾字')
  buffer.appendText('new', '新轮首字')
  assert.deepEqual(commits, [{id: 'old', text: '旧轮尾字', reasoning: undefined}], '换轮先 flush 旧轮，不能混批')
  t.mock.timers.tick(CHAT_STREAM_FLUSH_MS)
  assert.deepEqual(commits[1], {id: 'new', text: '新轮首字', reasoning: undefined})

  buffer.appendText('new', '待取消')
  buffer.reset()
  t.mock.timers.tick(CHAT_STREAM_FLUSH_MS * 2)
  assert.equal(commits.length, 2, 'reset 后迟到的定时器不能再提交')
})

test('trimStreamSuffix rolls back only the failed attempt tail without touching prior steps', () => {
  assert.equal(trimStreamSuffix('先查行情。半截失败', '半截失败'), '先查行情。')
  assert.equal(trimStreamSuffix('step1-reasonpartial-drop', 'partial-drop'), 'step1-reason')
  assert.equal(trimStreamSuffix('已保留正文', ''), '已保留正文')
  assert.equal(trimStreamSuffix('已保留正文', '不匹配尾部'), '已保留正文')
  assert.equal(trimStreamSuffix('只有本步推理', '只有本步推理'), '')
})
