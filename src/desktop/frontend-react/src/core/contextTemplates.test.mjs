import assert from 'node:assert/strict'
import test from 'node:test'
import {extractContextTemplate, materializeContextCells, parseTemplateMap} from './contextTemplateModel.ts'
import {planStage} from './stageModel.ts'

// 运行：node --experimental-strip-types --test src/core/contextTemplates.test.mjs

const knownTypes = ['orderbook', 'minute', 'dayk', 'anomaly', 'constituents', 'notice', 'fundflow', 'lhb']
const defaults = () => ({w: 6, h: 12})

test('extractContextTemplate 剥离单股/单板块临时参数，保留布局结构、展示偏好与独立联动组', () => {
  let seq = 0
  const plan = planStage({
    base: null,
    stageId: 'sg_ctx',
    title: '个股 · 金麒麟',
    contextKind: 'stock',
    contextMeta: {code: 'sh603586', name: '金麒麟', bk: 'BK1711', sector: '汽车'},
    stageLinks: {
      '1': {symbol: {code: 'sh603586', name: '金麒麟', type: 'stock'}, sector: {bk: 'BK1711', name: '汽车'}},
    },
    cells: [
      {x: 0, y: 0, w: 6, h: 12, type: 'dayk', link: '1', params: {klt: '101', adjust: 'qfq', annotations: [{id: 'a1'}]}},
      {x: 6, y: 0, w: 6, h: 12, type: 'constituents', link: '1', params: {bk: 'BK1711', name: '汽车', focus: 'sh603586', view: 'table', sortKey: 'dealAmount'}},
      {x: 0, y: 12, w: 6, h: 12, type: 'anomaly', link: '1', params: {mode: 'hist', keyword: '603586', preset: 'bull', aggregate: false}},
      {x: 6, y: 12, w: 6, h: 12, type: 'minute', link: 'none', code: 'sh000001'},
    ],
    knownTypes,
    cols: 12,
    defaults,
    makeId: () => `st_${++seq}`,
    now: '2026-11-25 15:00:00',
  })
  assert.equal(plan.ok, true)
  const tpl = extractContextTemplate(plan.stage)
  assert.equal(tpl.length, 4)
  assert.deepEqual(tpl[0], {x: 0, y: 0, w: 6, h: 12, type: 'dayk', link: '1', params: {klt: '101', adjust: 'qfq'}})
  assert.deepEqual(tpl[1], {x: 6, y: 0, w: 6, h: 12, type: 'constituents', link: '1', params: {view: 'table', sortKey: 'dealAmount'}})
  assert.deepEqual(tpl[2], {x: 0, y: 12, w: 6, h: 12, type: 'anomaly', link: '1', params: {mode: 'hist', preset: 'bull', aggregate: false}})
  assert.deepEqual(tpl[3], {x: 6, y: 12, w: 6, h: 12, type: 'minute', link: 'none', fixedCode: 'sh000001'})

  // 换一只新股票回填：不恢复被删掉的 notice，保留自定义大小、视图偏好与固定参照标的
  const nextCells = materializeContextCells(tpl, 'stock', {code: 'sz300750', name: '宁德时代', bk: 'BK1033', sector: '电池'})
  assert.equal(nextCells.length, 4)
  assert.equal(nextCells.some(c => c.type === 'notice'), false)
  assert.deepEqual(nextCells[1].params, {view: 'table', sortKey: 'dealAmount'})
  assert.equal(nextCells[2].params?.keyword, '300750')
  assert.equal(nextCells[3].code, 'sh000001')
  assert.equal(nextCells[3].link, 'none')
})

test('materializeContextCells 为板块上下文自动注入当前板块的资金流向选择', () => {
  const tpl = [
    {x: 0, y: 0, w: 5, h: 10, type: 'minute', link: '1'},
    {x: 5, y: 0, w: 7, h: 10, type: 'fundflow', link: '1', params: {tab: 'sector'}},
    {x: 0, y: 10, w: 12, h: 14, type: 'constituents', link: '1', params: {view: 'overlay'}},
  ]
  const cells = materializeContextCells(tpl, 'board', {bk: 'BK1042', name: '医药商业', kind: 'concept'})
  assert.deepEqual(cells[1].params, {tab: 'concept', sel: 'BK1042', selName: '医药商业'})
  assert.equal(cells[2].link, '1')
  assert.deepEqual(cells[2].params, {view: 'overlay'})
})

test('parseTemplateMap 忽略损坏数据与非法几何项', () => {
  assert.deepEqual(parseTemplateMap('{bad'), {})
  assert.deepEqual(parseTemplateMap(JSON.stringify({stock: [{x: -1, y: 0, w: 6, h: 6, type: 'dayk', link: '1'}]})), {})
  const ok = parseTemplateMap(JSON.stringify({
    board: [{x: 0, y: 0, w: 12, h: 24, type: 'constituents', link: '1', params: {view: 'overlay'}}],
  }))
  assert.equal(ok.board?.length, 1)
})
