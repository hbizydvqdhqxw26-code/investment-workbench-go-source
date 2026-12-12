// Boundary regressions: backend stale caches on first load, partial source failure, source metadata, long aggregation.
import assert from 'node:assert/strict'
import {mkdirSync, writeFileSync} from 'node:fs'
import {join} from 'node:path'
import {startSession} from '../../../../../tools/workbench_page.mjs'
const val = key => process.argv[process.argv.indexOf(key) + 1]
const out = process.argv.includes('--out') ? val('--out') : 'tmp/feed-packet-recovery'
const url = process.argv.includes('--url') ? val('--url') : 'http://127.0.0.1:5184'
mkdirSync(out, {recursive: true})
const pageErrors = [], evidence = {fixture: true, scenarios: [], pageErrors}
const session = await startSession({url, vw: 1440, vh: 1000, onPageError: e => pageErrors.push(e.message)})
const {p, close} = await session.openPage({waitMs: 1500, init: () => {
  window.__packetCheck = {calls: {}, mode: 'stale', ladderDelay: 16000, amountMode: 'no-prev'}
  // Install before the TopBar's first useOverview call: no frontend cache can mask the first stale packet.
  window.go = {main: {App: new Proxy({}, {get(_t, method) {
    return async (...args) => {
      const check = window.__packetCheck
      check.calls[method] = (check.calls[method] ?? 0) + 1
      const {mockBackend} = await import('/src/core/mockBackend.ts')
      if (typeof mockBackend[method] !== 'function') return undefined
      if (method === 'GetLadderHistory') await new Promise(r => setTimeout(r, check.ladderDelay))
      const raw = await mockBackend[method](...args)
      if (method === 'GetMarketOverview' || method === 'GetMarketRank') {
        const stale = check.mode === 'stale'
        return {...raw, stale, date: stale ? '2026-11-10' : '2026-11-12',
          as_of: stale ? '2026-11-10 14:30:00' : '2026-11-12 10:00:00',
          fetched_at: stale ? '2026-11-10 14:30:04' : '2026-11-12 10:00:03',
          error: stale ? 'fixture snapshot source timeout' : check.mode === 'fresh-partial' ? 'fixture local universe fallback' : '',
          index_error: method === 'GetMarketOverview' && check.mode === 'index-only' ? 'fixture index source timeout' : ''}
      }
      if (method === 'GetBKConstituentsPacket') return {...raw, as_of: '2026-11-12T10:30:00+08:00',
        fetched_at: '2026-11-12 10:30:02', provider: '东财板块名单及实时行情', note: 'fixture source metadata',
        data: {...raw.data, rows: raw.data.rows.map((r, i) => i ? r : {...r, price: null, main_net: null, change_pct: 0})}}
      if (method === 'GetMarketTrend') {
        const missing = check.amountMode === 'no-prev', value = check.amountMode === 'zero-prev' ? 0 : 100
        return {...raw, provider: '东财、腾讯', indices: raw.indices.map((i, n) => ({...i, provider: n ? '东财' : '腾讯'})),
          amount: {...raw.amount, provider: '东财', prev_date: missing ? '' : '2026-11-11',
          prev: missing ? [] : [{time: '09:30', cum: value}], prev_total: missing ? 0 : value,
          prev_at_now: missing ? 0 : value, diff_pct: 0}}
      }
      return raw
    }
  }})}}
}})
await p.evaluate(async () => {
  const loaded = name => performance.getEntriesByType('resource').find(r => new URL(r.name).pathname === `/src/core/${name}.ts`)?.name
  window.__packetFeed = await import(loaded('feed'))
  window.__packetPanels = await import(loaded('panels'))
  window.__packetApp = await import(loaded('appState'))
  if (window.__packetFeed.feedStats !== window.workbench.feedStats) throw new Error('check must use the running application feed instance')
})
const apply = async types => {
  const r = await p.evaluate(types => window.workbench.execute('canvas.applyLayout', {cells: types.map(type => ({type, w: 6, h: 18}))}), types)
  assert.equal(r.ok, true, JSON.stringify(r))
  await p.waitForTimeout(150)
}
const states = () => p.evaluate(async () => {
  const f = window.__packetFeed
  return {overview: f.peekFeed('breadth-overview'), rank: f.peekFeed('rank:change_pct:desc')}
})
const snapshots = () => p.evaluate(async () => {
  const defs = window.__packetPanels
  return Object.fromEntries(['breadth', 'ranking'].map(type => [type, defs.getPanelDef(type).snapshot()]))
})
try {
  await apply(['breadth', 'ranking'])
  await p.waitForFunction(() => {
    const f = window.__packetFeed
    return ['breadth-overview', 'rank:change_pct:desc'].every(key => f.peekFeed(key).retry && f.peekFeed(key).data)
  })
  const first = await states(), packets = await snapshots()
  for (const state of Object.values(first)) {
    assert.equal(state.quality, 'error')
    assert.equal(state.asOf, '2026-11-10 14:30:00')
    assert.equal(state.fetchedAt, '2026-11-10 14:30:04')
  }
  assert.equal(packets.breadth.status, 'stale')
  assert.equal(packets.ranking.status, 'stale')
  await p.waitForSelector('[data-feed-retry]')
  await p.screenshot({path: join(out, 'backend-stale-first-load.png')})
  await p.waitForFunction(() => window.__packetCheck.calls.GetMarketOverview >= 2 && window.__packetCheck.calls.GetMarketRank >= 2)
  const afterRetry = await states()
  assert.equal(afterRetry.overview.fetchedAt, first.overview.fetchedAt)
  assert.equal(afterRetry.rank.fetchedAt, first.rank.fetchedAt)
  evidence.scenarios.push({firstBackendStaleRetainedAndRetried: true, packets})

  await p.evaluate(async () => { window.__packetCheck.mode = 'fresh-partial'; (window.__packetFeed).refreshAllFeeds() })
  await p.waitForFunction(() => {
    const f = window.__packetFeed
    return ['breadth-overview', 'rank:change_pct:desc'].every(key => f.peekFeed(key).quality === 'partial' && !f.peekFeed(key).refreshing)
  })
  const partial = await states(), partialPackets = await snapshots()
  assert.equal(partialPackets.breadth.status, 'partial')
  assert.equal(partialPackets.ranking.status, 'partial')
  assert.equal(partial.overview.fetchedAt, '2026-11-12 10:00:03')
  assert.equal(partial.rank.fetchedAt, '2026-11-12 10:00:03')
  evidence.scenarios.push({freshPartialNotStale: true})

  await p.evaluate(async () => { window.__packetCheck.mode = 'index-only'; (window.__packetFeed).refreshAllFeeds() })
  await p.waitForFunction(() => {
    const f = (window.__packetFeed).peekFeed('breadth-overview')
    return !f.refreshing && f.error === 'fixture index source timeout' && !!f.retry
  })
  const onlyIndex = (await states()).overview
  assert.equal(onlyIndex.quality, 'partial')
  assert.equal(onlyIndex.data.stale, false)
  const count = await p.evaluate(() => window.__packetCheck.calls.GetMarketOverview)
  await p.waitForFunction(count => window.__packetCheck.calls.GetMarketOverview > count, count, {timeout: 5000})
  evidence.scenarios.push({indexOnlyFailureRetries: true, state: onlyIndex})
  await p.screenshot({path: join(out, 'index-only-partial-retry.png')})

  await p.evaluate(() => window.workbench.execute('link.setSector', {link: '1', bk: 'BK0475', name: '半导体'}))
  await apply(['constituents'])
  await p.waitForFunction(() => !!(window.__packetFeed).peekFeed('constituents:BK0475').data)
  const cons = await p.evaluate(async () => {
    const {app} = window.__packetApp
    const panel = Object.values(app.get().panels).find(p => p.type === 'constituents')
    return (window.__packetPanels).getPanelDef('constituents').snapshot(panel)
  })
  assert.equal(cons.asOf, '2026-11-12 10:30:00')
  assert.equal(cons.fetchedAt, '2026-11-12 10:30:02')
  assert.equal(cons.provider, '东财板块名单及实时行情')
  const unknown = cons.data.rows.find(r => r.price === null)
  assert.ok(unknown)
  assert.equal(unknown.main_net, null)
  assert.equal(unknown.change_pct, 0)
  assert.doesNotMatch(JSON.stringify(cons), /全是 float64|会被转成 0/)
  evidence.scenarios.push({constituentsSourceAndUnknownValuesPreserved: true, packet: cons})

  await apply(['ladder'])
  const ladderMountCalls = await p.evaluate(() => window.__packetCheck.calls.GetLadderHistory)
  assert.ok(ladderMountCalls > 0)
  await p.waitForFunction(() => {
    const f = (window.__packetFeed).peekFeed('ladder:10')
    return f.quality === 'ok' && !f.refreshing
  }, null, {timeout: 22000})
  assert.equal(await p.evaluate(() => window.__packetCheck.calls.GetLadderHistory), ladderMountCalls)
  assert.equal(await p.evaluate(() => window.__packetFeed.feedStats().find(f => f.key === 'ladder:10').attempt), 0)
  evidence.scenarios.push({ladderSuccessAfterOld15SecondLimit: true, delayMs: 16000, mountCalls: ladderMountCalls, extraCalls: 0})

  await apply(['markettemp'])
  for (const [mode, expected] of [['no-prev', [null, null, null]], ['zero-prev', [0, 0, null]], ['valid-prev', [100, 100, 0]]]) {
    const prior = await p.evaluate(() => window.__packetFeed.feedStats().find(f => f.key === 'markettrend').loads)
    await p.evaluate(mode => { window.__packetCheck.amountMode = mode; window.__packetFeed.refreshFeed('markettrend') }, mode)
    await p.waitForFunction(prior => {
      const f = window.__packetFeed.peekFeed('markettrend')
      return window.__packetFeed.feedStats().find(f => f.key === 'markettrend').loads > prior && !f.refreshing && f.quality === 'ok'
    }, prior)
    const amount = await p.evaluate(() => window.__packetFeed.peekFeed('markettrend').data.amount)
    assert.deepEqual([amount.prevTotal, amount.prevAtNow, amount.diffPct], expected)
    const packet = await p.evaluate(() => window.__packetPanels.getPanelDef('markettemp').snapshot())
    assert.deepEqual([packet.data.amount.prev_total, packet.data.amount.prev_at_now, packet.data.amount.diff_pct], expected)
    evidence.scenarios.push({amountPreviousData: mode, values: expected})
  }
  const trendPacket = await p.evaluate(() => window.__packetPanels.getPanelDef('markettemp').snapshot())
  assert.equal(trendPacket.data.index.provider, '腾讯')
  assert.equal(trendPacket.data.amount.provider, '东财')
  assert.match(trendPacket.provider, /腾讯/)
  assert.match(trendPacket.provider, /东财/)
  await p.waitForFunction(() => /分时 \d{4}-\d{2}-\d{2} \d{2}:\d{2} · 腾讯 · 量能 \d{4}-\d{2}-\d{2} \d{2}:\d{2} · 东财/.test(document.body.textContent ?? ''))
  await p.screenshot({path: join(out, 'markettemp-source-metadata.png')})
  evidence.scenarios.push({marketTrendSourceReachesViewAndPacket: true})
  assert.deepEqual(pageErrors, [])
  console.log(`PASS ${evidence.scenarios.length} packet recovery scenarios`)
} catch (err) {
  evidence.failure = {message: String(err), states: await states(), stats: await p.evaluate(async () => (window.__packetFeed).feedStats()),
    resources: await p.evaluate(() => performance.getEntriesByType('resource').map(r => r.name).filter(n => /feed\.ts|overview\.ts|panels\.ts/.test(n)))}
  await p.screenshot({path: join(out, 'packet-recovery-failure.png')})
  throw err
} finally {
  writeFileSync(join(out, 'packet-recovery.json'), JSON.stringify(evidence, null, 2))
  await close(); await session.close()
}
