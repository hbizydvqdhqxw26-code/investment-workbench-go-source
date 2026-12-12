import assert from 'node:assert/strict'
import {test} from 'node:test'
import {
  attachPaneRepaintSentinel, clampToPricePane, createLwcCoordAdapter, isOnPricePane,
  measurePaneRect, pointerYToPrice, pricePaneHeight,
} from './lwcCoordAdapter.ts'

function element(left, top, width, height, canvas = null) {
  return {
    getBoundingClientRect: () => ({left, top, width, height}),
    querySelector(selector) {
      assert.equal(selector, 'canvas')
      return canvas
    },
  }
}

function chartFixture({paneEl = null, height = 80, width = 150, leftScaleWidth = 0, detachError} = {}) {
  const primitives = new Set()
  const rangeListeners = new Set()
  const pane = {
    getHeight: () => height,
    getHTMLElement: () => paneEl,
    priceScale(id) {
      assert.equal(id, 'left')
      return {width: () => leftScaleWidth}
    },
    attachPrimitive: primitive => primitives.add(primitive),
    detachPrimitive(primitive) {
      assert.ok(primitives.delete(primitive))
      if (detachError) throw detachError
    },
  }
  const timeScale = {
    width: () => width,
    logicalToCoordinate: index => index * 10,
    coordinateToLogical: x => x / 10,
    subscribeVisibleLogicalRangeChange: cb => rangeListeners.add(cb),
    unsubscribeVisibleLogicalRangeChange: cb => assert.ok(rangeListeners.delete(cb)),
  }
  const chart = {panes: () => [pane], timeScale: () => timeScale}
  const mainSeries = {priceToCoordinate: price => 80 - price * 2, coordinateToPrice: y => (80 - y) / 2}
  const hostEl = element(100, 200, 300, 240)
  return {chart, pane, timeScale, mainSeries, hostEl, primitives, rangeListeners}
}

function setGlobal(t, key, value) {
  const previous = Object.getOwnPropertyDescriptor(globalThis, key)
  Object.defineProperty(globalThis, key, {value, configurable: true, writable: true})
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, key, previous)
    else delete globalThis[key]
  })
}

test('pane height comes from the selected official pane and rejects invalid or unavailable sizes', () => {
  const {chart, pane} = chartFixture({paneEl: element(0, 0, 40, 200)})
  assert.equal(pricePaneHeight(chart), 80)
  assert.equal(pricePaneHeight({panes: () => [{getHeight: () => 60}, pane]}, 1), 80)
  assert.equal(pricePaneHeight(chart, 3), 0)
  assert.equal(pricePaneHeight(null), 0)
  assert.equal(pricePaneHeight(undefined), 0)
  assert.equal(pricePaneHeight({panes: () => { throw new Error('removed') }}), 0)
  for (const height of [0, -1, NaN, Infinity, '10']) {
    assert.equal(pricePaneHeight(chartFixture({height}).chart), 0)
  }
})

test('pointer conversion rejects coordinates and pane sizes outside the price pane', () => {
  assert.equal(clampToPricePane(-3, 80), 0)
  assert.equal(clampToPricePane(81, 80), 80)
  assert.equal(clampToPricePane(13, 80), 13)
  assert.equal(isOnPricePane(0, 80), true)
  assert.equal(isOnPricePane(80, 80), true)

  const converted = []
  const convert = y => {
    converted.push(y)
    return y === 13 ? null : 80 - y
  }
  for (const [y, height] of [[0, 0], [0, -1], [1, NaN], [1, Infinity], [-0.1, 80], [80.1, 80], [NaN, 80]]) {
    assert.equal(pointerYToPrice(y, height, convert), null)
  }
  assert.equal(pointerYToPrice(0, 80, convert), 80)
  assert.equal(pointerYToPrice(80, 80, convert), 0)
  assert.equal(pointerYToPrice(13, 80, convert), null)
  assert.deepEqual(converted, [0, 80, 13])
})

