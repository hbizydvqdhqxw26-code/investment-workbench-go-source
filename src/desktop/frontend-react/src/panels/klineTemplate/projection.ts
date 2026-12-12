import type {SymbolRef} from '../../core/appState'
import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedResult, type FeedState} from '../../core/feed'
import {rememberSymbolName} from '../../core/symbolName'
import {pollMs} from '../../core/trading'
import {num, priceDigits} from '../../lib/format'
import {thsBoardID} from '../../lib/contract'
import {klineActivityOf} from '../dayk/activity'
import {fetchStockKline, onlineKlineCode, onlineKlineMetadata} from '../dayk/stockKlineSource'
import {ampOf} from '../dayk/amp'
import {finishDayK, validKlinePrices} from '../dayk/calculations'
import type {IndicatorPoint} from '../dayk/indicators'
import {
  DEFAULT_PERIOD,
  adjustOfSource,
  barCategory,
  isDomesticIndex,
  liveBarTime,
  periodTitle,
  supportsLivePeriod,
  type AdjustResult,
  type Period,
} from '../dayk/period'
import {DAYS, emSecid, loadDayK, peekDayK, requestedAdjust, useDayK, type DayK, type DayKBar, type DayKFeed} from '../dayk/projection'
import {roundPrice} from '../dayk/round'
import type {SourceIndicatorRow} from '../../core/sourceIndicatorTypes'
import {
  klineBarOrigin,
  klineHistoryLimit,
  originalPriceBasisOf,
  sourcePeriodGuardOf,
  type BarOrigin,
  type SourcePeriodGuard,
} from './klineEngine'

// 统一 K 线模板投影：
//  - 支持多周期（日/周/月 + 1/5/15/30/60 分钟）与复权选择（前复权/后复权/不复权）；
//  - 一次算好基础技术指标（MA5/10/20/60、BOLL、VOL MA、MACD、KDJ）并直接消费 Go 单一真源 4 组原式指标，
//    画布与 AI 快照读同一份计算结果，零重复计算。

export const TEMPLATE_DAYS = DAYS

export type RequestedAdjust = 'qfq' | 'hfq' | 'none'
export type DisplayAdjust = AdjustResult | 'hfq'

export type KlineTemplateBar = DayKBar

export interface KlineTemplateData {
  bars: KlineTemplateBar[]
  std: IndicatorPoint[]
  rows: SourceIndicatorRow[]
  periodGuard: SourcePeriodGuard
  providerQfqSince?: string
  providerQfqThrough?: string
  /** 标明当前 K 线柱体是数据源原生返回、还是由日线聚合/盘中实时合成 */
  barOrigin: BarOrigin
  source: string
  sourceNote?: string
  cached?: boolean
  provisional?: boolean
  adjust: DisplayAdjust
  klt: Period
  medianTurnover: number | null
  partialNote?: string | null
}

declare global {
  interface Window {
    __wbKlineTplMode?: 'stale' | 'partial' | 'empty' | 'unavailable' | null
  }
}

function templateMode(): string | null {
  return typeof window !== 'undefined' ? window.__wbKlineTplMode ?? null : null
}

export function adjustParamOf(v: unknown): RequestedAdjust {
  if (v === 'hfq' || v === 'none' || v === 'qfq') return v
  return 'qfq'
}

export function displayAdjustLabel(adjust: DisplayAdjust): string {
  if (adjust === 'qfq') return '前复权'
  if (adjust === 'hfq') return '后复权'
  if (adjust === 'none') return '不复权'
  return '口径未知'
}

export function klineTemplateFeedKey(code: string, adjust: RequestedAdjust, klt: Period): string {
  return `klineTpl:${code}:${adjust}:${klt}`
}

function templateData(dayk: DayK, klt: Period): KlineTemplateData {
  const {indicators: std, sourceRows: rows, ...base} = dayk
  return {...base, std, rows, klt}
}

function sharesOnlineFeed(sym: SymbolRef | null, klt: Period): boolean {
  return !!sym && onlineKlineCode(sym, klt) !== null && (thsBoardID(sym.code) !== null || templateMode() === null)
}

