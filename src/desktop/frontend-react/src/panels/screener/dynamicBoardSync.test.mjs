import assert from 'node:assert/strict'
import {registerHooks} from 'node:module'
import {existsSync} from 'node:fs'
import {extname} from 'node:path'
import test from 'node:test'

// Use the real store, QueryClient, backend adapter and generated Wails bindings without a Vite cache.
// Only extensionless local imports need Node resolution help; no production module is replaced.
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.startsWith('.') && !extname(specifier)) {
      for (const extension of ['.ts', '.js']) {
        const url = new URL(specifier + extension, context.parentURL)
        if (existsSync(url)) return nextResolve(url.href, context)
      }
    }
    return nextResolve(specifier, context)
  },
})

const {dynamicBoardsStore, liveScreenerFeedKey, liveScreenerFeedLoader, screenerWorkspace, subscribeDynamicBoardUpdates, mergeDynamicBoardSummaries} = await import('./store.ts')
const {subscribeDatasetSync} = await import('../../core/datasetSync.ts')
const {retainFeed} = await import('../../core/feed.ts')
const {queryClient} = await import('../../core/queryClient.ts')
const flush = () => new Promise(resolve => setImmediate(resolve))
const specs = [{id: 'live', name: '盘中', mode: 'live'}, {id: 'close', name: '收盘', mode: 'close'}]
const summary = (id, matchedCount) => ({id, name: id, matchedCount, evaluableCount: 20, unknownCount: 0, dataStatus: 'ok', targetDate: '2026-11-23', quoteDate: '2026-11-23', asOf: '2026-11-23 10:00:00'})
let handler
const backendSummary = n => ({avgChangePct: 1.5 + n, upCount: 10 + n, downCount: 3, limitUpCount: n, totalAmount: 1e9 * n})
const backendAsOf = n => `2026-11-23 10:0${n}:00`
let listCalls = 0
let summaryCalls = 0
let screenerCalls = 0
const host = {
  go: {main: {App: {
    ListDynamicBoards: async () => { listCalls++; return specs },
    EvaluateDynamicBoardSummaries: async () => { summaryCalls++; return [summary('live', 9), summary('close', 4)] },
    RunStockScreener: async spec => {
      screenerCalls++
      return {spec, rows: [], summary: backendSummary(screenerCalls), asOf: backendAsOf(screenerCalls), targetDate: '2026-11-23', dataStatus: 'ok'}
    },
  }}},
  runtime: {EventsOn(name, cb) {
    assert.equal(name, 'dynamicBoard:update')
    handler = cb
    return () => { handler = undefined }
  }},
}

function start(t, readySpecs = specs) {
  globalThis.window = host
  listCalls = summaryCalls = screenerCalls = 0
  dynamicBoardsStore.set(s => ({...s, specs: readySpecs, summaries: [summary('live', 1), summary('close', 4)], loading: false, summaryLoading: false, updateSeq: 7}))
  screenerWorkspace.set(s => ({...s, activeBoardId: null, draft: null}))
  const stop = subscribeDynamicBoardUpdates()
  t.after(() => { stop(); queryClient.clear(); delete globalThis.window })
  return stop
}

test('merge replaces by id, retains unticked close boards and keeps spec order without mutation', () => {
  const current = [summary('close', 4), summary('live', 1)]
  const incoming = [summary('live', 8)]
  const before = structuredClone(current)
  const merged = mergeDynamicBoardSummaries(current, incoming, specs)
  assert.deepEqual(merged, [incoming[0], current[0]])
  assert.equal(merged[1], current[0], 'unticked close summary must be retained')
  assert.deepEqual(current, before)
  assert.deepEqual(incoming, [summary('live', 8)])
})

test('merge adds a newly seen summary and drops summaries for deleted specs', () => {
  assert.deepEqual(mergeDynamicBoardSummaries([summary('deleted', 1), summary('close', 4)], [summary('live', 8)], specs), [summary('live', 8), summary('close', 4)])
})

