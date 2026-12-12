import assert from 'node:assert/strict'
import test from 'node:test'
import {axisPct, divergingSpan, finite, meterPct, segmentShares} from './scale.ts'

// 运行：node --experimental-strip-types --test src/views/scale.test.mjs
// 画法原语的长度、份额与位置。资金流与涨跌分布原先各自的条宽断言也迁到这里（行为不变）。

test('未知与零分开：未知为 null，零为 0', () => {
  for (const v of [null, undefined, Number.NaN, Number.POSITIVE_INFINITY]) {
    assert.equal(finite(v), null)
    assert.equal(meterPct(v, 10), null)
    assert.equal(divergingSpan(v, 10), null)
    assert.equal(axisPct(v, 0, 10), null)
  }
  assert.equal(meterPct(0, 10, 2), 0, '零不因 minVisible 被抬高')
  assert.deepEqual(divergingSpan(0, 10, 2), {left: 50, width: 0, sign: 0})
})

test('计量条：相对标尺、满格封顶、小值留最小可见', () => {
  assert.equal(meterPct(9, 9), 100, '最大那条满格')
  assert.equal(meterPct(12, 9), 100, '超过标尺也不溢出')
  assert.equal(meterPct(3, 0), 0, '标尺为 0 不画条')
  assert.equal(meterPct(-1, 9), 0, '负数不画（单向条）')
  assert.equal(meterPct(50, 100), 50)
  assert.equal(meterPct(1, 100000, 1.5), 1.5, '有量但很小时至少 1.5%（涨跌分布原口径）')
  assert.equal(meterPct(1, 100, 2), 2, '短线情绪原口径：至少 2%')
})

test('双极条：中线为零，满格是半边', () => {
  assert.deepEqual(divergingSpan(9, 9), {left: 50, width: 50, sign: 1})
  assert.deepEqual(divergingSpan(-4.5, 9), {left: 25, width: 25, sign: -1}, '负值向左，长度按绝对值')
  assert.deepEqual(divergingSpan(-20, 9), {left: 0, width: 50, sign: -1}, '超过标尺不溢出')
  assert.deepEqual(divergingSpan(3, 0), {left: 50, width: 0, sign: 0}, '标尺为 0 不画条')
  assert.deepEqual(divergingSpan(0.01, 100, 2), {left: 50, width: 1, sign: 1}, 'minVisible 按全宽计，半边各占一半')
})

test('分段条：份额、统一标尺与未知段', () => {
  assert.deepEqual(segmentShares([10, 0, 8]), [10 / 18 * 100, 0, 8 / 18 * 100], '省略 total 时按已知之和')
  assert.deepEqual(segmentShares([0, 0], 0), [0, 0], '合计为 0 是真实的零：各段为 0，不当成无数据')
  assert.deepEqual(segmentShares([0, 0]), [0, 0], '省略 total 且各段都是 0')
  assert.equal(segmentShares([10, 8], null), null, 'total 未知整条不画')
  assert.equal(segmentShares([null, null]), null, '全未知整条不画')
  assert.deepEqual(segmentShares([5, null, 5]), [50, null, 50], '未知段不画，也不挤占别段')
  assert.deepEqual(segmentShares([1, 0, 50], 100000, 1.5), [1.5, 0, 1.5], '统一标尺下小段留最小可见，零段为 0')
})

test('轴上位置：越界夹到两端，区间无效为 null', () => {
  assert.equal(axisPct(5, 0, 10), 50)
  assert.equal(axisPct(-3, 0, 10), 0)
  assert.equal(axisPct(30, 0, 10), 100)
  assert.equal(axisPct(5, 10, 10), null)
})
