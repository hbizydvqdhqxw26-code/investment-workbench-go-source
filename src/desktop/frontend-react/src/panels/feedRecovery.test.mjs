import assert from 'node:assert/strict'
import {test} from 'node:test'
import {feedStats, packetStatus, peekFeed, refreshFeed, retainFeed} from '../core/feed.ts'
import {prevMetricsResult} from '../core/prevMetricsModel.ts'
import {sparksResult} from './constituents/sparks.ts'
import {marketTrendResult} from './markettemp/trendResult.ts'

const flush = () => new Promise(resolve => setImmediate(resolve))
const later = () => { let resolve; const promise = new Promise(r => { resolve = r }); return {promise, resolve} }
const interval = () => 600_000
const begin = (t, key, load, timeout = 15000) => {
  const stop = retainFeed(key, load, interval, timeout)
  t.after(stop)
  return stop
}

test('a cold market temperature packet with a failed turnover leg retries before its closing poll', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  const key = 'test:markettemp-retry'
  const base = {as_of: '2026-11-20 15:00:00', trade_date: '2026-11-20', prev_date: '2026-11-19', phase: 'closed'}
  let calls = 0
  begin(t, key, async () => prevMetricsResult({
    ...base,
    metrics: [{id: 'amount_total', value: ++calls === 1 ? null : 246}, {id: 'sh_index_pct', value: 0}],
    retry_error: calls === 1 ? '深市 unexpected EOF' : undefined,
  }))
  await flush()
  assert.equal(peekFeed(key).data.metrics[1].value, 0)
  assert.equal(peekFeed(key).retry.nextInMs, 2000)
  t.mock.timers.tick(2000)
  await flush()
  assert.equal(calls, 2)
  assert.equal(peekFeed(key).data.metrics[0].value, 246)
  assert.equal(peekFeed(key).quality, 'ok')
  assert.equal(peekFeed(key).retry, null)
})

test('timeout retries at 2/4/8 seconds, stops at three, and manual refresh starts a new round', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  let calls = 0
  const requests = []
  begin(t, 'test:timeout', () => { calls++; const request = later(); requests.push(request); return request.promise }, 30)
  for (const [attempt, wait] of [[1, 2000], [2, 4000], [3, 8000]]) {
    t.mock.timers.tick(30); await flush()
    const f = peekFeed('test:timeout')
    assert.equal(f.quality, 'error')
    assert.deepEqual(f.retry, {attempt, max: 3, nextInMs: wait, exhausted: false})
    t.mock.timers.tick(wait - 1); await flush()
    assert.equal(calls, attempt)
    t.mock.timers.tick(1); await flush()
    assert.equal(calls, attempt + 1)
    assert.equal(peekFeed('test:timeout').retry.nextInMs, null)
  }
  t.mock.timers.tick(30); await flush()
  assert.equal(peekFeed('test:timeout').retry.exhausted, true)
  t.mock.timers.tick(interval() + 10000); await flush()
  assert.equal(calls, 4)
  // 旧桥调用仍悬挂，手动刷新也能重新发一轮。
  assert.equal(feedStats().find(f => f.key === 'test:timeout').pendingLoads, 0)
  refreshFeed('test:timeout')
  assert.equal(calls, 5)
  t.mock.timers.tick(30); await flush()
  assert.equal(peekFeed('test:timeout').retry.attempt, 1)
})

test('manual refresh replaces a hung request immediately; late results cannot overwrite the new packet', async t => {
  const old = later()
  let calls = 0
  begin(t, 'test:race', () => ++calls === 1 ? old.promise : Promise.resolve({data: ['fresh'], asOf: '2026-11-12 10:00:00'}))
  assert.equal(peekFeed('test:race').refreshing, true)
  refreshFeed('test:race')
  assert.equal(calls, 2)
  await flush()
  const fresh = peekFeed('test:race')
  old.resolve({data: ['old'], asOf: '2026-11-11 10:00:00'})
  await flush()
  assert.equal(peekFeed('test:race'), fresh)
  assert.deepEqual(fresh.data, ['fresh'])
  assert.equal(fresh.refreshing, false)
})

test('partial source failures retain usable data and retry, while permanent partial notes do not', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  let calls = 0
  begin(t, 'test:partial', async () => {
    calls++
    return calls <= 2 ? {data: ['available'], partial: '网络超时', retryError: '网络超时', asOf: '2026-11-12'}
      : {data: ['complete'], asOf: '2026-11-12'}
  })
  begin(t, 'test:history-gap', async () => ({data: [], partial: '该日没有历史记录'}))
  begin(t, 'test:real-empty', async () => ({data: []}))
  await flush()
  assert.deepEqual(peekFeed('test:partial').data, ['available'])
  assert.equal(peekFeed('test:partial').quality, 'partial')
  assert.equal(peekFeed('test:partial').retry.attempt, 1)
  assert.equal(peekFeed('test:history-gap').retry, null)
  assert.equal(peekFeed('test:real-empty').quality, 'ok')
  assert.equal(peekFeed('test:real-empty').retry, null)
  t.mock.timers.tick(2000); await flush()
  assert.equal(peekFeed('test:partial').retry.attempt, 2)
  t.mock.timers.tick(4000); await flush()
  assert.equal(calls, 3)
  assert.equal(peekFeed('test:partial').quality, 'ok')
  assert.equal(peekFeed('test:partial').retry, null)
})

