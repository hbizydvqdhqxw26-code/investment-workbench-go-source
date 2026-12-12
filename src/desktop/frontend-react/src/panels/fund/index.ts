import {z} from 'zod'
import type {PanelInstance} from '../../core/appState'
import {defineCommand} from '../../core/commands'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {fullAsOf} from '../../lib/format'
import {
  codeFieldOf, fundKltOf, fundTabOf, fundTypeOf, marketOf, PAGE_SIZE, pageOf, sortFieldOf, sortOrderOf, type FundCard,
} from './model'
import {
  FOLLOW_PAGE_SIZE, loadFundKline, loadHistory, loadHoldings, peekFollow, peekRanking, type RankData,
} from './projection'
import {FundView, rankRowPacket, ROWS_CAP} from './FundView'

const PROJECTION = 'go-stock GetFollowedFundPaged(page,size,keyword) / GetFundRanking(market,type,sort,order,page,size) · ' +
  'FollowFund / UnFollowFund · GetFundTop10Holdings(code) · GetFundHistoryNetValue(code,30) · GetFundKLine(code,klt,limit)'

/** 包里的单位说明（净值是元口径的每份净值；规模是亿元，键名带 _yi 标明口径，数值不换）。 */
const FUND_UNITS = {
  nav: '元/份（净值，四位小数）',
  accumulated: '元/份',
  price: '元',
  growth: '百分数（3.5 表示 3.5%）',
  ratio: '百分数（占基金净资产）',
  scale_yi: '亿元',
} as const

const NO_PROVIDER = '源未记来源：基金这几路接口只回行集，不回来源字段'

const cardPacket = (c: FundCard) => ({
  ...codeFieldOf(c.code),
  name: c.name,
  type: c.type,
  company: c.company,
  manager: c.manager,
  scale_yi: c.scale,
  nav: c.nav,
  nav_date: c.navDate,
  accumulated: c.accumulated,
  estimate: c.estimate,
  estimate_rate: c.estimateRate,
  estimate_time: c.estimateTime,
  actual_rate: c.actualRate,
  on_exchange: c.onExchange,
  growth: Object.fromEntries(c.growths.map(g => [g.key, g.value])),
})

/** 基金（迁移序 20）。两个页签的参数（页签、页码、关键词、市场/类型/排序）都存在容器 params 里随布局存档；
 *  每个页签只订阅自己那条投影。关注/取关只走 Go 的 FollowFund / UnFollowFund（与复盘版同一张表）。 */
