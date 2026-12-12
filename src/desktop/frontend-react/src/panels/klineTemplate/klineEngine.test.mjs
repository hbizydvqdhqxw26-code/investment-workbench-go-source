import test from 'node:test'
import assert from 'node:assert/strict'
import {emptySourceIndicatorRow} from '../../core/sourceIndicatorTypes.ts'
import {
  KLINE_WARMUP_BARS,
  displayFishStatus,
  klineHistoryLimit,
  mergeRealtimeDailyAndResample,
  originalPriceBasisOf,
  patchNativeBarsWithRealtimeQuote,
  periodBucketKey,
  resampleDailyBars,
  resolveGuardedSourceIndicators,
  sourcePeriodGuardOf,
  sourceStudyAvailable,
} from './klineEngine.ts'

test('捕捞状态显示档位名称，沿用原式信号与换手阈值', () => {
  const names = [
    ['蓝柱(>1.8)', '一档(>1.8)'],
    ['青柱(>2.1)', '二档(>2.1)'],
    ['大鱼(>3.8)', '三档（大鱼）(>3.8)'],
    ['绿柱(>6.1)', '四档(>6.1)'],
  ]
  for (const [index, [source, label]] of names.entries()) {
    const row = {fishLevel: index + 1, fishText: '金叉·' + source}
    assert.equal(displayFishStatus(row), '金叉·' + label)
    assert.equal(row.fishText, '金叉·' + source)
  }
  assert.equal(displayFishStatus({fishLevel: 0, fishText: '当日原价待核验'}), '当日原价待核验')
})

test('klineHistoryLimit 为日线与周月线补足 250 根预热窗', () => {
  assert.equal(KLINE_WARMUP_BARS, 250)
  assert.equal(klineHistoryLimit('101', 420), 1000)
  assert.equal(klineHistoryLimit('101', 800), 1050)
  assert.equal(klineHistoryLimit('102', 420), 670)
  assert.equal(klineHistoryLimit('103', 420), 670)
  assert.equal(klineHistoryLimit('5', 420), 420)
})

test('已核验的供应商前复权可以计算原式，同时区分历史对照口径', () => {
  const code = 'sz300750'
  const qualified = originalPriceBasisOf('qfq', code, true, 'tickflow', false, true)
  assert.equal(qualified, 'provider-qfq')
  const guard = sourcePeriodGuardOf('101', false, qualified)
  assert.ok(guard.note?.includes('历史对照归档'))
  for (const id of ['tdSignal', 'boxZ', 'fish']) assert.equal(sourceStudyAvailable(id, guard), true)
  assert.equal(guard.fishTierValid, true)
  assert.equal(originalPriceBasisOf('qfq', code, true, 'tickflow'), 'display-only')
  assert.equal(originalPriceBasisOf('none', code, true, 'tickflow', false, true), 'display-only')
  assert.equal(originalPriceBasisOf('qfq', code, true, 'eastmoney'), 'qfq')
})

test('resolveGuardedSourceIndicators 优先直通 Go 原式结果，离线缺省时返回安全空骨架', () => {
  const backendRows = [
    {...emptySourceIndicatorRow(), isYellow: true, heapWma5: 2.34, heapStatus: 'ok', fishLevel: 3, fishText: '金叉·大鱼(>3.8)', marks: ['◆共振']},
    {...emptySourceIndicatorRow(), cys13: null, fishText: '当日原价待核验', marks: []},
  ]
  const resolved = resolveGuardedSourceIndicators(2, '101', false, 'provider-qfq', backendRows)
  assert.equal(resolved.rows.length, 2)
  assert.equal(resolved.rows[0].heapWma5, 2.34)
  assert.equal(resolved.rows[0].fishLevel, 3)
  assert.deepEqual(resolved.rows[0].marks, ['◆共振'])
  assert.equal(resolved.rows[1].fishText, '当日原价待核验')

  const fallback = resolveGuardedSourceIndicators(2, '101', false, 'display-only', null)
  assert.equal(fallback.rows.length, 2)
  assert.equal(fallback.rows[0].fishText, '需前复权输入')
  assert.equal(fallback.rows[0].cysStatus, 'not-applicable')
  assert.deepEqual(fallback.rows[0].marks, [])
})

