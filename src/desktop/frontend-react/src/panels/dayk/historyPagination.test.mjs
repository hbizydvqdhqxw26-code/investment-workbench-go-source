import test from 'node:test'
import assert from 'node:assert/strict'
import {
  approachesKlineHistoryEdge,
  atKlineHistoryEdge,
  mayRetryKlineHistoryAutomatically,
  prependKlinePage,
  rangeOnKlineUpdate,
  refreshPagedKline,
  shouldContinueAtKlineHistoryEdge,
} from './historyPagination.ts'

const bar = (day, close = 10) => ({day, open: 10, high: 12, low: 9, close})

test('only a gesture failure with explicit transport evidence can schedule one auto retry', () => {
  const timeout = Error('request timed out')
  assert.equal(mayRetryKlineHistoryAutomatically('gesture', timeout), true)
  assert.equal(mayRetryKlineHistoryAutomatically('automatic', timeout), false)
  assert.equal(mayRetryKlineHistoryAutomatically('gesture', Error('历史续页暂未核对成功')), false)
  assert.equal(mayRetryKlineHistoryAutomatically('gesture', Error('来源没有返回更早记录')), false)
  assert.equal(mayRetryKlineHistoryAutomatically('gesture', Error('请求超时')), true)
})

test('prepends a page only when its sole overlapping candle agrees in date and all four prices', () => {
  const pivot = bar('2026-10-13')
  const current = [pivot, bar('2026-10-14')]
  const older = bar('2026-10-12')
  assert.deepEqual(prependKlinePage(current, [older, {...pivot}], '101'), [older, ...current])
  assert.deepEqual(prependKlinePage(current, [pivot], '101'), current)
  assert.equal(prependKlinePage(current, [older, {...pivot, high: 13}], '101'), null)
  assert.equal(prependKlinePage(current, [older], '101'), null)
  assert.equal(prependKlinePage(current, [older, {...older}, pivot], '101'), null)
  assert.equal(prependKlinePage(current, [older, pivot], '102'), null)
  assert.equal(prependKlinePage(current, [], '101'), null)
  const exact = {...pivot, unroundedOhlc: [10.001, 12, 9, 10]}
  const hiddenChange = {...pivot, unroundedOhlc: [10.002, 12, 9, 10]}
  assert.equal(prependKlinePage([exact], [older, hiddenChange], '101'), null)
  assert.equal(prependKlinePage([exact], [older, pivot], '101'), null)
  assert.deepEqual(prependKlinePage([exact], [older, {...exact}], '101'), [older, exact])
})

test('uses current bars after a recent-window refresh and forgets history if the overlap is repriced', () => {
  const first = bar('2026-10-12')
  const pivot = bar('2026-10-13')
  const last = bar('2026-10-14')
  const loaded = [first, pivot, last]
  const updated = {...last, close: 11}
  const newest = bar('2026-10-15')
  assert.deepEqual(refreshPagedKline(loaded, [pivot, updated, newest]), [first, pivot, updated, newest])
  assert.equal(refreshPagedKline(loaded, [{...pivot, open: 9}, updated]), null)
})

test('same-series overlap tolerates float representation noise and still detects hidden repricing', () => {
  const older = bar('2026-10-12')
  const pivot = {...bar('2026-10-13'), open: 10.20, unroundedOhlc: [10.20, 12, 9, 10]}
  const current = [pivot, bar('2026-10-14')]
  const samePrice = {...pivot, unroundedOhlc: [10.200000000000001, 12, 9, 10]}
  const changedPrice = {...pivot, unroundedOhlc: [10.200001, 12, 9, 10]}
  assert.deepEqual(prependKlinePage(current, [older, samePrice], '101'), [older, ...current])
  assert.equal(prependKlinePage(current, [older, changedPrice], '101'), null)
  assert.deepEqual(refreshPagedKline([older, ...current], [samePrice, current[1]]), [older, samePrice, current[1]])
  assert.equal(refreshPagedKline([older, ...current], [changedPrice, current[1]]), null)
})

test('maintains viewport anchor on prepend and only asks after movement toward the left edge', () => {
  const old = {from: 0.25, to: 81.25, category: '2026-10-14', index: 0}
  assert.deepEqual(rangeOnKlineUpdate(old, [bar('2026-10-12'), bar('2026-10-13'), bar('2026-10-14')]), {
    from: 2.25, to: 83.25,
  })
  assert.deepEqual(rangeOnKlineUpdate(old, [bar('2026-10-15')]), {from: 0, to: 81})
  assert.equal(rangeOnKlineUpdate(old, [bar('2026-10-12')]), null)
  assert.equal(approachesKlineHistoryEdge(10, null), false)
  assert.equal(approachesKlineHistoryEdge(10, 9), false)
  assert.equal(approachesKlineHistoryEdge(13, 16), false)
  assert.equal(approachesKlineHistoryEdge(12, 16), true)
  assert.equal(atKlineHistoryEdge(12), true)
  assert.equal(atKlineHistoryEdge(0), true)
  assert.equal(atKlineHistoryEdge(12.5), false)
  assert.equal(atKlineHistoryEdge(Number.NaN), false)
  assert.equal(shouldContinueAtKlineHistoryEdge(8, true), true)
  assert.equal(shouldContinueAtKlineHistoryEdge(8, false), false)
  assert.equal(shouldContinueAtKlineHistoryEdge(18, true), false)
  assert.equal(shouldContinueAtKlineHistoryEdge(null, true), false)
})
