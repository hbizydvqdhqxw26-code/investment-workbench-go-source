import assert from 'node:assert/strict'
import test from 'node:test'
import {makeNote, NOTE_MAX, noteLabel, noteText, noteTitle, readNote} from './panelNote.ts'

// 运行：node --experimental-strip-types --test src/core/panelNote.test.mjs

test('规整：压空白、去首尾，空串等于清除', () => {
  assert.equal(noteText('  涨停 92 分位，\n\n  接力变强 '), '涨停 92 分位， 接力变强')
  assert.equal(noteText('   '), null)
  assert.equal(noteText(null), null)
})

test('超长截断并加省略号，总长不超过上限', () => {
  const t = noteText('字'.repeat(NOTE_MAX + 50))
  assert.equal(t.length, NOTE_MAX)
  assert.ok(t.endsWith('…'))
})

test('makeNote：作者、依据时点、写下时刻原样记下；空正文返回 null', () => {
  assert.deepEqual(makeNote(' 资金流出 ', 'ai', ' 2026-11-13 15:00 ', '2026-11-13 15:32:10'),
    {text: '资金流出', by: 'ai', asOf: '2026-11-13 15:00', at: '2026-11-13 15:32:10'})
  assert.equal(makeNote('', 'user', null, 'x'), null)
  assert.equal(makeNote('看看', 'user', '', 'x').asOf, null, '空的依据时点记为 null，不写空串')
})

test('读档容错：形状不对当没有，未知作者按用户', () => {
  assert.equal(readNote(null), undefined)
  assert.equal(readNote('文本'), undefined)
  assert.equal(readNote({text: '  '}), undefined)
  assert.deepEqual(readNote({text: '晋级率回落', by: 'robot', asOf: 3, at: '2026-11-13 15:00:00'}),
    {text: '晋级率回落', by: 'user', asOf: null, at: '2026-11-13 15:00:00'})
})

test('标签与悬停说明区分作者，写明依据时点', () => {
  const ai = makeNote('分歧', 'ai', '2026-11-13 15:00', '2026-11-13 15:30:00')
  assert.equal(noteLabel(ai), '模型解读')
  assert.ok(noteTitle(ai).includes('依据 2026-11-13 15:00 的数据'))
  const mine = makeNote('我的看法', 'user', null, '2026-11-13 16:00:00')
  assert.equal(noteLabel(mine), '我的解读')
  assert.ok(noteTitle(mine).includes('未记依据时点'))
})
