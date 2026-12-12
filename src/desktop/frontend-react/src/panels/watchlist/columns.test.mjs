import assert from 'node:assert/strict'
import {
  DEFAULT_COLUMNS, COL_MAP, cellTone, formatCell, minColumnWidth, sortRows, sortValue, tableMinWidth,
} from './columns.ts'

// 运行：node --experimental-strip-types src/panels/watchlist/columns.test.mjs
// 表头列序/列宽/格式与复盘版 P0_DEFAULT 逐条对齐；未知一律 '—'，真实 0 不写成未知。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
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

// 1. 默认表头：列、列序、标题、默认宽（复盘版 P0_DEFAULT）
eq(DEFAULT_COLUMNS.map(c => c.key).join(','), 'name,price,pct,openPct,amount,volume,volumeRatio,amplitude,bidRate,addReturn', '列序')
eq(DEFAULT_COLUMNS.map(c => c.title).join(','), '名称,现价,涨幅,开盘涨幅,成交额,成交量,量比,振幅,委比,自选收益', '标题')
eq(DEFAULT_COLUMNS.map(c => c.w).join(','), '96,62,64,70,70,70,52,58,56,70', '默认列宽')
eq(DEFAULT_COLUMNS[0].align, 'left', '名称左对齐')
eq(DEFAULT_COLUMNS.slice(1).every(c => c.align === 'right'), true, '其余右对齐')

// 2. 表体最小宽度：列宽合计 + 26（复盘版 22px 多选列 + 4px 余量，本卡不做多选但保留 694）
eq(tableMinWidth({}), 694, '默认最小宽 694')
eq(tableMinWidth({name: 120, price: 100}), 694 - 96 - 62 + 120 + 100, '拖过的列宽替换默认值')
// 数字列拖不出声明宽度（规范 §4.1 第 5 条）：存量偏好里的小于下限，也算回下限
eq(minColumnWidth(COL_MAP.price), 62, '现价的下限＝声明宽 62')
eq(minColumnWidth(COL_MAP.amount), 70, '成交额的下限＝声明宽 70')
eq(minColumnWidth(COL_MAP.name), 64, '名称列守 64（规范 §4 第 1 条）')
eq(minColumnWidth(COL_MAP.code), 40, '其它文本列仍可拖到 40（截断有 title 兜底）')
eq(tableMinWidth({price: 40, name: 10}), 694 - 62 - 96 + 62 + 64, '偏好里的 40/10 被下限兜回 62/64')

// 3. 价格：≥1000 只留 1 位（复盘版同）
eq(formatCell(COL_MAP.price, 12.3), '12.30', '价格两位')
eq(formatCell(COL_MAP.price, 1680), '1680.0', '价格 ≥1000 一位')
eq(formatCell(COL_MAP.price, 0), '0.00', '真实 0 照常显示')
eq(formatCell(COL_MAP.price, null), '—', '价格未知')
eq(formatCell(COL_MAP.price, undefined), '—', '价格 undefined')

// 4. 涨幅：带符号两位 + %
eq(formatCell(COL_MAP.pct, 2.346), '+2.35%', '正涨幅带 +')
eq(formatCell(COL_MAP.pct, -1.2), '-1.20%', '负涨幅')
eq(formatCell(COL_MAP.pct, 0), '0.00%', '平盘不带符号')
eq(formatCell(COL_MAP.pct, null), '—', '涨幅未知')

// 5. 成交额：亿/万/整数；成交量：万手
eq(formatCell(COL_MAP.amount, 123450000), '1.23亿', '成交额亿')
eq(formatCell(COL_MAP.amount, 50000000), '5000万', '不足一亿换万')
eq(formatCell(COL_MAP.amount, 12000), '1万', '成交额万')
eq(formatCell(COL_MAP.amount, 5678), '5678', '小额整数')
eq(formatCell(COL_MAP.volume, 12345), '1.23万手', '成交量万手')
eq(formatCell(COL_MAP.volume, 9999), '9999手', '不足一万手原样')
eq(formatCell(COL_MAP.volume, 10000), '1.00万手', '整一万手')

// 6. 量比：≥1000 取整，其余两位
eq(formatCell(COL_MAP.volumeRatio, 1234.5), '1235', '量比大数取整')
eq(formatCell(COL_MAP.volumeRatio, 12.346), '12.35', '量比两位')
eq(formatCell(COL_MAP.volumeRatio, null), '—', '量比未知')

// 7. 排序取值：未知 null，0 是有效值，文本原样
eq(sortValue(COL_MAP.pct, row({pct: null})), null, '未知 null')
eq(sortValue(COL_MAP.price, row({price: 0})), 0, '0 不按未知')
eq(sortValue(COL_MAP.name, row({name: '平安银行'})), '平安银行', '文本取值')

// 8. 涨跌色：未知与真实 0 都是「平」，正负走 up/down
eq(cellTone(COL_MAP.pct, 1), 'text-up', '正=up')
eq(cellTone(COL_MAP.pct, -1), 'text-down', '负=down')
eq(cellTone(COL_MAP.pct, 0), 'text-flat', '0=flat')
eq(cellTone(COL_MAP.pct, null), 'text-faint', '未知=faint（规范 §3：不与真实 0 的平色合并）')
eq(cellTone(COL_MAP.price, 1), '', '无 tone 的列不上色')

// 9. 排序：未知值永远排最后，升降序都一样
const a = row({code: 'a', pct: -2})
const b = row({code: 'b', pct: 1})
const c = row({code: 'c', pct: null})
eq(sortRows([c, b, a], 'pct', 1).map(r => r.code).join(''), 'abc', '升序未知最后')
eq(sortRows([c, a, b], 'pct', -1).map(r => r.code).join(''), 'bac', '降序未知最后')

// 10. 文本按中文拼音序（复盘版 localeCompare('zh-CN')）
const z = row({code: 'z', name: '贵州茅台'})
const n2 = row({code: 'n', name: '宁德时代'})
const p = row({code: 'p', name: '平安银行'})
eq(sortRows([p, z, n2], 'name', 1).map(r => r.code).join(''), 'znp', '中文升序')
eq(sortRows([p, z, n2], 'name', -1).map(r => r.code).join(''), 'pnz', '中文降序')

// 11. 不认识的排序列原样返回；排序不改原数组
const src = [b, a]
eq(sortRows(src, 'nope', 1), src, '未知列原样')
const sorted = sortRows(src, 'pct', 1)
eq(sorted === src, false, '返回新数组')
eq(src[0].code, 'b', '原数组未被改')

console.log(`PASS watchlist.columns: ${n} 条断言全部通过`)
