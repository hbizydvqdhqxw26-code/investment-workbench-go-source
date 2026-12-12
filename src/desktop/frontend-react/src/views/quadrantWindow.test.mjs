import assert from 'node:assert/strict'
import {test} from 'node:test'
import {plotWindow, inPlot} from './quadrantWindow.ts'

test('full view contains every true coordinate; focus leaves outliers available and does not mutate input', () => {
  const points = Array.from({length:98}, (_,i) => Object.freeze({x:-2+i/40,y:i/20}))
  points.push(Object.freeze({x:12,y:35}),Object.freeze({x:-15,y:-40}))
  Object.freeze(points)
  const original = JSON.stringify(points), full = plotWindow(points), focus = plotWindow(points,true)
  assert.ok(points.every(p => inPlot(p,full)))
  assert.ok(points.filter(p => inPlot(p,focus)).length >= 80)
  assert.ok(!inPlot(points[99],focus))
  assert.ok(inPlot({x:0,y:0},focus))
  assert.equal(JSON.stringify(points),original)
})
test('small, empty and coincident samples keep finite usable extents and do not hide sparse points', () => {
  for(const points of [[],[{x:0,y:0}],[{x:-3,y:20},{x:8,y:-1}],Array.from({length:30},()=>({x:0,y:0}))]) {
    const w=plotWindow(points,true)
    for(const axis of [w.x,w.y]) {assert.ok(axis.every(Number.isFinite)); assert.ok(axis[1]>axis[0])}
    assert.ok(points.every(p=>inPlot(p,w)))
  }
})
