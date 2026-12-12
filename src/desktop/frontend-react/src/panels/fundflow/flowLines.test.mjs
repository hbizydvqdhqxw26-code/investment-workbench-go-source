import assert from 'node:assert/strict'
import test from 'node:test'
import {divergences, emphasisCls, flowModel, streakText, turnOf} from './flowLines.ts'

test('钱去哪了：15 分钟一列、拐头与回流、只给前 3 上色', () => {
  const m = flowModel({
    kind: 'industry', date: '2026-11-13', as_of: '2026-11-13 10:16:00', total: 9,
    times: ['09:35', '09:40', '09:45', '09:50', '09:55', '10:00', '10:05', '10:10', '10:15', '10:20'],
    inflow: [{code: 'BK1', name: '半导体', last: 50, values: [10, 10, 30, 30, 30, 60, 60, 60, 50, 50]}],
    outflow: [{code: 'BK2', name: '银行', last: -5, values: [null, -10, -20, -20, -30, -40, -40, -30, -10, -5]}],
    fetched_at: '',
  })
  assert.deepEqual(m.heatCols, ['09:45', '10:00', '10:15', '10:20'])
  assert.deepEqual(m.boards[0].deltas, [30, 30, -10, 0])
  assert.equal(turnOf('in', [30, 30, -10]), 'down')
  assert.equal(turnOf('in', [30, null, -10]), null)
  assert.equal(turnOf('out', [-10, -20, 5]), 'up')
  assert.equal(m.boards[0].points[0].x, 5)
  assert.equal(m.boards[1].points[0].y, null)
  assert.equal(emphasisCls(m.boards[0]), 'text-up')
  assert.equal(emphasisCls({...m.boards[1], rank: 2}), 'text-down opacity-60')
  assert.equal(emphasisCls({...m.boards[1], rank: 3}), undefined)
})

const an = (key, time, code, industry, bull = true, rate = 1) => ({key, time, code, name: '名' + code, typeName: '大笔买入', bull, changeRate: rate, industry})

test('价资背离与连续天数', () => {
  const boards = [
    {code: 'A', name: '算力', side: 'out', rank: 0, last: -2.4e8},
    {code: 'B', name: '白酒', side: 'in', rank: 0, last: 1.1e8},
    {code: 'C', name: '电池', side: 'in', rank: 1, last: 5e8},
    {code: 'D', name: '银行', side: 'out', rank: 1, last: -1e8},
  ]
  const d = divergences(boards, new Map([['A', 3.1], ['B', -1.8], ['C', 2], ['D', null]]))
  assert.deepEqual(d.map(x => x.code + x.flag), ['A涨而资金出', 'B跌而资金进'])
  assert.equal(streakText(3), '连 3 日流入')
  assert.equal(streakText(-2), '连 2 日流出')
  assert.equal(streakText(1), null)
  assert.equal(streakText(null), null)
})
