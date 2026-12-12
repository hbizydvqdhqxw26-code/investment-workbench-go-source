import assert from 'node:assert/strict'
import {test} from 'node:test'
import {DEMO_ACTIVE, DEMO_LAYOUTS, DEMO_PANELS, demoState} from './demoLayouts.ts'

function findOverlap(items) {
  for (let i = 0; i < items.length; i++) {
    const a = items[i]
    if (a.x < 0 || a.y < 0 || a.w <= 0 || a.h <= 0 || a.x + a.w > 12) {
      return `item ${a.i} out of 12-col bounds`
    }
    for (let j = i + 1; j < items.length; j++) {
      const b = items[j]
      if (a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y) {
        return `items ${a.i} and ${b.i} overlap`
      }
    }
  }
  return null
}

test('demoLayouts: all 6 preset tabs have valid non-overlapping geometry and complete panel references', () => {
  assert.ok(DEMO_LAYOUTS.length >= 6, 'should provide multi-tab preset layouts covering all major panels')
  assert.ok(DEMO_LAYOUTS.some(l => l.id === DEMO_ACTIVE), 'DEMO_ACTIVE must exist in DEMO_LAYOUTS')

  const referenced = new Set()
  const types = new Set()
  for (const layout of DEMO_LAYOUTS) {
    const err = findOverlap(layout.items)
    assert.equal(err, null, `layout ${layout.id} (${layout.title}) has invalid geometry: ${err}`)
    assert.ok(layout.items.length > 0, `layout ${layout.id} should not be empty`)
    for (const item of layout.items) {
      const panel = DEMO_PANELS[item.i]
      assert.ok(panel, `layout ${layout.id} references missing panel ${item.i}`)
      assert.equal(panel.id, item.i)
      assert.ok(panel.type, `panel ${item.i} must declare a concrete type`)
      assert.equal(panel.params?.date, undefined, `preset panel ${item.i} must not hardcode a stale date`)
      referenced.add(item.i)
      types.add(panel.type)
    }
  }

  for (const id of Object.keys(DEMO_PANELS)) {
    assert.ok(referenced.has(id), `orphan panel ${id} in DEMO_PANELS`)
  }
  for (const mustHave of ['markettemp', 'breadth', 'sentiment', 'board', 'constituents', 'fundflow', 'superchart', 'anomaly', 'ranking', 'ladder', 'uplimit', 'ztPool', 'lhb', 'watchlist', 'orderbook', 'dayk', 'minute', 'fund', 'futures', 'review', 'research', 'notice', 'trades', 'screener']) {
    assert.ok(types.has(mustHave), `preset layouts should cover panel type "${mustHave}"`)
  }
})

test('demoState: returns deep-cloned layouts and panels', () => {
  const a = demoState()
  const b = demoState()
  a.layouts[0].items[0].w = 99
  a.layouts[0].links['1'].symbol = null
  a.panels['d-live-bd'].params = {tab: 'mutated'}
  assert.notEqual(b.layouts[0].items[0].w, 99)
  assert.ok(b.layouts[0].links['1'].symbol)
  assert.equal(b.panels['d-live-bd'].params?.tab, 'rank')
})