test('push invalidates cached results, merges summaries and wakes consumers with no list/evaluate RPC', async t => {
  const stop = start(t)
  queryClient.setQueryData(['screener', 'result', 'old'], {rows: ['stale']})
  queryClient.setQueryData(['unrelated'], 42)
  handler({boards: [{boardId: 'live'}], summaries: [summary('live', 8)]})
  assert.equal(queryClient.getQueryData(['screener', 'result', 'old']), undefined)
  await flush()
  assert.deepEqual(dynamicBoardsStore.get().summaries, [summary('live', 8), summary('close', 4)])
  assert.equal(dynamicBoardsStore.get().updateSeq, 8)
  assert.equal(listCalls, 0)
  assert.equal(summaryCalls, 0)
  assert.equal(queryClient.getQueryData(['unrelated']), 42)
  stop()
  assert.equal(handler, undefined)
})

for (const [name, event, readySpecs] of [
  ['missing summaries', {boardId: 'live'}, specs],
  ['empty summaries', {summaries: []}, specs],
  ['unknown board id', {summaries: [summary('new', 8)]}, specs],
  ['specs not ready', {summaries: [summary('live', 8)]}, []],
]) {
  test(`${name} falls back to real refreshDynamicBoards and still wakes consumers`, async t => {
    start(t, readySpecs)
    queryClient.setQueryData(['screener', 'result', 'old'], {rows: ['stale']})
    handler(event)
    assert.equal(queryClient.getQueryData(['screener', 'result', 'old']), undefined)
    await flush()
    assert.equal(listCalls, 1)
    assert.equal(summaryCalls, 1)
    assert.equal(dynamicBoardsStore.get().updateSeq, 8)
    assert.deepEqual(dynamicBoardsStore.get().summaries, [summary('live', 9), summary('close', 4)])
  })
}

function datasetBridge(t) {
  let listener
  const stop = subscribeDatasetSync(cb => {
    listener = cb
    return () => { listener = undefined }
  })
  t.after(stop)
  let version = 0
  return () => listener?.({dataset: 'quotes.market', version: ++version, date: '2026-11-23', layer: 'live', status: 'ok'})
}

test('unsaved live draft reruns without saved dynamic boards', async t => {
  start(t, [])
  dynamicBoardsStore.set(s => ({...s, specs: [], summaries: []}))
  const draft = {id: '', name: '临时实时草案', mode: 'live', scope: {kind: 'all'}, rules: []}
  const shown = {spec: draft, rows: [], summary: backendSummary(0), asOf: backendAsOf(0), targetDate: '2026-11-23', dataStatus: 'ok'}
  screenerWorkspace.set(s => ({...s, activeBoardId: null, draft, result: shown, running: false}))
  const sendQuotesCommit = datasetBridge(t)
  const key = liveScreenerFeedKey(draft)
  assert.ok(key?.startsWith('screener:live:'))
  const release = retainFeed(key, liveScreenerFeedLoader(key), () => 0)
  t.after(release)
  await new Promise(r => setTimeout(r, 50))
  assert.equal(screenerCalls, 0, 'registering the feed must not rerun the result that was just computed')

  // No saved boards means no dynamicBoard:update; a quotes.market commit alone drives the backend rerun.
  sendQuotesCommit()
  await new Promise(r => setTimeout(r, 300))
  assert.equal(screenerCalls, 1, 'a quotes.market commit must rerun the open live draft once')

  // Close-only drafts never register a live feed.
  assert.equal(liveScreenerFeedKey({...draft, mode: 'close'}), null)

  // After the screener unmounts (feed released) commits no longer rerun anything.
  release()
  sendQuotesCommit()
  await new Promise(r => setTimeout(r, 300))
  assert.equal(screenerCalls, 1, 'released feed must not rerun')
})

test('screener summary and as-of come from the backend result', async t => {
  start(t, [])
  const draft = {id: '', name: '临时实时草案', mode: 'live', scope: {kind: 'all'}, rules: []}
  screenerWorkspace.set(s => ({...s, activeBoardId: null, draft, result: {spec: draft, rows: [], summary: backendSummary(0), asOf: backendAsOf(0)}, running: false}))
  const sendQuotesCommit = datasetBridge(t)
  const key = liveScreenerFeedKey(draft)
  t.after(retainFeed(key, liveScreenerFeedLoader(key), () => 0))
  await new Promise(r => setTimeout(r, 50))
  sendQuotesCommit()
  await new Promise(r => setTimeout(r, 300))
  const shown = screenerWorkspace.get().result
  assert.deepEqual(shown.summary, backendSummary(1), 'summary is the backend packet value, not recomputed')
  assert.equal(shown.asOf, backendAsOf(1), 'as-of is the backend snapshot time')
})
