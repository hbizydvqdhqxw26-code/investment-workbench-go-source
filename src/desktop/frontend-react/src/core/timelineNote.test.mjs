import assert from 'node:assert/strict'
import test from 'node:test'
import {activeMentionQuery, applyMention, codeEntity, noteEntities, parseMentions, suggestMentions} from './timelineNote.ts'

// 运行：node --experimental-strip-types --test src/core/timelineNote.test.mjs

const CANDS = [
  {kind: 'stock', code: 'sh600519', name: '贵州茅台'},
  {kind: 'stock', code: 'sz300750', name: '宁德时代'},
  {kind: 'board', code: 'BK1036', name: '半导体'},
]

test('代码形态直接认：前缀码、6 位裸码按交易所补前缀、东财 BK 与同花顺 .TI', () => {
  assert.deepEqual(codeEntity('SH600519'), {kind: 'stock', code: 'sh600519', name: ''})
  assert.deepEqual(codeEntity('600519'), {kind: 'stock', code: 'sh600519', name: ''})
  assert.deepEqual(codeEntity('300750'), {kind: 'stock', code: 'sz300750', name: ''})
  assert.deepEqual(codeEntity('830799'), {kind: 'stock', code: 'bj830799', name: ''})
  assert.deepEqual(codeEntity('510300'), {kind: 'stock', code: 'sh510300', name: ''})
  assert.deepEqual(codeEntity('900901'), {kind: 'stock', code: 'sh900901', name: ''})
  assert.deepEqual(codeEntity('113050'), {kind: 'stock', code: 'sh113050', name: ''})
  assert.deepEqual(codeEntity('920001'), {kind: 'stock', code: 'bj920001', name: ''})
  assert.equal(codeEntity('004001'), null)
  assert.deepEqual(codeEntity('bk0477'), {kind: 'board', code: 'BK0477', name: ''})
  assert.deepEqual(codeEntity('881121.ti'), {kind: 'board', code: '881121.TI', name: ''})
  assert.equal(codeEntity('茅台'), null)
})

test('@名称 走候选表；认不出的 @词 不进 entities、不猜代码', () => {
  const text = '10:12 @贵州茅台 放量，@半导体 跟风，@不存在的票 观察，@300750 翻红'
  const ps = parseMentions(text, CANDS)
  assert.deepEqual(ps.map(p => p.raw), ['贵州茅台', '半导体', '不存在的票', '300750'])
  assert.equal(ps[2].entity, null)
  assert.equal(ps[3].entity.name, '宁德时代', '代码命中候选表时带回名称')
  assert.deepEqual(noteEntities(text, CANDS), ['sh600519', 'BK1036', 'sz300750'])
  assert.deepEqual(noteEntities('@600519 和 @sh600519 同一只', CANDS), ['sh600519'], '去重')
})

test('中文标点截断 @词', () => {
  assert.deepEqual(parseMentions('@贵州茅台，再看@半导体。').map(p => p.raw), ['贵州茅台', '半导体'])
})

test('联想：光标前的 @词 → 候选 → 回填', () => {
  const text = '看 @宁德'
  const q = activeMentionQuery(text, text.length)
  assert.deepEqual(q, {query: '宁德', start: 2})
  assert.equal(activeMentionQuery('没有艾特', 4), null)
  assert.equal(activeMentionQuery('@茅台 后面', 7), null, '@词 后已空格则不在联想里')
  assert.deepEqual(suggestMentions('宁德', CANDS).map(c => c.code), ['sz300750'])
  assert.deepEqual(suggestMentions('bk', CANDS).map(c => c.code), ['BK1036'])
  assert.equal(suggestMentions('', CANDS, 2).length, 2)
  assert.deepEqual(applyMention(text, text.length, CANDS[1]), {text: '看 @宁德时代 ', caret: 8})
})
