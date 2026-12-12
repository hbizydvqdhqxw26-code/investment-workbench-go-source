import assert from 'node:assert/strict'
import {
  CATEGORIES, COL_MAP, COLUMNS, DEFAULT_COLUMNS, addCategory, applyPresetCols, cellTone,
  colsFromKeys, formatCell, moveColumn, presetToast, removeCategory, removeColumn,
  sortKeyAfterCols, tableMinWidth, tableText, toggleColumn,
} from './columns.ts'

// 运行：node --experimental-strip-types src/panels/watchlist/columns.ops.test.mjs
// 表头浮层的纯逻辑：字段库、勾选/移除、整类增删、拖拽、预设过滤、排序回落、当前表头导出。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}
function same(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

const row = (p = {}) => ({
  code: 'sh600519', name: '贵州茅台', digits: 2,
  price: null, preClose: null, open: null, high: null, low: null,
  bidVolume: null, askVolume: null, change: null, pct: null, openPct: null,
  amplitude: null, bidRate: null, amount: null, volume: null, volumeRatio: null,
  addPrice: null, addTime: null, addReturn: null, date: null, time: null,
  provider: null, live: false, ...p,
})

// 1. 字段库只列 WatchRow 真有的 23 项；默认表头仍是原来 10 列
eq(COLUMNS.length, 23, '字段库 23 项')
eq(COLUMNS.map(c => c.key).join(','), [
  'name', 'code',
  'price', 'pct', 'change', 'open', 'high', 'low', 'preClose', 'openPct', 'amplitude',
  'bidRate', 'bidVolume', 'askVolume', 'amount', 'volume', 'volumeRatio',
  'addPrice', 'addTime', 'addReturn',
  'date', 'time', 'provider',
].join(','), '字段库顺序')
eq(new Set(COLUMNS.map(c => c.key)).size, 23, '字段 key 不重复')
eq(COLUMNS.every(c => !!c.title && !!c.src && !!COL_MAP[c.key]), true, '每列有标题/来源/映射')
eq(DEFAULT_COLUMNS.map(c => c.key).join(','), 'name,price,pct,openPct,amount,volume,volumeRatio,amplitude,bidRate,addReturn', '默认表头不变')
eq(CATEGORIES.map(c => c.key).join(','), 'all,base,quote,self,meta', '分类顺序')
eq(COLUMNS.filter(c => c.cat === 'quote').length, 15, '行情 15 列')
eq(COLUMNS.filter(c => c.cat === 'self').length, 3, '自选 3 列')
eq(COLUMNS.filter(c => c.cat === 'meta').length, 3, '元信息 3 列')
eq(COL_MAP.code.w, 74, '代码列宽（复盘版同）')
eq(COL_MAP.change.w, 58, '涨跌额列宽（复盘版同）')
eq(COL_MAP.change.kind, 'price', '涨跌额按价格格式')
eq(COL_MAP.open.w, 56, '今开列宽（复盘版同）')
eq(COL_MAP.addTime.title, '自选时间', '自选时间标题（复盘版同）')
eq(COL_MAP.addTime.w, 118, '自选时间列宽（复盘版同）')

// 2. 当前列的最小宽度：列少了就变窄，隐藏列宽度不影响
eq(tableMinWidth({}, [COL_MAP.name, COL_MAP.price]), 96 + 62 + 26, '两列最小宽')
eq(tableMinWidth({name: 120}, [COL_MAP.name, COL_MAP.price]), 120 + 62 + 26, '列宽替换')
eq(tableMinWidth({}, [COL_MAP.name]), 122, '一列最小宽')
eq(colsFromKeys(['name', 'nope', 'name', 'price']).map(c => c.key).join(','), 'name,price', '取列过滤未知/去重')

// 3. 勾选与移除；最后一列挡住
same(toggleColumn(['name', 'price'], 'pct'), {cols: ['name', 'price', 'pct'], blocked: false}, '勾选追加')
same(toggleColumn(['name', 'price', 'pct'], 'price'), {cols: ['name', 'pct'], blocked: false}, '取消勾选')
same(toggleColumn(['name'], 'name'), {cols: ['name'], blocked: true}, '最后一列不可取消')
same(toggleColumn(['name'], 'nope'), {cols: ['name'], blocked: false}, '未知列忽略')
same(removeColumn(['name', 'price'], 'name'), {cols: ['price'], blocked: false}, '移除列')
same(removeColumn(['name'], 'name'), {cols: ['name'], blocked: true}, '移除最后一列挡住')
same(removeColumn(['name'], 'price'), {cols: ['name'], blocked: false}, '移除不存在的列原样')

// 4. 整类增删
same(addCategory(['name'], 'base'), {cols: ['name', 'code'], blocked: false}, '整类加入基础')
const quoteAdded = addCategory(DEFAULT_COLUMNS.map(c => c.key), 'quote')
eq(quoteAdded.cols.length, 17, '默认 + 行情 = 17 列')
eq(quoteAdded.cols.slice(10).join(','), 'change,open,high,low,preClose,bidVolume,askVolume', '整类加入按字段库顺序补末尾')
eq(addCategory(quoteAdded.cols, 'quote').cols === quoteAdded.cols, true, '整类已全加入时原样')
same(removeCategory(DEFAULT_COLUMNS.map(c => c.key), 'quote'), {cols: ['name', 'addReturn'], blocked: false}, '整类移除行情')
same(removeCategory(['name', 'price'], 'all'), {cols: ['name', 'price'], blocked: true}, '整类移除到空挡住')
const noMeta = ['name', 'price']
eq(removeCategory(noMeta, 'meta').cols === noMeta, true, '本类未选时整类移除原样')

// 5. 拖拽重排：插到目标前，__end__ 放末尾；原地/未知原样
eq(moveColumn(['name', 'price', 'pct'], 'name', 'pct').join(','), 'price,name,pct', '拖到目标前')
eq(moveColumn(['name', 'price', 'pct'], 'pct', 'name').join(','), 'pct,name,price', '从后往前')
eq(moveColumn(['name', 'price', 'pct'], 'name', '__end__').join(','), 'price,pct,name', '放到末尾')
const sameCols = ['name', 'price']
eq(moveColumn(sameCols, 'name', 'name') === sameCols, true, '原地不动原样')
eq(moveColumn(sameCols, 'name', 'nope') === sameCols, true, '未知目标原样')
eq(moveColumn(sameCols, 'price', '__end__') === sameCols, true, '已在末尾原样')

// 6. 预设过滤与跳过提示
const known = COLUMNS.map(c => c.key)
same(applyPresetCols(['price', 'nope', 'name', 'price'], known), {cols: ['price', 'name'], skipped: 1}, '未知列跳过、重复忽略')
same(applyPresetCols(['nope', 'p2'], known), {cols: [], skipped: 2}, '全不可用返回空')
same(applyPresetCols(['name'], known), {cols: ['name'], skipped: 0}, '全可用')
eq(presetToast(5, 0), '已应用 5 列', '全可用提示')
eq(presetToast(5, 2), '已应用 5 列，另 2 列待接入', '有跳过提示')
eq(presetToast(0, 3), '这个预设的列都还没接上数据', '全不可用提示')

// 7. 排序回落：被移除的排序键不能留着
eq(sortKeyAfterCols(['name', 'price'], 'price'), 'price', '排序键仍在')
eq(sortKeyAfterCols(['name', 'price'], 'pct'), '', '排序键被移除')
eq(sortKeyAfterCols(['name'], ''), '', '本来未排序')

// 8. 当前表头导出（制表符 + 表头），名称缺了用代码
const r = row({name: '贵州茅台', price: 1680, pct: 2.345, amount: 123450000, date: '2026-11-08'})
const exportCols = [COL_MAP.name, COL_MAP.code, COL_MAP.price, COL_MAP.pct]
eq(tableText([r], exportCols), '名称\t代码\t现价\t涨幅\n贵州茅台\tsh600519\t1680.0\t+2.35%', '当前表头导出')
eq(tableText([row({name: null})], [COL_MAP.name]), '名称\nsh600519', '名称缺了用代码')
eq(tableText([], exportCols), '名称\t代码\t现价\t涨幅', '空表只出表头')
eq(tableText([r], []), '', '没有列不出文本')

// 9. 新字段格式：涨跌额/开高低/日期/来源/委买量
eq(formatCell(COL_MAP.change, -1.2), '-1.20', '涨跌额两位')
eq(formatCell(COL_MAP.open, 12.3), '12.30', '今开价格两位')
eq(formatCell(COL_MAP.preClose, 1680), '1680.0', '昨收 ≥1000 一位')
eq(formatCell(COL_MAP.bidVolume, 12345), '1.23万手', '委买量万手')
eq(formatCell(COL_MAP.date, '2026-11-08'), '2026-11-08', '日期文本')
eq(formatCell(COL_MAP.provider, null), '—', '来源未知')
eq(cellTone(COL_MAP.change, 1.2), 'text-up', '涨跌额正=up')
eq(cellTone(COL_MAP.change, -1.2), 'text-down', '涨跌额负=down')
eq(cellTone(COL_MAP.change, 0), 'text-flat', '真实 0 = 平色')
eq(cellTone(COL_MAP.change, null), 'text-faint', '未知 = 三级文字色，不并成平')
eq(cellTone(COL_MAP.preClose, 1), '', '昨收不上色')

console.log(`PASS watchlist.columns.ops: ${n} 条断言全部通过`)
