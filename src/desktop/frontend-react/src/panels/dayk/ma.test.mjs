import assert from 'node:assert/strict'
import {maSeries} from './ma.ts'

// 运行：node --experimental-strip-types src/panels/dayk/ma.test.mjs
// 口径同 Go wbKlineRows 的 ma()：不足 N 根 null，第 N 根起取最近 N 根收盘均值；
// 求和顺序也必须同 Go（增量滑窗），否则 .5 分位会差 0.01。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}
function same(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// 与 Go 的 rnd 同一套：math.Round(v*scale)/scale
const r2 = (v) => Math.round(v * 100) / 100

// 60 根收盘 1..60：ma30[29] = mean(1..30) = 15.5，ma60[59] = mean(1..60) = 30.5，
// 末根 ma30[59] = mean(31..60) = 45.5；不足 N 根为 null。
const closes = Array.from({length: 60}, (_, i) => i + 1)
const ma5 = maSeries(closes, 5, Number)
const ma30 = maSeries(closes, 30, Number)
const ma60 = maSeries(closes, 60, Number)
eq(ma30.length, 60, '序列与收盘等长')
eq(ma30[28], null, '第 29 根 ma30 应为 null（只有 29 根）')
eq(ma30[29], 15.5, '第 30 根 ma30 = 15.5')
eq(ma60[58], null, '第 59 根 ma60 应为 null（只有 59 根）')
eq(ma60[59], 30.5, '第 60 根 ma60 = 30.5')
eq(ma30[59], 45.5, '末根 ma30 只含 31..60')
eq(ma5[3], null, '不足 5 根 ma5 为 null')
eq(ma5[4], 3, '第 5 根 ma5 = 3')

// 取整由调用方给：与投影的 round（价格位数）共用同一个函数，不外算一套
eq(maSeries([1, 2, 4], 3, r2)[2], 2.33, '2.333… 按两位取整为 2.33')
eq(maSeries([1, 2, 4], 3, Math.round)[2], 2, '整数品种按 Math.round')
same(maSeries([1, 2, 4], 0, Number), [null, null, null], 'n<=0 全为 null')
same(maSeries([], 5, Number), [], '空序列为空')

// 半分级回归（Go math.Round 口径）：2.67×5 + 2.68×5 的 ma10，
// 二进制均值略低于 2.675，toFixed 会得 2.67，Go 的 rnd 得 2.68。
const half = [2.67, 2.67, 2.67, 2.67, 2.67, 2.68, 2.68, 2.68, 2.68, 2.68]
eq(maSeries(half, 10, r2)[9], 2.68, '半分级按 Go rnd 得 2.68（toFixed 会得 2.67）')

// 求和顺序回归：增量滑窗与「每窗重算」在这一组上差 0.01（Go 用增量滑窗，得 18.97）。
const drift = [10.91, 23.96, 23.45, 23.69, 15.29, 23.55, 5.68, 24.59, 21.43, 16.2, 11.81, 19.02]
eq(maSeries(drift, 10, r2)[10], 18.97, '增量滑窗与 Go 同序（每窗重算会得 18.96）')

console.log(`PASS dayk.ma: ${n} 条断言全部通过`)
