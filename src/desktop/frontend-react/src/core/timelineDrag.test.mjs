import assert from 'node:assert/strict'
import test from 'node:test'
import {CONTEXT_CHIP_MIME, chipLabel, chipToPrompt, eventChip, hasChip, parseChip, rangeChip, readChip, writeChip} from './timelineDrag.ts'

// 运行：node --experimental-strip-types --test src/core/timelineDrag.test.mjs

const EV = [
  {id: 'e1', day: '2026-11-27', at: '2026-11-27T09:41:00+08:00', kind: 'note', text: '@贵州茅台 放量', entities: ['sh600519'], snapshot: {price: 1720.5, emotion: 62}},
  {id: 'e2', day: '2026-11-27', at: '2026-11-27T10:05:00+08:00', kind: 'workflow', text: '半导体异动', entities: ['BK1036'], run_id: 'r1', node_id: 'n1'},
  {id: 'e3', day: '2026-11-27', at: '2026-11-27T13:30:00+08:00', kind: 'note', text: '午后回落', entities: []},
]

function fakeDT() {
  const m = new Map()
  return {setData: (k, v) => m.set(k, v), getData: k => m.get(k) ?? '', get types() { return [...m.keys()] }}
}

test('单条芯片：时间点 + 冻结快照 + 原文 + 标的', () => {
  const chip = eventChip(EV[0])
  assert.equal(chip.scope, 'event')
  assert.equal(chip.from, chip.to)
  assert.deepEqual(chip.items[0].snapshot, {price: 1720.5, emotion: 62})
  assert.deepEqual(chip.entities, ['sh600519'])
  assert.equal(chipLabel(chip), '实况 09:41 · 1 条 · 1 个标的')
})

test('时段芯片：含端点、倒着框也行、按时间排序、标的取并集', () => {
  const chip = rangeChip('2026-11-27', '2026-11-27T10:05:00+08:00', '2026-11-27T09:30:00+08:00', [EV[2], EV[1], EV[0]])
  assert.equal(chip.from, '2026-11-27T09:30:00+08:00')
  assert.deepEqual(chip.items.map(i => i.id), ['e1', 'e2'])
  assert.deepEqual(chip.entities, ['sh600519', 'BK1036'])
  assert.equal(chipLabel(chip), '实况 09:30–10:05 · 2 条 · 2 个标的')
})

test('序列化往返 + 落区只认本 MIME 与合法结构', () => {
  const dt = fakeDT()
  const chip = rangeChip('2026-11-27', EV[0].at, EV[2].at, EV)
  writeChip(dt, chip)
  assert.ok(hasChip(dt))
  assert.deepEqual(readChip(dt), chip)
  assert.match(dt.getData('text/plain'), /09:41 @贵州茅台 放量 \[sh600519\]/, '纯文本兜底是可读引用块')
  assert.equal(hasChip({types: ['text/plain']}), false)
  assert.equal(hasChip(null), false)
  assert.equal(parseChip('not json'), null)
  assert.equal(parseChip(JSON.stringify({v: 2, scope: 'event', items: []})), null)
  assert.equal(parseChip(JSON.stringify({v: 1, scope: 'event', day: 'd', from: 'a', to: 'b', items: 'x'})), null)
  assert.equal(CONTEXT_CHIP_MIME, 'application/x-guanlan-context')
})

test('chipToPrompt：快照 JSON 原样带上，不在前端换算', () => {
  const s = chipToPrompt(eventChip(EV[0]))
  assert.match(s, /^【实况 09:41 · 1 条 · 1 个标的｜2026-11-27】/)
  assert.match(s, /快照：\{"price":1720.5,"emotion":62\}/)
})
