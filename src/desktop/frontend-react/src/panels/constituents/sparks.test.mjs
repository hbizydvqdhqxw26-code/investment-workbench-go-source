import assert from 'node:assert/strict'
import test from 'node:test'
import {overlaySeries, sparkHalf, sparkSeries} from './sparks.ts'

// 运行：node --experimental-strip-types --test src/panels/constituents/sparks.test.mjs

test('分时小图：用行情里的昨收换算涨幅；没有昨收整条未知；整组共用纵轴档位', () => {
  const members = [{code: 'sz000858', preClose: 120, changePct: 10}, {code: 'sh600809', preClose: null, changePct: null}]
  const s = sparkSeries({items: [
    {code: 'SZ000858', date: '', pre_close: 120, points: [{time: '09:30', price: 120}, {time: '09:31', price: 126}, {time: '09:32', price: null}]},
    {code: 'sh600809', date: '', pre_close: null, points: [{time: '09:30', price: 10}]},
  ], fetched_at: ''}, members)
  assert.deepEqual(s.get('sz000858').map(p => (p.y == null ? null : +p.y.toFixed(6))), [0, 5, null])
  assert.ok(s.get('sh600809').every(p => p.y == null))
  assert.equal(sparkHalf(s.values(), members), 10)
  assert.equal(sparkHalf([], []), 2)
  assert.equal(sparkHalf([[{x: 0, y: 10.02}]], []), 10)
})

test('同图叠加按同日实际时钟落槽，缺分钟和异日不能错位接线', () => {
  const day = '2026-11-06'
  const sparks = {fetched_at: '', items: [
    {code: 'SZ000001', date: day, pre_close: 10, points: [
      {time: '09:30', price: 10},
      {time: '09:32', price: 11},
      {time: '2026-11-05 09:33:00', price: 99},
      {time: '13:01', price: 10.5},
    ]},
    {code: 'sz000002', date: '2026-11-05', pre_close: 10, points: [{time: '09:31', price: 11}]},
    {code: 'sz000003', date: '', pre_close: 10, points: [{time: '09:31', price: 11}]},
  ]}
  const plots = overlaySeries(sparks, day)
  assert.deepEqual([...plots.keys()], ['sz000001'])
  const points = plots.get('sz000001')
  assert.deepEqual(points.slice(0, 4).map(p => p.y == null ? null : Math.round(p.y)), [0, null, 10, null])
  assert.equal(Math.round(points[121].y), 5)
  assert.equal(overlaySeries(sparks, null).size, 0)
})
