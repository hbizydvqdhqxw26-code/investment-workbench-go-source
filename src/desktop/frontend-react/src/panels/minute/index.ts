import {app, panelSymbol, type PanelInstance} from '../../core/appState'
import {annotationsOf} from '../../core/annotations'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {unitsOf} from '../../core/units'
import {isIndexCode, minutePacketData, peekMinute} from './projection'
import {MinuteView} from './MinuteView'

const PROJECTION = 'go-stock GetMinuteSparks · 板块 GetGlobalIndexTrend / GetBoardContext · 港美股 GetTdxMinuteTimeData'

export const minutePanel = definePanel({
  type: 'minute',
  title: '分时',
  description: '分时价格 + 均价 + 成交量；指数不画均价线',
  keywords: 'fs fen shi minute 分时',
  group: '图表',
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const s = app.get()
    const sym = panel ? panelSymbol(panel, s) : null
    const base = {type: 'minute', source: 'live' as const, projection: PROJECTION}
    if (!sym) {
      return {...base, params: {}, asOf: null, fetchedAt: null, status: 'unavailable', errors: {}, note: '没有可解析的标的', data: null}
    }
    const f = peekMinute(sym.code)
    const provider = f.data?.source === 'unknown' ? null : f.data?.source ?? null
    const notes: string[] = []
    if (f.data?.source === 'tdx') {
      const bits: string[] = []
      if (!f.data.date) bits.push('通达信分时响应未提供交易日')
      if (f.data.preClose == null) bits.push('通达信分时响应未提供昨收，涨幅未知')
      if (bits.length) notes.push(bits.join('；'))
      if (f.data.volumeUnit === 'unknown') notes.push('通达信分时成交量单位未注明，按未知处理（—/不画量柱）')
    } else if (f.data) {
      if (f.data.preClose == null) notes.push('源没给昨收，涨幅未知；对称轴按首点兜底')
      if (!f.data.date) notes.push('源没给交易日，行情时点未知')
    }
    if (isIndexCode(sym.code)) notes.push('指数不画均价线')
    if (!provider) notes.push('源未记来源：分时接口这一路没有回来源字段')
    return {
      ...base,
      params: {code: sym.code, date: f.data?.date ?? null},
      asOf: f.asOf,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!f.data, !!f.data && f.data.points.length === 0),
      errors: f.error ? {minute: f.error} : {},
      note: notes.length ? notes.join('；') : null,
      provider,
      units: unitsOf(['price', 'volume']),
      data: {
        ...(minutePacketData(sym.code, f.data) as Record<string, unknown>),
        // 标注随快照读回（FR-01）：与图上渲染同一份（annotationsOf），不只报「有几条」
        annotations: annotationsOf(panel),
      },
    }
  },
  commands: ['panel.setSymbol', 'panel.setLink', 'canvas.removePanel', 'ai.ref.add'],
  minPxW: 280,
  minPxH: 260,
  defaultW: 6,
  defaultH: 12,
  View: MinuteView,
})
