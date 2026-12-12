import assert from 'node:assert/strict'
import test from 'node:test'
import {chatTimeContext} from './chatTime.ts'

test('the cross-date instant supplies only the Beijing time anchor', () => {
  const at = new Date('2026-11-13T13:10:52-05:00')
  const context = chatTimeContext(at)
  assert.equal(context.split('\n')[0], '【当前时间】北京时间（Asia/Shanghai）：2026-11-14T02:10:52+08:00')
  assert.equal(context.match(/\d{4}-\d{2}-\d{2}T/g)?.length, 1)
  assert.doesNotMatch(context, /本机|纽约|New_York|两个时区|休市|竞价/)
})

test('host time zone and daylight saving do not change the Beijing anchor', () => {
  const original = process.env.TZ
  try {
    for (const zone of ['America/New_York', 'UTC', 'Asia/Kathmandu']) {
      process.env.TZ = zone
      assert.match(chatTimeContext(new Date('2026-11-01T05:30:00Z')), /2026-11-01T13:30:00\+08:00/)
      assert.match(chatTimeContext(new Date('2026-11-01T06:30:00Z')), /2026-11-01T14:30:00\+08:00/)
    }
  } finally {
    if (original === undefined) delete process.env.TZ
    else process.env.TZ = original
  }
})
