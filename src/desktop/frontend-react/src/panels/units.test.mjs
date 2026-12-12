import assert from 'node:assert/strict'
import {levelVolumeToHands, volumeSharesToHands} from './orderbook/units.ts'
import {ampOf} from './dayk/amp.ts'
import {fmtLots} from '../lib/format.ts'

// 运行：node --experimental-strip-types src/panels/units.test.mjs
// H6：五档量统一为手，日K振幅与页面/Go 同口径。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

// 腾讯原始申报就是手：不再除 100
eq(levelVolumeToHands(751, '腾讯'), 751, '腾讯五档原样')
eq(levelVolumeToHands(0, '腾讯'), 0, '腾讯真实 0')
// 新浪原始申报是股：除 100 成手
eq(levelVolumeToHands(75100, '新浪'), 751, '新浪股→手')
// 未知单位不猜
eq(levelVolumeToHands(751, ''), null, '未知数据商')
eq(levelVolumeToHands(751, '其他'), null, '未识别数据商')
eq(levelVolumeToHands(null, '腾讯'), null, '这一档没有量')

// 顶层成交量：股 → 手，与 Go WatchQuote.Volume 同算法
eq(volumeSharesToHands(41_000_000), 410_000, '成交股数→手')
eq(volumeSharesToHands(0), 0, '真实 0 不丢')
eq(volumeSharesToHands(null), null, '未知仍是 null')

// 页面五档量已经是手：只做千分位，不能再除 100
eq(fmtLots(751), '751', '手数原样显示')
eq(fmtLots(1000), '1,000', '千分位')
eq(fmtLots(0), '0', '真实 0')
eq(fmtLots(null), '—', '未知仍是 —')

// 振幅：两位小数；首根按开盘兜底；未知不写 0
eq(ampOf(10.3, 10.0, 10.2), 2.94, '常规振幅')
eq(ampOf(10.3, 10.0, 10.0), 3, '首根按开盘兜底')
eq(ampOf(10.3, 10.0, 10.2), 2.94, '四舍五入两位')
eq(ampOf(10.3, 10.0, null), null, '没有前收')
eq(ampOf(10.3, 10.0, 0), null, '前收为 0 不当分母')

console.log(`PASS units: ${n} 条断言全部通过`)
