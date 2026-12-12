import assert from 'node:assert/strict'
import {adjustLabel, daykPacketData} from './packet.ts'

// 运行：node --experimental-strip-types src/panels/dayk/packet.test.mjs
// 键表与 Go wb_kline 的 rows 同键（16 键，R-WB-066）；顺序也照 Go 的 map 字面量。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}
function same(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

const bar = {
  day: '2026-11-06', open: 10, close: 11, high: 12, low: 9,
  volume: 1234.5, amount: 678900, pct: 10, turnover: 2.5,
  openPct: 1.2, amp: 30, ma5: 10.5, ma10: 10.4, ma20: 10.3, ma30: 10.2, ma60: 10.1,
}
const d = {bars: [bar], source: 'eastmoney', adjust: 'qfq'}
const packet = daykPacketData('sh600519', d)

eq(packet.code, 'sh600519', 'code 原样')
eq(packet.adjust, 'qfq', 'adjust 原样')
eq(packet.source, '日K（前复权）·eastmoney', 'source 与 Go wb_kline 同格式')
same(Object.keys(packet.rows[0]), [
  'day', 'open', 'close', 'high', 'low', 'volume', 'amount', 'change_pct',
  'turnover', 'open_pct', 'amp', 'ma5', 'ma10', 'ma20', 'ma30', 'ma60',
], '行键表 16 键，顺序与 Go 一致')
eq(packet.rows[0].ma30, 10.2, 'ma30 进包')
eq(packet.rows[0].ma60, 10.1, 'ma60 进包')
eq(packet.rows[0].change_pct, 10, '页面 pct → 包 change_pct')
eq(packet.rows[0].open_pct, 1.2, '页面 openPct → 包 open_pct')

eq(daykPacketData('sh600519', null), null, '没有数据时包为 null')
eq(daykPacketData('sh600519', d, '周K').source, '周K（前复权）·eastmoney', '周K 包按周期写标题（WB-PORT-12）')
eq(daykPacketData('sh600519', d, '月K').source, '月K（前复权）·eastmoney', '月K 包按周期写标题')
eq(adjustLabel('qfq'), '前复权', 'qfq 标签')
eq(adjustLabel('hfq'), '后复权', 'hfq 标签')
eq(adjustLabel('none'), '不复权', 'none 标签')
eq(adjustLabel('unknown'), '口径未知', '未知口径不冒充前复权')
eq(daykPacketData('sh600519', {...d, adjust: 'unknown'}).source, '日K（口径未知）·eastmoney', '包里的口径未知照写')

console.log(`PASS dayk.packet: ${n} 条断言全部通过`)
