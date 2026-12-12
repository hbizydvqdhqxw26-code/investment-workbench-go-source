import type {PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {peekTrades} from './projection'
import {TRADES_LIMIT, UNITS, filterOf, recordPacket} from './model'
import {TradesView} from './TradesView'

const PROJECTION = 'go-stock GetTradingRecordList(query) · GetTradingRecordStatistics()（与模型工具 `wb_trading_records` 同一对绑定、同一份行形状）'

/** 两条绑定只回本地库的行与统计，不回 provider 字段（C05） */
const NO_PROVIDER = '源未记来源：GetTradingRecordList / GetTradingRecordStatistics 只回行集与统计，不回来源字段'

/** 交易记录（三端盘点 ①-3）：本地面板，不跟组内标的。 */
export const tradesPanel = definePanel({
  type: 'trades',
  title: '交易记录',
  description: '本地账本：成交明细（价格/数量/金额/理由）+ 统计（盈亏、收益率、持仓市值与估值覆盖）',
  keywords: 'trades 交易记录 成交 买卖 盈亏 持仓 账本 复盘',
  group: '研究与复盘',
  // 账本记的是「我做过什么」，与当前点中的股票无关
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const f0 = filterOf(panel?.params)
    const f = peekTrades(f0)
    const rows = f.data?.rows ?? []
    const errors: Record<string, string> = {}
    if (f.error) errors['交易记录'] = f.error
    if (f.data?.statsError) errors['统计'] = f.data.statsError

    const data = f.data == null ? null : {
      units: UNITS,
      statistics: f.data.statsRaw,
      records: rows.map(recordPacket),
      total: f.data.total,
      limit: TRADES_LIMIT,
    }

    const notes: string[] = []
    for (const [k, v] of Object.entries(errors)) notes.push(`${k}未更新：${v}`)
    if (f.quality === 'loading' && f.data == null) notes.push('这一路还在取数')
    if (f.quality === 'ok' && rows.length === 0 && (f.data?.total ?? 0) === 0) notes.push('本地账本里还没有交易记录（源返回空）')
    notes.push('行内 close 按 close_kind 区分价格性质：close=交易日收盘、quote=盘中报价、snapshot=库内快照、trade=回退成交价（此时 profit_known=false）')
    notes.push('statistics.valuation 给估值覆盖：缺报价的持仓在 unpriced_codes 里，不计入市值与盈亏；state=unavailable 时 profit_rate 不可用')
    notes.push('volume 是股（Amount = Price × Volume），不是手')
    notes.push(NO_PROVIDER)

    return {
      type: 'trades',
      source: 'live',
      projection: PROJECTION,
      params: {keyword: f0.keyword || null, direction: f0.direction || null, start: f0.start || null, end: f0.end || null, limit: TRADES_LIMIT},
      // 账本没有行情时点：行内价格各自带 close_date/close_kind，不在这里冒充一个 as_of
      asOf: null,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, data != null, rows.length === 0 && (f.data?.total ?? 0) === 0),
      errors,
      provider: null,
      units: UNITS,
      note: notes.join('；'),
      data,
    }
  },
  commands: ['panel.setParams', 'canvas.removePanel', 'ai.ref.add'],
  blocks: [
    {id: 'stats', minW: 200, minH: 40},
    {id: 'table', minW: 200, rows: {headH: 26, rowH: 24, minRows: 3, maxRows: 40}},
    {id: 'foot', minW: 160, minH: 24},
  ],
  minPxW: 240,
  minPxH: 180,
  defaultW: 8,
  defaultH: 12,
  View: TradesView,
})
