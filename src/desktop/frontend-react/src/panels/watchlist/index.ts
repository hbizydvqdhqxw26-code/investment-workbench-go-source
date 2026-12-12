import {definePanel, type Snapshot} from '../../core/panels'
import type {PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {unitsOf} from '../../core/units'
import {peekWatchlist, watchlistAsOfDate, watchlistPacketData} from './projection'
import {WatchlistView} from './WatchlistView'

const PROJECTION = 'go-stock GetFollowList(0) + GetGroupList/GetAllGroupStocks + GetWatchQuotes(codes)'

export const watchlistPanel = definePanel({
  type: 'watchlist',
  title: '自选',
  description: '自选名单 · 分组 · 现价/涨幅/成交额',
  keywords: 'zx zixuan',
  group: '行情',
  // 自选本身是名单，标题不挂标的（R-WB-116 收口；行为与改前一致）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const f = peekWatchlist()
    const groupId = Number(panel?.params?.groupId) || 0
    // 落地源取后端 QuoteProvider 逐行给出的值（腾讯/新浪），一个包里多只标的走不同源时并列写出
    const providers = f.data?.providers ?? []
    const provider = providers.length ? providers.join(' / ') : null
    // 整份取数失败时不要再补「源没给出行情时间」——失败原因在 errors 里，note 只说额外信息
    const notes: string[] = []
    if (!f.asOf && !(f.quality === 'error' && !f.data)) notes.push('源没给出行情时间，as_of 留空')
    if (!provider) notes.push('源未记来源：行情这一路没有回来源字段')
    return {
      type: 'watchlist',
      source: 'live',
      projection: PROJECTION,
      params: {group: groupId},
      asOf: f.asOf,
      asOfDate: watchlistAsOfDate(f.data),
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!f.data, watchlistPacketData(f.data, groupId)?.count === 0),
      errors: f.error ? {[f.quality === 'partial' ? 'watch_quotes' : 'refresh']: f.error} : {},
      provider,
      units: unitsOf(['price', 'change_amount', 'amount', 'volume_ratio']),
      note: notes.length ? notes.join('；') : null,
      data: watchlistPacketData(f.data, groupId),
    }
  },
  commands: [
    'watchlist.add', 'watchlist.remove', 'watchlist.createGroup', 'watchlist.removeGroup',
    'watchlist.addToGroup', 'watchlist.removeFromGroup', 'watchlist.batchAdd', 'panel.setParams',
    'selection.set', 'ai.ref.add',
  ],
  // 内容块清单（规范 v2.1 §7.2，本卡只登记声明位；接 usePanelFits 随迁移卡做，形态不动）：
  //   充裕 = 分组栏 138 + 工具条 40 + 表头 28 + 行 24 + 页脚 28，全部列；
  //   中等 = 分组栏收进浮层（现实现 <520），整列隐藏其余列，保留名称 / 现价 / 涨幅；
  //   窄、矮 = 只留名称 + 涨幅，行数按余高减（脚注写「显示 1–N / 全部」），表头与页脚最后让位。
  // 表头 28 / 行 24 来自 base.css 的 .tbl（--row），工具条 = h-7 + py-1.5。
  // 迁移时把上面「中等 / 窄、矮」写成各自的 variants（缩小 / 换排版），不再按宽度区间分支。
  blocks: [
    {id: 'toolbar', minW: 240, minH: 40},
    {id: 'table', minW: 180, rows: {headH: 28, rowH: 24, minRows: 3, maxRows: 40}},
    {id: 'foot', minW: 200, minH: 28},
  ],
  minPxW: 200,
  minPxH: 160,
  defaultW: 4,
  defaultH: 8,
  View: WatchlistView,
})
