import assert from 'node:assert/strict'
import test from 'node:test'
import {
  activePredictedVolumeTarget,
  applyPredictedVolumeAutoscale,
  deriveStudyColors,
  fishTierColor,
  latestValidVolumeTarget,
  volBarColor,
} from './studyPalette.ts'

function makePalette(dark) {
  return {
    dark,
    up: dark ? '#f05d63' : '#c92a32',
    down: dark ? '#1ea884' : '#0d7a4a',
    fg: dark ? '#ececee' : '#18181b',
    text: dark ? '#a1a1a8' : '#5f5f66',
    faint: dark ? '#92929a' : '#6a6a71',
    grid: dark ? '#232327' : '#efeeea',
    line: dark ? '#2d2d30' : '#e7e6e2',
    accent: dark ? '#5b9cf6' : '#1e53e5',
    price: dark ? '#dfe4ea' : '#1f6fc5',
    avg: dark ? '#f5a524' : '#a8600a',
    prev: dark ? '#828d9c' : '#73726c',
    ma5: '#ececee',
    ma10: '#f28868',
    ma20: '#d482cc',
    ma30: '#4cc990',
    ma60: '#45c4d6',
    float: dark ? '#1e1e22' : '#ffffff',
    panel: dark ? '#19191c' : '#ffffff',
  }
}

const DARK_TOKENS = {
  '--chart-k-bull-fill': '#f5b038',
  '--chart-k-bull-stroke': '#fbd07a',
  '--chart-k-bull-ink': '#f6bd4f',
  '--chart-k-bear-fill': '#1f9bc4',
  '--chart-k-bear-stroke': '#6ec6de',
  '--chart-k-bear-ink': '#5dc0dc',
  '--chart-k-sky': '#237d9e',
  '--chart-k-confirm': '#f69e57',
  '--chart-k-exit': '#f472b6',
  '--chart-k-anomaly': '#c096bc',
  '--chart-k-slow': '#f3b44c',
}

test('deriveStudyColors: 统一双画布色板，修复 weakRec 淡灰、boxFrozen 海蓝与暗色 fishLv2 阶梯', () => {
  const darkP = makePalette(true)
  const darkC = deriveStudyColors(darkP, (name, fb) => DARK_TOKENS[name] ?? fb)
  assert.equal(darkC.weakRec, darkP.faint, 'weakRec 必须保持淡灰而非紫色')
  assert.equal(darkC.boxFrozen, darkC.bearInk, 'boxZ.frozen 必须用海蓝而非紫色')
  assert.equal(fishTierColor(1, darkC), '#237d9e')
  assert.equal(fishTierColor(2, darkC), '#6ec6de', '暗色 fishLv2 必须取 bearStroke 恢复对比阶梯')
  assert.notEqual(fishTierColor(1, darkC), fishTierColor(2, darkC))
  assert.equal(fishTierColor(3, darkC), '#f5b038')
  assert.equal(fishTierColor(4, darkC), '#c096bc')

  const lightP = makePalette(false)
  const lightC = deriveStudyColors(lightP, (name, fb) => (name === '--chart-k-bear-fill' ? '#0492c0' : name === '--chart-k-bear-ink' ? '#037398' : fb))
  assert.equal(lightC.weakRec, lightP.faint)
  assert.equal(lightC.boxFrozen, '#037398')
  assert.equal(fishTierColor(2, lightC), '#0492c0')
})

test('volBarColor: 双画布共享量柱分级着色口径', () => {
  const p = makePalette(false)
  const c = deriveStudyColors(p, (_n, fb) => fb)
  assert.equal(volBarColor({close: 11}, 10, {volCode: 'v5_up'}, c), c.volAmpUp)
  assert.equal(volBarColor({close: 9}, 10, {volCode: 'vol_yin_y'}, c), c.volAmpDn)
  assert.equal(volBarColor({close: 10.5}, 10, {volCode: 'fake_yin'}, c), c.volFakeYinBar)
  assert.equal(volBarColor({close: 10.5}, 10, {volCode: 'shrink'}, c), c.volShrink)
  assert.equal(volBarColor({close: 9.5}, 10, {volCode: 'vol_yin'}, c), c.volNormDn)
})

test('latestValidVolumeTarget 与 activePredictedVolumeTarget: 跳过 null 实量，回放严格关闭盘中虚量', () => {
  const p = makePalette(true)
  const c = deriveStudyColors(p, (_n, fb) => fb)
  const bars = [
    {open: 10, close: 10.5, volume: 1200},
    {open: 10.5, close: 10.2, volume: 800},
    {open: 10.2, close: 10.2, volume: null},
  ]
  const latest = latestValidVolumeTarget(bars, c, true)
  assert.ok(latest)
  assert.equal(latest.index, 1, '应回溯找到最后一根有效实量柱')
  assert.equal(latest.volume, 800)

  const liveBars = [
    {open: 10, close: 10.5, volume: 1200},
    {open: 10.5, close: 11.0, volume: 1000},
  ]
  const liveRows = [{predictedVolume: null}, {predictedVolume: 3500}]
  const pred = activePredictedVolumeTarget(liveBars, liveRows, c, true, false)
  assert.ok(pred)
  assert.equal(pred.index, 1)
  assert.equal(pred.predictedVolume, 3500)
  assert.equal(pred.actualVolume, 1000)

  // 回放模式绝不显示盘中虚量
  assert.equal(activePredictedVolumeTarget(liveBars, liveRows, c, true, true), null)
  // 预估量不大于实量或停牌零量时不画虚柱
  assert.equal(activePredictedVolumeTarget(liveBars, [{predictedVolume: null}, {predictedVolume: 900}], c, true, false), null)
  assert.equal(activePredictedVolumeTarget([{open: 10, close: 10, volume: 0}], [{predictedVolume: 500}], c, true, false), null)
})

test('applyPredictedVolumeAutoscale: 仅在末根柱位于可见区间内时扩展纵轴，左拖看历史不压扁历史量柱', () => {
  const baseInfo = {priceRange: {minValue: 100, maxValue: 1200}}
  const target = {index: 249, predictedVolume: 5800}

  // 末根在可见区间内：扩展至预估量
  const visible = applyPredictedVolumeAutoscale(baseInfo, target, {from: 180, to: 252})
  assert.deepEqual(visible?.priceRange, {minValue: 0, maxValue: 5800})

  // 首次布局可见区间尚未就绪（null）：默认包含末根并扩展至预估量
  const initial = applyPredictedVolumeAutoscale(baseInfo, target, null)
  assert.deepEqual(initial?.priceRange, {minValue: 0, maxValue: 5800})

  // 向左拖动看历史，末根已移出可见区：原样保留历史纵轴，不被当日预估量压扁
  const scrolledLeft = applyPredictedVolumeAutoscale(baseInfo, target, {from: 40, to: 160})
  assert.equal(scrolledLeft, baseInfo)
  assert.deepEqual(scrolledLeft?.priceRange, {minValue: 100, maxValue: 1200})

  // 无预估量或 base 返回 null：透传
  assert.equal(applyPredictedVolumeAutoscale(null, target, {from: 180, to: 252}), null)
  assert.equal(applyPredictedVolumeAutoscale(baseInfo, null, {from: 180, to: 252}), baseInfo)
})