test('pane rectangle uses the host-relative canvas origin and official dimensions', () => {
  const paneEl = element(104, 245, 210, 95, element(108, 246, 140, 70))
  const {chart, pane, hostEl} = chartFixture({paneEl})
  assert.deepEqual(measurePaneRect(chart, hostEl), {left: 8, top: 46, width: 150, height: 80})
  assert.deepEqual(measurePaneRect({...chart, panes: () => [null, pane]}, hostEl, 1), {left: 8, top: 46, width: 150, height: 80})
  assert.equal(measurePaneRect(chart, hostEl, 1), null)
  assert.equal(measurePaneRect(null, hostEl), null)
  assert.equal(measurePaneRect(chart, null), null)
  for (const height of [0, -2, NaN, Infinity]) {
    assert.equal(measurePaneRect(chartFixture({height}).chart, hostEl), null)
  }
})

test('pane rectangle handles a visible left axis and container width fallbacks', () => {
  const axisCanvas = element(104, 245, 32, 80)
  const withAxis = chartFixture({paneEl: element(104, 245, 210, 95, axisCanvas), leftScaleWidth: 32})
  assert.deepEqual(measurePaneRect(withAxis.chart, withAxis.hostEl), {left: 36, top: 45, width: 150, height: 80})

  const withoutCanvas = chartFixture({paneEl: element(104, 245, 210, 95), width: 0})
  assert.deepEqual(measurePaneRect(withoutCanvas.chart, withoutCanvas.hostEl), {left: 4, top: 45, width: 210, height: 80})

  const withoutElement = chartFixture({width: NaN})
  const {chart, hostEl, pane} = withoutElement
  assert.deepEqual(measurePaneRect(chart, hostEl), {left: 0, top: 0, width: 300, height: 80})
  assert.equal(measurePaneRect(chart, element(0, 0, 0, 0)), null)
  assert.equal(measurePaneRect({...chart, panes: () => [pane, pane]}, hostEl, 1), null)
})

test('sentinel coalesces animation frames, cancels frame zero, and tolerates chart removal', t => {
  let frameId = 0
  const frames = new Map()
  const cancelled = []
  setGlobal(t, 'requestAnimationFrame', cb => {
    frames.set(frameId, cb)
    return frameId++
  })
  setGlobal(t, 'cancelAnimationFrame', id => {
    cancelled.push(id)
    frames.delete(id)
  })
  const {chart, primitives} = chartFixture({detachError: new Error('chart removed')})
  let repaints = 0
  const detach = attachPaneRepaintSentinel(chart, 0, () => { repaints++ })
  const [sentinel] = primitives
  sentinel.updateAllViews()
  sentinel.updateAllViews()
  assert.equal(frames.size, 1)
  assert.equal(repaints, 0)
  detach()
  detach()
  assert.deepEqual(cancelled, [0])
  assert.equal(primitives.size, 0)
  assert.equal(frames.size, 0)

  const detachNext = attachPaneRepaintSentinel(chart, 0, () => { repaints++ })
  const [next] = primitives
  next.updateAllViews()
  next.updateAllViews()
  const flush = frames.get(1)
  frames.delete(1)
  flush()
  assert.equal(repaints, 1)
  next.updateAllViews()
  assert.deepEqual([...frames.keys()], [2])
  detachNext()
  sentinel.updateAllViews()
  assert.equal(frames.size, 0)
})

test('sentinel falls back to a microtask and skips queued work after detaching', async t => {
  setGlobal(t, 'requestAnimationFrame', undefined)
  const {chart, primitives} = chartFixture()
  let repaints = 0
  const onRepaint = () => { repaints++ }
  attachPaneRepaintSentinel(null, 0, onRepaint)()
  attachPaneRepaintSentinel(chart, 2, onRepaint)()
  const detach = attachPaneRepaintSentinel(chart, 0, onRepaint)
  const [sentinel] = primitives
  sentinel.updateAllViews()
  sentinel.updateAllViews()
  assert.equal(repaints, 0)
  await Promise.resolve()
  assert.equal(repaints, 1)
  sentinel.updateAllViews()
  detach()
  await Promise.resolve()
  assert.equal(repaints, 1)
  assert.equal(primitives.size, 0)
})

