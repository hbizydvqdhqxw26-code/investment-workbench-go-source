import assert from 'node:assert/strict'
import {CANON_BARS, LAST_DAY, canonicalDaily, hash, lastTradingDays} from './mockDaily.ts'
import {aggregateBars, periodKeyOf} from './mockKlt.ts'

// 运行：node --experimental-strip-types src/core/mockDaily.test.mjs
// 对应 WB-MOCK-KLT-FIXTURE-FE 第 2 轮：mock 的价格路径必须与请求根数 n 无关，
// 同一标的同一天 101/102/103 的收盘（以及开高低量额）必须一致，不能只末根对得上。

let n = 0
function eq(actual, expected, msg) {
  n++
  assert.deepEqual(actual, expected, msg)
}
function ok(cond, msg) {
  n++
  assert.ok(cond, msg)
}
const near = (a, b, tol = 1e-9) => Math.abs(a - b) <= tol

const CODE = 'sh600519', TARGET = 1452.3
const all = canonicalDaily(CODE, TARGET)
const byDay = new Map(all.map(b => [b.day, b]))

// —— 规范日线本身 ——
eq(all.length, CANON_BARS, 'CANON_BARS 根')
eq(all[all.length - 1].day, LAST_DAY, `末根落在 ${LAST_DAY}`)
eq(+all[all.length - 1].close, TARGET, '末根收盘归一 to target')
ok(all[0].day < all[all.length - 1].day, '日期升序')
ok(all.every(b => +b.high >= Math.max(+b.open, +b.close)), 'high ≥ open/close')
ok(all.every(b => +b.low <= Math.min(+b.open, +b.close)), 'low ≤ open/close')
ok(all.every(b => +b.low > 0), '价格恒正')
ok(new Set(all.map(b => b.day)).size === all.length, '日期不重复')
// 只跳周末：2026-11-06 是周五，往前 5 根应是 11-06、05、04、03、02
eq(all.slice(-5).map(b => b.day), ['2026-11-02', '2026-11-03', '2026-11-04', '2026-11-05', '2026-11-06'], '交易日历只跳周末')
// 确定性 / 缓存：同代码同 target 再取，数值完全一致
eq(canonicalDaily(CODE, TARGET).slice(-3), all.slice(-3), '同参数结果稳定')
// 与 n 无关：只要从同一条序列切片，拿 250 根和拿 500 根，重合段必须一模一样
const d250 = all.slice(-250)
const d500 = all.slice(-500)
eq(d250, d500.slice(-250), '日线 250 根 = 500 根的尾段（路径不随 n 变）')

// —— 101 / 102 / 103 交叉一致 ——
const weekly = aggregateBars(all, '102')
const monthly = aggregateBars(all, '103')
ok(weekly.length >= 250, `周线可凑 250 根（实际 ${weekly.length}）`)
ok(monthly.length >= 250, `月线可凑 250 根（实际 ${monthly.length}）`)

// 请求 250 根时，三种周期都从同一条规范日线的尾部取
eq(weekly.slice(-250).length, 250, '周线请求 250 根 → 250 根')
eq(monthly.slice(-250).length, 250, '月线请求 250 根 → 250 根')

/** 周期的 day 是该周期最后一个交易日：首日开盘 = 周期 open，最后一日收盘 = 周期 close。 */
function sameDay(bar, label) {
  const d = byDay.get(bar.day)
  ok(!!d, `${label} ${bar.day} 在规范日线里存在`)
  eq(bar.close, d.close, `${label} ${bar.day} close = 日线 close`)
}

/** 周期 high/low 是该周期内日线的最大/最小，不是最后一天的高低。 */
function extremes(bar, klt, label) {
  const key = periodKeyOf(bar.day, klt)
  const g = all.filter(b => periodKeyOf(b.day, klt) === key)
  eq(bar.open, g[0].open, `${label} ${bar.day} open = 区间首日 open`)
  eq(+bar.high, Math.max(...g.map(b => +b.high)), `${label} ${bar.day} high = 区间最高`)
  eq(+bar.low, Math.min(...g.map(b => +b.low)), `${label} ${bar.day} low = 区间最低`)
}

