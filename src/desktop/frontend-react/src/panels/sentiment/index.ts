import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {peekSentimentMetrics} from '../../core/prevMetrics'
import {normalizeCode} from '../../lib/format'
import {SEAL_BUCKET_LABELS, unknownPools, poolCountsPacket} from '../pool/model'
import {peekPool, poolSnapshotMeta, sourceLine} from '../pool/projection'
import {metricsMatchPoolDate, sentimentMetrics} from './metrics'
import {BLOCKS} from './model'
import {SentimentView} from './SentimentView'

const PROJECTION = 'go-stock GetPoolSnapshot(date="") · GetSentimentMetrics(短线情绪指标带)'

/** 交给模型的单位说明：金额元，比率与涨幅是百分数。 */
const UNITS = {
  seal_rate: '百分数（83.3 表示 83.3%）',
  break_rate: '百分数',
  y_rate: '百分数',
  y_avg_change: '百分数',
  y_red_rate: '百分数',
  rate: '百分数',
  avg_change: '百分数',
}

/** 短线情绪（迁移序 7，R-WB-054）。与涨停池共用 pool:snapshot 这一条投影（开两块也只打一轮）。
 *  包里的行集只给聚合后的桶（卡面第 5 条）：明细在涨停池那份包里，这里不重复搬一遍。 */
export const sentimentPanel = definePanel({
  type: 'sentiment',
  title: '短线情绪',
  description: '涨停/炸板/跌停 · 封板率 · 连板结构 · 晋级 · 首封时段 · 涨停行业',
  keywords: 'dxqx duanxianqingxu sentiment 短线情绪 情绪 封板率 晋级率',
  group: '大盘与资金',
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(): Snapshot {
    const f = peekPool()
    const pf = peekSentimentMetrics()
    const d = f.data
    const {notes, ...meta} = poolSnapshotMeta(f)
    const metrics = d ? sentimentMetrics(d, pf.data) : []
    const metricsMeta = d && metricsMatchPoolDate(d, pf.data) ? pf.data : null
    if (d && pf.data && !metricsMeta) notes.push('指标带与池子数据日不一致，今昨对比未知')
    if (pf.error) {
      meta.errors.metrics = pf.error
      notes.push('指标带未更新：' + pf.error)
    }
    const empty = !!d && !d.zt.length && !d.zb.length && !d.dt.length && !d.yzt.length && !unknownPools(d).length
    const status = packetStatus(f.quality, !!d, empty)
    const packetStatusFinal = status === 'ok' && (pf.quality === 'error' || pf.quality === 'partial') ? 'partial' : status

    const derived = d?.derived ?? null
    const buckets = d && !d.errors.ZT ? (derived?.firstSealBuckets ?? null) : null
    const industries = d && !d.errors.ZT ? (derived?.industries.slice(0, 5) ?? null) : null
    const seal = d && !d.errors.ZT ? (derived?.sealStructure ?? null) : null
    const themes = d && !d.errors.ZT ? (derived?.themes.slice(0, 5) ?? null) : null
    const yztOutcome = d && !d.errors.YZT ? (derived?.yztOutcome ?? null) : null

    return {
      type: 'sentiment',
      ...meta,
      projection: PROJECTION,
      params: {},
      status: packetStatusFinal,
      note: notes.join('；'),
      data: d
        ? {
            units: UNITS,
            date: d.date,
            fetched_at: meta.fetchedAt,
            layer: d.layer,
            requested_date: d.requestedDate,
            source_line: sourceLine(d),
            counts: poolCountsPacket(d),
            // 现值来自共享池，今昨对比取同交易日的指标带
            metrics,
            metrics_as_of: metricsMeta?.as_of ?? null,
            metrics_prev_date: metricsMeta?.prev_date ?? null,
            metrics_phase: metricsMeta?.phase ?? null,
            // 哪几项是「没取到」而不是 0
            unknown_counts: unknownPools(d),
            ladder: d.errors.ZT ? null : d.ladder.map(s => ({boards: s.boards, count: s.count, names: s.names, codes: s.codes.map(normalizeCode)})),
            promotion: d.errors.YZT ? null : d.promotion.map(p => ({
              prev_board: p.prevBoard, total: p.total, promoted: p.promoted,
              rate: p.rate, avg_change: p.avgChange, red_rate: p.redRate,
            })),
            // 聚合后的后端单一真源桶（null = 上游没取到，不是「0 家」）
            first_seal: buckets ? {labels: [...SEAL_BUCKET_LABELS], counts: buckets} : null,
            themes,
            top3_theme_share_pct: d.errors.ZT ? null : (derived?.top3ThemeSharePct ?? null),
            theme_unavailable: d.errors.ZT ? true : Boolean(d.errors.THS || derived?.themeUnavailable),
            industries,
            seal_structure: seal,
            yzt_outcome: yztOutcome,
            errors: d.errors,
          }
        : null,
    }
  },
  commands: ['canvas.removePanel', 'ai.ref.add'],
  blocks: BLOCKS,
  // 自定：宽度低于 200 时连「涨停/炸板/跌停 + 封板率」那一行都挤，退到更小就没意义了
  minPxW: 200,
  minPxH: 96,
  defaultW: 6,
  defaultH: 12,
  View: SentimentView,
})
