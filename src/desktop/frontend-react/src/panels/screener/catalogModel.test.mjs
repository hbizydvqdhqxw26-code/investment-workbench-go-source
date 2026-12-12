import test from 'node:test'
import assert from 'node:assert/strict'
import fixture from '../../core/screenerGoFixture.json' with {type: 'json'}
import {
  CUSTOM_CATEGORY,
  EXPR_ENTRY_ID,
  RECENT_CATEGORY,
  STARTER_CATEGORY,
  buildBlockLibrary,
  countEntryUsage,
  defaultRuleForEntry,
  entriesOfCategory,
  findCustomIndicatorReferences,
  pushRecent,
} from './catalogModel.ts'
import {upsertRule} from './model.ts'

const catalog = fixture.catalog

function customOutputCount(cat) {
  return (cat.customIndicators ?? []).reduce((n, c) => n + (c.outputs ?? []).filter(o => o.type !== 'none').length, 0)
}

const baseSpec = {
  id: '', name: 't', scope: {kind: 'all'}, excludeSt: true,
  rules: [], sortBy: 'change_pct', sortDir: 'desc',
}

test('积木库条目覆盖全部字段、积木、自定义输出与高级公式，计数来自 catalog', () => {
  const lib = buildBlockLibrary(catalog)
  const expected = catalog.fields.length + catalog.blocks.length + customOutputCount(catalog) + 1
  assert.equal(lib.entries.length, expected)
  assert.equal(new Set(lib.entries.map(e => e.id)).size, expected, '条目 ID 必须唯一')
  const catTotal = lib.categories.filter(c => c.id !== RECENT_CATEGORY && c.id !== STARTER_CATEGORY).reduce((n, c) => n + c.count, 0)
  assert.equal(catTotal, expected, '分类计数之和等于条目数')
  assert.equal(lib.categories[0]?.id, STARTER_CATEGORY, '常用精选分类排在首位')
  assert.ok(entriesOfCategory(lib, STARTER_CATEGORY).length > 0)
  for (const c of lib.categories) assert.equal(entriesOfCategory(lib, c.id).length, c.count, c.label)
})

test('观澜原式单独成类，其余积木归入形态积木', () => {
  const lib = buildBlockLibrary(catalog)
  const guanlan = catalog.blocks.filter(b => b.category === '观澜原式').length
  const g = lib.categories.find(c => c.label === '观澜原式')
  const p = lib.categories.find(c => c.label === '形态积木')
  assert.equal(g?.count, guanlan)
  assert.equal(p?.count, catalog.blocks.length - guanlan)
})

test('自定义指标分类在没有自定义指标时也存在（新建入口）', () => {
  const lib = buildBlockLibrary({...catalog, customIndicators: []})
  const c = lib.categories.find(x => x.id === CUSTOM_CATEGORY)
  assert.ok(c)
  assert.equal(c.count, 0)
})

test('每个可选条目都能生成默认规则，planned 字段不可添加', () => {
  const lib = buildBlockLibrary(catalog)
  for (const e of lib.entries) {
    const rule = defaultRuleForEntry(e, catalog, 1)
    if (e.disabled) {
      assert.equal(rule, null, e.id)
      continue
    }
    assert.ok(rule, e.id)
    assert.ok(rule.id && rule.field && rule.op, e.id)
    assert.equal(rule.enabled, true)
  }
})

test('同一毫秒连续添加也不会生成重复规则 ID', () => {
  const lib = buildBlockLibrary(catalog)
  const e = lib.entries.find(x => x.kind === 'field' && !x.disabled)
  const ids = new Set(Array.from({length: 20}, () => defaultRuleForEntry(e, catalog, 42).id))
  assert.equal(ids.size, 20)
})

test('已加计数识别字段、积木与自定义输出', () => {
  const lib = buildBlockLibrary(catalog)
  let spec = baseSpec
  const picks = [
    lib.entries.find(x => x.kind === 'field' && !x.disabled),
    lib.entries.find(x => x.kind === 'block'),
    lib.entries.find(x => x.kind === 'custom'),
    lib.byId.get(EXPR_ENTRY_ID),
  ].filter(Boolean)
  for (const e of picks) spec = upsertRule(spec, defaultRuleForEntry(e, catalog))
  for (const e of picks) assert.equal(countEntryUsage(spec, e), 1, e.id)
  spec = upsertRule(spec, defaultRuleForEntry(picks[0], catalog))
  assert.equal(countEntryUsage(spec, picks[0]), 2)
})

test('删除自定义指标前能找出引用它的已存板块（字段、公式、打分排序）', () => {
  const id = catalog.customIndicators[0].id.toLowerCase()
  const out = catalog.customIndicators[0].outputs.find(o => o.type !== 'none').key
  const specs = [
    {...baseSpec, id: 'a', name: '直接引用', rules: [{id: 'r', field: `custom.${id}.${out}`, op: '>', value: 0, enabled: true}]},
    {...baseSpec, id: 'b', name: '公式引用', rules: [{id: 'r', field: 'expr', op: 'eval', value: `custom.${id}.${out} > 1`, enabled: true}]},
    {...baseSpec, id: 'c', name: '排序引用', sortExpr: `custom.${id}.${out} * 2`},
    {...baseSpec, id: 'd', name: '无关', rules: [{id: 'r', field: 'change_pct', op: '>=', value: 3, enabled: true}]},
  ]
  assert.deepEqual(findCustomIndicatorReferences(specs, id).map(s => s.name), ['直接引用', '公式引用', '排序引用'])
})

test('最近使用去重、新的在前、截断', () => {
  let list = []
  for (const id of ['a', 'b', 'c', 'a']) list = pushRecent(list, id, 3)
  assert.deepEqual(list, ['a', 'c', 'b'])
  const lib = buildBlockLibrary(catalog, ['fld:change_pct', 'nope'])
  const recent = lib.categories.find(c => c.id === RECENT_CATEGORY)
  assert.equal(recent?.count, 1, '不存在的条目不计入最近使用')
})
