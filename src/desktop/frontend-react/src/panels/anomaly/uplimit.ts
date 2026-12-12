import type {PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {unitsOf} from '../../core/units'
import {dateParam, normalizeCode} from '../../lib/format'
import {summaryText, UP_VIEWS, viewOf, type UpStock} from './uplimitModel'
import {peekUplimit, UP_PLATE_LIMIT} from './uplimitProjection'
import {UplimitView} from './UplimitView'

// 涨停梯队（迁移序 16）：一份 GetUplimitHot 切四视图，参数（视图/日期）随布局保存。
// 与涨停池不是同一个接口：涨停池是东财 push2ex 四池，这里是东财涨停热度镜像。
// 同刻对比时家数口径按各自接口说清楚，不把一个的 0 当成另一个的 0（回执里写了这条）。

const PROJECTION = `go-stock GetUplimitHot(YYYY-MM-DD, ${UP_PLATE_LIMIT}) · 东财涨停热度镜像（api.zizizaizai.com，Go 侧 60 秒缓存）`

/** 单位（回包金额是亿，包里换成元；其余为回包原样，Go 没换算） */
const UNITS = {
  amount: '元（源为亿，×1e8）',
  market_cap: '元（源为亿，×1e8）',
  fd_max: '百分数（封单比）',
  fd_close: '百分数（收盘封单比）',
  score: '回包自带热度分（原值，无换算）',
  boards: '连板数（1 = 首板）',
  up_limit_time: 'HH:MM:SS（封板时间）',
}

/** 这条投影只回行，不回来源字段（C05：说明为什么没有 provider） */
const NO_PROVIDER = '源未记来源：GetUplimitHot 只回涨停热度行集，不回来源字段'

/** 源给的是亿：换成元，与 C04 的基本单位对齐（两位小数的亿 ×1e8 是整数） */
const yiToYuan = (v: number | null): number | null => (v == null ? null : Math.round(v * 1e8))

function stockPacket(s: UpStock) {
  return {
    code: normalizeCode(s.code),
    name: s.name,
    boards: s.boards,
    board_type: s.type || null,
    board_desc: s.desc || null,
    time: s.time || null,
    fd_max: s.fdMax,
    fd_close: s.fdClose,
    amount: yiToYuan(s.amount),
    market_cap: yiToYuan(s.cap),
    plates: s.plates,
  }
}

export const uplimitPanel = definePanel({
  type: 'uplimit',
  title: '涨停梯队',
  description: '涨停高度 / 板块热度 / 个股热度 / 炸板股 · 点名字看同组日K与分时',
  keywords: 'zhangting tidui zttd 涨停梯队 涨停高度 板块热度 个股热度 炸板股 连板',
  group: '板块与连板',
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const view = viewOf(params.view)
    const date = dateParam(params?.date)
    const f = peekUplimit(date)
    const d = f.data
    const errors: Record<string, string> = {}
    if (f.quality === 'error') errors.feed = f.error ?? '本次未更新'

    const notes: string[] = []
    if (!d) {
      notes.push(f.error ?? '还没有取到这一日的涨停梯队')
    } else if (d.empty) {
      notes.push('该日没有涨停梯队数据（非交易日或数据源尚未更新）——不是 0 家涨停')
    } else {
      notes.push(`明细只覆盖热度前 ${UP_PLATE_LIMIT} 个板块；涨停家数（total_zt）与每级家数（ladder.count）来自全量 ban_info/stocks`)
      const gaps = d.levels.filter(l => l.missing > 0)
      if (gaps.length) {
        notes.push(`有家数没明细：${gaps.map(l => `${l.boards} 板 ${l.missing} 只`).join('、')}（不改写成 0，也不算进明细）`)
      }
      if (f.quality === 'error') notes.push(`本轮未更新，沿用上一份：${f.error ?? '取数失败'}`)
    }
    notes.push(NO_PROVIDER)

    return {
      type: 'uplimit',
      source: 'live',
      projection: PROJECTION,
      params: {view, date, plate_limit: UP_PLATE_LIMIT},
      // 行情时点就是这一日；回包不给分钟级时间，不按本机时间补
      asOf: date || null,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!d, !!d?.empty),
      errors,
      provider: null,
      units: unitsOf(['amount', 'market_cap']),
      note: notes.join('；'),
      data: d
        ? {
            units: UNITS,
            view,
            date,
            today: d.today,
            empty: d.empty,
            total_zt: d.totalZt,
            max_board: d.maxCount,
            view_summary: summaryText(view, d),
            ladder: d.levels.map(l => ({
              boards: l.boards,
              count: l.count,
              missing: l.missing,
              stocks: l.stocks.map(stockPacket),
            })),
            plates: d.plates,
            hot: d.hot.map(h => ({code: normalizeCode(h.code), name: h.name, score: h.score, super_hot: h.superHot, plates: h.plates})),
            hot_threshold: d.hotN,
            exploded: d.zb.map(stockPacket),
            coverage: {plate_limit: UP_PLATE_LIMIT, full_counts: 'total_zt / ladder[].count', detail_only: 'ladder[].stocks / plates[].zt / plates[].zb'},
            views: UP_VIEWS.map(v => v.label),
            errors,
            fetched_at: f.fetchedAt,
            as_of: date || null,
          }
        : null,
    }
  },
  commands: [
    'panel.setParams', 'link.setSymbol', 'watchlist.add', 'watchlist.createGroup',
    'canvas.removePanel', 'ai.ref.add',
  ],
  blocks: [
    {id: 'bar', minW: 180, minH: 34},
    {id: 'body', minW: 180, rows: {headH: 28, rowH: 24, minRows: 2, maxRows: 80}},
    {id: 'foot', minW: 180, minH: 28},
  ],
  // 自定：低于这个宽高只留一行摘要（当前视图的家数/条数）
  minPxW: 180,
  minPxH: 110,
  defaultW: 6,
  defaultH: 18,
  View: UplimitView,
})
