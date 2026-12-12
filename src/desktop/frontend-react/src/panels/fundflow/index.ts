import {z} from 'zod'
import type {PanelInstance} from '../../core/appState'
import {defineCommand} from '../../core/commands'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {unitsOf} from '../../core/units'
import {thsBoardID} from '../../lib/contract'
import {fullAsOf} from '../../lib/format'
import {peekMinute} from '../minute/projection'
import {
  boardFlowDate, boardFlowSelection, dateOf, FF_UNITS, ffTabOf, flowDirOf, industryBoardSort, industrySortOf, kindLabel, splitTop, stockSortOf, TOP_N,
  type FundFlowTab, type IndustryRow, type StockRow,
} from './model'
import {loadSeries, peekBoardSeries, peekFlowLines, peekIndustry, peekStock, peekTop, seriesPacket, topRowPacket} from './projection'
import {FundFlowView} from './FundFlowView'

const PROJECTION = 'go-stock GetBoardRank(industry, change|main, desc, 100) / GetMoneyRankSina(sort) · ' +
  'GetBKFundFlowTopListByDate / GetBKFundFlowListByDate · GetConceptFundFlowTopListByDate / GetConceptFundFlowListByDate'

const ROWS_CAP = 40

/** 包内数值字段的基本单位（C04）：金额元、换手率与涨幅百分数、价格元；单位表来自 core/units。 */
const PACKET_UNITS = unitsOf(['net_inflow', 'amount', 'price', 'turnover'])
const NO_PROVIDER = '源未记来源：新浪/东财资金流接口只回行集，不回来源字段'

/** 行业行：东财板块排行的 net_inflow 是主力净额（main_net），源不提供总流入/流出，故不给 in/out 字段。 */
const industryPacket = (r: IndustryRow) => ({
  code: r.code,
  name: r.name,
  change_pct: r.changePct,
  net_inflow: r.netAmount,
  net_ratio: r.netPct,
  leader: r.leader,
  leader_change_pct: r.leaderChangePct,
  leader_price: r.leaderPrice,
  leader_net_ratio: r.leaderNetPct,
})

const stockPacket = (r: StockRow) => ({
  code: r.code,
  name: r.name,
  price: r.price,
  change_pct: r.changePct,
  turnover: r.turnoverPct,
  amount: r.amount,
  in_amount: r.inAmount,
  out_amount: r.outAmount,
  net_inflow: r.netAmount,
  net_ratio: r.netPct,
  main_out: r.mainOut,
  main_in: r.mainIn,
  main_net: r.mainNet,
  main_ratio: r.mainPct,
  retail_out: r.retailOut,
  retail_in: r.retailIn,
  retail_net: r.retailNet,
  retail_ratio: r.retailPct,
})

/** 资金流向（迁移序 15）。页签/子排序/日期/选中的板块都存在容器 params（随布局保存）；
 *  每条投影只在自己那个页签上订阅，切走就停。点行只做联动（行业→板块、个股→个股），
 *  板块/概念点行把联动组切到该板块（旁边的成分股/日K/分时跟着走），双击打开板块看板。 */