test('failed refresh preserves the prior value, market time, and retrieval time', async t => {
  let fail = false
  begin(t, 'test:stale', async () => {
    if (fail) throw new Error('connection reset')
    return {data: [7], asOf: '2026-11-11 15:00:00'}
  })
  await flush()
  const prior = peekFeed('test:stale')
  fail = true
  refreshFeed('test:stale'); await flush()
  const f = peekFeed('test:stale')
  assert.equal(f.data, prior.data)
  assert.equal(f.asOf, prior.asOf)
  assert.equal(f.fetchedAt, prior.fetchedAt)
  assert.equal(f.quality, 'error')
  assert.equal(f.retry.attempt, 1)
})

test('shared consumers keep one request; final unsubscribe stops retries and ignores old responses', async t => {
  const pending = later()
  let calls = 0
  const load = () => { calls++; return pending.promise }
  const stop1 = retainFeed('test:shared', load, interval)
  const stop2 = retainFeed('test:shared', load, interval)
  assert.equal(calls, 1)
  stop1()
  assert.equal(feedStats().find(f => f.key === 'test:shared').users, 1)
  stop2()
  const removed = peekFeed('test:shared')
  pending.resolve({data: [1]}); await flush()
  assert.equal(peekFeed('test:shared'), removed)
  assert.equal(feedStats().find(f => f.key === 'test:shared').inflight, false)
  const stop3 = begin(t, 'test:shared', async () => ({data: [2]}))
  await flush()
  assert.deepEqual(peekFeed('test:shared').data, [2])
  void stop3
})

test('repeated clicks coalesce and expired waits release their slots', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  let calls = 0
  begin(t, 'test:bounded', () => { calls++; return new Promise(() => {}) }, 30)
  for (let i = 0; i < 20; i++) refreshFeed('test:bounded')
  assert.equal(calls, 2, 'first manual click replaces initial load; next clicks share it')
  for (let i = 0; i < 12; i++) {
    t.mock.timers.tick(30); await flush()
    refreshFeed('test:bounded'); await flush()
  }
  assert.equal(calls, 14, 'each explicit refresh can recover after a timed-out wait')
  assert.equal(feedStats().find(f => f.key === 'test:bounded').pendingLoads, 1)
  assert.equal(peekFeed('test:bounded').refreshing, true)
})

test('refresh invalidation during a manual request queues one trailing load for the latest changes', async t => {
  const pending = later()
  let calls = 0
  begin(t, 'test:invalidation', async () => {
    calls++
    if (calls === 2) return pending.promise
    return {data: [calls === 1 ? 'initial' : 'latest mutation']}
  })
  await flush()
  refreshFeed('test:invalidation')
  for (let i = 0; i < 20; i++) refreshFeed('test:invalidation')
  assert.equal(calls, 2)
  pending.resolve({data: ['before latest mutation']}); await flush()
  assert.equal(calls, 3, 'many invalidations coalesce into one trailing load')
  assert.deepEqual(peekFeed('test:invalidation').data, ['latest mutation'])
})

test('first backend stale packet retains source values and time across retries; a new partial packet remains partial', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  let stale = true, calls = 0
  begin(t, 'test:upstream-stale', async () => {
    calls++
    return stale ? {data: ['cached'], stale: true, asOf: '2026-11-10 15:00:00', fetchedAt: '2026-11-10 15:00:02', retryError: '源超时'}
      : {data: ['fresh'], stale: false, asOf: '2026-11-12 10:00:00', fetchedAt: '2026-11-12 10:00:01', partial: '名单回退', retryError: '名单回退'}
  })
  await flush()
  const first = peekFeed('test:upstream-stale')
  assert.deepEqual(first.data, ['cached'])
  assert.equal(packetStatus(first.quality, !!first.data), 'stale')
  assert.equal(first.retry.attempt, 1)
  t.mock.timers.tick(2000); await flush()
  assert.equal(calls, 2)
  assert.equal(peekFeed('test:upstream-stale').fetchedAt, first.fetchedAt)
  assert.equal(peekFeed('test:upstream-stale').retry.attempt, 2)
  stale = false
  refreshFeed('test:upstream-stale'); await flush()
  const next = peekFeed('test:upstream-stale')
  assert.deepEqual(next.data, ['fresh'])
  assert.equal(packetStatus(next.quality, !!next.data), 'partial')
  assert.equal(next.fetchedAt, '2026-11-12 10:00:01')
  assert.equal(next.retry.attempt, 1)
})

