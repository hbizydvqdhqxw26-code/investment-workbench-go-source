import assert from 'node:assert/strict'
import {computeRangeStats, indexCompare, rangeBars, rangeIndex} from './rangeStats.ts'
import {alignKey, barCategory} from './period.ts'

// 运行：node --experimental-strip-types src/panels/dayk/rangeStats.test.mjs
// 对应 WB-PORT-11 验收第 2 条：区间首末、单根、含 null、最大上涨/回撤（手算）、涨跌平天数、
// 均价与总和、平盘、前复权连续性、区间下标换算。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}
const near = (actual, expected, msg, eps = 1e-9) => {
  assert.ok(Math.abs(actual - expected) < eps, `${msg}: ${actual} != ${expected}`)
  n++
}

/** 造一根：默认量额换手齐全，收盘=开盘=高=低。 */
function bar(day, o, c, h, l, extra = {}) {
  return {day, open: o, close: c, high: h, low: l, volume: 1000, amount: 1000 * c * 100, pct: 0, turnover: 1, ...extra}
}

const sameDay = ['09:35','09:40','09:45'].map((time, i) => bar('2026-11-13', 100, 100+i, 103, 99, {time}))
const benchmark = ['09:35','09:45'].map((time, i) => bar('2026-11-13', 500, 500+i, 503, 499, {time}))
const timed = computeRangeStats(sameDay, benchmark, barCategory, true)
eq(timed.index.count, 2, '内部缺根时只计算同刻交易分钟')
eq(timed.firstDay, '2026-11-13 09:35', '分钟统计保留完整首根时间')
eq(timed.index.to, '2026-11-13 09:45', '比较末端用选区同刻的指数收盘')
eq(computeRangeStats(sameDay, [...benchmark.slice(0,1), {...benchmark[1], time:'09:46'}], barCategory, true).index, null, '邻近分钟不能填补缺失端点')

// 1. 选区百分比 → 区间下标（整份 n 根口径，一根 = 100/n）
eq(rangeIndex(250, 0, 100), {first: 0, last: 249}, '整段 = 全部 250 根')
eq(rangeIndex(250, 52, 100), {first: 130, last: 249}, '默认窗口 52–100 = 末 120 根')
eq(rangeIndex(250, 59.173, 66.413), {first: 147, last: 166}, '框选复合后的窗口按整份换算（含首末）')
eq(rangeIndex(250, 99.6, 100), {first: 249, last: 249}, '贴着最右的最窄选择 = 1 根')
eq(rangeIndex(250, 60, 60), {first: 150, last: 150}, '零宽选择兜底为 1 根')
eq(rangeIndex(1, 0, 100), {first: 0, last: 0}, '只有 1 根时整段就是它')
eq(rangeIndex(0, 0, 100), null, '没有 K 根返回 null')
eq(rangeIndex(250, -5, 120), {first: 0, last: 249}, '越界百分比夹到 0–100')
eq(rangeIndex(250, 100, 0), {first: 0, last: 249}, '起止反了按小区间到大区间算')
eq(rangeIndex(250, NaN, 50), {first: 0, last: 124}, '非法 start 按 0 兜底')

// 2. rangeBars：闭区间切片
const five = [bar('d1', 10, 10, 10, 10), bar('d2', 10, 11, 11, 10), bar('d3', 10, 12, 12, 10), bar('d4', 10, 13, 13, 10), bar('d5', 10, 14, 14, 10)]
eq(rangeBars(five, 0, 100).map(b => b.day), ['d1', 'd2', 'd3', 'd4', 'd5'], '整段取全部')
eq(rangeBars(five, 50, 50).map(b => b.day), ['d3'], '零宽取到中位那根')
eq(rangeBars([], 0, 100), [], '没有 K 根返回空数组')

