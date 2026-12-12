import {packetStatus} from '../../core/feed'
import {metricRows} from '../../core/indicators'
import {definePanel, type Snapshot} from '../../core/panels'
import {peekBreadthMetrics} from '../../core/prevMetrics'
import {fullAsOf} from '../../lib/format'
import {BLOCKS, countsOf, sampleOf, totalOf} from './model'
import {peekBreadthHistory, peekOverview} from './projection'
import {BreadthView} from './BreadthView'

const PROJECTION = 'go-stock GetMarketOverview(snapshot) · GetBreadthHistory(local batches) · GetBreadthMetrics(广度指标带)'

/** 交给模型的 data：与 Go `data.MarketOverview` / `data.BreadthHistory` 键名对齐（snake_case）。
 *  未知保持 null；历史只列本地批次里真实存在的交易日，没有就少一行，不补 0。 */
function breadthPacket(metrics: ReturnType<typeof metricRows>) {
  const f = peekOverview()
  const hf = peekBreadthHistory()
  const ov = f.data
  if (!ov && hf.data == null) return null
  const c = countsOf(ov)
  return {
    up: c.up,
    down: c.down,
    flat: c.flat,
    known: c.known,
    sample: sampleOf(ov, c),
    total: totalOf(c),
    limit_up: ov?.limitUp ?? null,
    limit_down: ov?.limitDown ?? null,
    median: ov?.median ?? null,
    // 指标带：视图与快照读同一份 metricRows 投影（id/value/prev_value/prev_as_of/…）
    metrics,
    bins: ov?.bins.map(b => ({key: b.key, label: b.label, direction: b.direction, count: b.count})) ?? null,
    date: ov?.date ?? null,
    as_of: ov?.asOf ?? null,
    stale: ov?.stale ?? null,
    quoted: ov?.quoted ?? null,
    universe: ov?.universe ?? null,
    history: hf.data?.map(d => ({
      date: d.date,
      up: d.up,
      down: d.down,
      flat: d.flat,
      sample: d.sample,
      source: d.source,
      status: d.status,
      as_of: d.asOf,
      fetched_at: d.fetchedAt,
      universe: d.universe,
      quoted: d.quoted,
      phase: d.phase,
      note: d.note,
    })) ?? null,
  }
}

export const breadthPanel = definePanel({
  type: 'breadth',
  title: '涨跌分布',
  description: '全市场涨跌家数与占比 · 11 档分布 · 近十日广度',
  keywords: 'zdfb zhangdiefenbu breadth 涨跌分布 涨跌家数 广度',
  group: '大盘与资金',
  // 涨跌分布是全市场统计，不跟任何标的（由组件自己声明，不在 PanelFrame 里按类型硬编码）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(): Snapshot {
    const f = peekOverview()
    const hf = peekBreadthHistory()
    const pf = peekBreadthMetrics()
    const ov = f.data
    const metrics = metricRows(pf.data, 'breadth')
    const c = countsOf(ov)
    const sample = sampleOf(ov, c)
    const errors: Record<string, string> = {}
    if (f.error) errors.overview = f.error
    if (hf.error) errors.history = hf.error
    if (pf.error) errors.metrics = pf.error

    const notes: string[] = []
    if (ov && !c.known) notes.push('涨/跌/平有字段缺失，计数与占比按未知处理')
    if (ov && sample == null) notes.push('样本数缺失，不拿三者部分和冒充')
    if (hf.data && !hf.data.length && !hf.error) notes.push('本地复盘批次里没有历史广度记录')
    if (hf.error) notes.push((hf.quality === 'partial' ? '历史部分缺失：' : '历史未更新：') + hf.error)
    if (!pf.data && pf.error) notes.push(`指标带未取到：${pf.error}（今昨对比为未知，不是 0）`)
    else if (pf.error) notes.push(`指标带未更新：${pf.error}`)
    if (ov?.stale) notes.push('快照未更新（stale）')
    if (ov?.error) notes.push(`部分数据未更新：${ov.error}`)
    // 快照对象（MarketOverview）没有来源字段：provider 只能为 null，理由写进 note
    notes.push('源未记来源：GetMarketOverview 只回统计，不回来源')

    let status = packetStatus(f.quality, !!ov)
    if (status === 'ok' && (hf.quality === 'error' || hf.quality === 'partial')) status = 'partial'
    if (status === 'ok' && (pf.quality === 'error' || pf.quality === 'partial')) status = 'partial'
    if (!ov && hf.data !== null) status = hf.quality === 'error' ? 'stale' : 'partial'
    const data = breadthPacket(metrics)

    return {
      type: 'breadth',
      source: 'live',
      projection: PROJECTION,
      params: {},
      asOf: ov ? fullAsOf(ov.asOf, ov.date) : f.asOf,
      fetchedAt: f.fetchedAt,
      status,
      errors,
      provider: null,
      note: notes.join('；'),
      data: data && {
        ...data,
        metrics_as_of: pf.data?.as_of ?? null,
        metrics_prev_date: pf.data?.prev_date ?? null,
        metrics_phase: pf.data?.phase ?? null,
      },
    }
  },
  commands: ['canvas.removePanel', 'ai.ref.add'],
  // 内容块清单（v2.1 §7.2）：核心数 / 占比条 / 涨停跌停中位 / 11 档 / 近十日 / 页脚，最小尺寸见 model.ts。
  blocks: BLOCKS,
  // 自定：拖缩下限按最小内容盒给——宽 120 时「涨 / 跌」各一行；高 100 减掉容器头 38 剩 62，
  // 放得下两行计数（实测 48.4 + 段首 6 + 段底 4 + 边框 1 = 59.4，取 60）。再小就连核心数都放不下。
  minPxW: 120,
  minPxH: 100,
  defaultW: 4,
  defaultH: 8,
  View: BreadthView,
})
