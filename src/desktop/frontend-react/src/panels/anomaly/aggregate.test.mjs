import assert from 'node:assert/strict'
import test from 'node:test'
import {aggregateAnomalies, secondsOf} from './aggregate.ts'

const an = (key, time, code, industry, bull = true, rate = 1) => ({key, time, code, name: '名' + code, typeName: '大笔买入', bull, changeRate: rate, industry})

test('异常流：同行业 5 分钟内 3 只以上合成板块卡，凑不够留单条；财联社异动单独成条；按时间倒序', () => {
  const items = aggregateAnomalies([
    an('1', '10:05:00', 'A', '半导体', true, 3),
    an('2', '10:03:00', 'B', '半导体', true, 5),
    an('3', '10:02:30', 'A', '半导体', false, -1),
    an('4', '10:01:00', 'C', '半导体', true, 2),
    an('5', '09:58:00', 'D', '半导体'), // 距 10:05 超过 5 分钟
    an('6', '10:04:00', 'E', '银行'),
    an('7', 'bad', 'F', '银行'),
  ], [{id: 'x', time: '2026-11-13 10:04:30', name: '半导体', dir: 'up'}])
  assert.deepEqual(items.map(i => i.kind + ':' + i.time), ['board:10:05', 'anchor:10:04', 'stock:10:04', 'stock:09:58'])
  const card = items[0]
  assert.equal(card.count, 3)
  assert.equal(card.from, '10:01')
  assert.deepEqual([card.bull, card.bear], [3, 1])
  assert.deepEqual(card.leaders.map(r => r.code), ['B', 'A', 'C'], '领头按涨跌幅绝对值，同一只只列一次')
  assert.equal(secondsOf('2026-11-13 10:04:30'), 36270)
  assert.equal(secondsOf('x'), null)
})
