import {aggregateAnomalies, type FlowItem} from '../../../panels/anomaly/aggregate'
import type {AnomalyRow} from '../../../panels/anomaly/model'
import {bareCode6, type StockCrossProfile} from '../../../panels/crossContext/model'

export interface IndustryPulse {
  name: string
  count: number
  bull: number
  bear: number
}

export interface AnomalyImpulseSummary {
  total: number
  bullCount: number
  bearCount: number
  bullPct: number | null
  topIndustries: IndustryPulse[]
}

/** 从实时/历史异动流提炼多空冲刺比与最热异动行业 Top N（零新请求）。 */
export function summarizeAnomalyImpulse(rows: readonly AnomalyRow[], topN = 4): AnomalyImpulseSummary {
  let bullCount = 0
  let bearCount = 0
  const byInd = new Map<string, IndustryPulse>()

  for (const r of rows) {
    if (r.bull === true) bullCount++
    else if (r.bull === false) bearCount++

    const ind = r.industry?.trim()
    if (!ind) continue
    let bucket = byInd.get(ind)
    if (!bucket) {
      bucket = {name: ind, count: 0, bull: 0, bear: 0}
      byInd.set(ind, bucket)
    }
    bucket.count++
    if (r.bull === true) bucket.bull++
    else if (r.bull === false) bucket.bear++
  }

  const known = bullCount + bearCount
  const bullPct = known > 0 ? (bullCount / known) * 100 : null
  const topIndustries = [...byInd.values()]
    .sort((a, b) => b.count - a.count || b.bull - a.bull)
    .slice(0, topN)

  return {
    total: rows.length,
    bullCount,
    bearCount,
    bullPct,
    topIndustries,
  }
}

export interface ResonanceBadge {
  key: string
  industry: string
  label: string
  detail: string
  kind: 'board' | 'anchor'
  dir: 'up' | 'down' | 'mixed'
}

/** 提炼 5 分钟同行业 3 只以上共振卡与财联社最新板块异动，用于顶部信号带零悬停直出。 */
export function extractResonanceSignals(
  rows: readonly AnomalyRow[],
  anchors: readonly {id: string; time: string; name: string; dir: 'up' | 'down'}[],
  limit = 3,
): {items: FlowItem[]; badges: ResonanceBadge[]} {
  const items = aggregateAnomalies(rows, anchors)
  const badges: ResonanceBadge[] = []
  const seen = new Set<string>()

  for (const it of items) {
    if (badges.length >= limit) break
    if (it.kind === 'board') {
      if (seen.has(it.industry)) continue
      seen.add(it.industry)
      badges.push({
        key: it.key,
        industry: it.industry,
        label: `${it.industry} ${it.count}只共振`,
        detail: `${it.from}–${it.time} 多 ${it.bull} / 空 ${it.bear} · 领头 ${it.leaders.map(l => l.name).join('、')}`,
        kind: 'board',
        dir: it.bull >= it.bear ? 'up' : 'down',
      })
    } else if (it.kind === 'anchor') {
      if (seen.has(it.name)) continue
      seen.add(it.name)
      badges.push({
        key: it.key,
        industry: it.name,
        label: `${it.name} ${it.dir === 'up' ? '拉升' : '下挫'}`,
        detail: `${it.time} 财联社板块异动`,
        kind: 'anchor',
        dir: it.dir,
      })
    }
  }

  return {items, badges}
}

/** 判断个股是否命中「自选 / 四池连板 / 龙虎榜」高关注身份。 */
export function isFocusedStock(
  code: string,
  stockMap: ReadonlyMap<string, StockCrossProfile>,
): boolean {
  const cross = stockMap.get(bareCode6(code))
  if (!cross) return false
  return Boolean(cross.inWatchlist || cross.pool || cross.lhb)
}

/** 按行业与高关注身份过滤异动条目。 */
export function filterAnomalyRows(
  rows: readonly AnomalyRow[],
  opts: {
    industry: string | null
    onlyFocus: boolean
    stockMap: ReadonlyMap<string, StockCrossProfile>
  },
): AnomalyRow[] {
  return rows.filter(r => {
    if (opts.industry && r.industry?.trim() !== opts.industry) return false
    if (opts.onlyFocus && !isFocusedStock(r.code, opts.stockMap)) return false
    return true
  })
}
