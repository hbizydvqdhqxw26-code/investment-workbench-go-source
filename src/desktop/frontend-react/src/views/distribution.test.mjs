import assert from 'node:assert/strict'
import {changeDistribution, distributionAlert, distributionBinOf} from './distribution.ts'

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

eq(distributionBinOf(null), null, '未知涨幅不落任何档位')
eq(distributionBinOf(NaN), null, 'NaN 不落任何档位')
eq(distributionBinOf(-7.01), 0, '<-7 落第 0 档')
eq(distributionBinOf(-7), 1, '-7 落 [-7,-3) 档')
eq(distributionBinOf(0), 3, '0 落平盘第 3 档')
eq(distributionBinOf(3), 4, '3 落 (0,3] 档')
eq(distributionBinOf(7.01), 6, '>7 落第 6 档')

// 普通涨跌结构（如 24 只里 14 只跌，且无明显少数强票背离）：不触发警示
const normal = changeDistribution([
  ...Array(10).fill(1.2),
  ...Array(14).fill(-1.1),
])
eq(distributionAlert(normal, 0), null, '普通 14/24 下跌不给警示药丸')

// 分化背离（24 只里 15 只跌 >=60%，同时存在涨停或 >=2 只大涨 >3%）：触发结构警示
const diverged = changeDistribution([
  10, 5.2, 1.1, 0.8, 0.5, 0.2, 0, 0, 0,
  ...Array(15).fill(-1.5),
])
eq(distributionAlert(diverged, 1), '多数下跌（15/24）· 仍有强势股', '分化警示只陈述涨跌分布')

// 极端普跌（>=80% 下跌）
const broadDrop = changeDistribution([1.0, 0, ...Array(8).fill(-2.4)])
eq(distributionAlert(broadDrop, 0), '普跌（8/10 下跌）', '>=80% 下跌触发普跌警示')

// 小样本不触发
eq(distributionAlert(changeDistribution([10, -2, -3, -4, -5]), 1), null, '少于 6 只不触发阈值警示')

console.log(`PASS views.distribution: ${n} 条断言全部通过`)
