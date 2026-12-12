import {type PanelInstance} from '../../core/appState'
import {definePanel, type Snapshot, type PacketStatus} from '../../core/panels'
import {packetStatus} from '../../core/feed'
import {metricRows} from '../../core/indicators'
import {peekMarketTempMetrics} from '../../core/prevMetrics'
import {unitsOf} from '../../core/units'
import {amountState, type IndexIn} from './model'
import {peekAnchors, peekMarketTrend, type MarketTrendData} from './projection'
import {indexAsOf} from './trendResult'
import {MarketTempView} from './MarketTempView'

const PROJECTION = 'go-stock GetMarketTrend · GetSectorAnchors(cls) · GetMarketTempMetrics'

/** 交给模型的 data：五个指数摘要 + 当前大图点位 + 两市成交额曲线 + 过滤后的异动。
 *  键名与 Go `market.MarketTrend` / `board.SectorAnchor` 对齐（snake_case），视图与模型读同一份投影。 */
function marketTrendPacket(
  main: IndexIn | null,
  data: MarketTrendData | null,
  anchors: {time: string; name: string; dir: 'up' | 'down'}[],
) {
  if (!data) return null
  return {
    index: main ? {
      provider: main.provider ?? null,
      retained: main.retained ?? false,
      code: main.code,
      name: main.name,
      date: main.date,
      pre_close: main.preClose,
      price: main.price,
      change_pct: main.changePct,
      points: main.points.map(p => ({time: p.t, price: p.price, amount: p.amount})),
    } : null,
    indices: data.indices.map(i => ({
      provider: i.provider ?? null,
      retained: i.retained ?? false,
      code: i.code,
      name: i.name,
      date: i.date,
      pre_close: i.preClose,
      price: i.price,
      change_pct: i.changePct,
      points_count: i.points.length,
    })),
    amount: {
      provider: data.amount.provider ?? null,
      today: data.amount.today.map(p => ({time: p.t, cum: p.cum})),
      prev: data.amount.prev.map(p => ({time: p.t, cum: p.cum})),
      today_total: data.amount.todayTotal,
      today_sh: data.amount.todaySH,
      today_sz: data.amount.todaySZ,
      prev_total: data.amount.prevTotal,
      prev_at_now: data.amount.prevAtNow,
      diff_pct: data.amount.diffPct,
      today_date: data.amount.todayDate,
      prev_date: data.amount.prevDate,
      last_time: data.amount.lastTime,
      today_incomplete: data.amount.todayIncomplete ?? null,
    },
    anchors: anchors.map(a => ({time: a.time, name: a.name, dir: a.dir})),
  }
}

/** 源成功但一个指数都没有时的包形状（来源成功但为空，不是取数失败）：与 marketTrendPacket 同键，集合为空、数值未知。 */
function emptyTrendPacket() {
  return {
    index: null,
    indices: [],
    amount: {
      today: [], prev: [], today_total: null, today_sh: null, today_sz: null,
      prev_total: null, prev_at_now: null, diff_pct: null,
      today_date: null, prev_date: null, last_time: null, today_incomplete: null,
    },
    anchors: [],
  }
}

