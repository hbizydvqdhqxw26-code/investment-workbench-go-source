import {z} from 'zod'
import type {PanelInstance} from '../../core/appState'
import {defineCommand} from '../../core/commands'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {unitsOf} from '../../core/units'
import {
  filterByReason,
  filterHotMoney,
  resolveLhbTabs,
  sortRows,
  type HotMoneyIn,
  type InstitutionIn,
  type LhbRow,
  type SeatsIn,
  type SortKey,
  type SummaryIn,
  UNITS,
} from './model'
import {loadSeats, panelDate, peekRank, peekSummary} from './projection'
import {LhbView} from './LhbView'

const PROJECTION = 'go-stock LongTigerRank(date) · GetLhbDailySummary(date) · GetLhbSeatDetail(code,date)（命令 lhb.seats）'

/** 这两条投影只回榜单/汇总行，不回来源字段（C05：说明为什么没有 provider） */
const NO_PROVIDER = '源未记来源：LongTigerRank / GetLhbDailySummary 只回行集，不回来源字段'

const isSortKey = (v: unknown): v is SortKey =>
  v === 'name' || v === 'close' || v === 'change' || v === 'net' || v === 'netRatio'
  || v === 'buy' || v === 'sell' || v === 'deal' || v === 'turnover' || v === 'mv'

/** 行交给模型的样子：键名与 Go LongTigerRankData 同义，单位写进包外层 units；未知一律 null。 */
function rowPacket(r: LhbRow) {
  return {
    code: r.code,
    name: r.name,
    reason: r.reason || null,
    trade_date: r.tradeDate || null,
    close: r.closePrice,
    change_pct: r.changeRate,
    net_buy: r.netAmt,
    buy: r.buyAmt,
    sell: r.sellAmt,
    deal: r.dealAmt,
    turnover: r.turnoverRate,
    free_market_cap: r.freeMarketCap,
  }
}

function hotMoneyPacket(h: HotMoneyIn) {
  return {
    name: h.name,
    tier: h.tier,
    note: h.note,
    total_buy: h.totalBuy,
    total_sell: h.totalSell,
    stocks: h.stocks.map(s => ({code: s.code, name: s.name, change_pct: s.changeRate, buy: s.buy, sell: s.sell, net: s.net})),
  }
}

function instPacket(i: InstitutionIn) {
  return {
    code: i.code,
    name: i.name,
    change_pct: i.changeRate,
    buy_count: i.buyCount,
    sell_count: i.sellCount,
    buy: i.buy,
    sell: i.sell,
    net: i.net,
  }
}

function summaryPacket(s: SummaryIn) {
  return {
    stock_count: s.stockCount,
    hot_money: s.hotMoney.map(hotMoneyPacket),
    institutions: s.institutions.map(instPacket),
  }
}

function seatsPacket(s: SeatsIn) {
  const side = (list: SeatsIn['buy']) => list.map(x => ({
    seat: x.name,
    type: x.type,
    hot_money: x.hotMoney,
    note: x.note,
    amount: x.amount,
    ratio: x.ratio,
  }))
  return {
    code: s.code,
    date: s.date || null,
    explanation: s.explanation,
    units: {amount: UNITS.amount, ratio: UNITS.ratio},
    buy: side(s.buy),
    sell: side(s.sell),
  }
}

