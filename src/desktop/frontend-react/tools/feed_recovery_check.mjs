// Real registered Views + shared PanelFrame/feed; isolated browser fixture, never the user's Wails window.
// node tools/feed_recovery_check.mjs --url http://127.0.0.1:5184 --out <evidence directory>
import assert from 'node:assert/strict'
import {mkdirSync, writeFileSync} from 'node:fs'
import {join} from 'node:path'
import {startSession} from '../../../../../tools/workbench_page.mjs'

const arg = name => process.argv[process.argv.indexOf(name) + 1]
const url = process.argv.includes('--url') ? arg('--url') : 'http://127.0.0.1:5184'
const out = process.argv.includes('--out') ? arg('--out') : 'tmp/feed-recovery'
mkdirSync(out, {recursive: true})
const errors = []
const session = await startSession({url, vw: 1440, vh: 1000, onPageError: e => errors.push(e.message)})
const {p, close} = await session.openPage({waitMs: 500})
const results = {url, fixture: true, coverage: [], scenarios: [], errors}
// Vite's running module can include an HMR query. Bare imports can create an unrelated empty store.
const bindRunningModules = () => p.evaluate(async () => {
  const loaded = name => performance.getEntriesByType('resource').find(r => new URL(r.name).pathname === `/src/core/${name}.ts`)?.name
  window.__feedModules = Object.fromEntries(await Promise.all(['feed', 'panels', 'mockBackend'].map(async name => {
    const url = loaded(name)
    if (!url) throw new Error(`Application did not load ${name}`)
    return [name, await import(url)]
  })))
  if (window.__feedModules.feed.feedStats !== window.workbench.feedStats) throw new Error('check must use the running application feed instance')
})
const mount = async (type, params = {}) => {
  const r = await p.evaluate(async ({type, params}) => {
    const wb = window.workbench
    await wb.execute('link.setSector', {link: '1', bk: 'BK0475', name: '半导体'})
    await wb.execute('link.setSymbol', {link: '1', code: 'sh600519', name: '贵州茅台'})
    return wb.execute('canvas.applyLayout', {cells: [{type, w: 12, h: 20, params}]})
  }, {type, params})
  assert.equal(r.ok, true, JSON.stringify(r))
  await p.waitForTimeout(450)
}
try {
  await bindRunningModules()
  await p.evaluate(async () => {
    const {mockBackend} = window.__feedModules.mockBackend
    window.__feedCheck = {calls: {}, overrides: {}, originals: {...mockBackend}}
    for (const [name, run] of Object.entries(mockBackend)) {
      if (typeof run !== 'function') continue
      mockBackend[name] = (...args) => {
        const check = window.__feedCheck
        check.calls[name] = (check.calls[name] ?? 0) + 1
        return check.overrides[name] ? check.overrides[name](...args) : run(...args)
      }
    }
  })
  const defs = await p.evaluate(async () => (window.__feedModules.panels).listPanelDefs().map(d => ({type: d.type, title: d.title})))
  for (const def of defs) {
    await mount(null)
    const before = await p.evaluate(async () => (window.__feedModules.feed).feedStats())
    await mount(def.type)
    const row = await p.evaluate(async ({def, before}) => {
      const feed = window.__feedModules.feed
      const active = feed.feedStats().filter(f => f.users > (before.find(b => b.key === f.key)?.users ?? 0)).map(f => f.key)
      const button = document.querySelector('[data-feed-refresh]')
      const keys = button?.getAttribute('data-feed-refresh')?.split(' ') ?? []
      const rect = button?.getBoundingClientRect()
      return {...def, active, keys, visible: !!rect?.width && getComputedStyle(button).opacity === '1', enabled: !!button && !button.disabled}
    }, {def, before})
    assert.ok(row.active.length, `${def.type}: no live feed subscribed`)
    assert.deepEqual([...row.keys].sort(), [...row.active].sort(), `${def.type}: refresh scope must match actual subscriptions`)
    assert.ok(row.visible && row.enabled, `${def.type}: refresh must be visible without hovering`)
    // Clicking the real button restarts each of this panel's idle feeds, leaving other feeds alone.
    await p.waitForFunction(keys => (window.__feedModules.feed).feedStats().filter(f => keys.includes(f.key)).every(f => !f.inflight), row.keys)
    const prior = await p.evaluate(async () => (window.__feedModules.feed).feedStats().filter(f => f.users))
    await p.locator('[data-feed-refresh]').click()
    await p.waitForFunction(({keys, prior}) => {
      const stats = (window.__feedModules.feed).feedStats()
      return keys.every(key => stats.find(f => f.key === key).loads > prior.find(f => f.key === key).loads)
    }, {keys: row.keys, prior})
    const after = await p.evaluate(async () => (window.__feedModules.feed).feedStats())
    for (const f of prior.filter(f => !row.keys.includes(f.key))) {
      assert.equal(after.find(a => a.key === f.key).loads, f.loads, `${def.type}: unrelated feed ${f.key} must not refresh`)
    }
    row.refreshLoads = row.keys.map(key => ({key, before: prior.find(f => f.key === key).loads, after: after.find(f => f.key === key).loads}))
    results.coverage.push(row)
    console.log(`PASS ${def.type}: ${row.keys.join(', ')}`)
  }

  await p.evaluate(() => window.workbench.execute('canvas.applyLayout', {cells: [{type: 'board', w: 6, h: 18}, {type: 'ranking', w: 6, h: 18}]}))
  await p.waitForTimeout(500)
  const panelKeys = await p.locator('[data-feed-refresh]').evaluateAll(buttons => buttons.map(b => b.dataset.feedRefresh.split(' ')))
  assert.equal(panelKeys.length, 2)
  await p.waitForFunction(() => (window.__feedModules.feed).feedStats().filter(f => f.users).every(f => !f.inflight))
  const prior = await p.evaluate(async () => (window.__feedModules.feed).feedStats())
  await p.locator('[data-feed-refresh]').first().click()
  await p.waitForFunction(({keys, prior}) => keys.every(key => window.__feedModules.feed.feedStats().find(f => f.key === key).loads > prior.find(f => f.key === key).loads), {keys: panelKeys[0], prior})
  const after = await p.evaluate(async () => (window.__feedModules.feed).feedStats())
  for (const key of panelKeys[0]) assert.equal(after.find(f => f.key === key).loads, prior.find(f => f.key === key).loads + 1)
  for (const key of panelKeys[1]) assert.equal(after.find(f => f.key === key).loads, prior.find(f => f.key === key).loads)
  results.scenarios.push({twoPanelsScopedRefresh: panelKeys})

  // Explicit packet failures that used to resolve successfully and skip retry.
  for (const [type, method, packet] of [
    ['markettemp', 'GetMarketTrend', {indices: [], amount: null, error: 'fixture network timeout'}],
    ['ranking', 'GetMarketRank', {rows: [], quoted: 0, error: 'fixture network timeout'}],
    ['constituents', 'GetBKConstituentsPacket', {status: 'unavailable', data: null, errors: {source: 'fixture network timeout'}}],
    ['ladder', 'GetLadderHistory', {days: [], errors: {trade_dates: 'fixture network timeout'}}],
    ['ztPool', 'GetPoolSnapshot', {errors: {ZT: 'timeout', ZB: 'timeout', DT: 'timeout', YZT: 'timeout'}}],
  ]) {
    // Fresh page proves the no-cache state, not only failure after a successful sample.
    await p.reload()
    await p.waitForFunction(() => !!window.workbench)
    await bindRunningModules()
    await p.evaluate(async ({method, packet}) => {
      const {mockBackend} = window.__feedModules.mockBackend
      const original = mockBackend[method]
      window.__feedCheck = {calls: {[method]: 0}, overrides: {[method]: async () => packet}, originals: {[method]: original}}
      mockBackend[method] = (...args) => {
        window.__feedCheck.calls[method]++
        return window.__feedCheck.overrides[method]?.(...args) ?? original(...args)
      }
    }, {method, packet})
    await mount(type)
    await p.locator('[data-feed-refresh]').click()
    await p.waitForFunction(() => !!document.querySelector('[data-feed-retry]'))
    const emptyFailure = await p.evaluate(async () => {
      const keys = document.querySelector('[data-feed-refresh]').dataset.feedRefresh.split(' ')
      const feed = window.__feedModules.feed
      const failed = keys.map(key => feed.peekFeed(key)).filter(f => f.quality === 'error')
      return failed.length > 0 && failed.every(f => f.data === null)
    })
    assert.equal(emptyFailure, true, `${type}: first failed response must be unavailable, not fake empty data`)
    const count = await p.evaluate(method => window.__feedCheck.calls[method], method)
    await p.waitForFunction(({method, count}) => window.__feedCheck.calls[method] > count, {method, count}, {timeout: 5000})
    assert.ok(await p.locator('[data-feed-refresh]').isEnabled())
    await p.screenshot({path: join(out, `error-${type}.png`)})
    await p.evaluate(method => { delete window.__feedCheck.overrides[method] }, method)
    await p.locator('[data-feed-refresh]').click()
    await p.waitForFunction(() => {
      const keys = document.querySelector('[data-feed-refresh]').dataset.feedRefresh.split(' ')
      const feed = window.__feedModules.feed
      return keys.map(key => feed.peekFeed(key)).every(f => !f.refreshing && !f.retry && f.quality !== 'error')
    })
    results.scenarios.push({type, method, firstLoadUnavailable: true, packetErrorRetried: true, recoveredByButton: true})
    if (type === 'markettemp') {
      await p.waitForSelector('[role="img"][aria-label$="当日分时"]')
      await p.waitForTimeout(150)
      await p.screenshot({path: join(out, 'recovered-markettemp.png')})
      const before = await p.evaluate(async () => (window.__feedModules.feed).peekFeed('markettrend'))
      await p.evaluate(({method, packet}) => { window.__feedCheck.overrides[method] = async () => packet }, {method, packet})
      await p.locator('[data-feed-refresh]').click()
      await p.waitForFunction(() => !!document.querySelector('[data-feed-retry]'))
      const after = await p.evaluate(async () => (window.__feedModules.feed).peekFeed('markettrend'))
      assert.equal(after.quality, 'error')
      for (const field of ['data', 'asOf', 'fetchedAt']) assert.deepEqual(after[field], before[field])
      results.scenarios.push({type, totalSourceFailurePreservesPriorDataAndTimes: true})
      await p.screenshot({path: join(out, 'stale-markettemp.png')})
    }
  }

  // Full source failure keeps the same values and timestamps, and renders the recovery control.
  await mount('board')
  const old = await p.evaluate(async () => {
    const key = document.querySelector('[data-feed-refresh]').dataset.feedRefresh
    const state = (window.__feedModules.feed).peekFeed(key)
    return {key, data: state.data, asOf: state.asOf, fetchedAt: state.fetchedAt}
  })
  await p.evaluate(async () => { (window.__feedModules.mockBackend).mockBackend.GetBoardRank = async () => { throw new Error('fixture source offline') } })
  await p.locator('[data-feed-refresh]').click()
  await p.waitForFunction(() => !!document.querySelector('[data-feed-retry]'))
  const stale = await p.evaluate(async key => (window.__feedModules.feed).peekFeed(key), old.key)
  assert.deepEqual(stale.data, old.data)
  assert.equal(stale.asOf, old.asOf)
  assert.equal(stale.fetchedAt, old.fetchedAt)
  results.scenarios.push({type: 'board', preservedDataAndTimes: true})
  await p.screenshot({path: join(out, 'stale-board.png')})
  assert.deepEqual(errors, [], 'no unhandled browser errors')
} finally {
  writeFileSync(join(out, 'coverage.json'), JSON.stringify(results, null, 2))
  await close(); await session.close()
}
console.log(`PASS ${results.coverage.length} registered panels; ${results.scenarios.length} recovery scenarios`)
