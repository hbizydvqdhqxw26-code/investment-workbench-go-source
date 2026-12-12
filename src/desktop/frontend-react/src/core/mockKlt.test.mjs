import assert from 'node:assert/strict'
import {aggregateBars, mockKltOf, periodKeyOf} from './mockKlt.ts'

// 运行：node --experimental-strip-types src/core/mockKlt.test.mjs
// 对应 WB-MOCK-KLT-FIXTURE-FE 验收：开发预览点「周」「月」不再拿日线冒充（R-WB-062）。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// 1. klt 归一：只认 101/102/103，别的一律按日线（与 panels/dayk/period.ts 的 periodOf 兜底一致）
eq(mockKltOf('101'), '101', '日线原样')
eq(mockKltOf('102'), '102', '周线')
eq(mockKltOf('103'), '103', '月线')
eq(mockKltOf(102), '102', '数字 102 也认（Go 侧可能传 int）')
eq(mockKltOf(103), '103', '数字 103 也认')
eq(mockKltOf(' 102 '), '102', '前后空格不影响')
eq(mockKltOf('60'), '101', '60 分钟线：mock 不认，按日线（卡面 d 条）')
eq(mockKltOf(60), '101', '数字 60 同理')
eq(mockKltOf(''), '101', '空串按日线')
eq(mockKltOf(null), '101', 'null 按日线')
eq(mockKltOf(undefined), '101', 'undefined 按日线')
eq(mockKltOf({klt: 102}), '101', '对象不炸，按日线')
eq(mockKltOf('104'), '101', '未知值按日线')

// 2. 周期键：周 = 该周周一；月 = YYYY-MM；日线 = 原 day
eq(periodKeyOf('2026-11-06', '102'), '2026-11-02', '周五归到本周一（2026-11-02）')
eq(periodKeyOf('2026-11-02', '102'), '2026-11-02', '周一就是它自己')
eq(periodKeyOf('2026-11-04', '102'), '2026-11-02', '周中归本周一')
eq(periodKeyOf('2026-11-08', '102'), '2026-11-02', '周日归本周一（不是下周一）')
eq(periodKeyOf('2026-11-09', '102'), '2026-11-09', '下周一开新周')
eq(periodKeyOf('2026-01-01', '102'), '2025-12-29', '跨年也按周一归（2026-01-01 是周四）')
eq(periodKeyOf('2026-11-06', '103'), '2026-11', '月键到月')
eq(periodKeyOf('2026-01-01', '103'), '2026-01', '跨年不出错')
eq(periodKeyOf('2026-11-06', '101'), '2026-11-06', '日线不改 day')
eq(periodKeyOf('乱七八糟', '102'), '乱七八糟', '认不出的 day 原样返回，不炸')

// 3. 聚合：开取首、收取末、高取最大、低取最小、量额换手求和；day 取该周期最后一个交易日
const bar = (day, open, close, high, low, volume, amount, turnoverRate) => ({
  day, open, close, high, low, volume, amount, changePercent: '', changeValue: '', amplitude: '', turnoverRate,
})
// 2026-11-02（一）~ 11-06（五）一周，再加 11-09（一）~ 11-10（二）一周
const weekDays = [
  bar('2026-11-02', '10.00', '10.20', '10.30', '9.90', '1000', '10200', '1.00'),
  bar('2026-11-03', '10.20', '10.10', '10.40', '10.00', '2000', '20300', '2.00'),
  bar('2026-11-04', '10.10', '10.60', '10.70', '10.05', '3000', '31500', '3.00'),
  bar('2026-11-05', '10.60', '10.50', '10.80', '10.40', '4000', '42800', '4.00'),
  bar('2026-11-06', '10.50', '10.90', '11.00', '10.45', '5000', '54500', '5.00'),
  bar('2026-11-09', '10.90', '11.00', '11.20', '10.80', '6000', '66000', '6.00'),
  bar('2026-11-10', '11.00', '11.30', '11.40', '10.95', '7000', '79100', '7.00'),
]
const weeks = aggregateBars(weekDays, '102')
eq(weeks.length, 2, '7 个交易日折成 2 周')
eq(weeks[0].day, '2026-11-06', '周 bar 的 day 是该周最后一个交易日（周五）')
eq(weeks[0].open, '10.00', '周开 = 周一开')
eq(weeks[0].close, '10.90', '周收 = 周五收')
eq(weeks[0].high, '11.00', '周高 = 周内最高')
eq(weeks[0].low, '9.90', '周低 = 周内最低')
eq(weeks[0].volume, '15000', '周量 = 求和')
eq(weeks[0].amount, '159300', '周额 = 求和')
eq(weeks[0].turnoverRate, '15.00', '周换手 = 求和')
eq(weeks[0].changePercent, '9.00', '第一根涨跌幅以自身开盘为基准：10.00 → 10.90 = +9.00%')
eq(weeks[0].changeValue, '0.90', '涨跌额 = 收 − 基准')
eq(weeks[0].amplitude, '11.00', '振幅 = (周高 − 周低) / 基准 = 1.10 / 10.00')
eq(weeks[1].day, '2026-11-10', '第二周 day 是本周最后交易日')
eq(weeks[1].open, '10.90', '第二周开 = 周一开')
eq(weeks[1].close, '11.30', '第二周收')
eq(weeks[1].changePercent, '3.67', '第二根涨跌幅以上一周收盘为基准：10.90 → 11.30')
eq(weeks[1].changeValue, '0.40', '第二根涨跌额')
eq(weeks[1].volume, '13000', '第二周量')