// 逐根比：不只末根（周 250 根全部、月最近 60 根）
eq(weekly.slice(-250).map(b => b.day), weekly.slice(-250).map(b => byDay.get(b.day)?.day), '周线 day 都落在日线上')
for (const b of weekly.slice(-250)) { sameDay(b, '周线'); extremes(b, '102', '周线') }
for (const b of monthly.slice(-60)) { sameDay(b, '月线'); extremes(b, '103', '月线') }

// 同一交易日收盘相等（取一根中段周线，避开末尾归一那根）：
// 周线的 day 就是该周最后交易日，它与日线同一天的收盘必须相等；月线同理（由 sameDay 逐根覆盖）。
{
  const mid = weekly[weekly.length - 40]
  const dailyBar = byDay.get(mid.day)
  eq(+mid.close, +dailyBar.close, `中段 ${mid.day}：周线 close = 日线 close`)
  const mon = monthly[monthly.length - 3]
  eq(+mon.close, +byDay.get(mon.day).close, `月线 ${mon.day} 的 close = 同日日线 close`)
}

// 量额：周期内求和，与日线逐日相加一致
{
  const sum = (pred, field) => all.filter(pred).reduce((s, b) => s + Number(b[field]), 0)
  const w = weekly[weekly.length - 7]
  const inWeek = b => periodKeyOf(b.day, '102') === periodKeyOf(w.day, '102')
  eq(Number(w.volume), sum(inWeek, 'volume'), `周 ${w.day} volume = 区间日线和`)
  eq(Number(w.amount), sum(inWeek, 'amount'), `周 ${w.day} amount = 区间日线和`)
  const days = all.filter(inWeek).length
  ok(days >= 1 && days <= 5, `一周交易日 1–5 天（实际 ${days}）`)
  const m = monthly[monthly.length - 7]
  const inMonth = b => periodKeyOf(b.day, '103') === periodKeyOf(m.day, '103')
  eq(Number(m.volume), sum(inMonth, 'volume'), `月 ${m.day} volume = 区间日线和`)
  eq(Number(m.amount), sum(inMonth, 'amount'), `月 ${m.day} amount = 区间日线和`)
  ok(all.filter(inMonth).length >= 20 && all.filter(inMonth).length <= 23, '一个月约 22 个交易日')
}

// 同一代码生成的量额随周期可加，末根收盘仍归一到 target（末根不例外）
eq(+monthly[monthly.length - 1].close, TARGET, '月线末根close = target')
eq(+weekly[weekly.length - 1].close, TARGET, '周线末根 close = target')
eq(weekly[weekly.length - 1].day, LAST_DAY, '周线末根 day = LAST_DAY')

// 三个标的（种子价 / 无种子价 / 3 位小数 ETF）都不串
for (const [code, target] of [['sz300750', 268.4], ['sh600519', 1452.3], ['sh999999', 10 + (hash('sh999999') % 4000) / 100], ['sh510300', 4.123]]) {
  const bars = canonicalDaily(code, target)
  eq(+bars[bars.length - 1].close, +target.toFixed(/\.\d{3}$/.test(bars[0].open) ? 3 : 2), `${code} 末根收盘归一`)
  const w = aggregateBars(bars, '102')
  eq(+w[w.length - 1].close, +bars[bars.length - 1].close, `${code} 周线末根与日线末根同价`)
}

// lastTradingDays 边界：只要 n 根、周末不出现在日历里
{
  const cal = lastTradingDays(10)
  eq(cal.length, 10, '取到 10 个交易日')
  eq(cal[cal.length - 1], LAST_DAY, '以 LAST_DAY 结尾')
  ok(cal.every(d => { const w = new Date(`${d}T00:00:00Z`).getUTCDay(); return w >= 1 && w <= 5 }), '日历里没有周末')
}

console.log(`mockDaily.test.mjs: ${n} assertions passed`)
