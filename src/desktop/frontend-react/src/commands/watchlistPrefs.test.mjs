import assert from 'node:assert/strict'
import {applyWidths, checkColumns, nextSort, WIDTH_MAX, WIDTH_MIN} from './watchlistPrefs.ts'

// 运行：node --experimental-strip-types src/commands/watchlistPrefs.test.mjs
// 对应 WB-AGENT-COMMAND-CEILING-FE：自选偏好的排序切换 / 列宽补丁 / 表头校验，
// 界面点击与模型调 watchlist.set* 走的就是这三个纯函数。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// 1. 排序：点表头与调命令同一套
eq(nextSort({sortKey: '', sortDir: 1}, 'pct'), {sortKey: 'pct', sortDir: 1}, '第一次点某列＝升序')
eq(nextSort({sortKey: 'pct', sortDir: 1}, 'pct'), {sortKey: 'pct', sortDir: -1}, '同一列再点＝反向')
eq(nextSort({sortKey: 'pct', sortDir: -1}, 'pct'), {sortKey: 'pct', sortDir: 1}, '再点回来＝升序')
eq(nextSort({sortKey: 'pct', sortDir: 1}, 'amount'), {sortKey: 'amount', sortDir: 1}, '换列从升序起（不沿用上一列的降序）')
eq(nextSort({sortKey: 'pct', sortDir: -1}, 'amount', -1), {sortKey: 'amount', sortDir: -1}, '显式 dir 不看当前状态')
eq(nextSort({sortKey: 'pct', sortDir: -1}, 'pct', 1), {sortKey: 'pct', sortDir: 1}, '显式 dir 优先于切换')
eq(nextSort({sortKey: 'pct', sortDir: -1}, ''), {sortKey: '', sortDir: 1}, '空 key＝回自选原始顺序')

// 2. 列宽：夹取、取整、null 删回默认、其它列不丢
{
  const cur = {name: 96, pct: 64}
  const r = applyWidths(cur, {pct: 120}, ['name', 'pct', 'price'])
  eq(r.next, {name: 96, pct: 120}, '只改给到的列，别的列原样')
  eq(r.prev, {name: 96, pct: 64}, 'prev 是改前那一份（撤销用）')
  eq(r.changed, true, '真的变了')
  eq(cur, {name: 96, pct: 64}, '不改传入的对象本身')
}
eq(applyWidths({}, {pct: WIDTH_MIN - 30}, ['pct']).next, {pct: WIDTH_MIN}, '小于下限夹到 40')
eq(applyWidths({}, {pct: WIDTH_MAX + 300}, ['pct']).next, {pct: WIDTH_MAX}, '大于上限夹到 420')
eq(applyWidths({}, {pct: 91.6}, ['pct']).next, {pct: 92}, '取整')
eq(applyWidths({name: 96, pct: 64}, {pct: null}, ['name', 'pct']).next, {name: 96}, 'null＝删掉该列，回默认宽')
{
  const r = applyWidths({name: 96}, {bogus: 100}, ['name'])
  eq(r.unknown, ['bogus'], '不认识的列单独报出')
  eq(r.next, {name: 96}, '不认识的列不写进去')
  eq(r.changed, false, '什么都没写＝没变')
}
eq(applyWidths({name: 96}, {name: 96}, ['name']).changed, false, '同一个宽度不算变化')
eq(applyWidths({}, {pct: NaN}, ['pct']).next, {}, '非有限数按 null 处理（回默认），不写 NaN')

// 3. 表头校验：去空白、去重、保序、未知列报出
eq(checkColumns(['name', ' pct '], ['name', 'pct']), {ok: ['name', 'pct'], unknown: []}, '去空白、保序')
eq(checkColumns(['pct', 'name', 'pct'], ['name', 'pct']).ok, ['pct', 'name'], '重复的只留第一次')
eq(checkColumns(['pct', 'nope'], ['name', 'pct']), {ok: ['pct'], unknown: ['nope']}, '未知列报出、已知的照收')
eq(checkColumns(['', '  '], ['pct']), {ok: [], unknown: []}, '空串忽略（命令据此判「至少要留一列」）')

console.log(`PASS commands.watchlistPrefs: ${n} 条断言全部通过`)
