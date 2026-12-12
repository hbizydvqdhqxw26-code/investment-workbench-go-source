import type {PanelInstance} from '../../core/appState'
import {definePanel, type Snapshot} from '../../core/panels'
import {packetStatus} from '../../core/feed'
import {unitsOf} from '../../core/units'
import {defaultRankField, peekRank, rankPacketData} from './projection'
import {RankingView} from './RankingView'

const PROJECTION = 'go-stock GetMarketRank(field, asc, limit=100) · 东财全市场快照'

/** 这条投影只回行情行，不回来源字段（C05：说明为什么没有 provider） */
const NO_PROVIDER = '源未记来源：GetMarketRank 只回行情行，不回来源字段'

/** 榜单（迁移清单序 10）。排序来源与方向存在容器 params 里（随布局保存），
 *  同组多开时按各自的来源各取一条 feed；Go 侧全市场快照共享，多开也只打一轮行情。 */
export const rankingPanel = definePanel({
  type: 'ranking',
  title: '榜单',
  description: '全市场榜单 · 排序来源可切 · 点行联动',
  keywords: 'bangdan bd paixing',
  group: '行情',
  // 榜单是同一投影下的不同排序来源（同一张表切指标），不是「一只股票」：组内选中个股时
  // 容器头只写「榜单」，不挂代码徽标（卡面第 3 条、R-WB-116）。
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const field = defaultRankField(params.field)
    const asc = !!params.asc
    const f = peekRank(field, asc)
    const d = f.data
    const errors: Record<string, string> = {}
    const err = d?.sourceError ?? f.error
    if (err) errors.snapshot = err
    const notes: string[] = []
    // stale = 本轮刷新失败、手里还是上一轮快照；这句只说额外信息，失败原文在 errors 里
    if (d?.stale) notes.push('本轮全市场快照刷新失败，沿用上一轮的行情')
    notes.push(NO_PROVIDER)
    return {
      type: 'ranking',
      source: 'live',
      projection: PROJECTION,
      params: {field, asc, limit: 100},
      asOf: d?.asOf ?? f.asOf,
      fetchedAt: d?.fetchedAt ?? f.fetchedAt,
      status: packetStatus(f.quality, !!d, !!d && d.rows.length === 0),
      errors,
      provider: null,
      units: unitsOf(['price', 'volume', 'amount', 'turnover', 'volume_ratio']),
      note: notes.join('；'),
      data: rankPacketData(d),
    }
  },
  commands: [
    'panel.setParams', 'link.setSymbol', 'watchlist.add', 'watchlist.createGroup',
    'canvas.removePanel', 'ai.ref.add',
  ],
  // 内容块清单（规范 v2.1 §7.2）：工具条 / 表体 / 页脚；表体行数按余高在 3–40 之间增减，
  // 宽不够时先整列去掉次要列（列预算见 RankingView 的 RANK_PLAN），不用横向滚动条兜。
  blocks: [
    {id: 'toolbar', minW: 220, minH: 40},
    {id: 'table', minW: 200, rows: {headH: 28, rowH: 24, minRows: 3, maxRows: 40}},
    {id: 'foot', minW: 200, minH: 28},
  ],
  minPxW: 200,
  minPxH: 160,
  defaultW: 6,
  defaultH: 10,
  View: RankingView,
})