// 3. 主例（手算）：起始/终止=首末收盘，涨跌幅三者自洽，均价按 Σ额÷(Σ手×100)
const A = [
  bar('2026-01-05', 10, 10.5, 10.8, 9.9, {volume: 1000, amount: 1_050_000, pct: 5, turnover: 1}),
  bar('2026-01-06', 10.5, 10.2, 10.7, 10.1, {volume: 2000, amount: 2_040_000, pct: -2.86, turnover: 2}),
  bar('2026-01-07', 10.2, 10.2, 10.4, 10, {volume: 1500, amount: 1_530_000, pct: 0, turnover: 1.5}),
  bar('2026-01-08', 10.2, 11, 11.2, 10.2, {volume: 3000, amount: 3_300_000, pct: 7.84, turnover: 3}),
]
const s = computeRangeStats(A)
eq(s.firstDay, '2026-01-05', '区间首日 = 首根')
eq(s.lastDay, '2026-01-08', '区间末日 = 末根')
eq(s.count, 4, '周期个数 = 区间根数')
eq(s.startClose, 10.5, '起始价 = 首根收盘（不用开盘）')
eq(s.endClose, 11, '终止价 = 末根收盘')
near(s.changePct, (11 / 10.5 - 1) * 100, '涨跌幅 = 终止/起始 − 1')
eq(s.high, 11.2, '最高 = max(high)')
eq(s.low, 9.9, '最低 = min(low)')
near(s.amplitudePct, (11.2 - 9.9) / 10.5 * 100, '振幅 = (最高−最低)/起始')
eq(s.totalVolume, 7500, '总手 = Σvolume（单位已是手）')
eq(s.totalAmount, 7_920_000, '金额 = Σamount')
near(s.avgPrice, 7_920_000 / (7500 * 100), '均价 = Σ额 ÷ (Σ手×100)')
near(s.avgPrice, 10.56, '均价手算值 10.56（若漏乘 100 会得 1056）')
eq(s.avgVolume, 1875, '平均量 = 总手 / 根数')
eq(s.avgAmount, 1_980_000, '平均金额 = 总额 / 根数')
eq(s.turnoverSum, 7.5, '换手 = Σturnover')
eq([s.upBars, s.downBars, s.flatBars], [2, 1, 1], '阳/阴/平线按收盘与开盘比')
eq([s.upDays, s.downDays, s.flatDays, s.unknownDays], [2, 1, 1, 0], '涨/跌/平/未判定天数按 pct')
near(s.maxRisePct, (11 / 10.2 - 1) * 100, '最大上涨：从区间最低收盘 10.2 到 11.0')
near(s.maxDrawdownPct, (10.2 / 10.5 - 1) * 100, '最大回撤：从区间最高收盘 10.5 到 10.2')
eq([s.upBars + s.downBars + s.flatBars], [s.count], '阳+阴+平 = 周期个数（每根恰好一类）')
eq([s.upDays + s.downDays + s.flatDays + s.unknownDays], [s.count], '涨+跌+平+未判定 = 周期个数')
eq(s.index, null, '没给指数时 index 为 null')
eq(s.deviationPct, null, '没给指数时偏离值为 null')

// 4. 同花顺参照数：17.06 → 17.72 应得 +3.87%（三者自洽，卡面截图口径）
const ref = computeRangeStats([bar('2026-05-06', 17, 17.06, 17.1, 16.9), bar('2026-05-07', 17.1, 17.72, 17.8, 17)])
eq(ref.startClose, 17.06, '参照：起始价 17.06')
eq(ref.endClose, 17.72, '参照：终止价 17.72')
near(ref.changePct, (17.72 / 17.06 - 1) * 100, '参照涨跌幅 = 3.8687%')
eq(ref.changePct.toFixed(2), '3.87', '参照涨跌幅按 2 位 = +3.87%（与截图一致）')
near(ref.amplitudePct, (17.8 - 16.9) / 17.06 * 100, '参照振幅 = (17.8−16.9)/17.06')

// 5. 单根区间：涨跌幅 0、最大上涨/回撤 0，振幅仍按首根收盘
const one = computeRangeStats([bar('2026-03-02', 10, 10.4, 10.6, 9.8, {volume: 500, amount: 520_000, pct: 4, turnover: 1})])
eq(one.count, 1, '单根：周期个数 1')
eq(one.changePct, 0, '单根：涨跌幅 0（终止=起始）')
eq(one.maxRisePct, 0, '单根：最大上涨 0')
eq(one.maxDrawdownPct, 0, '单根：最大回撤 0')
near(one.amplitudePct, (10.6 - 9.8) / 10.4 * 100, '单根：振幅按首根收盘')
near(one.avgPrice, 520_000 / (500 * 100), '单根：均价 = 额 ÷ (手×100)')
eq([one.upBars, one.downBars, one.flatBars], [1, 0, 0], '单根：收盘>开盘 = 阳线')

// 6. 含 null：量/额/换手缺一根 → 对应整项 null（不跳过缺失假装总和），其它项照算
const volGap = computeRangeStats([
  bar('2026-02-02', 10, 10.2, 10.3, 9.9, {volume: 1000, amount: 1_020_000, turnover: 1}),
  bar('2026-02-03', 10.2, 10.1, 10.4, 10, {volume: null, amount: 1_010_000, turnover: 2}),
  bar('2026-02-04', 10.1, 10.5, 10.6, 10, {volume: 1500, amount: 1_575_000, turnover: 3}),
])
eq(volGap.totalVolume, null, '缺一根量：总手整项 null（不求和为 2500）')
eq(volGap.avgVolume, null, '缺一根量：平均量 null')
eq(volGap.avgPrice, null, '缺一根量：均价 null（不拿收盘均值冒充）')
eq(volGap.totalAmount, 3_605_000, '缺量不影响金额（额都齐全）')
eq(volGap.avgAmount, 3_605_000 / 3, '缺量不影响平均金额')
eq(volGap.turnoverSum, 6, '缺量不影响换手合计')

