import assert from 'node:assert/strict'
import {formatMeterTokens, meterPercent, meterTooltip, meterAriaLabel, meterVisible} from './contextMeter.ts'

// 运行：node --experimental-strip-types src/ai/contextMeter.test.mjs
// R-WB-052：余量环的文案与百分比。数字只来自 Go 的 used / limit，这里只负责显示形态。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

// 1. token 格式：≥1000 一位小数 k；<1000 原样
eq(formatMeterTokens(5200), '5.2k', '5200 → 5.2k')
eq(formatMeterTokens(12000), '12.0k', '12000 → 12.0k')
eq(formatMeterTokens(999), '999', '999 原样')
eq(formatMeterTokens(1000), '1.0k', '1000 → 1.0k')
eq(formatMeterTokens(127800), '127.8k', '127800 → 127.8k')
eq(formatMeterTokens(-5), '0', '负数按 0，不显示负用量')
eq(formatMeterTokens(Number.NaN), '0', 'NaN 按 0')

// 2. 百分比夹 0–100，四舍五入
eq(meterPercent(4952, 12000), 41, '会话刚开始 4952/12000 → 41%')
eq(meterPercent(5200, 12000), 43, '正常一轮 5200/12000 → 43%')
eq(meterPercent(11500, 12000), 96, '接近上限 → 96%')
eq(meterPercent(13000, 12000), 100, '超过上限夹到 100')
eq(meterPercent(-1, 12000), 0, '负数夹到 0')
eq(meterPercent(100, 0), 0, '没有上限按 0')

// 3. 悬停与 aria 文案逐字
eq(meterTooltip(5200, 12000), '上下文 5.2k / 12.0k (43%)', '悬停小条')
eq(meterAriaLabel(5200, 12000), '上下文已用 5.2k，上限 12.0k，占 43%', 'aria 文案')

// 4. 无数据不画环
eq(meterVisible(undefined, 12000), false, '没有 used 不画')
eq(meterVisible(5200, undefined), false, '没有 limit 不画')
eq(meterVisible(5200, 0), false, 'limit=0 不画')
eq(meterVisible(0, 12000), true, '真实 0 可以画（有数据）')

// 5. 不出现压缩明细类字样（R-WB-052：前端只给余量，不透出压了什么/压了多少）
for (const s of [meterTooltip(5200, 12000), meterAriaLabel(5200, 12000)]) {
  eq(/压缩|清理|裁剪|摘要/.test(s), false, '余量文案不含压缩明细：' + s)
}

console.log(`PASS contextMeter: ${n} 条断言全部通过`)
