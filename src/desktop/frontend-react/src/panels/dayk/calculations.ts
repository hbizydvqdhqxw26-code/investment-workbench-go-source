import type {DayK, DayKBar} from './projection'
import type {AdjustResult, Period} from './period'
import {indicatorSeries} from './indicators.ts'
import {maSeries} from './ma.ts'
import {roundPct, roundPrice} from './round.ts'
import type {SourceIndicatorRow} from '../../core/sourceIndicatorTypes.ts'
import {resolveGuardedSourceIndicators, type BarOrigin, type OriginalPriceBasis} from '../klineTemplate/klineEngine.ts'

export function validKlinePrices(open: number, high: number, low: number, close: number, signed: boolean): boolean {
  if (!signed) return Math.min(open, high, low, close) > 0
  return high >= Math.max(open, close) && low <= Math.min(open, close) && (high !== 0 || low !== 0)
}

function medianOf(vals: readonly (number | null)[]): number | null {
  const nums = vals.filter((v): v is number => typeof v === 'number' && Number.isFinite(v)).sort((a, b) => a - b)
  if (!nums.length) return null
  const mid = Math.floor(nums.length / 2)
  return nums.length % 2 ? nums[mid] : (nums[mid - 1] + nums[mid]) / 2
}

export function finishDayK(
  bars: DayKBar[],
  source: string,
  adjust: AdjustResult,
  digits: number,
  klt: Period = '101',
  barOrigin: BarOrigin = 'native',
  displayCount = bars.length,
  priceBasis: OriginalPriceBasis = 'qfq',
  providerQfqThrough?: string,
  providerQfqSince?: string,
  backendSourceRows?: readonly SourceIndicatorRow[] | null,
): DayK {
  const round = (v: number) => roundPrice(v, digits)
  const closes = bars.map(b => b.close)
  const ma5 = maSeries(closes, 5, round)
  const ma10 = maSeries(closes, 10, round)
  const ma20 = maSeries(closes, 20, round)
  const ma30 = maSeries(closes, 30, round)
  const ma60 = maSeries(closes, 60, round)
  bars.forEach((b, i) => {
    b.ma5 = ma5[i]
    b.ma10 = ma10[i]
    b.ma20 = ma20[i]
    b.ma30 = ma30[i]
    b.ma60 = ma60[i]
    const previousClose = closes[i - 1]
    b.openPct = previousClose > 0 ? roundPct((b.open / previousClose - 1) * 100) : null
  })
  // 五类轻量基础指标（MA/MACD/KDJ/BOLL/RSI）保留前端即时算；4 组原式指标消费 Go 单一真源下发结果。
  const indicators = indicatorSeries(bars, round)
  const {rows: sourceRows, guard: periodGuard} = resolveGuardedSourceIndicators(
    bars.length, klt, barOrigin === 'synthetic', priceBasis, backendSourceRows,
  )
  const start = Math.max(0, bars.length - displayCount)
  const visibleBars = start ? bars.slice(start) : bars
  const medianTurnover = medianOf(visibleBars.map(b => b.turnover))
  return {
    bars: visibleBars, source, adjust, barOrigin, periodGuard, medianTurnover, providerQfqSince, providerQfqThrough,
    indicators: start ? indicators.slice(start) : indicators,
    sourceRows: start ? sourceRows.slice(start) : sourceRows,
  }
}
