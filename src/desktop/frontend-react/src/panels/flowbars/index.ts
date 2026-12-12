import {app, type PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {peekBoard} from '../board/projection'
import {flowKindOf, flowLists} from './model'
import {FlowBarsView} from './FlowBarsView'

const PROJECTION = 'go-stock GetBoardRank(type, main, desc/asc, 100)：板块主力净额两头（与板块组件同一份取数）'

/** 资金方向（《可视化组件规划》③ 双极条列表）：回答「钱往哪边走，和价格一致吗」。全市场板块，不跟标的。 */
export const flowBarsPanel = definePanel({
  type: 'flowbars',
  title: '资金方向',
  description: '板块主力净流入两头，中线为零同一把标尺；每行一句依据，标出涨而资金出、跌而资金进',
  keywords: 'zijin fangxiang flowbars 资金 方向 流入 流出 背离',
  group: '大盘与资金',
  hidden: true,
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const p = panel ? (app.get().panels[panel.id] ?? panel) : null
    const kind = flowKindOf(p?.params?.kind)
    const desc = peekBoard(kind, 'main', false)
    const asc = peekBoard(kind, 'main', true)
    const lists = desc.data ? flowLists(desc.data.rows, asc.data?.rows ?? null) : null
    const errors: Record<string, string> = {}
    if (desc.error) errors.inflow = desc.error
    if (asc.error) errors.outflow = asc.error
    let status = packetStatus(desc.quality, lists != null)
    if (status === 'ok' && !asc.data) status = 'partial'
    const strip = ({code, name, mainNet, basis, flag}: {code: string; name: string; mainNet: number; basis: string; flag: string | null}) =>
      ({code, name, main_net: mainNet, basis, divergence: flag})
    return {
      type: 'flowbars',
      source: 'live',
      projection: PROJECTION,
      params: {kind},
      asOf: desc.data?.asOf ?? null,
      fetchedAt: desc.fetchedAt,
      status,
      errors,
      provider: desc.data?.provider ?? null,
      units: {main_net: '元'},
      note: [
        desc.data?.provider ? null : '源未记来源：板块排行未回 provider',
        asc.data ? null : '流出一侧未取到，只有流入一侧',
      ].filter(Boolean).join('；') || null,
      data: lists && {kind, inflow: lists.inflow.map(strip), outflow: lists.outflow.map(strip)},
    }
  },
  commands: ['panel.setParams', 'link.setSector', 'board.openContext', 'canvas.removePanel', 'ai.ref.add', 'panel.setNote'],
  minPxW: 300,
  minPxH: 220,
  defaultW: 5,
  defaultH: 12,
  View: FlowBarsView,
})