// 4. 月线：跨月分组，day 取该月最后一个交易日
const monthDays = [
  bar('2026-10-30', '9.00', '9.50', '9.60', '8.90', '100', '950', '0.50'),
  bar('2026-11-02', '9.50', '9.80', '9.90', '9.40', '200', '1960', '1.00'),
  bar('2026-11-06', '9.80', '10.10', '10.20', '9.70', '300', '3030', '1.50'),
]
const months = aggregateBars(monthDays, '103')
eq(months.length, 2, '3 个交易日跨 2 个月')
eq(months[0].day, '2026-10-30', '10 月 bar 收在 10-30')
eq(months[1].day, '2026-11-06', '11 月 bar 收在最新交易日（当月未走完就是最新一根）')
eq(months[1].open, '9.50', '月开 = 该月首日开')
eq(months[1].close, '10.10', '月收 = 该月最后一日收')
eq(months[1].high, '10.20', '月高')
eq(months[1].low, '9.40', '月低')
eq(months[1].volume, '500', '月量求和')
eq(months[1].changePercent, '6.32', '月涨跌幅以上月收盘 9.50 为基准 → 10.10')
eq(months[1].turnoverRate, '2.50', '月换手求和')

// 5. 101 原样返回（同一个数组，不复制、不改写）；空输入不炸
eq(aggregateBars(weekDays, '101') === weekDays, true, '日线直接返回原数组')
eq(aggregateBars([], '102'), [], '空输入返回空')
eq(aggregateBars([], '103'), [], '空输入返回空（月）')

// 6. 三位小数（ETF/可转债）不该被抹成两位
const etfDays = [
  bar('2026-11-02', '1.234', '1.245', '1.250', '1.230', '10', '12', '0.10'),
  bar('2026-11-03', '1.245', '1.238', '1.260', '1.235', '20', '25', '0.20'),
]
const etfWeek = aggregateBars(etfDays, '102')[0]
eq(etfWeek.open, '1.234', '三位小数原样保留（开）')
eq(etfWeek.close, '1.238', '三位小数原样保留（收）')
eq(etfWeek.changeValue, '0.004', '涨跌额也保留三位')

// 7. 一周只有 4 个交易日（节假日）：仍按周一分组，不串周
const holiday = [
  bar('2026-09-29', '5.00', '5.10', '5.20', '4.90', '10', '51', '0.10'),
  bar('2026-09-30', '5.10', '5.20', '5.30', '5.05', '10', '52', '0.10'),
  bar('2026-10-08', '5.20', '5.30', '5.40', '5.15', '10', '53', '0.10'),
]
const hw = aggregateBars(holiday, '102')
eq(hw.length, 2, '9-28 那周与 10-08 那周分开（10-01~10-07 休市）')
eq(hw[1].day, '2026-10-08', '节后那周只有一根也独立成周')

console.log(`mockKlt.test.mjs: ${n} assertions passed`)
