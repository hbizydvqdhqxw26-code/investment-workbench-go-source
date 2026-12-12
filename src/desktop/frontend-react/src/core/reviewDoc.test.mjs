import assert from 'node:assert/strict'
import test from 'node:test'
import {drillFromHref, drillOf, parseReviewDoc} from './reviewDoc.ts'

// 运行：node --experimental-strip-types --test src/core/reviewDoc.test.mjs

const DOC = [
  '# 2026-11-27 复盘',
  '',
  '<!-- guanlan-source {"run_id":"r1","node_id":"analysis","drill_targets":[{"kind":"stock","code":"sh600519","name":"贵州茅台"},{"kind":"board","bk":"bk1036","name":"半导体"},{"kind":"weird"}]} -->',
  '',
  '## 主线',
  '[贵州茅台](stock:sh600519) 领涨。',
  '',
  '<!-- guanlan-source {"run_id":"r1","node_id":"pools"} -->',
  '',
  '    {"limit_up": 63}',
  '',
].join('\n')

test('按 guanlan-source 切段：每段带源 run_id / node_id，标题单独取出', () => {
  const v = parseReviewDoc(DOC)
  assert.equal(v.title, '2026-11-27 复盘')
  assert.equal(v.sections.length, 2)
  assert.deepEqual(v.sections.map(s => [s.runId, s.nodeId]), [['r1', 'analysis'], ['r1', 'pools']])
  assert.match(v.sections[0].markdown, /^## 主线/)
  assert.equal(v.sections[1].markdown, '{"limit_up": 63}', '数据段正文去掉首尾空白')
})

test('drill_targets 只认 stock / board，映射到上下文浮窗命令', () => {
  const [s] = parseReviewDoc(DOC).sections
  assert.deepEqual(s.drills, [
    {id: 'stock.openContext', params: {code: 'sh600519', name: '贵州茅台'}, label: '贵州茅台'},
    {id: 'board.openContext', params: {bk: 'BK1036', name: '半导体'}, label: '半导体'},
  ])
  assert.equal(drillOf({kind: 'stock', code: 'abc'}), null)
  assert.equal(drillOf(null), null)
})

test('正文 stock: / board: 链接 → 命令；普通链接不拦', () => {
  assert.deepEqual(drillFromHref('stock:600519', '茅台'), {id: 'stock.openContext', params: {code: '600519', name: '茅台'}, label: '茅台'})
  assert.deepEqual(drillFromHref('board:881121.TI'), {id: 'board.openContext', params: {bk: '881121.TI'}, label: '881121.TI'})
  assert.equal(drillFromHref('https://example.com'), null)
  assert.equal(drillFromHref(undefined), null)
})

test('空文档 / 坏元数据不抛异常', () => {
  assert.deepEqual(parseReviewDoc(''), {title: '', intro: '', sections: []})
  const v = parseReviewDoc('# t\n<!-- guanlan-source {bad} -->\n正文')
  assert.equal(v.sections.length, 1)
  assert.equal(v.sections[0].nodeId, '')
  assert.equal(v.sections[0].markdown, '正文')
})