export async function loadKlineTemplate(
  sym: SymbolRef,
  klt: Period = DEFAULT_PERIOD,
  reqAdjust: RequestedAdjust = 'qfq',
): Promise<FeedResult<KlineTemplateData>> {
  if (!supportsLivePeriod(sym.code, klt)) throw new Error(`当前标的暂未接入${periodTitle(klt)}`)
  const isIndex = isDomesticIndex(sym.code)
  const isSector = sym.type === 'sector' || /^bk\d+$/i.test(sym.code)
  const effectiveReqAdjust = requestedAdjust(sym, reqAdjust, klt)
  const mode = templateMode()
  if (sharesOnlineFeed(sym, klt)) {
    const result = await loadDayK(sym, klt, effectiveReqAdjust)
    return {...result, data: templateData(result.data, klt)}
  }
  if (mode === 'unavailable' || mode === 'stale') {
    throw new Error('行情历史源连接超时（样板注入）')
  }
  if (mode === 'empty') {
    return {
      data: {
        bars: [],
        std: [],
        rows: [],
        periodGuard: sourcePeriodGuardOf(klt, false, originalPriceBasisOf(effectiveReqAdjust, sym.code)),
        barOrigin: 'native',
        source: 'mock',
        adjust: effectiveReqAdjust,
        klt,
        medianTurnover: null,
      },
      asOf: null,
    }
  }

  const be = backend()
  const isBrowserMock = be.kind === 'mock'
  const onlineCode = onlineKlineCode(sym, klt)
  const managed = !isBrowserMock && !!onlineCode && (klt !== '101' || !!be.GetStockDailyKLineWithActivity)
  let source = ''
  let sourceNote: string | undefined
  let adjust: DisplayAdjust = 'unknown'
  let rawRows = [] as NonNullable<Awaited<ReturnType<typeof be.GetStockEastMoneyKLine>>>
  let answered = false
  let metadata = onlineKlineMetadata()
  let originalQfq = false
  let providerQfq = false
  let providerQfqSince: string | undefined
  let providerQfqThrough: string | undefined
  let wireSourceIndicators: SourceIndicatorRow[] | undefined

  if (isSector) {
    if (!isBrowserMock && be.GetStockKLineWithFallback) {
      const res = await be.GetStockKLineWithFallback(emSecid(sym), sym.name ?? '', klt, klineHistoryLimit(klt, TEMPLATE_DAYS), 'none')
      source = res?.source || 'eastmoney'
      sourceNote = res?.note
      metadata = onlineKlineMetadata(res, false)
      adjust = 'none'
      rawRows = res?.data ?? []
      wireSourceIndicators = res?.sourceIndicators
      answered = res != null && res.data != null
    } else {
      const res = await be.GetStockEastMoneyKLine(emSecid(sym), sym.name ?? '', klt, klineHistoryLimit(klt, TEMPLATE_DAYS))
      source = isBrowserMock ? 'sample-sector-simulated' : 'eastmoney'
      adjust = 'none'
      rawRows = res ?? []
      answered = res != null
    }
  } else {
    const res = await fetchStockKline(be, sym, klt, klineHistoryLimit(klt, TEMPLATE_DAYS), effectiveReqAdjust)
    if (res?.name) rememberSymbolName(sym.code, res.name)
    source = res?.source ?? ''
    sourceNote = res?.note
    metadata = onlineKlineMetadata(res, managed)
    originalQfq = res?.originalQfq === true
    providerQfq = res?.providerQfq === true
    providerQfqSince = res?.providerQfqSince
    providerQfqThrough = res?.providerQfqThrough
    wireSourceIndicators = res?.sourceIndicators
    adjust = managed && !isIndex && !res?.adjustment ? 'unknown' : adjustOfSource(source, sym.code, res?.adjustment, klt, effectiveReqAdjust)
    rawRows = res?.data ?? []
    answered = res != null
  }

  const barOrigin = klineBarOrigin(source, klt, isBrowserMock)
  const {cached, provisional, ...feedMetadata} = metadata
  const priceBasis = originalPriceBasisOf(adjust, sym.code, !!onlineCode && !isBrowserMock, source, originalQfq, providerQfq)
  const signedPrices = managed && (adjust === 'qfq' || adjust === 'hfq')

  if (!rawRows.length && answered) {
    return {
      data: {
        bars: [],
        std: [],
        rows: [],
        periodGuard: sourcePeriodGuardOf(klt, barOrigin === 'synthetic', priceBasis),
        barOrigin,
        source,
        sourceNote,
        cached,
        provisional,
        adjust,
        klt,
        medianTurnover: null,
      },
      asOf: null,
      ...feedMetadata,
    }
  }

  const digits = priceDigits(onlineCode ?? sym.code)
  const round = (v: number) => roundPrice(v, digits)
  const partial = mode === 'partial'

  const bars: KlineTemplateBar[] = []
  const hasWireSource = !partial && Array.isArray(wireSourceIndicators) && wireSourceIndicators.length === rawRows.length
  const keptSourceRows: SourceIndicatorRow[] | undefined = hasWireSource ? [] : undefined
  let lastCat = ''
  for (let i = 0; i < rawRows.length; i++) {
    const k = rawRows[i]
    const stamp = liveBarTime(k.day, klt)
    if (!stamp || barCategory(stamp) <= lastCat) continue
    lastCat = barCategory(stamp)
    const open = num(k.open)
    const high = num(k.high)
    const low = num(k.low)
    const close = num(k.close)
    if (open == null || high == null || low == null || close == null) continue
    if (!validKlinePrices(open, high, low, close, signedPrices)) continue

    const barOpen = round(open)
    const prevClose = bars.length ? bars[bars.length - 1].close : barOpen
    bars.push({
      ...stamp,
      open: barOpen,
      high: round(high),
      low: round(low),
      close: round(close),
      ...klineActivityOf(k, source, onlineCode ?? sym.code, adjust, managed),
      ...(partial ? {amount: null, turnover: null, avgPrice: null} : {}),
      pct: num(k.changePercent),
      amp: ampOf(high, low, prevClose),
      openPct: null,
      ma5: null,
      ma10: null,
      ma20: null,
      ma30: null,
      ma60: null,
    })
    if (keptSourceRows && wireSourceIndicators) {
      keptSourceRows.push(wireSourceIndicators[i])
    }
  }

  if (!bars.length) throw new Error(`没有取到 ${sym.code} 的${periodTitle(klt)}`)

  const computed = finishDayK(bars, source, adjust, digits, klt, barOrigin, TEMPLATE_DAYS, priceBasis,
    providerQfqThrough, providerQfqSince, keptSourceRows)
  const finalSource = partial ? 'sample-sina-missing-fields' : source
  const partialNote = partial
    ? '缺字段场景：保留价量，遮蔽成交额、逐日换手和成交均价。对应指标留空。'
    : null

  return {
    data: {
      bars: computed.bars, std: computed.indicators, rows: computed.sourceRows,
      periodGuard: computed.periodGuard, medianTurnover: computed.medianTurnover, providerQfqSince, providerQfqThrough,
      barOrigin, source: finalSource, sourceNote: partial ? undefined : sourceNote, adjust, klt, partialNote, cached, provisional,
    },
    asOf: barCategory(bars[bars.length - 1]),
    ...feedMetadata,
  }
}

