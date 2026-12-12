import type {PanelInstance} from '../../core/appState'
import {panelSector} from '../../core/appState'
import {definePanel, type Snapshot} from '../../core/panels'
import {packetStatus} from '../../core/feed'
import {
  constituentsPacket, defaultSortKey, fixedSector, peekConstituents, sortRows,
} from './projection'
import {ConstituentsView} from './ConstituentsView'

const PROJECTION = 'go-stock GetBKConstituentsPacket(bk) · 排序在客户端（降序，未知最后）'

/** 板块成分股（迁移清单序 12）：跟随同组板块（panelSector），没有板块就只说「未选板块」。
 *  点行只换同组标的（link.setSymbol 不动板块），「看板块走势」走 link.setSector（R-WB-124/125）。
 *  状态与来源一律取 Go 包（C10）：packet 的 status/note/units 原样进快照，不从行数推断。 */
export const constituentsPanel = definePanel({
  type: 'constituents',
  title: '板块成分股',
  description: '跟随同组板块 · 列出成分股 · 点行换标的，表不动',
  keywords: 'bankuaichenggufen cfg chengfen',
  group: '板块与连板',
  // 成分股是「某个板块的一张表」，标题不挂标的（R-WB-116 / 卡面 22:52 追加）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const sortKey = defaultSortKey(params.sortKey)
    // 参数里固定了板块（展台的板块看板）就用它，否则跟随联动组
    const sector = fixedSector(params) ?? (panel ? panelSector(panel) : null)
    // 没选板块：不发请求、不伪造空数组，包里 data=null + 一句说明
    if (!sector) {
      return {
        type: 'constituents',
        source: 'live',
        projection: PROJECTION,
        params: {sortKey},
        asOf: null,
        fetchedAt: null,
        status: 'unavailable',
        errors: {},
        provider: null,
        units: {},
        note: '未选板块：跟随同组板块，板块为空时不出行。',
        data: null,
      }
    }
    const f = peekConstituents(sector.bk)
    const page = f?.data ?? null
    const errors: Record<string, string> = {}
    if (f?.error) errors.snapshot = f.error
    if (page) for (const [k, v] of Object.entries(page.errors)) errors[k] = v
    return {
      type: 'constituents',
      source: 'live',
      projection: PROJECTION,
      params: {sortKey, bk: sector.bk, sector: sector.name},
      // 源行情时点与原始取数时刻由同一包进入 feed，失败保旧，不用本机时间顶替。
      asOf: f?.asOf ?? null,
      fetchedAt: f?.fetchedAt ?? null,
      status: packetStatus(f?.quality ?? 'loading', !!page, page?.status === 'empty'),
      errors,
      provider: page?.provider ?? null,
      units: page?.units ?? {},
      note: page?.note ?? null,
      // 行按当前排序键重排；unavailable 的 data 为 null（包里没有行），empty 给空数组
      data: page && page.status !== 'unavailable' ? constituentsPacket(sector, sortKey, {...page, rows: sortRows(page.rows, sortKey)}) : null,
    }
  },
  // 纯成分股行：点行只换标的、不改板块；加自选走既有的 watchlist.*
  commands: [
    'panel.setParams', 'link.setSymbol', 'link.setSector', 'board.openContext', 'stock.openContext', 'watchlist.add',
    'watchlist.createGroup', 'canvas.removePanel', 'ai.ref.add',
  ],
  // 内容块（v2.1 §7.2）：板块条 / 表体 / 页脚；列按容器查询整列收起，不用横向滚动条
  blocks: [
    {id: 'bar', minW: 196, minH: 32},
    {id: 'table', minW: 196, rows: {headH: 28, rowH: 24, minRows: 3, maxRows: 40}},
    {id: 'foot', minW: 196, minH: 28},
  ],
  minPxW: 196,
  minPxH: 160,
  defaultW: 6,
  defaultH: 10,
  View: ConstituentsView,
})
