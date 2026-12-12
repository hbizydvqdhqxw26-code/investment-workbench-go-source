import assert from 'node:assert/strict'
import test from 'node:test'
import {promotionByBoard, topShare, yesterdayDeclineCounts} from './model.ts'

// 运行：node --experimental-strip-types --test src/panels/sentiment/model.test.mjs

test('晋级率挂到下一板：昨日 1 板晋级的比例显示在今天 2 板那一行', () => {
  const m = promotionByBoard([{prevBoard: 1, rate: 30}, {prevBoard: 2, rate: null}])
  assert.equal(m.get(2), 30)
  assert.equal(m.get(3), null)
  assert.equal(m.has(1), false)
})

test('主线集中度：前 3 个行业占涨停总数；总数未知或为 0 不给', () => {
  assert.equal(topShare([{count: 14}, {count: 11}, {count: 9}, {count: 4}], 62).toFixed(1), '54.8')
  assert.equal(topShare([{count: 1}], 0), null)
  assert.equal(topShare(null, 10), null)
})

const row = (code, changePct) => ({code, changePct})
test('昨板跌幅统计不把缺失跌停池或涨幅当作零', () => {
  assert.deepEqual(yesterdayDeclineCounts([row('sh600001', -6)], [], false, true), {drop5: 1, limitOrDrop98: null})
  assert.deepEqual(yesterdayDeclineCounts([row('sh600001', null)], [], false, false), {drop5: null, limitOrDrop98: null})
  assert.equal(yesterdayDeclineCounts([], [], true, false), null)
})
test('昨板跌幅统计保留已核实零、阈值和两集合重叠', () => {
  assert.deepEqual(yesterdayDeclineCounts([row('sh600001', 2)], [], false, false), {drop5: 0, limitOrDrop98: 0})
  assert.deepEqual(yesterdayDeclineCounts([row('sh600001', -6), row('sz000001', -10)], [row('600001', null)], false, false), {drop5: 2, limitOrDrop98: 2})
})
