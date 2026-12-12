import assert from 'node:assert/strict'
import test from 'node:test'
import {marksApply, marksFrom} from './marks.ts'

// 运行：node --experimental-strip-types --test src/panels/minute/marks.test.mjs

test('只有个股画异动标记：指数、板块不画', () => {
  assert.equal(marksApply('sh688256'), true)
  assert.equal(marksApply('sz300750'), true)
  assert.equal(marksApply('sh000001'), false)
  assert.equal(marksApply('sz399006'), false)
  assert.equal(marksApply('bj899050'), false)
  assert.equal(marksApply('BK0477'), false)
  assert.equal(marksApply(null), false)
})

test('当天的异动按时刻落到槽位：别的日子不收，同一分钟同类型去重，按时间排', () => {
  const slots = ['09:30', '09:58', '10:41', '13:22']
  const slotOf = t => { const i = slots.indexOf(t); return i < 0 ? undefined : i }
  const rows = [
    {changeTime: '13:22:05', changeDate: '2026-11-13', changeType: 16, typeName: '打开涨停板'},
    {changeTime: '10:41:00', changeDate: '2026-11-13', changeType: 4, typeName: '封涨停板'},
    {changeTime: '10:41:30', changeDate: '2026-11-13', changeType: 4, typeName: '封涨停板'},
    {changeTime: '09:58:12', changeDate: '2026-11-13', changeType: 8194, typeName: '大笔卖出'},
    {changeTime: '09:58:12', changeDate: '2026-11-12', changeType: 64, typeName: '有大买盘'},
    {changeTime: '15:30:00', changeDate: '2026-11-13', changeType: 64, typeName: '有大买盘'},
  ]
  const m = marksFrom(rows, '2026-11-13', slotOf)
  assert.deepEqual(m.map(x => `${x.time} ${x.label} ${x.bull}`), ['09:58 大笔卖出 false', '10:41 封涨停板 true', '13:22 打开涨停板 true'])
  assert.deepEqual(marksFrom(rows, null, slotOf), [])
})
