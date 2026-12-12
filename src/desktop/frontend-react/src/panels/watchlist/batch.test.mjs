import assert from 'node:assert/strict'
import {BATCH_MAX, parseBatchTokens, toInternal} from './batch.ts'

// 运行：node --experimental-strip-types src/panels/watchlist/batch.test.mjs
// 批量解析照搬复盘版：每行认 6 位代码，认不出代码才当名称；逗号/顿号/制表符再拆；去重、上限 200。
// 6 位代码补前缀的 normCode6 已并到 lib/format.ts（号段表只留 exchangeOf6 一份，WB-CODE-NORMALIZE-BJ），
// 它的断言在 src/lib/format.test.mjs 第 11 组。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

// 1. （原 normCode6 断言已移至 src/lib/format.test.mjs）

// 2. ts_code → 内部代码
eq(toInternal('600519.SH'), 'sh600519', '上交所')
eq(toInternal('000001.SZ'), 'sz000001', '深交所')
eq(toInternal('830799.BJ'), 'bj830799', '北交所')
eq(toInternal('00700.HK'), 'hk00700', '港股')
eq(toInternal('bad'), '', '认不出返回空串')

// 3. 复盘版的粘贴样例：代码行、名称行、带前缀、同花顺整行
const sample = '600000\n平安银行\nsh601318\n贵州茅台 600519 1680.00 +2.1%'
// sh601318 的 6 位数字前是字母、没有词边界，所以按「名称 token」保留，交给 normCode6 再认
eq(parseBatchTokens(sample).join('|'), '600000|平安银行|sh601318|600519', '整行只取 6 位代码，带前缀令牌保留')
eq(parseBatchTokens('600000\n600000\n600000').join('|'), '600000', '去重')
eq(parseBatchTokens('平安银行,万科A，贵州茅台、中国平安').join('|'), '平安银行|万科A|贵州茅台|中国平安', '逗号/顿号拆名称')
eq(parseBatchTokens('600519\t000001').join('|'), '600519|000001', '制表符拆代码')
eq(parseBatchTokens('  600519  ').join('|'), '600519', '两侧空白')
eq(parseBatchTokens('').length, 0, '空文本')
eq(parseBatchTokens('\n\n').length, 0, '只有空行')
// 同花顺一行里有价格和时间，不能把 1680.00 当代码
eq(parseBatchTokens('贵州茅台 600519 1680.00 +2.1%').join('|'), '600519', '整行只认 6 位')

// 4. 上限 200（复盘版同值）
const many = Array.from({length: 250}, (_, i) => String(600000 + i)).join('\n')
eq(parseBatchTokens(many).length, BATCH_MAX, '截到 200 个')

console.log(`PASS watchlist.batch: ${n} 条断言全部通过`)