export const fundPanel = definePanel({
  type: 'fund',
  title: '基金',
  description: '基金自选（估值/净值/涨跌/十大持仓，60 秒刷新）· 基金排行（场外/场内 × 类型 × 排序）· 历史净值',
  keywords: 'jijin fund 基金 自选基金 基金排行 净值 估值 ETF LOF 场外 场内 十大持仓',
  group: '行情',
  // 基金不是标的：不跟联动组里的股票（R-WB-116）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const tab = fundTabOf(params.tab)
    const errors: Record<string, string> = {}

    if (tab === 'follow') {
      const page = pageOf(params.fpage)
      const kw = typeof params.kw === 'string' ? params.kw : ''
      const f = peekFollow(page, FOLLOW_PAGE_SIZE, kw)
      const d = f.data
      if (f.error && !d) errors.snapshot = f.error
      if (f.quality === 'error' && d) errors.refresh = f.error ?? '本次刷新失败'
      const notes: string[] = ['每 60 秒刷新一次（非交易时段 5 分钟）；估值/净值取不到时是 null，不是 0']
      if (d?.note) notes.push(d.note)
      if (f.quality === 'error' && d) notes.push('本次刷新失败，沿用上一份')
      notes.push(NO_PROVIDER)
      return {
        type: 'fund',
        source: 'live',
        projection: PROJECTION,
        params: {tab, page, page_size: FOLLOW_PAGE_SIZE, keyword: kw},
        asOf: d?.asOf ?? f.asOf,
        fetchedAt: f.fetchedAt,
        status: packetStatus(f.quality, !!d, d?.cards.length === 0),
        errors,
        provider: null,
        note: notes.join('；'),
        data: d
          ? {
              tab,
              rows: d.cards.map(cardPacket),
              units: FUND_UNITS,
              as_of: d.asOf,
              total: d.total,
              page: d.page,
              pages: d.pages,
              page_size: d.pageSize,
              keyword: d.keyword,
              errors,
            }
          : null,
      }
    }

    const market = marketOf(params.market)
    const fundType = fundTypeOf(market, params.ftype)
    const sortField = sortFieldOf(params.sort)
    const sortOrder = sortOrderOf(params.order)
    const page = pageOf(params.page)
    const f = peekRanking(market, fundType, sortField, sortOrder, page, PAGE_SIZE)
    const d: RankData | null = f.data
    if (f.error && !d) errors.snapshot = f.error
    if (f.quality === 'error' && d) errors.refresh = f.error ?? '本次刷新失败'
    const notes: string[] = []
    if (d?.note) notes.push(d.note)
    if (f.quality === 'error' && d) notes.push('本次刷新失败，沿用上一份')
    notes.push(NO_PROVIDER)
    return {
      type: 'fund',
      source: 'live',
      projection: PROJECTION,
      params: {tab, market, fund_type: fundType, sort: sortField, order: sortOrder, page},
      asOf: d?.asOf ?? f.asOf,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!d, d?.rows.length === 0),
      errors,
      provider: null,
      note: notes.join('；'),
      data: d
        ? {
            tab,
            rows: d.rows.slice(0, ROWS_CAP).map(rankRowPacket),
            rows_capped_at: ROWS_CAP,
            units: FUND_UNITS,
            as_of: d.asOf,
            total: d.total,
            page: d.page,
            pages: d.pages,
            market,
            fund_type: fundType,
            sort: sortField,
            order: sortOrder,
            errors,
          }
        : null,
    }
  },
  commands: ['panel.setParams', 'fund.holdings', 'fund.history', 'canvas.removePanel', 'ai.ref.add'],
  blocks: [
    {id: 'tabs', minW: 180, minH: 34},
    {id: 'body', minW: 180, minH: 120},
    {id: 'foot', minW: 180, minH: 24},
  ],
  minPxW: 260,
  minPxH: 200,
  defaultW: 8,
  defaultH: 12,
  View: FundView,
})

/** 取某只基金的十大持仓（占净资产比例是百分数；报告期一起给出，取不到就是 null）。 */
defineCommand({
  id: 'fund.holdings',
  title: '取某只基金的十大持仓（占比百分数 + 报告期 + 最新价/涨跌幅）',
  params: z.object({
    code: z.string().min(1).describe('基金代码，如 110022'),
  }),
  risk: 'read',
  log: false,
  async run({code}) {
    const res = await loadHoldings(code)
    return {
      code,
      units: {ratio: FUND_UNITS.ratio, price: FUND_UNITS.price, growth: FUND_UNITS.growth},
      ...res.data,
    }
  },
})

/** 取某只基金的历史净值（近 30 条）与指定周期的净值 K 线（101 日 / 102 周 / 103 月）。 */
defineCommand({
  id: 'fund.history',
  title: '取某只基金近 30 条历史净值 + 指定周期（日/周/月）的净值 K 线',
  params: z.object({
    code: z.string().min(1).describe('基金代码，如 110022'),
    klt: z.enum(['101', '102', '103']).optional().describe('101=日，102=周，103=月；不给按日'),
  }),
  risk: 'read',
  log: false,
  async run({code, klt}) {
    const period = fundKltOf(klt)
    const hist = await loadHistory(code, 30)
    const kline = await loadFundKline(code, period)
    return {
      code,
      klt: period,
      units: {nav: FUND_UNITS.nav, accumulated: FUND_UNITS.accumulated, growth: FUND_UNITS.growth},
      rows: hist.data.rows,
      rows_count: hist.data.rows.length,
      as_of_full: fullAsOf(hist.data.asOf),
      bars_count: kline.data.bars.length,
      source: kline.data.source,
      adjustment: kline.data.adjustment,
      bars_from: kline.data.bars[0]?.day ?? null,
      bars_to: kline.data.bars[kline.data.bars.length - 1]?.day ?? null,
      notes: [hist.data.note, kline.data.note].filter(Boolean),
    }
  },
})