export const fundflowPanel = definePanel({
  type: 'fundflow',
  title: '资金流向',
  description: '行业/概念/个股主力净额与双极流向、盘中轨迹与15分热力 · 点行联动、双击看板块看板',
  keywords: 'zijinliuxiang fundflow zijin fangxiang flowbars 资金 资金流向 资金方向 净流入 主力 散户 板块资金 概念资金 背离',
  group: '大盘与资金',
  // 全市场排名，不跟联动组里的某只标的（R-WB-116）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const tab: FundFlowTab = ffTabOf(params.tab)
    const errors: Record<string, string> = {}

    const selection = boardFlowSelection(params)
    if (selection) {
      const {kind, code, name} = selection
      const ths = !!thsBoardID(code)
      const date = boardFlowDate(peekMinute(code).data?.date)
      const f = peekBoardSeries(kind, code, date)
      const d = f?.data ?? null
      if (f?.error) errors[d ? 'refresh' : 'series'] = f.error
      const status = f ? packetStatus(f.quality, !!d, d?.points.length === 0) : 'unavailable'
      return {
        type: 'fundflow',
        source: 'live',
        projection: PROJECTION,
        params: {kind, code, date: d?.actualDate ?? date, view: 'boardSeries'},
        asOf: null,
        fetchedAt: d?.collectedAt ?? null,
        status,
        errors,
        provider: ths && d?.points.length ? '同花顺资金榜' : null,
        units: {net_inflow: PACKET_UNITS.net_inflow},
        note: [
          d?.note,
          status === 'stale' ? '本次刷新失败，沿用上一份采集' : null,
          ths ? '同花顺资金榜净额，collected_at 是采集时刻' : '本机资金快照，源未记录来源和行情时点，collected_at 是采集时刻',
        ].filter(Boolean).join('；'),
        data: d ? {...seriesPacket(d), kind, name} : null,
      }
    }

    if (tab === 'industry') {
      const sort = industrySortOf(params.ind)
      const f = peekIndustry(sort)
      const d = f.data
      if (f.error && !d) errors.snapshot = f.error
      if (f.quality === 'error' && d) errors.refresh = f.error ?? '本次刷新失败'
      const notes: string[] = []
      if (d?.note) notes.push(d.note)
      if (f.quality === 'error' && d) notes.push('本次刷新失败，沿用上一份')
      return {
        type: 'fundflow',
        source: 'live',
        projection: PROJECTION,
        params: {tab, sort, board_sort: industryBoardSort(sort)},
        asOf: d?.asOf ?? f.asOf,
        fetchedAt: f.fetchedAt,
        status: packetStatus(f.quality, !!d, d?.rows.length === 0),
        errors,
        provider: d?.provider ?? null,
        units: PACKET_UNITS,
        note: [
          ...(notes.length ? notes : ['东财行业板块排行：net_inflow 是主力净额，源不提供总流入/流出']),
          '单页最多 100 条，未返回的行业仍可能存在',
        ].join('；'),
        data: d
          ? {
              kind: 'industry',
              date: null,
              units: FF_UNITS,
              as_of: d.asOf,
              rows: d.rows.slice(0, ROWS_CAP).map(industryPacket),
              rows_capped_at: ROWS_CAP,
              errors,
            }
          : null,
      }
    }

    if (tab === 'stock') {
      const sort = stockSortOf(params.stock)
      const f = peekStock(sort)
      const d = f.data
      if (f.error && !d) errors.snapshot = f.error
      if (f.quality === 'error' && d) errors.refresh = f.error ?? '本次刷新失败'
      const notes: string[] = []
      if (d?.note) notes.push(d.note)
      if (f.quality === 'error' && d) notes.push('本次刷新失败，沿用上一份')
      return {
        type: 'fundflow',
        source: 'live',
        projection: PROJECTION,
        params: {tab, sort},
        asOf: d?.asOf ?? f.asOf,
        fetchedAt: f.fetchedAt,
        status: packetStatus(f.quality, !!d, d?.rows.length === 0),
        errors,
        provider: null,
        units: PACKET_UNITS,
        note: [...(notes.length ? notes : ['新浪这一路不带行情时点，as_of 为空（只有取数时刻）']), NO_PROVIDER].join('；'),
        data: d
          ? {
              kind: 'stock',
              date: null,
              units: FF_UNITS,
              as_of: d.asOf,
              rows: d.rows.slice(0, ROWS_CAP).map(stockPacket),
              rows_capped_at: ROWS_CAP,
              errors,
            }
          : null,
      }
    }

    const kind = tab === 'concept' ? 'concept' : 'sector'
    // 线族 / 热力画法：交给模型的是画面上那几个板块的主力累计、最近 15 分钟变化、拐头与连续天数
    const view = params.view === 'lines' || params.view === 'heat' ? params.view : 'rank'
    if (view !== 'rank') {
      const lf = peekFlowLines(kind === 'concept' ? 'concept' : 'industry')
      const m = lf.data
      const brief = (side: 'in' | 'out') => (m?.boards ?? []).filter(b => b.side === side).map(b => ({
        code: b.code, name: b.name, main_net: b.last, last_15m_change: b.deltas[b.deltas.length - 1] ?? null,
        turn: b.turn === 'down' ? '拐头流出' : b.turn === 'up' ? '回流' : null, streak_days: b.streak,
      }))
      return {
        type: 'fundflow', source: 'live', projection: PROJECTION, params: {tab, kind, view},
        asOf: lf.asOf, fetchedAt: lf.fetchedAt, status: packetStatus(lf.quality, !!m, !!m && m.boards.length === 0),
        errors: lf.error ? {snapshot: lf.error} : {}, provider: null,
        units: {...PACKET_UNITS, main_net: '元', last_15m_change: '元', streak_days: '天'},
        note: [m?.note, '本机资金快照（每 60 秒）；streak_days 正为连续流入、负为连续流出，日度表 2026-11-14 起留存', NO_PROVIDER].filter(Boolean).join('；'),
        data: m && {kind, view, date: m.date, inflow: brief('in'), outflow: brief('out')},
      }
    }
    const dir = flowDirOf(params.dir)
    const date = dateOf(params.date)
    const f = peekTop(kind, date)
    const d = f.data
    if (f.error && !d) errors.snapshot = f.error
    if (f.quality === 'error' && d) errors.refresh = f.error ?? '本次刷新失败'
    const sp = d ? splitTop(d.rows, TOP_N) : {inflow: [], outflow: [], zero: 0}
    const shown = dir === 'in' ? sp.inflow : sp.outflow
    const topStatus = packetStatus(f.quality, d !== null, shown.length === 0)
    const notes = ['日期与记录时间来自本地采集，行情时点未知']
    if (d?.note) notes.push(d.note)
    if (f.quality === 'error' && d) notes.push('排行未更新，显示上次排行')
    return {
      type: 'fundflow',
      source: 'live',
      projection: PROJECTION,
      params: {tab, kind, date, dir},
      asOf: null,
      fetchedAt: f.fetchedAt,
      status: topStatus,
      errors,
      provider: null,
      units: PACKET_UNITS,
      note: [...notes, NO_PROVIDER].join('；'),
      data: d
        ? {
            kind,
            date,
            dir,
            top_status: topStatus,
            units: FF_UNITS,
            as_of: null,
            collected_at: d?.collectedAt ?? null,
            rows: shown.slice(0, TOP_N).map((r, i) => ({side: dir, rank: i + 1, ...topRowPacket(r)})),
            counts: {inflow: sp.inflow.length, outflow: sp.outflow.length, zero: sp.zero},
            errors,
          }
        : null,
    }
  },
  commands: ['panel.setParams', 'link.setSector', 'link.setSymbol', 'fundflow.series', 'canvas.removePanel', 'ai.ref.add'],
  blocks: [
    {id: 'tabs', minW: 180, minH: 34},
    {id: 'body', minW: 180, rows: {headH: 26, rowH: 22, minRows: 3, maxRows: 40}},
    {id: 'foot', minW: 180, minH: 24},
  ],
  minPxW: 200,
  minPxH: 140,
  defaultW: 6,
  defaultH: 12,
  View: FundFlowView,
})

/** 独立序列查询（净流入，元；9:29 起）。最近交易日回退通过 actual_date 和 note 告知。 */
defineCommand({
  id: 'fundflow.series',
  title: '取某板块/概念在指定日期的资金采样序列（元，9:29 起）。同花顺 .TI 使用资金榜净额',
  params: z.object({
    kind: z.enum(['sector', 'concept']).describe('sector=行业板块，concept=概念板块'),
    code: z.string().min(1).describe('板块或概念代码，如 BK0475 或 881117.TI'),
    date: z.string().optional().describe('YYYY-MM-DD；不给取当天'),
  }),
  risk: 'read',
  // 纯取数，不改变界面与数据：不进操作记录（history.list 同一口径）
  log: false,
  async run({kind, code, date}) {
    const d = dateOf(date)
    const res = await loadSeries(kind, code, d)
    return {
      kind,
      ...seriesPacket(res.data),
      metric: thsBoardID(code) ? '同花顺资金榜净额' : '主力净额',
      date: d,
      units: {net_inflow: FF_UNITS.net_inflow},
      points_count: res.data.points.length,
      as_of_full: fullAsOf(res.data.asOf),
      label: kindLabel(kind),
    }
  },
})
