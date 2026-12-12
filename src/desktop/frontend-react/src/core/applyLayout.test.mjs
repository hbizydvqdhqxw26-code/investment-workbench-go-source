import assert from 'node:assert/strict'
import {COLS, planApplyLayout} from './applyLayout.ts'

// 运行：node --experimental-strip-types src/core/applyLayout.test.mjs
// 一条命令铺一屏（R-WB-172）：cells 是目标布局的全集——显式 i 复用、其余按顺序带入、带完不够的新建、
// 没被带上的删除；几何/类型不合法整份不落，并点名第几格。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}
function ok(v, msg) {
  assert.ok(v, msg)
  n++
}

const cells12 = () =>
  Array.from({length: 12}, (_, k) => ({x: (k % 4) * 3, y: Math.floor(k / 4) * 8, w: 3, h: 8, type: 'orderbook'}))

/** 命令层给的构造：这里只验几何与增删，所以 type/params 照抄，不碰注册表 */
const panelFor = (id, cell, base) => ({...(base ?? {link: '1'}), id, type: cell.type ?? null, params: cell.type ? (cell.params ?? {}) : {}})
const mk = () => {
  let k = 0
  return () => `new${++k}`
}
const plan = (items, panels, cells, known = ['orderbook']) => planApplyLayout({items, panels, cells, knownTypes: known, makeId: mk(), panelFor})

// 1. 空画布铺 12 格：全新建，几何按 cells，顺序不变
{
  const r = plan([], {}, cells12())
  eq(r.ok, true, '空画布能铺开')
  eq(r.items.length, 12, '12 个容器')
  eq(r.create.length, 12, '12 个都是新建')
  eq(r.update.length, 0, '没有复用的')
  eq(r.removed, [], '没有要删的')
  eq(r.items.map(it => [it.x, it.y, it.w, it.h]), cells12().map(c => [c.x, c.y, c.w, c.h]), '几何与 cells 一一对应')
  eq(new Set(r.items.map(it => it.i)).size, 12, 'id 互不相同')
  eq(r.create.every(p => p.type === 'orderbook'), true, '类型都落上了')
}

// 2. 复用：给了 i 且在当前布局里 → 同一个 id 改几何与类型
{
  const items = [{i: 'a'}, {i: 'b'}]
  const panels = {a: {id: 'a', type: null}, b: {id: 'b', type: 'watchlist', params: {}}}
  const r = plan(items, panels, [
    {i: 'a', x: 0, y: 0, w: 6, h: 12, type: 'orderbook'},
    {i: 'b', x: 6, y: 0, w: 6, h: 12, type: 'watchlist'},
  ], ['orderbook', 'watchlist'])
  eq(r.items.map(it => it.i), ['a', 'b'], '显式 i 原样复用')
  eq(r.create, [], '没有新建')
  eq(r.update.map(p => p.id), ['a'], '只有 a 变了（b 类型没动）')
  eq(r.update[0].type, 'orderbook', 'a 换成新类型')
  eq(r.removed, [], '两个都用上了，没有删除')
}

// 3. 按顺序带入：不给 i → 现有容器按数组顺序填入前 N 格，带完还不够的新建
{
  const items = [{i: 'a'}, {i: 'b'}]
  const panels = {a: {id: 'a', type: 'orderbook'}, b: {id: 'b', type: 'orderbook'}}
  const r = plan(items, panels, [
    {x: 0, y: 0, w: 6, h: 12},
    {x: 6, y: 0, w: 6, h: 12},
    {x: 0, y: 12, w: 12, h: 12},
  ], ['orderbook'])
  eq(r.items.map(it => it.i), ['a', 'b', 'new1'], '前两格带入现有容器，第三格新建')
  eq(r.create.length, 1, '新建 1 个')
  eq(r.removed, [], '都带上了')
  // 省略 type = 空白容器：两个旧容器的组件被清掉，要报出来
  eq(r.cleared, ['a', 'b'], '省略 type 的复用容器组件被清成空白，计入 cleared')
}

// 4. 删除：cells 比现有容器少 → 多出来的进 removed
{
  const items = [{i: 'a'}, {i: 'b'}, {i: 'c'}]
  const panels = {a: {id: 'a', type: null}, b: {id: 'b', type: null}, c: {id: 'c', type: null}}
  const r = plan(items, panels, [{x: 0, y: 0, w: 12, h: 24}])
  eq(r.items.map(it => it.i), ['a'], '第一格带走 a')
  eq(r.removed, ['b', 'c'], 'b、c 被移除')
}

// 5. 显式 i 优先：先认所有给了 i 的格子，再从剩下的容器按顺序补
{
  const items = [{i: 'a'}, {i: 'b'}, {i: 'c'}]
  const panels = Object.fromEntries(items.map(({i}) => [i, {id: i, type: null}]))
  const r = plan(items, panels, [
    {i: 'c', x: 0, y: 0, w: 6, h: 12},
    {x: 6, y: 0, w: 6, h: 12},
  ])
  eq(r.items.map(it => it.i), ['c', 'a'], '第 1 格按 i 拿 c，第 2 格再按顺序拿 a')
  eq(r.removed, ['b'], 'b 没被用上')
}

