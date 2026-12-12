import assert from 'node:assert/strict'
import {test} from 'node:test'
import {placeLabels2D, selectNonOverlapping1D, spreadLabels1D} from './labelAvoidance.ts'

test('vertical labels spread forward, back away from the bottom, and retain input order', () => {
  assert.deepEqual(spreadLabels1D([10, 12, 50], 100), [10, 23, 50])
  assert.deepEqual(spreadLabels1D([50, 12, 10], 100, 10), [50, 20, 10])
  assert.deepEqual(spreadLabels1D([98, 99, 100], 100, 10), [80, 90, 100])
  assert.deepEqual(spreadLabels1D([-4, 103, 0], 100, 10), [0, 100, 10])
  assert.deepEqual(spreadLabels1D([0, 0, 0], 10), [-16, -3, 10])
  assert.deepEqual(spreadLabels1D([], 100), [])
})

test('horizontal selection prefers priority, accepts exact gaps, and breaks ties by input order', () => {
  const items = Object.freeze([
    {id: 'right', x: 20, priority: 4},
    {id: 'near-left', x: 4, priority: 2},
    {id: 'left', x: 0, priority: 5},
    {id: 'near-right', x: 17, priority: 4},
    {id: 'middle', x: 10, priority: 1},
  ])
  const pick = gap => selectNonOverlapping1D(items, item => item.x, item => item.priority, gap)
  assert.deepEqual(pick(10), [items[2], items[4], items[0]])
  assert.deepEqual(pick(0), [items[2], items[1], items[4], items[3], items[0]])
  assert.deepEqual(selectNonOverlapping1D([], item => item.x, item => item.priority, 10), [])
})

const bounds = {width: 100, height: 80}
const label = (id, options = {}) => ({id, anchorX: 10, anchorY: 20, width: 20, height: 10, priority: 1, ...options})
const obstacle = (kind, x = 10, y = 20, width = 20, height = 10) => ({kind, x, y, width, height})
const placement = (id, x, y, options = {}) => ({id, x, y, width: 20, height: 10, usedFallback: false, forced: false, ...options})

test('2D culling precedes clamp and considers both axes, including required labels', () => {
  const candidates = [
    label('far-left', {anchorX: -25, priority: 101, altAnchors: [{x: 6, y: 6}]}),
    label('too-low', {anchorY: 105}),
    label('left-edge', {anchorX: -24}),
    label('right-edge', {anchorX: 124, anchorY: 104}),
  ]
  assert.deepEqual(placeLabels2D(candidates, bounds, []), {
    placed: [placement('left-edge', 4, 20), placement('right-edge', 76, 66)],
    dropped: ['far-left', 'too-low'],
  })
  assert.deepEqual(placeLabels2D([label('far', {anchorY: -1})], bounds, [], {cullMargin: 0}), {
    placed: [], dropped: ['far'],
  })
})

test('2D placement tries alternate anchors at each step and respects immovable labels', () => {
  const hard = obstacle('hard')
  assert.deepEqual(placeLabels2D([label('alternate', {altAnchors: [{x: 40, y: 20}]})], bounds, [hard]), {
    placed: [placement('alternate', 40, 20)], dropped: [],
  })
  assert.deepEqual(placeLabels2D([label('fixed', {movable: false, altAnchors: [{x: 40, y: 20}]})], bounds, [hard]), {
    placed: [placement('fixed', 40, 20)], dropped: [],
  })
  assert.deepEqual(placeLabels2D([label('shift')], bounds, [hard, obstacle('hard', 10, 33)]), {
    placed: [placement('shift', 10, 7)], dropped: [],
  })
})

test('2D placement ranks by priority and enforces label gaps with stable ties', () => {
  const candidates = Object.freeze([
    label('low', {movable: false}),
    label('first-high', {priority: 10}),
    label('second-high', {priority: 10}),
  ])
  assert.deepEqual(placeLabels2D(candidates, bounds, []), {
    placed: [placement('first-high', 10, 20), placement('second-high', 10, 33)], dropped: ['low'],
  })
})

test('2D placement leaves soft obstacles if a clean slot exists and otherwise keeps the first fallback', () => {
  assert.deepEqual(placeLabels2D([label('clean')], bounds, [obstacle('soft')]), {
    placed: [placement('clean', 10, 33)], dropped: [],
  })
  assert.deepEqual(placeLabels2D([label('fallback', {priority: 100})], bounds, [obstacle('soft', 0, 0, 100, 80)]), {
    placed: [placement('fallback', 10, 20, {usedFallback: true})], dropped: [],
  })
})

test('a required label may overlap another label, while hard obstacles remain protected', () => {
  const candidates = [
    label('first', {priority: 101}),
    label('forced', {priority: 100, movable: false}),
    label('optional', {priority: 99, movable: false}),
  ]
  assert.deepEqual(placeLabels2D(candidates, bounds, []), {
    placed: [placement('first', 10, 20), placement('forced', 10, 20, {forced: true})], dropped: ['optional'],
  })
  const hard = obstacle('hard', 30, 20)
  const required = label('hard-contact', {priority: 100, movable: false})
  assert.deepEqual(placeLabels2D([required], bounds, [hard]), {placed: [], dropped: ['hard-contact']})
  assert.deepEqual(placeLabels2D([required], bounds, [hard], {obstacleGap: 0}), {
    placed: [placement('hard-contact', 10, 20)], dropped: [],
  })
})

test('2D placement honors custom padding, spacing, and force threshold', () => {
  const candidates = [label('first', {anchorX: 0, priority: 5}), label('second', {anchorX: 0}), label('force', {priority: 2, anchorX: 0, movable: false})]
  assert.deepEqual(placeLabels2D(candidates, bounds, [], {pad: 6, labelGap: 5, forcePriority: 2}), {
    placed: [placement('first', 6, 20), placement('force', 6, 20, {forced: true}), placement('second', 6, 35)], dropped: [],
  })
})
