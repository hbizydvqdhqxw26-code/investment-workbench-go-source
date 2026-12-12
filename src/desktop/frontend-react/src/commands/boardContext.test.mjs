import assert from 'node:assert/strict'
import test from 'node:test'
import {boardContextCells} from './boardContext.ts'

// 运行：node --experimental-strip-types --test src/commands/boardContext.test.mjs

test('板块看板只用现有组件：分时、资金流向、成分股；格子在 12 列内互不重叠且全部加入展台独立联动组 1', () => {
  const cells = boardContextCells('BK0477', '酿酒行业', 'concept')
  assert.deepEqual(cells.map(c => c.type), ['minute', 'fundflow', 'constituents'])
  assert.ok(cells.every(c => c.link === '1'), '板块看板全部组件默认加入展台独立联动组 1')
  assert.equal(cells[0].code, 'BK0477')
  assert.deepEqual(cells[1].params, {tab: 'concept', sel: 'BK0477', selName: '酿酒行业'})
  assert.equal(boardContextCells('BK1', '', 'industry')[1].params.tab, 'sector')
  assert.deepEqual(cells[2].params, {bk: 'BK0477', name: '酿酒行业', view: 'overlay'})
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

test('同花顺板块看板的分时、日线和资金共用原生板块代码', () => {
  for (const [input, code, kind] of [
    [' 881121.ti ', '881121.TI', 'industry'],
    ['886042.TI', '886042.TI', 'concept'],
  ]) {
    const cells = boardContextCells(input, code, kind)
    assert.deepEqual(cells.map(cell => [cell.type, cell.code ?? cell.params?.sel]), [['minute', code], ['dayk', code], ['fundflow', code]])
    assert.deepEqual(cells[1].params, {klt: '101', adjust: 'none'})
    assert.deepEqual(cells[2].params, {tab: kind === 'concept' ? 'concept' : 'sector', sel: code, selName: code})
  }
})
