import assert from 'node:assert/strict'
import test from 'node:test'
import {matchesDatasetFeed, subscribeDatasetSync} from './datasetSync.ts'
import {peekFeed, retainFeed, subscribeFeed} from './feed.ts'

const flush = () => new Promise(resolve => setImmediate(resolve))
const commit = (dataset, subject, params, version = 1) =>
  ({dataset, subject, params, version, date: '2026-11-24', layer: 'live', status: 'ok'})

function bridge(t) {
  let listener
  const stop = subscribeDatasetSync(cb => {
    listener = cb
    return () => { listener = undefined }
  })
  t.after(stop)
  return {send: event => listener?.(event), stop}
}

async function startLastRetry(t) {
  for (const wait of [2000, 4000, 8000]) {
    t.mock.timers.tick(30)
    await flush()
    t.mock.timers.tick(wait)
    await flush()
  }
}

for (const duringLastRetry of [false, true]) {
  test(`a dataset commit recovers ${duringLastRetry ? 'the last in-flight retry' : 'an exhausted cold feed'}`, async t => {
    t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
    const key = duringLastRetry ? 'constituents:BK0475' : 'board:industry:main:desc'
    const event = duringLastRetry ? commit('board.constituents', 'BK0475') : commit('board.rank', 'industry', 'main:desc')
    const {send} = bridge(t)
    let calls = 0
    let ready = false
    let exhaustedSeen = false
    t.after(subscribeFeed(key, () => { exhaustedSeen ||= !!peekFeed(key).retry?.exhausted }))
    t.after(retainFeed(key, () => {
      calls++
      return ready ? Promise.resolve({data: ['committed row']}) : new Promise(() => {})
    }, () => 30000, 30))
    await startLastRetry(t)
    assert.equal(calls, 4)
    if (duringLastRetry) {
      ready = true
      send(event)
      send(event)
      send({...event, version: 2})
      t.mock.timers.tick(1)
      await flush()
      assert.equal(calls, 4, 'automatic wake must not replace the in-flight wait')
      t.mock.timers.tick(29)
    } else {
      t.mock.timers.tick(30)
      await flush()
      assert.equal(peekFeed(key).retry?.exhausted, true)
      t.mock.timers.tick(60000)
      assert.equal(calls, 4, 'the cold feed stopped its timer')
      ready = true
      send(event)
      t.mock.timers.tick(1)
    }
    await flush()
    assert.equal(exhaustedSeen, true)
    assert.equal(calls, 5)
    assert.equal(peekFeed(key).retry, null)
    assert.deepEqual(peekFeed(key).data, ['committed row'])
    send(event)
    t.mock.timers.tick(1)
    await flush()
    assert.equal(calls, 5, 'duplicate or out-of-order version reloaded the feed')
  })
}

test('dataset commits match the actual keys and subjects of their consumers', () => {
  const keys = [
    'board:industry:change:desc', 'board:industry:main:asc', 'board:concept:main:asc',
    'board-anchors:today', 'constituents:BK0475', 'constituents:BK04750', 'boardctx:BK0475', 'boardctx:BK0001',
    'pool:snapshot', 'ladder:10', 'prev-metrics', 'sentiment-metrics', 'breadth-metrics', 'breadth-overview', 'breadth-history:10',
    'rank:changePct:desc', 'markettrend', 'markettemp-metrics', 'minute:sh600000', 'minute:sh600001',
    'sparks:600000,600001', 'cons-sparks:600001', 'fundflow:stock:r0_net',
  ]
  const matching = event => keys.filter(key => matchesDatasetFeed(event, key))
  assert.deepEqual(matching(commit('board.rank', 'industry', 'main:asc')), ['board:industry:main:asc'])
  assert.deepEqual(matching(commit('board.funds', 'concept')), ['board:concept:main:asc'])
  assert.deepEqual(matching(commit('board.constituents', 'BK0475')), ['constituents:BK0475', 'boardctx:BK0475'])
  assert.deepEqual(matching(commit('board.constituents')), [])
  assert.deepEqual(matching(commit('pools.snapshot')), ['boardctx:BK0475', 'boardctx:BK0001', 'pool:snapshot', 'ladder:10', 'prev-metrics', 'sentiment-metrics'])
  assert.deepEqual(matching(commit('breadth.daily')), ['prev-metrics', 'breadth-metrics', 'breadth-history:10'])
  assert.deepEqual(matching(commit('quotes.market')), ['prev-metrics', 'breadth-metrics', 'breadth-overview', 'rank:changePct:desc'])
  assert.deepEqual(matching(commit('minute.day', 'sh600000')), ['minute:sh600000', 'sparks:600000,600001'])
  assert.deepEqual(matching(commit('minute.day', 'sh000001')), ['prev-metrics', 'breadth-overview', 'markettrend', 'markettemp-metrics'])
  assert.deepEqual(matching(commit('other.dataset', 'BK0475')), [])
})

test('commits may arrive out of order for different keys and cleanup cancels queued wakes', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  const {send, stop} = bridge(t)
  const reads = new Map()
  for (const code of ['BK0475', 'BK0001', 'BK0002']) {
    const release = retainFeed(`constituents:${code}`, async () => {
      reads.set(code, (reads.get(code) ?? 0) + 1)
      return {data: code}
    }, () => 30000)
    if (code === 'BK0002') release()
    else t.after(release)
  }
  await flush()
  send(commit('board.constituents', 'BK0475', undefined, 9))
  send(commit('board.constituents', 'BK0001', undefined, 8))
  send(commit('board.constituents', 'BK0002', undefined, 7))
  t.mock.timers.tick(1)
  await flush()
  assert.deepEqual([...reads.values()], [2, 2, 1])
  send(commit('board.constituents', 'BK0475', undefined, 10))
  stop()
  t.mock.timers.tick(1)
  await flush()
  assert.deepEqual([...reads.values()], [2, 2, 1])
})

test('quotes.market commit wakes live screener and dynamic board feeds', () => {
  const keys = ['screener:live:abc', 'dynboard:board-1', 'screener:result:abc', 'dynboard', 'pool:snapshot', 'rank:changePct:desc']
  const matching = event => keys.filter(key => matchesDatasetFeed(event, key))
  assert.deepEqual(matching(commit('quotes.market')), ['screener:live:abc', 'dynboard:board-1', 'rank:changePct:desc'])
  assert.deepEqual(matching(commit('quotes.market', 'sh600000')), [])
  assert.deepEqual(matching(commit('pools.snapshot')), ['pool:snapshot'])
})
