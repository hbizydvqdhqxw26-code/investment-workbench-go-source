import type {IntradayPulseRowWire} from '../../../core/intradayWire'
import {shortDate} from '../../../lib/format'
import type {BinIn, DayIn} from '../../../panels/breadth/model'
import {historySourceName, prevBinCount} from '../../../panels/breadth/model'
import type {AnchorEvent} from '../../../panels/markettemp/model'
import type {LadderItem, PoolCountsData, PoolRow, PromoItem, ThemeGroup} from '../../../panels/pool/model'
import {themeGroups} from '../../../panels/pool/model'
import type {BreadthHeatDay} from '../../../views/BreadthHeatStrip'
import type {DistributionBin} from '../../../views/DistributionStrip'
import type {MarketEventItem} from '../../../views/EventTrack'
import type {PromotionRung, YztOutcomeSummary} from '../../../views/PromotionLadder'
import {finite} from '../../../views/scale'
import {sessionX, type SeriesPoint} from '../../../views/series'

const SHORT_BIN_LABELS: Record<string, string> = {
  limit_down: '跌停',
  lt_n7: '<-7',
  n5_n7: '-5',
  n2_n5: '-2',
  '0_n2': '-0',
  flat: '0',
  '0_2': '+0',
  '2_5': '+2',
  '5_7': '+5',
  gt7: '>7',
  limit_up: '涨停',
}

/** 将大盘财联社异动事件转为底轨时间轴事件项，不再糊在折线上。 */
export function anchorEventsToTrack(anchors: readonly AnchorEvent[]): MarketEventItem[] {
  return anchors.map((a, idx) => ({
    id: `${a.time}-${a.code || a.name}-${idx}`,
    time: a.time,
    title: `${a.name}${a.dir === 'down' ? '回落' : '异动拉升'}`,
    category: 'sector',
    direction: a.dir,
    entity: a.name,
    source: '财联社',
  }))
}

/** 取中位数曲线最后一个有效数值，用于顶栏与指数涨幅直接做剪刀差对照。 */
export function latestFinite(values: readonly (number | null)[] | null | undefined): number | null {
  if (!values?.length) return null
  for (let i = values.length - 1; i >= 0; i--) {
    const v = values[i]
    if (v != null && Number.isFinite(v)) return v
  }
  return null
}

/** 格式化带正负号的成交额增减（元 -> 亿 / 万亿）。 */
export function fmtSignedMoneyDelta(deltaYuan: number | null): string {
  if (deltaYuan == null || !Number.isFinite(deltaYuan)) return '—'
  const sign = deltaYuan > 0 ? '+' : deltaYuan < 0 ? '-' : ''
  const abs = Math.abs(deltaYuan)
  if (abs >= 1e12) return `${sign}${(abs / 1e12).toFixed(2)}万亿`
  if (abs >= 1e8) return `${sign}${Math.round(abs / 1e8).toLocaleString('zh-CN')}亿`
  if (abs >= 1e4) return `${sign}${Math.round(abs / 1e4).toLocaleString('zh-CN')}万`
  return `${sign}${Math.round(abs)}`
}

/** 将 Go 从涨停→跌停排列的 11 档翻转为跌停→涨停（左跌右涨），并对齐昨日同刻分档家数。 */
export function toDistributionBins(
  bins: readonly BinIn[],
  prevBins: readonly number[] | null | undefined,
): DistributionBin[] {
  const ordered = [...bins].reverse()
  return ordered.map(b => ({
    key: b.key,
    label: b.label,
    shortLabel: SHORT_BIN_LABELS[b.key] ?? b.label,
    count: b.count ?? 0,
    prevCount: prevBinCount(b.key, prevBins),
    tone: b.direction,
  }))
}

/** 将历史广度记录转为紧凑 10 日热力块输入。 */
export function toHeatDays(days: readonly DayIn[]): BreadthHeatDay[] {
  return days
    .filter(d => d.up != null && d.down != null && d.flat != null)
    .map(d => ({
      date: d.date,
      label: d.live ? (d.label || shortDate(d.date)) : shortDate(d.date),
      up: d.up as number,
      flat: d.flat as number,
      down: d.down as number,
      sample: d.sample ?? ((d.up as number) + (d.flat as number) + (d.down as number)),
      live: d.live,
      partial: d.status === 'partial',
      sourceLabel: historySourceName(d.source),
    }))
}