/** 面板快照：页签、日期与过滤条件照实写进 params（模型据此知道你看到的是哪一份）。 */
export const lhbPanel = definePanel({
  type: 'lhb',
  title: '龙虎榜',
  description: '龙虎榜（日期/上榜原因/列头排序/买五卖五席位） · 游资动向（游资/机构聚合）',
  keywords: 'lhb longhu 龙虎榜 游资 席位 机构 上榜 东财',
  group: '研究与复盘',
  // 全市场榜单：不跟组内标的（点行才推给联动组，R-WB-116）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const {tab, sub} = resolveLhbTabs(params)
    const date = panelDate(params)
    const reason = typeof params.reason === 'string' ? params.reason : ''
    const sortKey: SortKey = isSortKey(params.sort) ? params.sort : 'turnover'
    const asc = params.asc === true
    const hm = typeof params.hm === 'string' && params.hm ? params.hm : null

    const rk = peekRank(date)
    const sm = peekSummary(date)
    const errors: Record<string, string> = {}
    if (rk.error) errors['龙虎榜'] = rk.error
    if (sm.error) errors['游资动向'] = sm.error

    const rows = rk.data ?? []
    const shown = rows.length ? sortRows(filterByReason(rows, reason), sortKey, asc) : []

    // 页签决定哪一份是「本包主数据」：游资动向页不拿龙虎榜的行当主数据（两份都在，免得模型看到半份）
    const data = tab === 'rank'
      ? (rk.data == null ? null : {
          date,
          units: UNITS,
          filters: {reason: reason || null, sort: sortKey, asc},
          count: rows.length,
          shown_count: shown.length,
          rows: shown.map(rowPacket),
        })
      : (sm.data == null ? null : {
          date,
          units: UNITS,
          filters: {hm},
          summary: {
            ...summaryPacket(sm.data),
            hot_money: filterHotMoney(sm.data, hm).map(hotMoneyPacket),
          },
        })

    const f = tab === 'rank' ? rk : sm
    const notes: string[] = []
    for (const [k, v] of Object.entries(errors)) notes.push(`${k}未更新：${v}`)
    if (f.quality === 'loading' && f.data == null) notes.push('这一路还在取数')
    if (tab === 'rank' && rk.quality === 'ok' && rows.length === 0) {
      notes.push(`${date} 无上榜记录（收盘后约 17 点发布当日榜单）`)
    }
    notes.push(NO_PROVIDER)

    return {
      type: 'lhb',
      source: 'live',
      projection: PROJECTION,
      params: {tab, ...(tab === 'summary' ? {sub} : {}), date, reason: reason || null, sort: sortKey, asc, hm},
      // 榜单是某一交易日的收盘数据：行情时点就是那个交易日（YYYY-MM-DD）
      asOf: f.asOf ?? (rows[0]?.tradeDate || null),
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, data != null, tab === 'rank'
        ? (rk.data != null && rows.length === 0)
        : (sm.data != null && sm.data.stockCount === 0 && sm.data.hotMoney.length === 0 && sm.data.institutions.length === 0)),
      errors,
      provider: null,
      units: unitsOf(['turnover']),
      note: notes.join('；'),
      data,
    }
  },
  commands: ['panel.setParams', 'link.setSymbol', 'watchlist.add', 'watchlist.createGroup', 'lhb.seats', 'canvas.removePanel', 'ai.ref.add'],
  // 内容块（规范 v2.1 §7.2）：页签+日期/过滤 / 表体 / 脚注；窄格由列上的容器查询整列收掉（卡面第 4 条）
  blocks: [
    {id: 'tabs', minW: 180, minH: 34},
    {id: 'body', minW: 160, rows: {headH: 26, rowH: 24, minRows: 3, maxRows: 40}},
    {id: 'foot', minW: 180, minH: 24},
  ],
  minPxW: 200,
  minPxH: 160,
  defaultW: 8,
  defaultH: 12,
  View: LhbView,
})

/** 买五/卖五席位明细：不放进整包（一次点开才用得上，且东财一页一页拉），单独一条只读命令。
 *  与弹窗同一条路（`loadSeats`）：同一次调用、同一份归一，模型读到的和屏幕上看到的一致。 */
defineCommand({
  id: 'lhb.seats',
  title: '取某只股票某交易日的龙虎榜买五/卖五席位（营业部、席位类型、买卖额与占比）',
  params: z.object({
    code: z.string().min(1).describe('6 位代码或带市场前缀（如 002241 / sz002241）'),
    date: z.string().optional().describe('YYYY-MM-DD；不给取最近一个已发布龙虎榜的交易日'),
  }),
  risk: 'read',
  // 纯取数：不改界面与数据，不进操作记录
  log: false,
  async run({code, date}) {
    const d = date ?? panelDate({})
    const seats = await loadSeats(code.replace(/^(sh|sz|bj)/i, ''), d)
    return {
      ...seatsPacket(seats),
      as_of: d,
      note: seats.buy.length || seats.sell.length ? null : '该股当日没有席位明细（东财未发布或未上榜）',
    }
  },
})