test('stale MinuteSparks keeps old curve, original date/time, and triggers 2s retry to recover', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  const key = 'test:sparks-stale'
  let calls = 0
  begin(t, key, async () => {
    calls++
    if (calls === 1) {
      return sparksResult({
        items: [{
          code: 'sz300001', date: '2026-11-19', pre_close: 10, stale: true, fetched_at: '2026-11-19 15:00:05',
          points: [{time: '09:30', price: 10.1}, {time: '10:30', price: 10.2}],
        }],
        fetched_at: '2026-11-19 15:00:05',
        trade_date: '2026-11-20',
        stale: true,
        retry_error: 'sz300001 分时来源暂不可用',
      })
    }
    return sparksResult({
      items: [{
        code: 'sz300001', date: '2026-11-20', pre_close: 10.2,
        points: [{time: '09:30', price: 10.3}, {time: '10:32', price: 10.4}],
      }],
      fetched_at: '2026-11-20 10:32:01',
      trade_date: '2026-11-20',
    })
  })
  await flush()
  const first = peekFeed(key)
  assert.equal(first.data.items.length, 1)
  assert.equal(first.asOf, '2026-11-19 10:30:00')
  assert.equal(first.fetchedAt, '2026-11-19 15:00:05')
  assert.equal(packetStatus(first.quality, !!first.data), 'stale')
  assert.equal(first.retry.nextInMs, 2000)
  t.mock.timers.tick(2000); await flush()
  const recovered = peekFeed(key)
  assert.equal(calls, 2)
  assert.equal(recovered.quality, 'ok')
  assert.equal(recovered.asOf, '2026-11-20 10:32:00')
  assert.equal(recovered.fetchedAt, '2026-11-20 10:32:01')
  assert.equal(recovered.retry, null)
})

test('stale MarketTrend keeps old curves, original date/time, and triggers retry', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  const key = 'test:trend-stale'
  let calls = 0
  begin(t, key, async () => {
    calls++
    const prev = peekFeed(key).data
    if (calls === 1) {
      return marketTrendResult({
        fetched_at: '2026-11-20 10:30:00',
        provider: '腾讯',
        as_of: '2026-11-20 10:30:00',
        stale: true,
        error: '上证指数 分时来源暂不可用',
        retry_error: '上证指数 分时来源暂不可用',
        indices: [{
          code: 'sh000001', name: '上证指数', date: '2026-11-20', preclose: 3500, price: 3510, change_pct: 0.28, provider: '腾讯',
          points: [{time: '09:30', price: 3505}, {time: '10:30', price: 3510}],
        }],
        amount: {
          today: [{time: '09:30', cum: 1e10}, {time: '10:30', cum: 5e11}],
          prev: [], today_total: 5e11, today_sh: 2e11, today_sz: 3e11,
          prev_total: 0, prev_at_now: 0, diff_pct: 0, today_date: '2026-11-20', prev_date: '', last_time: '10:30',
        },
      }, prev)
    }
    return marketTrendResult({
      fetched_at: '2026-11-20 10:32:00',
      provider: '腾讯',
      as_of: '2026-11-20 10:32:00',
      indices: [{
        code: 'sh000001', name: '上证指数', date: '2026-11-20', preclose: 3500, price: 3520, change_pct: 0.57, provider: '腾讯',
        points: [{time: '09:30', price: 3505}, {time: '10:32', price: 3520}],
      }],
      amount: {
        today: [{time: '09:30', cum: 1e10}, {time: '10:32', cum: 5.2e11}],
        prev: [], today_total: 5.2e11, today_sh: 2.1e11, today_sz: 3.1e11,
        prev_total: 0, prev_at_now: 0, diff_pct: 0, today_date: '2026-11-20', prev_date: '', last_time: '10:32',
      },
    }, prev)
  })
  await flush()
  const first = peekFeed(key)
  assert.equal(first.data.indices.length, 1)
  assert.equal(first.asOf, '2026-11-20 10:30')
  assert.equal(first.fetchedAt, '2026-11-20 10:30:00')
  assert.equal(packetStatus(first.quality, !!first.data), 'stale')
  assert.equal(first.retry.nextInMs, 2000)
  t.mock.timers.tick(2000); await flush()
  const recovered = peekFeed(key)
  assert.equal(calls, 2)
  assert.equal(recovered.quality, 'ok')
  assert.equal(recovered.asOf, '2026-11-20 10:32')
  assert.equal(recovered.fetchedAt, '2026-11-20 10:32:00')
  assert.equal(recovered.retry, null)
})