function makeDailySeq(count, opts = {}) {
  const baseTurnover = opts.turnover ?? 1.0
  const out = []
  let price = 100
  // 从 2025-01-06（周一）起生成工作日序列
  const d = new Date(Date.UTC(2025, 0, 6))
  for (let i = 0; i < count; i++) {
    while (d.getUTCDay() === 0 || d.getUTCDay() === 6) d.setUTCDate(d.getUTCDate() + 1)
    const day = d.toISOString().slice(0, 10)
    const open = price
    const close = +(price * (1 + (i % 5 === 0 ? 0.025 : 0.008))).toFixed(2)
    const high = +(Math.max(open, close) * 1.01).toFixed(2)
    const low = +(Math.min(open, close) * 0.99).toFixed(2)
    const volume = 10000 + (i % 7) * 500
    out.push({
      day,
      open,
      high,
      low,
      close,
      volume,
      amount: Math.round(volume * close * 100),
      pct: +(((close / open) - 1) * 100).toFixed(2),
      amp: +(((high - low) / open) * 100).toFixed(2),
      turnover: baseTurnover,
    })
    price = close
    d.setUTCDate(d.getUTCDate() + 1)
  }
  return out
}

test('resampleDailyBars: 周线按 ISO 周一归并，含节假日短周，正确计算 OHLC/量额/累计与日均换手', () => {
  const daily = [
    // 第1周（完整3个交易日，模拟节假日短周：周三~周五）
    {day: '2026-01-07', open: 10, high: 11, low: 9.8, close: 10.5, volume: 1000, amount: 1050000, pct: 5, amp: 12, turnover: 1.0},
    {day: '2026-01-08', open: 10.5, high: 12, low: 10.2, close: 11.0, volume: 1500, amount: 1650000, pct: 4.76, amp: 17.14, turnover: 1.5},
    {day: '2026-01-09', open: 11.0, high: 11.4, low: 10.6, close: 11.2, volume: 1200, amount: 1344000, pct: 1.82, amp: 7.27, turnover: 1.1},
    // 第2周（周一~周二）
    {day: '2026-01-12', open: 11.3, high: 11.8, low: 11.1, close: 11.6, volume: 2000, amount: 2320000, pct: 3.57, amp: 6.25, turnover: 2.0},
    {day: '2026-01-13', open: 11.6, high: 12.5, low: 11.5, close: 12.32, volume: 2200, amount: 2710400, pct: 6.21, amp: 8.62, turnover: 2.2},
  ]

  assert.equal(periodBucketKey('2026-01-09', '102'), '2026-01-05')
  assert.equal(periodBucketKey('2026-01-12', '102'), '2026-01-12')

  const weekly = resampleDailyBars(daily, '102', 2)
  assert.equal(weekly.length, 2)
  assert.equal(weekly[0].day, '2026-01-09')
  assert.equal(weekly[0].open, 10)
  assert.equal(weekly[0].high, 12)
  assert.equal(weekly[0].low, 9.8)
  assert.equal(weekly[0].close, 11.2)
  assert.equal(weekly[0].volume, 3700)
  assert.equal(weekly[0].tradingDays, 3)
  assert.equal(weekly[0].turnover, 3.6)
  assert.equal(weekly[0].avgDailyTurnover, 1.2)

  assert.equal(weekly[1].day, '2026-01-13')
  assert.equal(weekly[1].tradingDays, 2)
  // 第2周涨跌幅以第1周收盘 11.2 为基准：(12.32/11.2 - 1)*100 = 10.00%
  assert.equal(weekly[1].pct, 10)
})

test('mergeRealtimeDailyAndResample: 盘中多次 tick 幂等更新当周未收盘柱，不重复累加量能且跨周自动新开柱', () => {
  const completed = [
    // 上周完成（周五）
    {day: '2026-01-09', open: 10, high: 11, low: 9.5, close: 10.5, volume: 5000, amount: 5250000, pct: 5, amp: 15, turnover: 4.0},
    // 本周一已完成
    {day: '2026-01-12', open: 10.6, high: 11.2, low: 10.4, close: 11.0, volume: 2000, amount: 2200000, pct: 4.76, amp: 7.62, turnover: 1.5},
  ]

  // 本周二 10:30 第一次实时快照
  const w1 = mergeRealtimeDailyAndResample(
    completed,
    {day: '2026-01-13', open: 11.0, high: 11.5, low: 10.9, close: 11.4, volume: 1200, amount: 1368000, turnover: 0.9},
    '102',
    2,
  )
  assert.equal(w1.length, 2)
  assert.equal(w1[1].day, '2026-01-13')
  assert.equal(w1[1].volume, 3200) // 周一 2000 + 周二实时 1200
  assert.equal(w1[1].high, 11.5)

  // 本周二 14:30 第二次实时快照（幂等覆盖周二，不能重复累加）
  const w2 = mergeRealtimeDailyAndResample(
    [...completed, {day: '2026-01-13', open: 11.0, high: 11.5, low: 10.9, close: 11.4, volume: 1200, amount: 1368000, pct: 3.64, amp: 5.45, turnover: 0.9}],
    {day: '2026-01-13', open: 11.0, high: 11.8, low: 10.9, close: 11.6, volume: 2500, amount: 2900000, turnover: 1.8},
    '102',
    2,
  )
  assert.equal(w2.length, 2)
  assert.equal(w2[1].volume, 4500) // 周一 2000 + 周二最新 2500（绝非 5700）
  assert.equal(w2[1].high, 11.8)
  assert.equal(w2[1].close, 11.6)

  // 下周一开盘 tick 自动新开第 3 根周 K
  const w3 = mergeRealtimeDailyAndResample(
    completed,
    {day: '2026-01-19', open: 11.2, high: 11.6, low: 11.1, close: 11.5, volume: 1800, amount: 2070000, turnover: 1.1},
    '102',
    2,
  )
  assert.equal(w3.length, 3)
  assert.equal(w3[2].day, '2026-01-19')
  assert.equal(w3[2].tradingDays, 1)
})

