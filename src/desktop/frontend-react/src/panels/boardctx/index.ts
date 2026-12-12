import type {PanelInstance} from '../../core/appState'
import {app, panelSector} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot, type PacketStatus} from '../../core/panels'
import {memberSortOf, readingOf, sortMembers} from './model'
import {peekBoardCtx} from './projection'
import {BoardCtxView} from './BoardCtxView'

const PROJECTION = 'go-stock GetBoardContext(bk, name) · GetMinuteSparks(前 40 只成分股)'

/** 交给模型的成分股行数上限：看板上画 40 只，给模型前 20 只足够判断领涨与跟风 */
const PACKET_MEMBERS = 20

function subjectOf(panel?: PanelInstance): {bk: string; name: string} | null {
  if (!panel) return null
  const p = app.get().panels[panel.id] ?? panel
  const bk = typeof p.params?.bk === 'string' ? p.params.bk : ''
  if (bk) return {bk, name: typeof p.params?.name === 'string' ? p.params.name : ''}
  return app.get().panels[panel.id] ? panelSector(p) : null
}

/** 板块上下文看板（《看板信息架构》第三节）：点开一个板块，四区一屏——头部带、走势、异动与涨停原因、同组分时小图。
 *  主体来自容器参数 {bk, name}（展台里就是这样打开的）；参数空着时跟随联动组的板块。 */
export const boardCtxPanel = definePanel({
  type: 'boardctx',
  title: '板块看板',
  description: '点开一个板块：此刻表现、分时与资金、近 15 日、异动与涨停原因、同组分时小图',
  keywords: 'bankuaikanban shangxiawen context board',
  group: '板块与连板',
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const subject = subjectOf(panel)
    const sort = memberSortOf((panel && (app.get().panels[panel.id] ?? panel).params?.sort))
    if (!subject) {
      return {
        type: 'boardctx', source: 'live', projection: PROJECTION, params: {sort}, asOf: null, fetchedAt: null,
        status: 'unavailable', errors: {}, provider: null, units: {}, note: '还没有选板块', data: null,
      }
    }
    const f = peekBoardCtx(subject.bk)
    const c = f.data
    const errors: Record<string, string> = {...(c?.errors ?? {})}
    if (f.error) errors.snapshot = f.error
    return {
      type: 'boardctx',
      source: 'live',
      projection: PROJECTION,
      params: {bk: subject.bk, name: c?.name || subject.name, sort},
      asOf: f.asOf,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!c) as PacketStatus,
      errors,
      provider: c?.provider ?? null,
      units: {
        change_pct: '百分数（3.5 表示 3.5%）', main_net: '元', amount: '元', amount_ratio: '倍',
        pct: '百分数（3.5 表示 3.5%）', turnover: '百分数（3.5 表示 3.5%）',
      },
      note: c?.amountNote ?? null,
      data: c && {
        code: c.code,
        name: c.name,
        kind: c.kind,
        trade_date: c.tradeDate,
        reading: readingOf(c),
        quote: c.quote && {
          change_pct: c.quote.changePct, main_net: c.quote.mainNet, main_pct: c.quote.mainPct,
          up_count: c.quote.upCount, down_count: c.quote.downCount, amount: c.quote.amount,
          leader: c.quote.leader, leader_pct: c.quote.leaderPct,
        },
        amount_avg20: c.amountAvg20,
        amount_ratio: c.amountRatio,
        summary: c.summary,
        // 分时每 15 分钟取一个点：形状够用，不把 240 个点塞给模型
        trend_15m: c.trend.filter(p => p.x % 15 === 0).map(p => ({minute: p.x, pct: p.y})),
        main_net_last: c.flow.length ? c.flow[c.flow.length - 1].y : null,
        fund_flow_history: c.fundFlowHistory,
        days: c.days.map(d => ({date: d.date, change_pct: d.changePct, main_net: d.mainNet})),
        members_top: sortMembers(c.members, sort).slice(0, PACKET_MEMBERS).map(m => ({
          code: m.code, name: m.name, change_pct: m.changePct, main_net: m.mainNet, turnover: m.turnover,
          limit_up: m.limitUp, broken: m.broken, board_count: m.boardCount, reason: m.reason,
        })),
        events: c.events.slice(0, 12),
      },
    }
  },
  commands: ['panel.setParams', 'link.setSector', 'canvas.removePanel', 'ai.ref.add', 'panel.setNote'],
  minPxW: 320,
  minPxH: 260,
  defaultW: 8,
  defaultH: 12,
  View: BoardCtxView,
})
