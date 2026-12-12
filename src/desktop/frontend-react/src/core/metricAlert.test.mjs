import assert from 'node:assert/strict'
import test from 'node:test'
import {metricAlert} from './metricAlert.ts'

const row = (id, value, pct) => ({id, value, position: pct == null ? null : {pct, samples: 100}})

test('门槛描边只看分位，样本不足或今日值未知不判', () => {
  assert.equal(metricAlert(row('zt_count', 80, 93)).level, 'hot')
  assert.equal(metricAlert(row('zt_count', 80, 89)), null)
  assert.equal(metricAlert(row('up_count', 900, 5)).level, 'cold')
  assert.equal(metricAlert(row('dt_count', 30, null)), null)
  assert.equal(metricAlert(row('dt_count', null, 99)), null)
  assert.equal(metricAlert(row('seal_rate', 50, 99)), null)
})

const amount = {
  today: [{t: '09:31', cum: 100}, {t: '09:32', cum: 220}, {t: '09:33', cum: 300}],
  prev: [{t: '09:31', cum: 200}, {t: '09:32', cum: 200}, {t: '09:33', cum: 0}],
  todayTotal: 300, prevTotal: 1000, prevAtNow: 250, todayDate: '2026-11-13', prevDate: '2026-11-12',
}
