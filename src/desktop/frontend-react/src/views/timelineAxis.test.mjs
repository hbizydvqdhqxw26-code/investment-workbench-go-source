import assert from 'node:assert/strict'
import test from 'node:test'
import {clockOfIso, clockOfX, eventX, isoAt, percentOfX, sortedRange, xOfPointer} from './timelineAxis.ts'

// 运行：node --experimental-strip-types --test src/views/timelineAxis.test.mjs

test('分钟 ↔ 钟点：午休不占轴', () => {
  assert.equal(clockOfX(0), '09:30')
  assert.equal(clockOfX(119), '11:29')
  assert.equal(clockOfX(120), '11:30')
  assert.equal(clockOfX(121), '13:01')
  assert.equal(clockOfX(240), '15:00')
  assert.equal(clockOfX(-5), '09:30')
  assert.equal(clockOfX(999), '15:00')
})

test('指针 → 分钟、框选区间排序', () => {
  assert.equal(xOfPointer(0, 300), 0)
  assert.equal(xOfPointer(150, 300), 120)
  assert.equal(xOfPointer(400, 300), 240)
  assert.equal(xOfPointer(10, 0), 0)
  assert.deepEqual(sortedRange(180, 30), {from: 30, to: 180})
  assert.equal(percentOfX(60), 25)
})

test('事件 ISO → 轴位置；盘前盘后为 null', () => {
  assert.equal(eventX('2026-11-27T09:42:00+08:00'), 12)
  assert.equal(eventX('2026-11-27T13:24:00+08:00'), 144)
  assert.equal(eventX('2026-11-27T08:55:00+08:00'), null)
  assert.equal(eventX('14:00'), 180)
  assert.equal(clockOfIso('2026-11-27T13:24:00+08:00'), '13:24')
  assert.equal(isoAt('2026-11-27', '10:05'), '2026-11-27T10:05:00+08:00')
})
