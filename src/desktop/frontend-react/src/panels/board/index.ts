import type {PanelInstance} from '../../core/appState'
import {definePanel, type Snapshot, type PacketStatus} from '../../core/panels'
import {packetStatus} from '../../core/feed'
import {unitsOf} from '../../core/units'
import {
  defaultBoardType, defaultTab, peekBoard, peekBoardAnchors, type AnchorRow, type BoardData, type BoardType,
} from './projection'
import {peekTaxonomy} from './taxonomy'
import {expandedOf, levelOf} from './tree'
import {BoardView} from './BoardView'

const PROJECTION = 'go-stock GetBoardRank(type, sort, asc, limit=100) · GetSectorAnchors(cls) · GetAllBKCodes/GetAllConceptCodes'

/** 异动页签那一条投影自带来源标签（与下面 boardPacket 里 data.source 同一句话）；
 *  排行和资金的数据来源随 GetBoardRank 回包提供。 */
const ANCHORS_PROVIDER = '财联社盘面异动'
const NO_PROVIDER = '板块排行响应未提供数据来源'

/** 交给模型的 data：键名与 Go `market.BoardRankResult` / `board.SectorAnchor` 对齐（snake_case）。
 *  排行/资金给行业或概念的一页板块；异动给财联社条目的时间、方向与板块名（map 到 BK 由视图做）。
 *  as_of 只在 as_of_from_rows 为真时才算行情时点，否则 null + note，不拿取数时刻冒充。 */
function boardPacket(tab: string, type: BoardType, sort: string, asc: boolean, level: number) {
  if (tab === 'move') {
    const f = peekBoardAnchors()
    const rows = f.data
    if (!rows) return null
    return {
      kind: 'anchors',
      source: '财联社盘面异动',
      date: f.asOf,
      anchors: rows.map(a => ({time: a.time, name: a.name, dir: a.dir})),
    }
  }
  const f = peekBoard(type, sort === 'main' ? 'main' : 'change', asc)
  const d: BoardData | null = f.data
  if (!d) return null
  const tax = peekTaxonomy()
  // 层级/父/家数逐行带上（R-WB-128）：模型不用自己反查目录。
  // 目录没覆盖的板块 rank/parent/stock_count 一律 null——不是 0，也不猜成某一级。
  const taxOf = (code: string) => tax.tree.byCode.get(code) ?? null
  return {
    kind: 'boards',
    type,
    sort,
    asc,
    /** 当前筛选档：0＝全部、1/2/3＝只看该级。目录行永远是整份，模型可自行再筛 */
    level,
    units: {main_net: '元', change_pct: '百分数（3.5 表示 3.5%）', main_pct: '百分数'},
    total: d.total,
    as_of: d.asOf,
    // 目录时点与行情时点分开写（卡面第 4 条）：as_of 是行情，taxonomy_built_at 是目录
    taxonomy_built_at: tax.builtAt,
    taxonomy_status: tax.status,
    taxonomy_error: tax.error,
    rows: d.rows.map(r => ({
      rank: taxOf(r.code)?.rank ?? null,
      parent_code: taxOf(r.code)?.parent ?? null,
      parent_name: (() => {
        const p = taxOf(r.code)?.parent
        return p ? tax.tree.byCode.get(p)?.name ?? null : null
      })(),
      stock_count: taxOf(r.code)?.stockCount ?? null,
      code: r.code,
      name: r.name,
      price: r.price,
      change_pct: r.changePct,
      main_net: r.mainNet,
      main_pct: r.mainPct,
      up_count: r.upCount,
      down_count: r.downCount,
      leader: r.leader,
      leader_code: r.leaderCode,
      leader_pct: r.leaderPct,
      super_large_net: r.superLargeNet,
      large_net: r.largeNet,
      medium_net: r.mediumNet,
      small_net: r.smallNet,
    })),
  }
}

/** 板块（迁移清单序 11）：行业/概念 × 排行/资金/异动。页签、行业/概念与方向都存容器 params，
 *  随布局保存；每条投影只在它那个页签上订阅，切走就停。点行只做板块联动（link.setSector）。 */
export const boardPanel = definePanel({
  type: 'board',
  title: '板块',
  description: '行业/概念 · 排行/资金/异动 · 点行让同组看这个板块',
  keywords: 'bankuai bk hangye gainian',
  group: '板块与连板',
  // 板块是行业/概念的排行，不挂个股或板块标的（卡面第 3 条、R-WB-116）：联动组有 sector 时
  // 标题只写「板块」，不把 BK 徽标挂到容器头。
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const tab = defaultTab(params.tab)
    const type = defaultBoardType(params.board)
    const sort = tab === 'fund' ? 'main' : 'change'
    const asc = tab === 'fund' ? !!params.fundOut : !!params.rankAsc
    const level = tab === 'move' ? 0 : levelOf(params.level)
    const expanded = expandedOf(params.expanded)
    const f = tab === 'move' ? peekBoardAnchors() : peekBoard(type, sort, asc)
    const d = f.data
    const errors: Record<string, string> = {}
    if (f.error) errors.snapshot = f.error
    // 排行/资金的 as_of 若只是取数时刻（as_of_from_rows=false），包里不写进 as_of
    const asOfOnlyFromRows = tab !== 'move' && d != null && (d as BoardData).asOf == null
    // 空态的唯一事实：这一页的目标集合（异动条目 / 板块行）长度为 0，且上游本身成功
    const empty = d == null
      ? false
      : tab === 'move'
        ? (d as AnchorRow[]).length === 0
        : (d as BoardData).rows.length === 0
    const provider = tab === 'move' ? ANCHORS_PROVIDER : (d as BoardData | null)?.provider ?? null
    const notes: string[] = []
    if (asOfOnlyFromRows) notes.push('后端未给行内行情时点，as_of 留空（只有取数时刻，不当行情时点用）')
    if (!provider) notes.push(NO_PROVIDER)
    return {
      type: 'board',
      source: 'live',
      projection: PROJECTION,
      params: {tab, type, sort, asc, level, expanded, limit: 100},
      asOf: asOfOnlyFromRows ? null : (d ? (d as BoardData).asOf : f.asOf),
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!d, empty) as PacketStatus,
      errors,
      provider,
      units: unitsOf(['price']),
      note: notes.length ? notes.join('；') : null,
      data: boardPacket(tab, type, sort, asc, level),
    }
  },
  commands: ['panel.setParams', 'link.setSector', 'board.children', 'board.openContext', 'canvas.removePanel', 'ai.ref.add'],
  // 内容块（v2.1 §7.2）：页签条 / 表体（排行·资金）或异动列表 / 页脚。板块行是板块不是证券，
  // 因此不登记 watchlist.* 命令，也没有右键加自选。
  blocks: [
    {id: 'tabs', minW: 200, minH: 38},
    {id: 'body', minW: 196, rows: {headH: 28, rowH: 24, minRows: 3, maxRows: 40}},
    {id: 'foot', minW: 196, minH: 28},
  ],
  minPxW: 196,
  minPxH: 160,
  defaultW: 6,
  defaultH: 12,
  View: BoardView,
})
