import assert from 'node:assert/strict'
import {test} from 'node:test'
import {feedStats, peekFeed, refreshFeed, retainFeed} from './feed.ts'
const flush = () => new Promise(resolve => setImmediate(resolve))

test('feed consumers share the TanStack cache and restore the remaining subscription on release', async t => {
  const {queryClient} = await import('./queryClient.ts')
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  const key = 'test:tanstack-subscriptions'
  const queryKey = ['feed', key]
  const reads = []
  let hangSlow = false
  const slow = () => {
    reads.push('slow')
    return hangSlow ? new Promise(() => {}) : Promise.resolve({data: 'slow'})
  }
  const fast = () => {
    reads.push('fast')
    return new Promise(() => {})
  }
  t.after(retainFeed(key, slow, () => 100, 20))
  const releaseFast = retainFeed(key, fast, () => 50, 60)
  t.after(releaseFast)
  await flush()
  assert.deepEqual(reads, ['slow'])
  assert.equal(queryClient.getQueryData(queryKey), peekFeed(key))
  t.mock.timers.tick(50); await flush()
  assert.deepEqual(reads, ['slow', 'fast'])
  t.mock.timers.tick(59); await flush()
  assert.equal(peekFeed(key).refreshing, true)
  t.mock.timers.tick(1); await flush()
  assert.match(peekFeed(key).error, /0\.06 秒/)

  releaseFast()
  refreshFeed(key)
  await flush()
  assert.deepEqual(reads, ['slow', 'fast', 'slow'])
  assert.equal(queryClient.getQueryData(queryKey), peekFeed(key))
  t.mock.timers.tick(99); await flush()
  assert.equal(reads.length, 3)
  t.mock.timers.tick(1); await flush()
  assert.deepEqual(reads, ['slow', 'fast', 'slow', 'slow'])
  hangSlow = true
  t.mock.timers.tick(100); await flush()
  t.mock.timers.tick(20); await flush()
  assert.match(peekFeed(key).error, /0\.02 秒/)
})

test('after a successful manual refresh, the next poll can still be replaced by a click', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  const key = 'test:manual-after-poll'
  let calls = 0
  t.after(retainFeed(key, async () => ++calls === 3 ? new Promise(() => {}) : {data: calls}, () => 50))
  await flush()
  refreshFeed(key)
  await flush()
  t.mock.timers.tick(50)
  await flush()
  assert.equal(calls, 3)
  refreshFeed(key)
  await flush()
  assert.equal(peekFeed(key).data, 4)
})

test('remount recovers after four hung bridge calls and ignores their late replies', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  const key='test:remount-hung', pending=[]
  let stop=retainFeed(key,()=>new Promise(resolve=>pending.push(resolve)),()=>30000,30)
  for(const wait of [2000,4000,8000]) {t.mock.timers.tick(30); await flush(); t.mock.timers.tick(wait); await flush()}
  t.mock.timers.tick(30); await flush()
  assert.equal(pending.length,4)
  stop()
  stop=retainFeed(key,async()=>({data:['fresh']}),()=>30000,30)
  t.after(stop)
  await flush()
  assert.deepEqual(peekFeed(key).data,['fresh'])
  const fresh=peekFeed(key)
  for(const resolve of pending) resolve({data:['old']})
  await flush()
  assert.equal(peekFeed(key),fresh)
  assert.equal(feedStats().find(f=>f.key===key).pendingLoads,0)
  refreshFeed(key); await flush()
  assert.deepEqual(peekFeed(key).data,['fresh'])
})

test('partial results continue normal polling after recovery retries are exhausted', async t => {
  t.mock.timers.enable({apis:['setTimeout', 'setInterval']})
  const key='test:partial-ongoing'; let calls=0
  const stop=retainFeed(key,async()=>({data:++calls,partial:'one source unavailable',retryError:'one source unavailable'}),()=>30000)
  t.after(stop)
  await flush()
  for(const wait of [2000,4000,8000]) {t.mock.timers.tick(wait); await flush()}
  assert.equal(calls,4)
  assert.equal(peekFeed(key).retry.exhausted,true)
  t.mock.timers.tick(29999); await flush(); assert.equal(calls,4)
  t.mock.timers.tick(1); await flush(); assert.equal(calls,5)
  assert.equal(peekFeed(key).data,5)
  assert.equal(peekFeed(key).quality,'partial')
})

test('a displayed market feed resumes normal polling after a prolonged connection failure', async t => {
  t.mock.timers.enable({apis: ['setTimeout', 'setInterval']})
  const key = 'test:live-market-recovery'
  const interval = 15000
  let calls = 0
  let price = 100
  let available = true
  const stop = retainFeed(key, async () => {
    calls++
    if (!available) throw new Error('connection reset')
    return {data: price, asOf: `2026-11-24 13:0${price - 100}:00`}
  }, () => interval)
  t.after(stop)
  await flush()

  available = false
  t.mock.timers.tick(interval)
  await flush()
  for (const delay of [2000, 4000, 8000]) {
    t.mock.timers.tick(delay)
    await flush()
  }
  assert.equal(calls, 5)
  assert.equal(peekFeed(key).retry.exhausted, true)
  assert.equal(peekFeed(key).data, 100)
  assert.equal(peekFeed(key).asOf, '2026-11-24 13:00:00')

  t.mock.timers.tick(interval)
  await flush()
  assert.equal(calls, 6, 'a failed routine poll still leaves the subscription running')
  assert.equal(peekFeed(key).retry.exhausted, true)

  available = true
  for (const next of [101, 102]) {
    price = next
    t.mock.timers.tick(interval)
    await flush()
    assert.equal(peekFeed(key).data, next)
    assert.equal(peekFeed(key).asOf, `2026-11-24 13:0${next - 100}:00`)
    assert.equal(peekFeed(key).retry, null)
  }
  assert.equal(calls, 8, 'normal polling recovers without a click')
})