const amtGap = computeRangeStats([
  bar('2026-02-02', 10, 10.2, 10.3, 9.9, {volume: 1000, amount: null, turnover: 1}),
  bar('2026-02-03', 10.2, 10.1, 10.4, 10, {volume: 1000, amount: 1_010_000, turnover: 2}),
])
eq(amtGap.totalAmount, null, '缺一根额：金额整项 null')
eq(amtGap.avgAmount, null, '缺一根额：平均金额 null')
eq(amtGap.totalVolume, 2000, '缺额不影响总手')

const turnGap = computeRangeStats([
  bar('2026-02-02', 10, 10.2, 10.3, 9.9, {turnover: 1}),
  bar('2026-02-03', 10.2, 10.1, 10.4, 10, {turnover: null}),
])
eq(turnGap.turnoverSum, null, '缺一根换手：换手合计 null（不同源口径不混加）')

// 真实 0 不是缺失：0 手的那根照常计入总和
const zeroVol = computeRangeStats([
  bar('2026-02-02', 10, 10, 10, 10, {volume: 0, amount: 0, turnover: 0}),
  bar('2026-02-03', 10, 10.5, 10.6, 9.9, {volume: 2000, amount: 2_100_000, turnover: 2}),
])
eq(zeroVol.totalVolume, 2000, '0 手是真实值：总和 = 0 + 2000')
eq(zeroVol.turnoverSum, 2, '0% 换手是真实值：合计 = 0 + 2')
near(zeroVol.avgPrice, 2_100_000 / (2000 * 100), '0 量不把均价整项打成 null')

// 7. 最大上涨 / 最大回撤：三组手算序列（开=收=高=低，只看收盘序列）
const closes = arr => arr.map((c, i) => bar(`s${i + 1}`, c, c, c, c, {volume: null, amount: null, turnover: null}))
const s1 = computeRangeStats(closes([10, 12, 9, 15]))
near(s1.maxRisePct, (15 / 9 - 1) * 100, '序列1 最大上涨：10→12→9→15，从 9 到 15 = +66.67%')
near(s1.maxDrawdownPct, (9 / 12 - 1) * 100, '序列1 最大回撤：从 12 到 9 = −25%')
const s2 = computeRangeStats(closes([10, 9, 8, 7]))
eq(s2.maxRisePct, 0, '序列2 单边下跌：最大上涨 0')
near(s2.maxDrawdownPct, (7 / 10 - 1) * 100, '序列2 最大回撤：从 10 到 7 = −30%')
const s3 = computeRangeStats(closes([10, 11, 10, 12]))
near(s3.maxRisePct, (12 / 10 - 1) * 100, '序列3 最大上涨：从 10 到 12 = +20%')
near(s3.maxDrawdownPct, (10 / 11 - 1) * 100, '序列3 最大回撤：从 11 到 10 = −9.09%')

// 8. 涨/跌/平天数：pct 为 null 单独计「未判定」，不并进平盘
const pctNull = computeRangeStats([
  bar('p1', 10, 10, 10, 10, {pct: 1}),
  bar('p2', 10, 10, 10, 10, {pct: null}),
  bar('p3', 10, 10, 10, 10, {pct: -1}),
  bar('p4', 10, 10, 10, 10, {pct: 0}),
  bar('p5', 10, 10, 10, 10, {pct: null}),
])
eq([pctNull.upDays, pctNull.downDays, pctNull.flatDays, pctNull.unknownDays], [1, 1, 1, 2], 'pct 正/负/零/null 四类分开数')
eq(pctNull.flatDays, 1, '平盘日只数 pct=0，不把 null 并进来')

// 9. 大盘对比：按 day 交集（指数缺一天不按下标错位），首末共同收盘算涨跌幅
const idx = [
  bar('2026-01-05', 3000, 3000, 3000, 3000),
  bar('2026-01-06', 3000, 3010, 3010, 3000),
  // 指数缺 2026-01-07（模拟停牌/缺根），不能拿 01-08 的指数值顶到 01-07 上
  bar('2026-01-08', 3010, 3050, 3050, 3010),
]
const withIdx = computeRangeStats(A, idx)
eq(withIdx.index.from, '2026-01-05', '大盘对比：从共同首日算')
eq(withIdx.index.to, '2026-01-08', '大盘对比：到共同末日算')
eq(withIdx.index.count, 3, '大盘对比：共同交易日 3 根（不是区间 4 根）')
near(withIdx.index.changePct, (3050 / 3000 - 1) * 100, '大盘涨跌幅 = 3050/3000 − 1')
near(withIdx.deviationPct, withIdx.changePct - withIdx.index.changePct, '偏离值 = 个股涨跌幅 − 大盘涨跌幅')
near(withIdx.deviationPct, (11 / 10.5 - 3050 / 3000) * 100, '偏离值手算 = 3.0952%')
eq(indexCompare(A, [bar('2026-01-06', 1, 3010, 3010, 1)]), null, '共同交易日不足 2 根：对比为 null')
eq(indexCompare(A, []), null, '没有指数数据：对比为 null')
eq(indexCompare(A, null), null, '指数为 null：对比为 null')
eq(computeRangeStats(A, [bar('2026-01-05', 1, 3000, 3000, 1), bar('2026-01-06', 1, 3010, 3010, 1)]).deviationPct != null, true, '共同 2 根即可算偏离值')