test('sourcePeriodGuardOf: 周线/月线/模拟口径屏蔽日线换手分档与250日堆量，日线保持开启', () => {
  const daily = makeDailySeq(350, {turnover: 0.9})
  const {guard: dayGuard} = resolveGuardedSourceIndicators(daily.length, '101')
  assert.equal(dayGuard.isDaily, true)
  assert.equal(dayGuard.fishTierValid, true)
  assert.equal(dayGuard.wma5HeapValid, true)

  const weekly = resampleDailyBars(daily, '102', 2)
  assert.ok(weekly.length >= 65)
  assert.ok(weekly[weekly.length - 2].turnover >= 4.0, '周累计换手已越过日线 3.8% 大鱼线')

  const {rows: wkRows, guard: wkGuard} = resolveGuardedSourceIndicators(weekly.length, '102')
  assert.equal(wkGuard.isDaily, false)
  assert.equal(wkGuard.fishTierValid, false)
  assert.equal(wkGuard.wma5HeapValid, false)
  assert.equal(wkRows.every(r => r.fishLevel === 0), true)
  assert.equal(wkRows.every(r => r.heapWma5 === null && r.heapStatus === 'not-applicable'), true)
  assert.equal(wkRows.every(r => r.fishTierStatus === 'not-applicable'), true)
  assert.ok(sourcePeriodGuardOf('103').note?.includes('月线'))

  const synthetic = resolveGuardedSourceIndicators(daily.length, '101', true)
  assert.equal(synthetic.guard.isDaily, true)
  assert.equal(synthetic.guard.wma5HeapValid, false)
  assert.equal(synthetic.rows.at(-1)?.cysStatus, 'not-applicable')
  assert.equal(synthetic.rows.at(-1)?.heapWma5, null)
})

test('patchNativeBarsWithRealtimeQuote: 原生周/日K 盘中实时末根合并，同日不重复累加、跨周自动追加', () => {
  const nativeWeekly = [
    {day: '2026-01-09', open: 10, high: 11, low: 9.5, close: 10.5, volume: 5000, amount: 5250000, pct: 5, amp: 15, turnover: 4.0},
    {day: '2026-01-15', open: 10.6, high: 11.4, low: 10.2, close: 11.0, volume: 4000, amount: 4400000, pct: 4.76, amp: 11.43, turnover: 3.1},
  ]
  // 同周周四同日更新：不重复累加成交量，取 max
  const sameDay = patchNativeBarsWithRealtimeQuote(
    nativeWeekly,
    '102',
    {day: '2026-01-15', open: 10.9, high: 11.6, low: 10.8, close: 11.55, volume: 4300, amount: 4750000, turnover: null},
    2,
  )
  assert.equal(sameDay.merged, true)
  assert.equal(sameDay.bars.length, 2)
  assert.equal(sameDay.bars[1].high, 11.6)
  assert.equal(sameDay.bars[1].close, 11.55)
  assert.equal(sameDay.bars[1].volume, 4300) // max(4000, 4300)，非 8300
  assert.equal(sameDay.bars[1].pct, 10) // (11.55/10.5 - 1)*100

  // 同周周五新交易日：叠加周五量能并推进日期到周五
  const friday = patchNativeBarsWithRealtimeQuote(
    nativeWeekly,
    '102',
    {day: '2026-01-16', open: 11.1, high: 12.0, low: 11.0, close: 11.8, volume: 1500, amount: 1750000, turnover: null},
    2,
  )
  assert.equal(friday.bars.length, 2)
  assert.equal(friday.bars[1].day, '2026-01-16')
  assert.equal(friday.bars[1].volume, 5500) // 4000 + 1500

  // 下周一跨周：自动追加第 3 根周 K
  const nextWeek = patchNativeBarsWithRealtimeQuote(
    nativeWeekly,
    '102',
    {day: '2026-01-19', open: 11.2, high: 11.9, low: 11.0, close: 11.6, volume: 1800, amount: 2080000, turnover: null},
    2,
  )
  assert.equal(nextWeek.bars.length, 3)
  assert.equal(nextWeek.bars[2].day, '2026-01-19')
  assert.equal(nextWeek.bars[2].open, 11.2)
})

