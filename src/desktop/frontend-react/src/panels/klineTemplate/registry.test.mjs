import test from 'node:test'
import assert from 'node:assert/strict'
import {
  applyPreset,
  detectActivePreset,
  hasSourceStudyMounted,
  isSeriesOn,
  legacyIndicatorsFromStudies,
  movePane,
  paneStretchFactors,
  removeOverlay,
  resolveDaykStudies,
  setOverlayVisible,
  studiesFromLegacyIndicators,
  toggleOverlay,
  toggleOverlaySeries,
  togglePane,
  togglePaneSeries,
} from './registry.ts'

test('presets: 纯裸K / 标准经典 / 4组原式 互相独立且子图例默认正确', () => {
  const naked = applyPreset('naked')
  assert.equal(naked.overlays.length, 0)
  assert.equal(naked.panes.length, 0)
  assert.equal(detectActivePreset(naked), 'naked')
  assert.equal(hasSourceStudyMounted(naked), false)

  const classic = applyPreset('classic')
  assert.deepEqual(classic.overlays.map(o => o.id), ['ma'])
  assert.deepEqual(classic.panes.map(p => p.id), ['vol'])
  assert.equal(isSeriesOn(classic.overlays[0], 'ma30'), true)
  assert.equal(isSeriesOn(classic.overlays[0], 'ma60'), true)
  assert.equal(isSeriesOn(classic.panes[0], 'vol'), true)
  assert.equal(isSeriesOn(classic.panes[0], 'ma5'), true)
  assert.equal(isSeriesOn(classic.panes[0], 'ma10'), true)

  const s5 = applyPreset('source5')
  assert.deepEqual(s5.overlays.map(o => o.id), ['ma', 'tdSignal', 'boxZ'])
  assert.deepEqual(s5.panes.map(p => p.id), ['perfectVol', 'fish'])
  assert.equal(detectActivePreset(s5), 'source5')
  assert.equal(isSeriesOn(s5.overlays[0], 'ma20'), true)
  assert.equal(isSeriesOn(s5.overlays[0], 'ma30'), false)
  assert.equal(isSeriesOn(s5.overlays[0], 'ma60'), false)
  assert.equal(isSeriesOn(s5.overlays[1], 'weakRec'), false)
  assert.equal(isSeriesOn(s5.overlays[2], 'frozen'), false)
  assert.equal(hasSourceStudyMounted(s5), true)
})

test('两级显隐: 单击子图例独立开关（如关 MA60、关成交量柱只留均量MA10）', () => {
  let st = applyPreset('classic')
  st = toggleOverlaySeries(st, 'ma', 'ma60')
  assert.equal(isSeriesOn(st.overlays[0], 'ma5'), true)
  assert.equal(isSeriesOn(st.overlays[0], 'ma60'), false)

  st = togglePaneSeries(st, 'vol', 'vol')
  st = togglePaneSeries(st, 'vol', 'ma5')
  assert.equal(isSeriesOn(st.panes[0], 'vol'), false)
  assert.equal(isSeriesOn(st.panes[0], 'ma5'), false)
  assert.equal(isSeriesOn(st.panes[0], 'ma10'), true)
})

test('插件级操作: 自由叠加、整组显隐、副图排序与移除', () => {
  let st = applyPreset('classic')
  st = toggleOverlay(st, 'tdSignal')
  assert.deepEqual(st.overlays.map(o => o.id), ['ma', 'tdSignal'])
  assert.equal(detectActivePreset(st), 'custom')

  st = setOverlayVisible(st, 'tdSignal', false)
  assert.equal(isSeriesOn(st.overlays.find(o => o.id === 'tdSignal'), 'yellow'), false)

  st = removeOverlay(st, 'ma')
  assert.deepEqual(st.overlays.map(o => o.id), ['tdSignal'])

  st = togglePane(st, 'macd')
  st = togglePane(st, 'fish')
  st = movePane(st, 'fish', -1)
  assert.deepEqual(st.panes.map(p => p.id), ['vol', 'fish', 'macd'])
})

test('paneStretchFactors: 0~4 个副图比例之和严格为 1', () => {
  for (const n of [0, 1, 2, 3, 4]) {
    const f = paneStretchFactors(n)
    assert.equal(f.length, n + 1)
    const sum = f.reduce((a, b) => a + b, 0)
    assert.ok(Math.abs(sum - 1) < 1e-9, `n=${n} sum=${sum}`)
  }
})

test('resolveDaykStudies: 默认标准经典，无缝兼容老版 params.indicators 与 AI chart.setIndicators', () => {
  assert.equal(detectActivePreset(resolveDaykStudies(undefined)), 'classic')
  const legacy = resolveDaykStudies({indicators: {main: ['MA', 'BOLL'], sub: 'MACD'}})
  assert.deepEqual(legacy.overlays.map(o => o.id), ['ma', 'boll'])
  assert.deepEqual(legacy.panes.map(p => p.id), ['macd'])
  assert.deepEqual(legacyIndicatorsFromStudies(legacy), {main: ['MA', 'BOLL'], sub: 'MACD'})

  const noSub = studiesFromLegacyIndicators({main: [], sub: null})
  assert.equal(detectActivePreset(noSub), 'naked')
  assert.deepEqual(legacyIndicatorsFromStudies(noSub), {main: [], sub: null})
})