export const marketTempPanel = definePanel({
  type: 'markettemp',
  title: '大盘温度',
  description: '五个指数分时 + 两市成交额；上证叠财联社板块异动',
  keywords: 'dpwd dapanwendou market temp 大盘温度',
  group: '大盘与资金',
  // 大盘温度是五个指数的统计，不跟任何个股/板块，所以不显示联动标的。联动组选中、切「无」两态都不挂标的。
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const selected = typeof panel?.params?.index === 'string' ? panel.params.index : 'sh000001'
    const trend = peekMarketTrend()
    const pf = peekMarketTempMetrics()
    const metrics = metricRows(pf.data, 'markettemp')
    const data = trend.data
    const main = data?.indices.find(i => i.code === selected) ?? null
    const anchorsFeed = main?.code === 'sh000001' ? peekAnchors(main.date) : null
    const anchors = anchorsFeed?.data ?? []
    const base = {type: 'markettemp', source: 'live' as const, projection: PROJECTION, provider: data?.provider ?? null}
    const sourceNote = data?.provider ? '' : '源未记来源：GetMarketTrend 未回来源'
    const errors: Record<string, string> = {}
    if (trend.error) errors.market = trend.error
    if (anchorsFeed?.error) errors.anchors = anchorsFeed.error
    if (pf.error) errors.metrics = pf.error

    const hasTrend = !!data && (data.indices.length > 0 || data.amount.today.length > 0 || data.amount.prev.length > 0)
    if (!hasTrend) {
      // 源成功但一个指数都没有：目标集合为空（empty），包仍是形状完整的空对象；其余情况 data 为 null
      const status = packetStatus(trend.quality, !!data, !!data)
      return {
        ...base,
        params: {index: selected},
        asOf: trend.asOf,
        fetchedAt: trend.fetchedAt,
        status,
        errors,
        note: [trend.quality === 'error' ? trend.error : '还没有取到大盘分时', sourceNote].filter(Boolean).join('；'),
        data: status === 'unavailable' ? null : {...emptyTrendPacket(), metrics},
      }
    }

    let status: PacketStatus = packetStatus(trend.quality, !!data)
    if (status === 'ok' && (!main || anchorsFeed?.error)) status = 'partial'
    if (status === 'ok' && (pf.quality === 'error' || pf.quality === 'partial')) status = 'partial'

    const notes: string[] = []
    if (!main) notes.push(`指数 ${selected} 的分时未取到`)
    else if (main.code !== 'sh000001') notes.push('财联社异动只在上证指数（sh000001）上标注')
    else if (main.date) notes.push(`异动按指数交易日 ${main.date} 过滤；c_time 日期对不上不标`)
    if (main && main.preClose == null) notes.push('源没给昨收，对称轴按首点兜底，右轴百分比不画')
    if (main?.retained) notes.push('本轮沿用同一交易日的分时')
    if (data.amount.todayIncomplete) notes.push(data.amount.todayIncomplete)
    else if (amountState(data.amount).delta == null) notes.push('量能字段不全（今日累计/昨日同期），放量/缩量未判定')
    if (trend.error) notes.push(`部分数据未更新：${trend.error}`)
    if (anchorsFeed?.error) notes.push(`异动取数失败：${anchorsFeed.error}`)
    if (!pf.data && pf.error) notes.push(`指标带未取到：${pf.error}（今昨对比为未知，不是 0）`)
    else if (pf.error) notes.push(`指标带未更新：${pf.error}`)
    if (sourceNote) notes.push(sourceNote)

    return {
      ...base,
      params: {index: selected, date: main?.date ?? null},
      asOf: indexAsOf(main) ?? trend.asOf,
      fetchedAt: trend.fetchedAt,
      status,
      errors,
      note: notes.join('；'),
      units: unitsOf(['price', 'amount']),
      data: {
        ...marketTrendPacket(main, data, anchors),
        metrics,
        metrics_as_of: pf.data?.as_of ?? null,
        metrics_prev_date: pf.data?.prev_date ?? null,
        metrics_phase: pf.data?.phase ?? null,
      },
    }
  },
  commands: ['panel.setParams', 'panel.setLink', 'canvas.removePanel', 'ai.ref.add'],
  // 内容块清单（规范 v2.1 §7.2，本卡只登记声明位；接 usePanelFits 随迁移卡做，形态不动）：
  //   充裕 = 指数条 1 行 + 指标带 1 行 + 主图 + 成交额 96 图 + 页脚；
  //   中等 = 指数条收成紧凑两列（宽 <560，约 74 高），成交额图先让位（宽 <380 或高 <340）；
  //   窄、矮 = 当前指数名 / 点位 / 涨幅 + 主图，指数条只留当前项。
  // 指数条一行 ≈ py-1 8 + 名称行 17 + 价格/迷你线 18；指标带 = 标签 11 + 大字 20 + 昨值 10.5 + 内距；
  // 成交额 = 标题 20 + 图 96 + 内距 10。
  // 迁移时把上面「中等 / 窄、矮」写成各自的 variants（缩小 / 换排版），不再按宽度区间分支。
  blocks: [
    {id: 'indexbar', minW: 220, minH: 43},
    {id: 'metrics', minW: 300, minH: 52},
    {id: 'chart', minW: 240, minH: 72},
    {id: 'amount', minW: 280, minH: 126},
    {id: 'foot', minW: 200, minH: 28},
  ],
  minPxW: 300,
  minPxH: 260,
  defaultW: 8,
  defaultH: 12,
  View: MarketTempView,
})
