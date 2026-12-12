import {app, panelSymbol, type PanelInstance} from '../../core/appState'
import {annotationsOf} from '../../core/annotations'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {chartViewOf, cursorSync} from '../../core/uiState'
import {unitsOf} from '../../core/units'
import {DAYS, daykPacketData, peekDayK, requestedAdjust} from './projection'
import {INDICATOR_PARAMS, defaultWindow, indicatorRowAt, indicatorRowsOf, selectionOf, windowRange} from './indicators'
import {daykVolumeUnit, volumeNote} from './volumeUnits'
import {historicalByPanel} from './HistoricalControls'
import {historicalTitle} from './historical'
import {DayKView} from './DayKView'
import {DayKHeaderTools} from './IndicatorSwitch'
import {barCategory, isDomesticIndex, periodName, periodOf, periodTitle, supportsLivePeriod} from './period'
import {onlineKlineCode} from './stockKlineSource'
import {detectActivePreset, hasSourceStudyMounted, resolveDaykStudies} from '../klineTemplate/registry'
import {displayFishStatus, sourceStudyAvailable} from '../klineTemplate/klineEngine'

const PROJECTION = '沪深北个股和交易所指数共用日线入口 · 其他周期沿用原生K线 · 板块走东财 secid'

export const daykPanel = definePanel({
  type: 'dayk',
  title: '日K',
  description: '日、周、月与沪深分钟K线，含均线和成交量。复权口径按实际来源显示，也可查询本地未复权历史日线及5分钟线。',
  keywords: 'rk rik kxian k xian 蜡烛 zhou yue zhouk yuek',
  group: '图表',
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const s = app.get()
    const sym = panel ? panelSymbol(panel, s) : null
    const base = {type: 'dayk', source: 'live' as const, projection: PROJECTION}
    if (!sym) {
      return {...base, params: {}, asOf: null, fetchedAt: null, status: 'unavailable', errors: {}, note: '没有可解析的标的', data: null}
    }
    const historical = historicalByPanel.get()[panel?.id ?? '']
    if (historical?.code === sym.code) {
      const view = historical.view
      const packet = view?.packet
      const chart = view?.chart
      const sel = selectionOf(panel?.params?.indicators)
      const window = chart?.bars.length ? chartViewOf(panel?.id ?? '') ?? defaultWindow(chart.bars.length) : null
      const range = chart && window ? windowRange(chart.bars.length, window) : null
      return {
        type: 'dayk',
        source: packet?.layer ?? 'frozen',
        projection: 'historical_bars',
        provider: packet?.provider ?? null,
        params: packet ? {...packet.params} : {code: sym.code},
        asOf: packet?.as_of ?? null,
        fetchedAt: packet?.fetched_at ?? null,
        status: packet?.status ?? 'unavailable',
        errors: packet?.errors ?? {},
        note: packet ? packet.note : '尚未读取本地历史 K 线',
        units: packet?.units,
        data: packet?.data && chart ? {
          ...packet.data,
          title: historicalTitle(packet.params.period),
          result_ref: view?.resultRef,
          indicators: {main: sel.main, sub: sel.sub, params: INDICATOR_PARAMS},
          view: range ? {
            from: barCategory(chart.bars[range.from]),
            to: barCategory(chart.bars[range.to]),
            count: range.to - range.from + 1,
          } : null,
          visible: range ? indicatorRowsOf(chart, sel, range.from, range.to) : [],
        } : null,
      }
    }
    // 周期来自容器参数（缺省/非法值按日线，见 ./period.ts）；缓存按 (代码, 口径, 周期) 分开，读的就是本容器请求的那一份
    const klt = periodOf(panel?.params?.klt)
    if (!supportsLivePeriod(sym.code, klt)) {
      const reason = `当前标的暂未接入${periodName(klt)}`
      return {...base, params: {code: sym.code, klt}, asOf: null, fetchedAt: null, status: 'unavailable', errors: {period: reason}, note: reason, data: null}
    }
    const reqAdj = requestedAdjust(sym, panel?.params?.adjust, klt)
    const f = peekDayK(sym.code, reqAdj, klt)
    // 落地源以 Go K 线结果里的 source 为准（eastmoney / sina / tencent / tdx-mac…），没有就 null 并在 note 说明
    const provider = f.data?.source || null
    // note 与 Go 侧同一套说明：复权口径 → 周期口径 → 首根振幅兜底 → 源没给交易日。
    const notes: string[] = []
    if (f.data?.sourceNote) notes.push(f.data.sourceNote)
    if (f.data?.adjust === 'none' && !(sym.type === 'sector' || /^bk\d+$/i.test(sym.code))) notes.push(`命中源「${f.data.source}」返回${isDomesticIndex(sym.code) ? '指数点位' : '不复权价'}`)
    if (f.data?.adjust === 'unknown') notes.push(`命中源「${f.data.source}」的复权口径没核实过，标「口径未知」，不要按前复权解释`)
    if (f.data?.bars.length && klt !== '101') {
      const fromDaily = onlineKlineCode(sym, klt) && (klt === '102' || klt === '103')
      const origin = fromDaily ? '由日线聚合' : '取自源的同周期数据'
      notes.push(`${periodTitle(klt)}${origin}，均线按每根收盘计算`)
    }
    if (f.data?.bars.length) notes.push('振幅按上一根收盘价计算，无前根时用本根开盘价')
    // 成交量口径与 Go wb_kline 同义：换算过就写清源与除数，源即手就写未换算，没核实过就说不猜。
    if (f.data?.bars.length) {
      if (onlineKlineCode(sym, klt)) notes.push(f.data.bars.some(bar => bar.volume != null)
        ? '成交量已统一为手，逐根缺值保留空值'
        : '成交量缺失或单位未核实，保留空值')
      else notes.push(volumeNote(f.data.source, daykVolumeUnit(f.data.source, sym.code)))
    }
    if (!f.asOf && !(f.quality === 'error' && !f.data)) notes.push('源没给出交易日，as_of 留空')
    if (!provider && f.data) notes.push('源未记来源：这次 K 线结果没有带来源字段')
    const studies = resolveDaykStudies(panel?.params)
    const sourceMounted = hasSourceStudyMounted(studies)
    if (sourceMounted && f.data?.periodGuard.note) notes.push(f.data.periodGuard.note)
    const note = notes.length ? notes.join('；') : null
    // 指标（FR-05）：选择读容器参数，数值读投影里同一份 indicators；当前可见窗口取图表可视范围
    // 的同一份状态（chartView），光标处取 cursorSync 的 day。样本不足处为 null，绝不填 0。
    const sel = selectionOf(panel?.params?.indicators)
    const d = f.data
    const view = d && d.bars.length ? (chartViewOf(panel?.id ?? '') ?? defaultWindow(d.bars.length)) : null
    const range = d && view ? windowRange(d.bars.length, view) : null
    const lastSrc = d && d.sourceRows.length ? d.sourceRows[d.sourceRows.length - 1] : null
    return {
      ...base,
      params: {code: sym.code, klt, days: DAYS, adjust: d?.adjust ?? reqAdj},
      asOf: f.asOf,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!d, !!d && d.bars.length === 0),
      errors: f.error ? {kline: f.error} : {},
      note,
      provider,
      units: unitsOf(['volume', 'amount', 'turnover', 'amp']),
      data: d
        ? {
            ...(daykPacketData(sym.code, d, periodTitle(klt)) as Record<string, unknown>),
            cached: d.cached,
            provisional: d.provisional,
            // 标注随快照读回（FR-01）：与图上渲染同一份（annotationsOf），不只报「有几条」
            annotations: annotationsOf(panel),
            indicators: {main: sel.main, sub: sel.sub, params: INDICATOR_PARAMS},
            studies: {
              preset: detectActivePreset(studies),
              overlays: studies.overlays.filter(o => o.visible && sourceStudyAvailable(o.id, d.periodGuard)).map(o => o.id),
              panes: studies.panes.filter(p => p.visible && sourceStudyAvailable(p.id, d.periodGuard)).map(p => p.id),
              barOrigin: d.barOrigin,
            },
            ...(sourceMounted && lastSrc
              ? {
                  sourceLatest: {
                    day: d.bars[d.bars.length - 1]?.day ?? null,
                    td: lastSrc.tdText,
                    boxZ: lastSrc.boxText,
                    perfectVol: lastSrc.volText,
                    wma5Heap: lastSrc.heapWma5,
                    wma5Status: lastSrc.heapStatus,
                    fish: displayFishStatus(lastSrc),
                    cys13: lastSrc.cys13,
                    cysEstimated: lastSrc.cysEstimated,
                    cysStatus: lastSrc.cysStatus,
                    fishTierStatus: lastSrc.fishTierStatus,
                    avgPrice: d.bars[d.bars.length - 1]?.avgPrice ?? null,
                    avgPriceEstimated: d.bars[d.bars.length - 1]?.avgPriceEstimated ?? false,
                    priceBasis: d.periodGuard.priceBasis,
                    providerQfqSince: d.providerQfqSince,
                    providerQfqThrough: d.providerQfqThrough,
                    periodGuard: d.periodGuard.note,
                  },
                }
              : {}),
            view: view && range
              ? {
                  start: view.start,
                  end: view.end,
                  from: barCategory(d.bars[range.from]),
                  to: barCategory(d.bars[range.to]),
                  count: Math.max(0, range.to - range.from + 1),
                }
              : null,
            /** 当前可见窗口里每根 K 的同源指标值（只含当前选择用到的字段） */
            visible: range ? indicatorRowsOf(d, sel, range.from, range.to) : [],
            /** 光标处（chart.syncCursor 的 day）那一根的同源指标值；没有光标为 null */
            cursor: klt === '101' ? indicatorRowAt(d, sel, cursorSync.get().day) : null,
          }
        : null,
    }
  },
  commands: ['panel.setSymbol', 'panel.setLink', 'panel.setParams', 'canvas.removePanel', 'ai.ref.add'],
  minPxW: 300,
  minPxH: 260,
  defaultW: 6,
  defaultH: 12,
  HeaderTools: DayKHeaderTools,
  View: DayKView,
})
