import assert from 'node:assert/strict'
import {prevMetricsResult} from './prevMetricsModel.ts'

const result = prevMetricsResult({
  as_of: '2026-11-16 10:00:00', trade_date: '2026-11-16', prev_date: '2026-11-13', phase: 'continuous',
  metrics: [{id: 'up_count', compare_mode: 'prev_close', value: 100, prev_value: 90, prev_status: 'ok'}],
  errors: {overview: 'HTTP 502'},
})
assert.equal(result.partial, 'HTTP 502')
assert.equal(result.data.metrics[0].value, 100)
assert.equal(result.asOf, '2026-11-16 10:00:00')
console.log('PASS prevMetrics: 有指标且有错误时保留数据并标 partial')
