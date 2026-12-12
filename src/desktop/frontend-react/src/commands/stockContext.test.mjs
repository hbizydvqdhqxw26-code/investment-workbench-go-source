import assert from 'node:assert/strict'
import test from 'node:test'
import {stockContextCells} from './stockContext.ts'

// 运行：node --experimental-strip-types --test src/commands/stockContext.test.mjs

test('个股看板只用现有组件：盘口、分时、日K、异动历史、同组成分股；格子在 12 列×24 行内互不重叠且全部加入展台独立联动组 1', () => {
  const cells = stockContextCells('sh688256', {bk: 'BK1036', name: '半导体'})
  assert.deepEqual(cells.map(c => c.type), ['orderbook', 'minute', 'dayk', 'anomaly', 'constituents'])
  assert.ok(cells.every(c => c.link === '1'), '包括异动监控在内的全部格均加入展台独立联动组 1')
  assert.deepEqual(cells[3].params, {mode: 'hist', keyword: '688256', page: 1})
  assert.deepEqual(cells[4].params, {bk: 'BK1036', name: '半导体', view: 'mini', focus: 'sh688256'})
  const taken = new Set()
  for (const c of cells) {
    assert.ok(c.x + c.w <= 12)
    assert.ok(c.y + c.h <= 24, `${c.type} 超出首屏`)
    for (let x = c.x; x < c.x + c.w; x++) for (let y = c.y; y < c.y + c.h; y++) {
      assert.ok(!taken.has(`${x},${y}`), `${c.type} 重叠`)
      taken.add(`${x},${y}`)
    }
  }
})

test('不知道所属行业时，同组那一格换成公告且同样加入展台联动组 1', () => {
  const cells = stockContextCells('sz300750', null)
  assert.equal(cells[4].type, 'notice')
  assert.equal(cells[4].code, 'sz300750')
  assert.equal(cells[4].link, '1')
})
