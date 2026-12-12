import assert from 'node:assert/strict'
import test from 'node:test'
import {flowFlag, flowKindOf, flowLists, moneyText} from './model.ts'

// 运行：node --experimental-strip-types --test src/panels/flowbars/model.test.mjs

const row = (name, mainNet, changePct, extra = {}) =>
  ({code: 'BK' + name, name, mainNet, changePct, mainPct: 1.5, leader: null, leaderPct: null, ...extra})

test('两头各取前 n 行，主力净额未知的行不进列表', () => {
  const desc = [row('甲', 30e8, 2), row('乙', null, 1), row('丙', 10e8, -1), row('丁', 5e8, 0.5), row('戊', -1e8, -2)]
  const asc = [row('己', -20e8, 1.2), row('庚', -4e8, -0.3), row('辛', 2e8, 0.1)]
  const l = flowLists(desc, asc, 2)
  assert.deepEqual(l.inflow.map(r => r.name), ['甲', '丙'])
  assert.deepEqual(l.outflow.map(r => r.name), ['己', '庚'])
  assert.equal(l.maxAbs, 30e8, '两头共用一把标尺：可见行的最大绝对值')
})

test('背离标记：涨而资金出、跌而资金进；未知不标', () => {
  assert.equal(flowFlag(2.1, -5e8), '涨而资金出')
  assert.equal(flowFlag(-1.2, 3e8), '跌而资金进')
  assert.equal(flowFlag(1, 1e8), null)
  assert.equal(flowFlag(null, -1e8), null)
  const l = flowLists([row('丙', 10e8, -1)], [row('己', -20e8, 1.2)])
  assert.equal(l.inflow[0].flag, '跌而资金进')
  assert.equal(l.outflow[0].flag, '涨而资金出')
})

test('依据一句话：涨幅与净占比带符号，未知写「—」，有领涨股才写', () => {
  const [r] = flowLists([row('甲', 3e8, 2.1, {mainPct: 4.2, leader: '某某', leaderPct: 9.98})], null).inflow
  assert.equal(r.basis, '涨幅 +2.10% · 主力净占比 +4.20% · 领涨 某某 +9.98%')
  const [u] = flowLists([row('乙', 3e8, null, {mainPct: null})], null).inflow
  assert.equal(u.basis, '涨幅 — · 主力净占比 —')
})

test('一侧没取到：另一侧照常，标尺只按已有的行', () => {
  const l = flowLists([row('甲', 3e8, 1)], null)
  assert.deepEqual([l.inflow.length, l.outflow.length, l.maxAbs], [1, 0, 3e8])
  assert.deepEqual(flowLists(null, null), {inflow: [], outflow: [], maxAbs: 0})
})

test('参数与金额文案', () => {
  assert.equal(flowKindOf('concept'), 'concept')
  assert.equal(flowKindOf('乱写'), 'industry')
  assert.equal(moneyText(5.23e8), '+5.23亿')
  assert.equal(moneyText(-12.35e8), '-12.35亿')
})