export interface PromotionRungWithCodes extends PromotionRung {
  codes: readonly string[]
}

/** 合并「今日连板天梯」与「昨日连板晋级」，自动补齐中间断层板位，高板在上、首板在下。 */
export function buildPromotionRungs(
  ladder: readonly LadderItem[],
  promo: readonly PromoItem[],
): PromotionRungWithCodes[] {
  if (!ladder.length && !promo.length) return []
  const byBoard = new Map<number, LadderItem>()
  for (const s of ladder) byBoard.set(s.boards, s)
  const promoByTarget = new Map<number, PromoItem>()
  for (const p of promo) promoByTarget.set(p.prevBoard + 1, p)

  let maxB = 1
  for (const s of ladder) if (s.boards > maxB) maxB = s.boards
  for (const p of promo) if (p.prevBoard + 1 > maxB && p.promoted > 0) maxB = p.prevBoard + 1

  const rungs: PromotionRungWithCodes[] = []
  for (let b = maxB; b >= 1; b--) {
    const step = byBoard.get(b)
    const p = promoByTarget.get(b)
    rungs.push({
      boards: b,
      label: b === 1 ? '首板' : `${b}板`,
      todayCount: step?.count ?? 0,
      prevBaseCount: p?.total ?? null,
      promoRate: b === 1 ? null : (p?.rate ?? null),
      prevAvgPct: b === 1 ? null : (p?.avgChange ?? null),
      names: step?.names ?? [],
      codes: step?.codes ?? [],
    })
  }
  return rungs
}

/** 从昨日涨停池（d.yzt）现算今日去向分布：连板 / 红盘 / 绿盘 / 跌停，暴露大肉与核按钮结构。 */
export function buildYztOutcome(
  yzt: readonly PoolRow[],
  counts: PoolCountsData,
  errored: boolean,
): YztOutcomeSummary | null {
  if (errored || !yzt.length) return null
  let limitUp = 0
  let red = 0
  let green = 0
  let limitDown = 0
  let sumPct = 0
  let validPct = 0

  for (const r of yzt) {
    const pct = r.changePct
    if (pct == null) continue
    validPct++
    sumPct += pct
    const atLimitUp = r.promoted != null
      ? r.promoted
      : (r.limitPrice != null && r.price != null && r.price >= r.limitPrice - 0.005)
    if (atLimitUp) {
      limitUp++
    } else if (pct <= -9.8 && !r.code.startsWith('30') && !r.code.startsWith('68') && !r.code.startsWith('8') && !r.code.startsWith('4') && !r.code.startsWith('92')) {
      limitDown++
    } else if (pct > 0) {
      red++
    } else {
      green++
    }
  }
  const total = limitUp + red + green + limitDown
  if (!total) return null
  const avgPct = counts.yAvg ?? (validPct > 0 ? sumPct / validPct : null)
  const redRate = counts.yRed ?? ((limitUp + red) / total) * 100
  return {total, limitUp, red, green, limitDown, avgPct, redRate}
}

/** 从涨停池中提取当日封单金额最强的代表股。 */
export function topSealStock(zt: readonly PoolRow[]): PoolRow | null {
  let best: PoolRow | null = null
  for (const r of zt) {
    if (r.sealFund == null || !Number.isFinite(r.sealFund) || r.sealFund <= 0) continue
    if (!best || (best.sealFund ?? 0) < r.sealFund) best = r
  }
  return best
}

/** 提取当日按涨停原因归组的 Top N 主线题材（含代表股与最高板）。 */
export function topThemes(zt: readonly PoolRow[], n = 5): ThemeGroup[] {
  if (!zt.length) return []
  return themeGroups([...zt]).slice(0, n)
}

/** 提取盘中 5 分钟留存里的封板率曲线（消费 IntradayPulse 里的 seal_rate）。 */
export function pulseSealRateSeries(rows: readonly IntradayPulseRowWire[] | null | undefined): SeriesPoint[] {
  return (rows ?? []).flatMap(r => {
    const x = sessionX(r.time)
    return x == null ? [] : [{x, y: finite(r.seal_rate)}]
  })
}