test('adapter delegates coordinates, batches all events, and cleans up every subscription', async t => {
  setGlobal(t, 'requestAnimationFrame', undefined)
  const canvas = element(108, 246, 140, 70)
  const observed = []
  let onResize
  let disconnects = 0
  setGlobal(t, 'ResizeObserver', class {
    constructor(cb) { onResize = cb }
    observe(target) { observed.push(target) }
    disconnect() { disconnects++ }
  })
  const {chart, pane, timeScale, hostEl, mainSeries, primitives, rangeListeners} = chartFixture({
    paneEl: element(104, 245, 210, 95, canvas),
  })
  const secondChart = {...chart, panes: () => [null, pane]}
  const {api, dispose} = createLwcCoordAdapter({chart: secondChart, mainSeries, hostEl, paneIndex: 1})
  assert.deepEqual(observed, [canvas])
  assert.deepEqual(api.paneRect(), {left: 8, top: 46, width: 150, height: 80})
  assert.equal(api.indexToX(3), 30)
  assert.equal(api.xToIndex(36), 4)
  assert.equal(api.priceToY(13), 54)
  assert.equal(api.yToPrice(54), 13)
  assert.equal(api.yToPrice(80), 0)
  assert.equal(api.indexToX(NaN), null)
  assert.equal(api.xToIndex(Infinity), null)
  assert.equal(api.priceToY(Infinity), null)
  assert.equal(api.yToPrice(NaN), null)
  timeScale.logicalToCoordinate = () => null
  timeScale.coordinateToLogical = () => NaN
  mainSeries.priceToCoordinate = () => Infinity
  mainSeries.coordinateToPrice = () => null
  assert.equal(api.indexToX(1), null)
  assert.equal(api.xToIndex(1), null)
  assert.equal(api.priceToY(1), null)
  assert.equal(api.yToPrice(1), null)

  const notifications = []
  api.subscribe(() => notifications.push('remaining'))
  const unsubscribe = api.subscribe(() => notifications.push('removed'))
  const [sentinel] = primitives
  const [onRange] = rangeListeners
  sentinel.updateAllViews()
  onRange()
  onResize()
  unsubscribe()
  assert.deepEqual(notifications, [])
  await Promise.resolve()
  assert.deepEqual(notifications, ['remaining'])
  onRange()
  await Promise.resolve()
  onResize()
  await Promise.resolve()
  assert.deepEqual(notifications, ['remaining', 'remaining', 'remaining'])

  sentinel.updateAllViews()
  dispose()
  dispose()
  api.subscribe(() => assert.fail('subscribed after disposal'))()
  onRange()
  onResize()
  await Promise.resolve()
  assert.equal(notifications.length, 3)
  assert.equal(disconnects, 1)
  assert.equal(rangeListeners.size, 0)
  assert.equal(primitives.size, 0)
})

test('adapter observes the host without a pane canvas and rolls back a failed observer setup', t => {
  const fixture = chartFixture()
  let observed
  let fail = false
  let disconnects = 0
  setGlobal(t, 'ResizeObserver', class {
    observe(target) {
      observed = target
      if (fail) throw new Error('observer setup failed')
    }
    disconnect() { disconnects++ }
  })
  createLwcCoordAdapter(fixture).dispose()
  assert.equal(observed, fixture.hostEl)
  fail = true
  assert.throws(() => createLwcCoordAdapter(fixture), /observer setup failed/)
  assert.equal(disconnects, 2)
  assert.equal(fixture.primitives.size, 0)
  assert.equal(fixture.rangeListeners.size, 0)
})
