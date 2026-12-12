import {app, panelSymbol, type PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {unitsOf} from '../../core/units'
import {periodOf, periodTitle} from '../dayk/period'
import {requestedAdjust} from '../dayk/projection'
import {displayFishStatus, sourceStudyAvailable} from './klineEngine'
import {KlineTemplateView} from './KlineTemplateView'
import {adjustParamOf, peekKlineTemplate, TEMPLATE_DAYS} from './projection'
import {detectActivePreset, resolveKlineTemplateStudies} from './registry'

const PROJECTION = 'kline_standard_base + tradingview_plugins（底座多周期复权 + 可插拔主图叠加与多副图）'

export const klineTemplatePanel = definePanel({
  type: 'klineTemplate',
  title: '标准K线（新样板）',
  description: '零策略污染的标准 K 线底座（多周期/复权/红涨绿跌），通过 TradingView 式主图叠加与可拖拽多副图栈自由挂载基础指标或 4 组原式指标。',
  keywords: 'kline dayk standard tradingview 多周期 主图叠加 多副图 样板',
  group: '图表',
  projection: PROJECTION,
  commands: [],
  minPxW: 210,
  minPxH: 260,
  defaultW: 8,
  defaultH: 18,
  snapshot(panel?: PanelInstance): Snapshot {
    const s = app.get()
    const sym = panel ? panelSymbol(panel, s) : null
    const base = {type: 'klineTemplate', source: 'live' as const, projection: PROJECTION}
    if (!sym) {
      return {...base, params: {}, asOf: null, fetchedAt: null, status: 'unavailable', errors: {}, note: '没有可解析的标的', data: null}
    }
    const klt = periodOf(panel?.params?.klt)
    const reqAdj = requestedAdjust(sym, adjustParamOf(panel?.params?.adjust), klt)
    const feed = peekKlineTemplate(sym, reqAdj, klt)
    const d = feed.data
    const lastIdx = d && d.bars.length ? d.bars.length - 1 : -1
    const lastBar = lastIdx >= 0 ? d!.bars[lastIdx] : null
    const lastStd = lastIdx >= 0 ? d!.std[lastIdx] : null
    const lastRow = lastIdx >= 0 ? d!.rows[lastIdx] : null
    const studies = resolveKlineTemplateStudies(panel?.params)
    const overlays = studies.overlays.filter(item => item.visible && sourceStudyAvailable(item.id, d?.periodGuard)).map(item => item.id)
    const panes = studies.panes.filter(item => item.visible && sourceStudyAvailable(item.id, d?.periodGuard)).map(item => item.id)
    const status = d?.partialNote && feed.quality === 'ok'
      ? 'partial'
      : packetStatus(feed.quality, !!d, !!d && d.bars.length === 0)

    const mounted: Record<string, unknown> = {}
    if (lastBar && lastStd && lastRow) {
      if (overlays.includes('ma')) {
        mounted.ma = {ma5: lastBar.ma5, ma10: lastBar.ma10, ma20: lastBar.ma20, ma30: lastBar.ma30, ma60: lastBar.ma60}
      }
      if (overlays.includes('boll')) {
        mounted.boll = {upper: lastStd.boll_upper, mid: lastStd.boll_mid, lower: lastStd.boll_lower}
      }
      if (overlays.includes('tdSignal')) {
        mounted['①顶底信号'] = lastRow.tdText
      }
      if (overlays.includes('boxZ')) {
        mounted['②横盘突破Z'] = lastRow.boxText
        mounted.box_width_pct = lastRow.boxWidthPct
        mounted.frozen_upper = lastRow.frozenUpper
      }
      if (panes.includes('vol')) {
        mounted.vol = {volume_hands: lastBar.volume, vol_ma5: lastStd.vol_ma5, vol_ma10: lastStd.vol_ma10}
      }
      if (panes.includes('perfectVol')) {
        mounted['③完美量能+堆量'] = lastRow.volText
        mounted.heap_wma5 = lastRow.heapWma5
        mounted.heap_ma5 = lastRow.heapMa5
        mounted.heap_status = lastRow.heapStatus
      }
      if (panes.includes('fish')) {
        mounted['④捕捞季节'] = displayFishStatus(lastRow)
        mounted.cys13 = lastRow.cys13
        mounted.xyshsl = lastRow.xyshsl
        mounted.cys_status = lastRow.cysStatus
        mounted.cys_estimated = lastRow.cysEstimated
        mounted.fish_tier_status = lastRow.fishTierStatus
      }
      if (panes.includes('macd')) {
        mounted.macd = {dif: lastStd.macd_dif, dea: lastStd.macd_dea, hist: lastStd.macd_hist}
      }
      if (panes.includes('kdj')) {
        mounted.kdj = {k: lastStd.kdj_k, d: lastStd.kdj_d, j: lastStd.kdj_j}
      }
    }

    return {
      ...base,
      provider: d?.source || null,
      params: {
        code: sym.code,
        klt,
        days: TEMPLATE_DAYS,
        adjust: d?.adjust ?? reqAdj,
        preset: detectActivePreset(studies),
        overlays,
        panes,
      },
      asOf: feed.asOf,
      fetchedAt: feed.fetchedAt,
      status,
      errors: feed.error ? {kline: feed.error} : {},
      note: d?.partialNote ?? d?.sourceNote ?? d?.periodGuard.note ?? (d && !d.source ? '源未记来源' : null),
      units: unitsOf(['volume', 'amount', 'turnover', 'amp']),
      data: d ? {
        cached: d.cached,
        provisional: d.provisional,
        title: periodTitle(klt),
        count: d.bars.length,
        adjust: d.adjust,
        price_basis: d.periodGuard.priceBasis,
        provider_qfq_since: d.providerQfqSince,
        provider_qfq_through: d.providerQfqThrough,
        bar_origin: d.barOrigin,
        latest: lastBar ? {
          day: lastBar.day,
          time: lastBar.time ?? null,
          open: lastBar.open,
          high: lastBar.high,
          low: lastBar.low,
          close: lastBar.close,
          pct: lastBar.pct,
          amp: lastBar.amp,
          volume: lastBar.volume,
          amount: lastBar.amount,
          turnover: lastBar.turnover,
          avg_price: lastBar.avgPrice ?? null,
          avg_price_estimated: lastBar.avgPriceEstimated ?? false,
          mounted,
        } : null,
      } : null,
    }
  },
  View: KlineTemplateView,
})
