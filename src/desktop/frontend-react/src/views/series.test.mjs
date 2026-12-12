import assert from 'node:assert/strict'
import test from 'node:test'
import {areaPath, fitDomain, gapBridgePath, indexX, isolatedPoints, lastKnown, linePath, niceCeil, pctSeries, sessionX, symmetricDomain, zeroY} from './series.ts'

// 运行：node --experimental-strip-types --test src/views/series.test.mjs

test('钟点换横坐标：午休停在上午收盘，下午接着走', () => {
  assert.equal(sessionX('09:20'), null)
  assert.equal(sessionX('09:30'), 0)
  assert.equal(sessionX('2026-11-13 10:31'), 61)
  assert.equal(sessionX('11:30'), 120)
  assert.equal(sessionX('12:15'), 120)
  assert.equal(sessionX('13:00'), 120)
  assert.equal(sessionX('13:01:05'), 121)
  assert.equal(sessionX('15:00'), 240)
  assert.equal(sessionX('15:20'), 240)
  assert.equal(sessionX('x'), null)
  assert.equal(indexX(-3), 0)
  assert.equal(indexX(300), 240)
})

test('对称区间：覆盖最大绝对值并取好读的数；没有数也有最小半幅', () => {
  assert.deepEqual(symmetricDomain([1.2, -3.1, null, NaN]), {lo: -5, hi: 5})
  assert.deepEqual(symmetricDomain([0.4, -0.2]), {lo: -1, hi: 1})
  assert.deepEqual(symmetricDomain([], 2), {lo: -2, hi: 2})
  assert.equal(niceCeil(2.2), 2.5)
  assert.equal(niceCeil(7e8), 1e9)
  assert.equal(niceCeil(0), 0)
})

test('折线：未知点断开，不连到 0；越界夹到边上', () => {
  const d = linePath([{x: 0, y: 1}, {x: 120, y: null}, {x: 240, y: -1}, {x: 240, y: 9}], 240, 100, -2, 2)
  assert.equal(d, 'M0.0 25.0M240.0 75.0L240.0 0.0')
  assert.equal(linePath([{x: 0, y: null}], 10, 10, -1, 1), '')
  assert.equal(zeroY(100, -2, 2), 50)
  assert.deepEqual(lastKnown([{x: 0, y: 1}, {x: 1, y: null}]), {x: 0, y: 1})
  const ad = areaPath([{x: 0, y: 1}, {x: 60, y: 2}, {x: 120, y: null}, {x: 180, y: -1}, {x: 240, y: -1}], 240, 100, -2, 2, 50)
  assert.equal(ad, 'M0.0 50.0L0.0 25.0L60.0 0.0L60.0 50.0ZM180.0 50.0L180.0 75.0L240.0 75.0L240.0 50.0Z')
})

test('价格换涨幅：昨收无效整条未知，0 价是未知', () => {
  const s = pctSeries([10, 0, 11, null], 10)
  assert.deepEqual(s.map(p => p.y), [0, null, 10.000000000000009, null])
  assert.ok(pctSeries([10, 11], null).every(p => p.y == null))
})

test('按数据取区间：上下留余量，非负下界钳位到 0，没数据给最小跨度', () => {
  assert.deepEqual(fitDomain([1000, 2000]), {lo: 920, hi: 2080})
  assert.deepEqual(fitDomain([0, 25]), {lo: 0, hi: 27})
  assert.deepEqual(fitDomain([-5, 5]), {lo: -5.8, hi: 5.8})
  assert.deepEqual(fitDomain([null]), {lo: 0, hi: 1})
  assert.deepEqual(fitDomain([5, 5], 2), {lo: 4, hi: 6})
})

test('缺口桥接与孤立点：只连接 null 缺口两端，孤立点单独返回坐标', () => {
  const pts = [{x: 0, y: 10}, {x: 60, y: null}, {x: 120, y: 20}, {x: 180, y: null}]
  assert.equal(gapBridgePath(pts, 240, 100, 0, 20), 'M0.0 50.0L120.0 0.0')
  assert.deepEqual(isolatedPoints(pts, 240, 100, 0, 20), [{x: 0, y: 50}, {x: 120, y: 0}])
})

test('末端标签避让：保持次序、至少隔 gap、不出上下边', async () => {
  const {spreadLabels} = await import('./series.ts')
  assert.deepEqual(spreadLabels([10, 12, 50], 100, 10), [10, 20, 50])
  assert.deepEqual(spreadLabels([98, 99, 100], 100, 10), [80, 90, 100])
  assert.deepEqual(spreadLabels([30, 5], 100, 10), [30, 5])
  assert.deepEqual(spreadLabels([], 100, 10), [])
})

test('分段差：每 3 格一段取末值之差，最后不足一段也算；未知是 null', async () => {
  const {bucketDeltas} = await import('./series.ts')
  assert.deepEqual(bucketDeltas([1, 2, 3, 4, 5, 9, 10], 3), [3, 6, 1])
  assert.deepEqual(bucketDeltas([1, 2, null, 4, 5, 9], 3), [null, 7], '上一段末值未知时接在最近的已知值（2）后面')
  assert.deepEqual(bucketDeltas([], 3), [])
})

test('同花顺小图自适应纵轴：包住 0% 基准线与自身极值，小幅波动不被高涨幅股压平', async () => {
  const {autoSparkBounds} = await import('./series.ts')
  const mild = autoSparkBounds([{x: 0, y: 0.2}, {x: 60, y: 2.4}, {x: 120, y: 1.8}])
  assert.ok(mild.lo < 0 && mild.hi > 2.4 && mild.hi < 3.5, `小涨股独立放大：${JSON.stringify(mild)}`)
  const cross = autoSparkBounds([{x: 0, y: -1.5}, {x: 60, y: 0.8}])
  assert.ok(cross.lo < -1.5 && cross.hi > 0.8, `跨 0% 股双侧包住：${JSON.stringify(cross)}`)
  const flat = autoSparkBounds([{x: 0, y: 0}, {x: 120, y: 0}])
  assert.ok(flat.hi - flat.lo >= 0.6, `平盘保底最小跨度：${JSON.stringify(flat)}`)
})