// 10. 前复权连续性：跨除权日 qfq 序列是连续的（不复权序列的跳空不算进统计）
const rawSplit = [
  bar('2026-06-10', 20, 20, 20, 20, {volume: 1000, amount: 2_000_000, pct: 0, turnover: 1}),
  bar('2026-06-11', 2, 2.05, 2.05, 2, {volume: 10_000, amount: 2_050_000, pct: 2.5, turnover: 10}),
]
const qfqSplit = [
  bar('2026-06-10', 2, 2, 2, 2, {volume: 10_000, amount: 2_000_000, pct: 0, turnover: 10}),
  bar('2026-06-11', 2, 2.05, 2.05, 2, {volume: 10_000, amount: 2_050_000, pct: 2.5, turnover: 10}),
]
near(computeRangeStats(rawSplit).changePct, (2.05 / 20 - 1) * 100, '不复权序列跨 10 送 1 会显示 −89.75%（跳空）')
near(computeRangeStats(qfqSplit).changePct, 2.5, '前复权序列跨除权日连续，涨跌幅 +2.5%')
eq(computeRangeStats(qfqSplit).maxDrawdownPct, 0, '前复权序列没有假回撤（不还原不复权跳空）')

// 11. 防御：空区间与非法起始价
eq(computeRangeStats([]), null, '空区间返回 null')
const zeroStart = computeRangeStats([bar('z1', 0, 0, 0, 0), bar('z2', 0, 0, 0, 0)])
eq(zeroStart.changePct, null, '起始价为 0：涨跌幅 null，不产生 Infinity')
eq(zeroStart.amplitudePct, null, '起始价为 0：振幅 null')
eq(zeroStart.maxRisePct, 0, '起始价为 0：最大上涨不产生 NaN')
eq(zeroStart.maxDrawdownPct, 0, '起始价为 0：最大回撤不产生 NaN')

// 12. 周期对齐（WB-PORT-12）：周/月的大盘对比按对齐键配，不按两边的字面日期硬碰
const stockW = [
  bar('2026-10-16', 10, 10.5, 10.8, 9.9),   // 周五
  bar('2026-10-23', 10.5, 11, 11.2, 10.4),
  bar('2026-10-30', 11, 10.8, 11.1, 10.5),
]
const indexW = [
  bar('2026-10-12', 3000, 3010, 3020, 2990), // 周一标的指数（不同源习惯）
  bar('2026-10-19', 3010, 3030, 3040, 3000),
  bar('2026-10-26', 3030, 3060, 3070, 3020),
]
eq(indexCompare(stockW, indexW), null, '不传对齐键：周五 vs 周一日期对不上，对比为 null（证明必须按周对齐）')
const weekly = indexCompare(stockW, indexW, b => alignKey(b.day, '102'))
eq(weekly.count, 3, '按周键对齐：3 个共同周都配上')
near(weekly.changePct, (3060 / 3010 - 1) * 100, '大盘周涨跌幅 = 首末共同周收盘')
const withW = computeRangeStats(stockW, indexW, b => alignKey(b.day, '102'))
near(withW.deviationPct, withW.changePct - weekly.changePct, '周K 偏离值 = 个股周涨跌幅 − 大盘周涨跌幅')
const stockM = [bar('2026-09-30', 10, 11, 11.2, 9.9), bar('2026-10-30', 11, 12, 12.2, 10.8)]
const indexM = [bar('2026-09-29', 3000, 3020, 3030, 2990), bar('2026-10-31', 3020, 3100, 3110, 3010)]
const monthly = indexCompare(stockM, indexM, b => alignKey(b.day, '103'))
eq(monthly.count, 2, '月键对齐：两个共同月')
near(monthly.changePct, (3100 / 3020 - 1) * 100, '大盘月涨跌幅')
eq(indexCompare(stockM, indexM), null, '不传月键：月末日期不同也对不上')

console.log(`PASS panels.dayk.rangeStats: ${n} 条断言全部通过`)