// 6. 同一个 i 给两次：第二次当成没给（按顺序带入别的容器），不会有两格共用一个 id
{
  const items = [{i: 'a'}, {i: 'b'}]
  const panels = {a: {id: 'a', type: null}, b: {id: 'b', type: null}}
  const r = plan(items, panels, [
    {i: 'a', x: 0, y: 0, w: 6, h: 24},
    {i: 'a', x: 6, y: 0, w: 6, h: 24},
  ])
  eq(r.ok, true, '重复 i 不报错')
  eq(r.items.map(it => it.i), ['a', 'b'], '第二格落到另一个现有容器')
  eq(new Set(r.items.map(it => it.i)).size, 2, 'id 不重复')
}

// 7. 坏几何整份不落，并说清第几格
{
  const bad = [
    [{x: 0, y: 0, w: 6, h: 24}, {x: 6, y: 20, w: 6, h: 8}], // 纵向不再设上限 → 合法
    [{x: 0, y: 0, w: 6, h: 12}, {x: 3, y: 6, w: 6, h: 12}], // 重叠
    [{x: 0, y: 0, w: 0, h: 12}], // w=0
    [{x: 0, y: 0, w: 6, h: 0}], // h=0
    [{x: 8, y: 0, w: 6, h: 12}], // 越过 12 列
    [{x: -1, y: 0, w: 6, h: 12}], // 负坐标
    [{x: 0.5, y: 0, w: 6, h: 12}], // 非整数
    [{x: 0, y: 0, w: 6, h: 12}, {x: 6, y: 0, w: 6, h: 12, type: 'nope'}], // 未注册组件
    [{x: 0, y: 0, w: 6, h: 12, code: 'sh600519'}], // 空白容器带 code
  ]
  for (const case_ of bad) {
    const r = plan([], {}, case_)
    if (r.ok) {
      // 唯一合法的那条：y=20 h=8 → 28 行（R-WB-168 之后纵向不设上限）
      ok(case_.length === 2 && case_[1].y === 20, `这一例应当失败：${JSON.stringify(case_)}`)
      continue
    }
    ok(/^第 \d+ 格/.test(r.reason), `失败原因点名第几格：${r.reason}`)
  }
  const overlap = plan([], {}, [{x: 0, y: 0, w: 6, h: 12}, {x: 3, y: 6, w: 6, h: 12}])
  eq(overlap.ok, false, '重叠被拒')
  ok(/第 1 格与第 2 格重叠/.test(overlap.reason), `重叠说清是哪两格：${overlap.reason}`)
  const wide = plan([], {}, [{x: 0, y: 0, w: 6, h: 12}, {x: 8, y: 0, w: 6, h: 12}])
  ok(/第 2 格/.test(wide.reason), `越列点名第 2 格：${wide.reason}`)
}

// 8. cells 为空：直接拒绝（否则等于把整张画布删空）
{
  const r = plan([{i: 'a'}], {a: {id: 'a', type: null}}, [])
  eq(r.ok, false, '空 cells 被拒')
  ok(/不能为空/.test(r.reason), `说清为什么：${r.reason}`)
}

// 9. 固定证券：给了 code 就 link='none' 并写 symbol；没给 code 的复用容器保留原来的联动组与标的
{
  let k = 0
  const build = (id, cell, base) => {
    const p = {...(base ?? {link: '1'}), id, type: cell.type ?? null, params: cell.type ? (cell.params ?? {}) : {}}
    if (cell.type && cell.code) { p.link = 'none'; p.symbol = {code: cell.code} }
    return p
  }
  const r = planApplyLayout({
    items: [{i: 'a'}, {i: 'b'}],
    panels: {a: {id: 'a', type: 'orderbook', params: {}, link: '2', symbol: {code: 'sz000001', name: '平安银行'}}, b: {id: 'b', type: null}},
    cells: [
      {i: 'a', x: 0, y: 0, w: 6, h: 24, type: 'orderbook', params: {tab: 'depth'}},
      {x: 6, y: 0, w: 6, h: 24, type: 'orderbook', code: 'sh600519'},
    ],
    knownTypes: ['orderbook'],
    makeId: () => `n${++k}`,
    panelFor: build,
  })
  eq(r.ok, true, '固定证券那例能落')
  const a = r.update.find(p => p.id === 'a')
  eq(a.link, '2', '没给 code 的复用容器保留原联动组')
  eq(a.symbol.code, 'sz000001', '固定标的也保留')
  const b = r.update.find(p => p.id === 'b')
  eq(b.link, 'none', '给了 code 的容器退出联动组')
  eq(b.symbol.code, 'sh600519', '写进固定标的')
}

// 10. 只改几何（type 全给成原样）不算数据损失：cleared 为空
{
  const items = [{i: 'a'}, {i: 'b'}]
  const panels = {a: {id: 'a', type: 'orderbook', params: {}}, b: {id: 'b', type: 'watchlist', params: {}}}
  const r = plan(items, panels, [
    {x: 0, y: 0, w: 6, h: 12, type: 'orderbook'},
    {x: 6, y: 0, w: 6, h: 12, type: 'watchlist'},
  ], ['orderbook', 'watchlist'])
  eq(r.cleared, [], '组件没被清空')
  eq(r.removed, [], '没有删除')
  eq(r.items.map(it => it.i), ['a', 'b'], '容器复用')
}

// 11. 横向固定 12 列：12 列铺满合法，13 列越界
{
  const full = plan([], {}, [{x: 0, y: 0, w: COLS, h: 24}])
  eq(full.ok, true, '12 列整宽合法')
  const over = plan([], {}, [{x: 1, y: 0, w: COLS, h: 24}])
  eq(over.ok, false, '13 列越界被拒')
}

console.log(`PASS applyLayout: ${n} 条断言全部通过`)