export function useKlineTemplate(
  sym: SymbolRef | null,
  klt: Period = DEFAULT_PERIOD,
  reqAdjust: RequestedAdjust = 'qfq',
): DayKFeed<KlineTemplateData> {
  const effectiveAdj = requestedAdjust(sym, reqAdjust, klt)
  const shared = sharesOnlineFeed(sym, klt)
  const online = useDayK(shared ? sym : null, klt, effectiveAdj)
  const key = !shared && sym && supportsLivePeriod(sym.code, klt) ? klineTemplateFeedKey(sym.code, effectiveAdj, klt) : null
  const sample = useFeed<KlineTemplateData>(
    key,
    () => loadKlineTemplate(sym!, klt, effectiveAdj),
    () => pollMs(60000, 600000),
  )
  return shared ? {...online, data: online.data ? templateData(online.data, klt) : null} : sample
}

export function peekKlineTemplate(sym: SymbolRef, reqAdjust: RequestedAdjust = 'qfq', klt: Period = DEFAULT_PERIOD): FeedState<KlineTemplateData> {
  const adjust = requestedAdjust(sym, reqAdjust, klt)
  if (!sharesOnlineFeed(sym, klt)) return peekFeed<KlineTemplateData>(klineTemplateFeedKey(sym.code, adjust, klt))
  const online = peekDayK(sym.code, adjust, klt)
  return {...online, data: online.data ? templateData(online.data, klt) : null}
}
