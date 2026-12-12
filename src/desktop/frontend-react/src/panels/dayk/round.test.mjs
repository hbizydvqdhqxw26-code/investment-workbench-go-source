import assert from 'node:assert/strict'
import {roundPct, roundPrice} from './round.ts'

// 运行：node --experimental-strip-types src/panels/dayk/round.test.mjs
// 与 Go wbKlineRows 的 rnd / math.Round 同口径：先乘 scale 再取整；负数半远离零。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

// 价格按 Go 口径四舍五入，包含复权产生的负价。
eq(roundPrice(2.6749999999999998, 2), 2.68, '二进制略低于 .5：Go rnd 得 2.68（toFixed 得 2.67）')
eq(roundPrice(2.675, 2), 2.68, '.5 分位向上')
eq(roundPrice(10.125, 3), 10.125, '三位品种原样')
eq(roundPrice(10.12, 2), 10.12, '整数分位不变')
eq(roundPrice(0.005, 2), 0.01, '小价格 .5 分位')
eq(roundPrice(-0.125, 2), -0.13, '负复权价格 .5 分位远离零')

// 百分数：参数是百分数值（如 -0.125 表示 -0.125%），半远离零（Go math.Round），
// JS Math.round 的负数半向 +∞ 要修正
eq(roundPct(0.125), 0.13, '正 .5 分位向上')
eq(roundPct(-0.125), -0.13, '负 .5 分位远离零（JS 原生会得 -0.12）')
eq(roundPct(-12.5), -12.5, '已是两位的百分数不变')
eq(roundPct(0), 0, '0 不变')

console.log(`PASS dayk.round: ${n} 条断言全部通过`)
