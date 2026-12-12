import test from 'node:test'
import assert from 'node:assert/strict'
import {barCategory, historicalOnlineLimit, historicalQueryOf, readHistoricalView} from './historical.ts'

const row = {date: '2026-11-04', time: '09:35', open: 10, high: 11, low: 9, close: 10, volume: 12, amount: 12001}
const packet = {
  layer: 'frozen', provider: 'tickflow', projection: 'historical_bars',
  params: {code: 'sh600519', period: '5m', start_date: row.date, end_date: row.date},
  status: 'partial', errors: {missing_intervals: 'some bars missing'},
  units: {volume: '手', amount: '元'},
  data: {
    current_state: {code: 'sh600519', period: '5m', adjustment: 'none', rows: [row, {...row, time: '09:40', close: 11}]},
    evidence: {source_revision: 'r1'},
  },
}
const project = value => readHistoricalView(JSON.stringify(value), 2, 'ref1')

test('the five-minute projection preserves actual times, units, and underlying evidence', () => {
  const view = project(packet)
  assert.deepEqual(view.chart.bars.map(barCategory), ['2026-11-04 09:35', '2026-11-04 09:40'])
  assert.equal(view.chart.bars[0].volume, 12)
  assert.equal(view.chart.bars[1].pct, 10)
  assert.deepEqual(view.packet, packet)
  assert.equal(view.resultRef, 'ref1')
})

test('daily history retains a date-only chart category and does not share five-minute categories', () => {
  const value = structuredClone(packet)
  value.params.period = value.data.current_state.period = '1d'
  value.data.current_state.rows = [{...row, time: '15:00'}]
  assert.equal(barCategory(project(value).chart.bars[0]), row.date)
})

test('empty and unavailable retain distinct statuses and unit mismatches are rejected', () => {
  const empty = structuredClone(packet)
  empty.status = 'empty'
  empty.data.current_state.rows = []
  assert.deepEqual(project(empty).chart.bars, [])
  assert.equal(project({...packet, status: 'unavailable', data: null}).chart, null)
  assert.throws(() => project({...packet, units: {volume: '股', amount: '元'}}))
  assert.throws(() => project({...packet, layer: 'live'}))
})

test('Tencent supplements retain original gaps, row provenance, and unknown amount in the unadjusted chart', () => {
  const value = structuredClone(packet)
  value.layer = 'live'
  value.provider = 'tickflow+tencent'
  value.params.period = value.data.current_state.period = '1d'
  value.params.online_fill = true
  const later = '2026-11-05'
  value.data.evidence = {missing_dates: [later], online_fill: {added_dates: [later]}}
  value.data.current_state.rows = [{...row, time: '15:00'}, {
    ...row, date: later, time: '15:00', amount: null, provider: 'tencent', fetched_at: '2026-11-15 09:15:00',
  }]
  const view = project(value)
  assert.deepEqual(view.packet, value)
  assert.equal(view.chart.adjust, 'none')
  assert.equal(view.chart.bars[0].history.provider, 'tickflow')
  assert.deepEqual(view.chart.bars[1].history, {provider: 'tencent', fetchedAt: '2026-11-15 09:15:00'})
  assert.equal(view.chart.bars[1].amount, null)
})

test('a paged receipt keeps the original range and cursor without treating earlier-page cutoff as the original', () => {
  const params = {...packet.params, start_date: '2026-11-04', end_date: '2026-11-10', time: '15:00:00',
    requested_start_date: '2026-11-01', requested_end_date: '2026-11-15',
    before: '2026-11-11', next_before: '2026-11-04', page_days: 7, online_fill: true}
  assert.deepEqual(historicalQueryOf(params), {code: 'sh600519', period: '5m', start_date: '2026-11-01',
    end_date: '2026-11-15', time: undefined, before: '2026-11-11', page_days: 7})
  assert.equal(historicalQueryOf({...params, before: '', time: '11:00:00'}).time, '11:00:00')
})

test('online fill is restricted to Shanghai and Shenzhen daily bars', () => {
  assert.equal(historicalOnlineLimit('sh600519', '1d'), '')
  assert.equal(historicalOnlineLimit('sz000001', '1d'), '')
  assert.match(historicalOnlineLimit('bj920007', '1d'), /北交所/)
  assert.match(historicalOnlineLimit('sh600519', '5m'), /5分钟/)
  assert.match(historicalOnlineLimit('00700', '1d'), /仅支持沪深日线/)
})