test('patchNativeBarsWithRealtimeQuote: 日线盘中合并不清空原价与均价，保留捕捞CYS13与量能分类', () => {
  const daily = makeDailySeq(30, {turnover: 4.2}).map((bar, i, arr) => ({
    ...bar,
    avgPrice: bar.close * 0.99,
    rawOpen: bar.open,
    rawHigh: bar.high,
    rawLow: bar.low,
    rawClose: bar.close,
    preClose: i > 0 ? arr[i - 1].close : bar.open,
  }))
  const last = daily[daily.length - 1]
  const nextTick = {
    day: '2025-03-03',
    open: last.close,
    high: +(last.close * 1.04).toFixed(2),
    low: +(last.close * 0.99).toFixed(2),
    close: +(last.close * 1.035).toFixed(2),
    volume: last.volume * 3,
    amount: Math.round(last.volume * 3 * (last.close * 1.02) * 100),
    turnover: 5.5,
  }
  const appended = patchNativeBarsWithRealtimeQuote(daily, '101', nextTick, 2)
  assert.equal(appended.merged, true)
  const tail = appended.bars.at(-1)
  assert.equal(tail.rawClose, nextTick.close)
  assert.equal(tail.preClose, last.rawClose)
  assert.ok(tail.avgPrice != null && tail.avgPrice >= tail.low * 0.99 && tail.avgPrice <= tail.high * 1.01)
  assert.equal(tail.avgPriceEstimated, true)

  const sameDayTick = {
    ...nextTick,
    high: +(last.close * 1.05).toFixed(2),
    close: +(last.close * 1.045).toFixed(2),
    volume: last.volume * 4,
    amount: Math.round(last.volume * 4 * (last.close * 1.03) * 100),
  }
  const updated = patchNativeBarsWithRealtimeQuote(appended.bars, '101', sameDayTick, 2)
  const sameTail = updated.bars.at(-1)
  assert.equal(sameTail.rawClose, sameDayTick.close)
  assert.equal(sameTail.preClose, last.rawClose)
  assert.ok(sameTail.avgPrice != null)
})

test('方案 A：指数与板块放开顶底 tdSignal，横盘突破 boxZ 保持仅个股适用，捕捞换手叠柱保持屏蔽', () => {
  for (const [code, wantBasis] of [
    ['sh000001', 'index'],
    ['sz399006', 'index'],
    ['885921.TI', 'board'],
    ['BK0475', 'board'],
    ['90.BK0475', 'board'],
  ]) {
    const basis = originalPriceBasisOf('none', code, true, 'eastmoney', false, false)
    assert.equal(basis, wantBasis, code)
    const guard = sourcePeriodGuardOf('101', false, basis)
    assert.equal(sourceStudyAvailable('tdSignal', guard), true, `${code} 应放开 tdSignal`)
    assert.equal(sourceStudyAvailable('boxZ', guard), false, `${code} 按方案 A 屏蔽 boxZ`)
    assert.equal(sourceStudyAvailable('perfectVol', guard), true, `${code} 保留 perfectVol`)
    assert.equal(sourceStudyAvailable('fish', guard), true, `${code} 保留 fish 动量`)
    assert.equal(guard.fishTierValid, false, `${code} 屏蔽个股换手四档叠柱`)
    assert.equal(guard.wma5HeapValid, true, `${code} 日线保留 250 日堆量`)

    const resolved = resolveGuardedSourceIndicators(2, '101', false, basis, null)
    assert.equal(resolved.rows[0].fishText, '—', `${code} 不应误报需前复权输入`)
    assert.equal(resolved.rows[0].cysStatus, 'not-applicable')
    assert.equal(resolved.rows[0].fishTierStatus, 'not-applicable')
  }
})
