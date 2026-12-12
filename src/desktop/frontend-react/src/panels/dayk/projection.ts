import {useCallback, useEffect, useMemo, useRef} from 'react'
import {type SymbolRef} from '../../core/appState'
import {backend, type KLineBar, type KLineSourceResult} from '../../core/backend'
import {peekFeed, refreshActiveFeed, useFeed, type FeedResult, type FeedState} from '../../core/feed'
import {SNAPSHOT_TIMEOUT_MS} from '../../core/retry'
import {createStore, useStore} from '../../core/store'
import {rememberSymbolName} from '../../core/symbolName'
import {pollMs, trading} from '../../core/trading'
import {num, priceDigits} from '../../lib/format'
import {eastmoneySecid, thsBoardID} from '../../lib/contract'
import {ampOf} from './amp'
import {klineActivityOf} from './activity'
import {fetchStockKline, onlineKlineCode, onlineKlineMetadata} from './stockKlineSource'
import {useOnlineKlineUpdate} from './useDailyKlineUpdate'
import type {IndicatorPoint} from './indicators'
import {finishDayK, validKlinePrices} from './calculations'
import {mayRetryKlineHistoryAutomatically, prependKlinePage, refreshPagedKline, type KlineHistoryRequestCause, type UnroundedOhlc} from './historyPagination'
import {daykPacketData} from './packet'
import {roundPrice} from './round'
import {emptySourceIndicatorRow, type SourceIndicatorBar, type SourceIndicatorRow} from '../../core/sourceIndicatorTypes'
import {DEFAULT_PERIOD, adjustOfSource, barCategory, daykFeedKey, isDomesticIndex, isMinutePeriod, isTDXDailyHistorySource, liveBarTime, periodTitle, supportsLivePeriod, type AdjustResult, type Period} from './period'
import {klineBarOrigin, klineHistoryLimit, originalPriceBasisOf, patchNativeBarsWithRealtimeQuote, sourcePeriodGuardOf, type BarOrigin, type SourcePeriodGuard} from '../klineTemplate/klineEngine'

// A 股日、周、月共用后端日线，切换周期或复权口径时按各自的键缓存。

export interface DayKBar extends SourceIndicatorBar {
  day: string
  time?: string
  /** 历史图逐根显示来源；在线补档有独立采集时点。 */
  history?: {provider: 'tickflow' | 'tencent'; fetchedAt?: string}
  open: number
  close: number
  high: number
  low: number
  /** 同源续页校验保留复权后的源四价精度，展示仍按证券位数取整。 */
  unroundedOhlc?: UnroundedOhlc
  /** 成交量（手）：已按「市场 + 源」换算（WB-049）；源没核实过为 null */
  volume: number | null
  amount: number | null
  /** 涨跌幅（%）；源没给为 null */
  pct: number | null
  /** 振幅（%）：与 Go `wb_kline.amp`、页面浮层同一算法——(最高-最低)/前收×100；首根按开盘兜底 */
  amp: number | null
  /** 换手率（%） */
  turnover: number | null
  /** 开盘涨幅（%）：相对前一根收盘；第一根为 null */
  openPct: number | null
  /** 均线（收盘均值，按价格位数取整）；不足 N 根为 null */
  ma5: number | null
  ma10: number | null
  ma20: number | null
  ma30: number | null
  ma60: number | null
}

export interface DayK {
  bars: DayKBar[]
  /** 实际命中的源（eastmoney/mac/sina/tencent/tdx） */
  source: string
  sourceStatus?: KLineSourceResult['status']
  sourceIssues?: KLineSourceResult['issues']
  sourceNote?: string
  historyExhausted?: boolean
  cached?: boolean
  provisional?: boolean
  /** 结果侧口径：qfq 前复权；hfq 后复权；none 不复权（新浪回退链或板块）；unknown = 命中源没核实过，不冒充前复权 */
  adjust: AdjustResult
  /** 五类基础指标（FR-05）：与 bars 等长，派生量只在这里算一次；视图与快照读同一个数组 */
  indicators: IndicatorPoint[]
  /** 4 组原式指标（带非日线守卫）：日线 100% 原式，周/月/分钟屏蔽日线阈值防误报 */
  sourceRows: SourceIndicatorRow[]
  /** 当前周期的原式口径守卫信息 */
  periodGuard: SourcePeriodGuard
  providerQfqSince?: string
  providerQfqThrough?: string
  /** 柱体来源形态：原生多周期 / 日线聚合(仅开发态 mock) / 盘中实时末根合成 */
  barOrigin: BarOrigin
  /** 换手率中位数（%），用于低换手蓝筹标注「低换手看CYS」 */
  medianTurnover: number | null
}

/** 抬升至 420 根：覆盖 WMA5 250日堆量与 200日AMO新高预热，同时保持首屏轻量。 */
export const DAYS = 420

const OLDER_PAGE_SIZE = 240
const calculationBars = new WeakMap<DayK, readonly DayKBar[]>()
const calculationSourceRows = new WeakMap<DayK, readonly SourceIndicatorRow[]>()

/** 请求侧的复权口径：前复权 / 后复权 / 不复权。板块指数与分钟线固定不复权。 */
export type Adjust = 'qfq' | 'hfq' | 'none'

/** 这次请求哪一种口径：板块指数与分钟线固定不复权；个股默认前复权，也可按容器参数选后复权/不复权。 */
export function requestedAdjust(sym: SymbolRef | null, pref?: unknown, klt: Period = DEFAULT_PERIOD): Adjust {
  if (!sym) return 'qfq'
  if (sym.type === 'sector' || /^bk\d+$/i.test(sym.code) || thsBoardID(sym.code) || isDomesticIndex(sym.code) || isMinutePeriod(klt)) return 'none'
  if (pref === 'hfq' || pref === 'none' || pref === 'qfq') return pref
  return 'qfq'
}

/** 东财 secid：板块 90.BKxxxx；沪 1.；深/北 0.。 */
export function emSecid(sym: SymbolRef): string {
  const c = String(sym.code || '').trim()
  if (thsBoardID(c)) return ''
  if (sym.type === 'sector' || /^bk\d+$/i.test(c)) return '90.' + c.toUpperCase()
  return eastmoneySecid(c)
}

const sleep = (ms: number) => new Promise(r => setTimeout(r, ms))

/** 测试注入：让这些代码的日K取数直接失败，不碰网络（WB-016 回放用）。
 *  - 打开页面时带 `?wb_kline_fail=sz000001,sh600000`：从首取就失败；
 *  - 页面里写 `window.__wbKlineFail = ['sz000001']`：之后的取数失败（配合 `workbench.refreshFeeds()`
 *    可验「同一标的刷新失败保留旧图并标过期」）。
 *  正常使用两者都不出现，等于没有这段。 */
declare global {
  interface Window { __wbKlineFail?: string[] }
}

function injectedFailure(code: string): string | null {
  const fromUrl = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_kline_fail') : null
  const armed = typeof window !== 'undefined' ? window.__wbKlineFail ?? [] : []
  const list = (fromUrl ? fromUrl.split(',') : []).concat(armed).map(s => s.trim()).filter(Boolean)
  return list.includes(code) ? `注入的取数失败（?wb_kline_fail=${code}）` : null
}

function projectBars(
  wire: readonly KLineBar[],
  klt: Period,
  code: string,
  source: string,
  adjust: AdjustResult,
  managed: boolean,
  wireSourceIndicators?: readonly SourceIndicatorRow[] | null,
): {bars: DayKBar[]; sourceRows?: SourceIndicatorRow[]} {
  // 原生前后复权的历史价格可能为负或零。
  const signed = managed && (adjust === 'qfq' || adjust === 'hfq')
  const digits = priceDigits(code)
  const round = (v: number) => roundPrice(v, digits)
  const bars: DayKBar[] = []
  const hasSourceIndicators = Array.isArray(wireSourceIndicators) && wireSourceIndicators.length === wire.length
  const sourceRows: SourceIndicatorRow[] | undefined = hasSourceIndicators ? [] : undefined
  let lastCategory = ''
  for (let i = 0; i < wire.length; i++) {
    const k = wire[i]
    const stamp = liveBarTime(k.day, klt)
    if (!stamp || barCategory(stamp) <= lastCategory) throw new Error(`${periodTitle(klt)}回包时间无效或未按顺序排列`)
    lastCategory = barCategory(stamp)
    const open = num(k.open)
    const close = num(k.close)
    const high = num(k.high)
    const low = num(k.low)
    if (open == null || close == null || high == null || low == null || !validKlinePrices(open, high, low, close, signed)) continue
    const barOpen = round(open)
    const prevClose = bars.length ? bars[bars.length - 1].close : barOpen
    bars.push({
      ...stamp,
      open: barOpen,
      close: round(close),
      high: round(high),
      low: round(low),
      unroundedOhlc: [open, high, low, close],
      ...klineActivityOf(k, source, code, adjust, managed),
      pct: num(k.changePercent),
      amp: ampOf(high, low, prevClose),
      openPct: null,
      ma5: null,
      ma10: null,
      ma20: null,
      ma30: null,
      ma60: null,
    })
    if (sourceRows && wireSourceIndicators) {
      sourceRows.push(wireSourceIndicators[i])
    }
  }
  return {bars, sourceRows}
}

export async function loadDayK(sym: SymbolRef, klt: Period = DEFAULT_PERIOD, reqAdj?: Adjust): Promise<FeedResult<DayK>> {
  if (!supportsLivePeriod(sym.code, klt)) throw new Error(`当前标的未接入${periodTitle(klt)}`)
  const injected = injectedFailure(sym.code)
  if (injected) throw new Error(injected)
  const be = backend()
  const isBrowserMock = be.kind === 'mock'
  const nativeBoard = thsBoardID(sym.code)
  if (isBrowserMock && nativeBoard) throw new Error(`没有取到 ${nativeBoard} 的在线日K`)
  const isSector = sym.type === 'sector' || /^bk\d+$/i.test(sym.code)
  const isIndex = isDomesticIndex(sym.code)
  const onlineCode = onlineKlineCode(sym, klt)
  const managed = !isBrowserMock && !!onlineCode && (klt !== '101' || !!be.GetStockDailyKLineWithActivity)
  const effectiveReq = requestedAdjust(sym, reqAdj, klt)
  const fetchBars = async () => {
    if (isSector && !nativeBoard) {
      if (!isBrowserMock && be.GetStockKLineWithFallback) {
        const res = await be.GetStockKLineWithFallback(emSecid(sym), sym.name ?? '', klt, klineHistoryLimit(klt, DAYS), 'none')
        return {
          source: res?.source || 'eastmoney',
          adjust: 'none' as AdjustResult,
          rows: res?.data ?? [],
          answered: res != null && res.data != null,
          status: res?.status,
          issues: res?.issues,
          note: res?.note,
          historyExhausted: res?.historyExhausted === true,
          originalQfq: false,
          providerQfq: false,
          providerQfqSince: undefined,
          providerQfqThrough: undefined,
          sourceIndicators: res?.sourceIndicators,
          metadata: onlineKlineMetadata(res, false),
        }
      }
      const rows = await be.GetStockEastMoneyKLine(emSecid(sym), sym.name ?? '', klt, klineHistoryLimit(klt, DAYS))
      // answered：源回了包（哪怕 0 根），与「调用失败/没有绑定」区分——空是 empty，不是取数失败
      return {
        source: isBrowserMock ? 'sample-sector-simulated' : 'eastmoney',
        adjust: 'none' as AdjustResult, rows: rows ?? [], answered: rows != null,
        status: undefined as KLineSourceResult['status'], issues: undefined as KLineSourceResult['issues'], note: undefined,
        historyExhausted: false,
        originalQfq: false, providerQfq: false, providerQfqSince: undefined, providerQfqThrough: undefined,
        sourceIndicators: undefined as SourceIndicatorRow[] | undefined,
        metadata: onlineKlineMetadata(),
      }
    }
    const res = await fetchStockKline(be, sym, klt, klineHistoryLimit(klt, DAYS), effectiveReq)
    if (res?.name) rememberSymbolName(sym.code, res.name)
    const source = res?.source ?? ''
    const actualAdj = managed && !isIndex && !nativeBoard && !res?.adjustment
      ? 'unknown' : adjustOfSource(source, sym.code, res?.adjustment, klt, effectiveReq)
    return {source, adjust: actualAdj, rows: res?.data ?? [], answered: res != null,
      status: res?.status, issues: res?.issues, note: res?.note,
      historyExhausted: res?.historyExhausted === true,
      originalQfq: res?.originalQfq === true, providerQfq: res?.providerQfq === true,
      providerQfqSince: res?.providerQfqSince, providerQfqThrough: res?.providerQfqThrough,
      sourceIndicators: res?.sourceIndicators,
      metadata: onlineKlineMetadata(res, managed)}
  }
  let got = await fetchBars()
  if (!got.answered && !managed && !isMinutePeriod(klt)) {
    await sleep(1200)
    got = await fetchBars()
  }
  const {cached, provisional, ...feedMetadata} = got.metadata
  const priceBasis = originalPriceBasisOf(got.adjust, sym.code, !!onlineCode && !isBrowserMock, got.source, got.originalQfq, got.providerQfq)
  const digits = priceDigits(onlineCode ?? sym.code)
  const projected = projectBars(got.rows, klt, onlineCode ?? sym.code, got.source, got.adjust, managed, got.sourceIndicators)
  let bars = projected.bars
  let sourceIndicators = projected.sourceRows
  let barOrigin = klineBarOrigin(got.source, klt, isBrowserMock)
  // 只有来源确认 0 根才是 empty。收到无效 OHLC 后过滤成 0 根属于失败。
  if (!got.rows.length && got.answered) {
    return {
      data: {
        bars: [],
        source: got.source,
        sourceStatus: got.status,
        sourceIssues: got.issues,
        sourceNote: got.note,
        historyExhausted: got.historyExhausted,
        cached, provisional,
        adjust: got.adjust,
        indicators: [],
        sourceRows: [],
        periodGuard: sourcePeriodGuardOf(klt, barOrigin === 'synthetic', priceBasis),
        barOrigin,
        medianTurnover: null,
      },
      asOf: null,
      ...feedMetadata,
    }
  }
  if (!bars.length) throw new Error(`没有取到 ${sym.code} 的${periodTitle(klt)}`)

  // 仅旧接线用盘口刷新末根，托管日周月线由在线周期源更新。
  if (!onlineCode && !isSector && !isIndex && !isMinutePeriod(klt) && !isTDXDailyHistorySource(got.source) && trading.get().phase !== 'closed' && !isBrowserMock) {
    try {
      const quotes = await be.GetWatchQuotes([sym.code])
      const q = quotes?.[0]
      if (q && q.date && Number.isFinite(q.price) && q.price > 0) {
        // GetWatchQuotes (app_workbench.go:86) 已将成交量统一折算为手，不得再按原始源二次除 100。
        const qVolHands = num(q.volume)
        const patched = patchNativeBarsWithRealtimeQuote(
          bars,
          klt,
          {
            day: q.date,
            open: q.open,
            high: q.high,
            low: q.low,
            close: q.price,
            volume: qVolHands,
            amount: num(q.amount),
            turnover: null,
          },
          digits,
        )
        if (patched.merged) {
          const prevLen = bars.length
          bars = patched.bars
          if (sourceIndicators && sourceIndicators.length === prevLen) {
            const pendingRow = emptySourceIndicatorRow({fishText: '盘口已更新·待计算'})
            if (patched.bars.length === prevLen) {
              sourceIndicators = [...sourceIndicators.slice(0, prevLen - 1), pendingRow]
            } else if (patched.bars.length === prevLen + 1) {
              sourceIndicators = [...sourceIndicators, pendingRow]
            } else {
              sourceIndicators = undefined
            }
          } else if (sourceIndicators && patched.bars.length !== sourceIndicators.length) {
            sourceIndicators = undefined
          }
          barOrigin = 'live-merged'
        }
      }
    } catch {
      // 实时盘口短暂不可用时静默回退到刚取回的原生 K 线，绝不拖垮整张图
    }
  }

  // 派生量在这里算一次（契约 §6）：页面画的均线、基础指标与 Go 4 组原式和 AI 快照读同一份结果。
  const visible = finishDayK(bars, got.source, got.adjust, digits, klt, barOrigin, DAYS, priceBasis,
    got.providerQfqThrough, got.providerQfqSince, sourceIndicators)
  const data = {
    ...visible,
    sourceStatus: got.status, sourceIssues: got.issues, sourceNote: got.note,
    historyExhausted: got.historyExhausted && visible.bars.length === bars.length, cached, provisional,
  }
  calculationBars.set(data, bars)
  if (sourceIndicators && sourceIndicators.length === bars.length) {
    calculationSourceRows.set(data, sourceIndicators)
  }
  return {data, asOf: barCategory(bars[bars.length - 1]), ...feedMetadata}
}

/** 交给模型的 data 在 ./packet.ts（纯映射，可单测）；这里转出，消费方仍从投影入口拿。
 *  键表与 Go `wb_kline` 同一套（16 键，含 ma30/ma60，R-WB-066）。 */
export {daykPacketData}

/** 缓存键带复权口径与周期：同一代码不同口径、不同周期各取各的，互不覆盖
 *  （WB-025 / WB-PORT-12：切周期不能复用另一周期的缓存）。 */
export const feedKey = daykFeedKey

type HistoryStatus = 'loading' | 'retry' | 'done'
export type DayKFeed<T> = FeedState<T> & {
  loadOlder?: (cause?: KlineHistoryRequestCause) => void
  historyStatus?: HistoryStatus
  historyAutoRetry?: boolean
}

interface DayKHistoryProgress {
  loaded?: DayK
  source: string
  adjust: Adjust
  pivot: string
  status?: HistoryStatus
  retryAt?: number
  autoRetry?: boolean
}

const dayKHistory = createStore<Record<string, DayKHistoryProgress>>({})

function saveHistory(key: string, next: DayKHistoryProgress) {
  dayKHistory.set(entries => {
    const retained = Object.entries(entries).filter(([id]) => id !== key)
    // 只保留近期图表的内存展开状态。后端负责持久化行情。
    const oldest = retained.findIndex(([, entry]) => entry.status !== 'loading')
    if (retained.length >= 23 && oldest >= 0) retained.splice(oldest, 1)
    return {...Object.fromEntries(retained), [key]: next}
  })
}

function expandedDayK(
  recent: DayK,
  bars: DayKBar[],
  sym: SymbolRef,
  klt: Period,
  historyExhausted?: boolean,
  explicitWarmupBars?: readonly DayKBar[],
  explicitWarmupRows?: readonly SourceIndicatorRow[],
  mergedSourceRows?: readonly SourceIndicatorRow[],
  providerQfqSince?: string,
): DayK {
  const code = onlineKlineCode(sym, klt) ?? sym.code
  const first = barCategory(bars[0])
  let prior: readonly DayKBar[] = []
  let priorRows: readonly SourceIndicatorRow[] | undefined
  if (explicitWarmupBars && explicitWarmupBars.length > 0) {
    prior = explicitWarmupBars.filter(bar => barCategory(bar) < first)
    if (explicitWarmupRows && explicitWarmupRows.length === explicitWarmupBars.length) {
      priorRows = explicitWarmupRows.slice(0, prior.length)
    }
  } else {
    const recentCalc = calculationBars.get(recent) ?? []
    prior = recentCalc.filter(bar => barCategory(bar) < first)
    const recentRows = calculationSourceRows.get(recent)
    if (recentRows && recentRows.length === recentCalc.length) {
      priorRows = recentRows.slice(0, prior.length)
    }
  }
  // 计算会更新均线字段，始终复制共享投影中的 K 线。
  const full = [...prior, ...bars].map(bar => ({...bar}))
  let fullSourceRows: SourceIndicatorRow[] | undefined
  if (mergedSourceRows && mergedSourceRows.length === bars.length) {
    if (prior.length === 0) {
      fullSourceRows = [...mergedSourceRows]
    } else if (priorRows && priorRows.length === prior.length) {
      fullSourceRows = [...priorRows, ...mergedSourceRows]
    }
  }
  const effectiveSince = providerQfqSince ?? recent.providerQfqSince
  const data = {
    ...recent,
    ...finishDayK(full, recent.source, recent.adjust, priceDigits(code), klt, recent.barOrigin, bars.length,
      recent.periodGuard.priceBasis,
      recent.providerQfqThrough, effectiveSince, fullSourceRows),
    historyExhausted: historyExhausted ?? recent.historyExhausted,
  }
  calculationBars.set(data, full)
  if (fullSourceRows && fullSourceRows.length === full.length) {
    calculationSourceRows.set(data, fullSourceRows)
  }
  return data
}

function withPagedHistory(recent: DayK | null, loaded: DayK | undefined, sym: SymbolRef, klt: Period): DayK | null {
  if (!recent || !loaded || loaded.source !== recent.source || loaded.adjust !== recent.adjust) return recent
  const bars = refreshPagedKline(loaded.bars, recent.bars)
  if (!bars) return recent
  const recentStart = barCategory(recent.bars[0])
  const offset = loaded.bars.findIndex(bar => barCategory(bar) === recentStart)
  const mergedRows = offset > 0 && loaded.sourceRows.length === loaded.bars.length && recent.sourceRows.length === recent.bars.length
    ? [...loaded.sourceRows.slice(0, offset), ...recent.sourceRows]
    : undefined
  const first = barCategory(bars[0])
  const loadedCalc = calculationBars.get(loaded) ?? []
  const warmupBars = loadedCalc.filter(bar => barCategory(bar) < first)
  const loadedCalcRows = calculationSourceRows.get(loaded)
  const warmupRows = loadedCalcRows && loadedCalcRows.length === loadedCalc.length
    ? loadedCalcRows.slice(0, warmupBars.length)
    : undefined
  const since = loaded.providerQfqSince && (!recent.providerQfqSince || loaded.providerQfqSince < recent.providerQfqSince)
    ? loaded.providerQfqSince
    : recent.providerQfqSince
  return expandedDayK(recent, bars, sym, klt, loaded.historyExhausted || recent.historyExhausted,
    warmupBars, warmupRows, mergedRows, since)
}

function pageableSource(klt: Period, source: string): boolean {
  if (isMinutePeriod(klt)) return false
  const online = source === 'tickflow' || source === 'fuyao' || source === 'tencent'
  return online || (klt === '101' && (source === 'tdx-index-online' || source === 'tdx-index-cache'))
}

async function loadOlderDayK(key: string, sym: SymbolRef, klt: Period, cause: KlineHistoryRequestCause) {
  const fetchPage = backend().GetStockKLineHistoryPage
  const progress = dayKHistory.get()[key]
  const base = peekFeed<DayK>(key).data
  const current = withPagedHistory(base, progress?.loaded, sym, klt)
  if (!fetchPage || !current?.bars.length || current.adjust === 'unknown' || current.historyExhausted || !pageableSource(klt, current.source)) return
  const {source, adjust} = current
  const pivot = barCategory(current.bars[0])
  const sameBoundary = progress?.pivot === pivot && progress.source === source && progress.adjust === adjust
  if (progress?.status === 'loading' || (sameBoundary && (progress.status === 'done' || (progress.retryAt ?? 0) > Date.now()))) return
  if (cause === 'automatic' && (!sameBoundary || progress.status !== 'retry' || !progress.autoRetry)) return
  const pending = {loaded: progress?.loaded, source, adjust, pivot, status: 'loading' as const}
  saveHistory(key, pending)
  let transient = false
  try {
    const result = await fetchPage(sym.code, sym.name ?? '', klt, OLDER_PAGE_SIZE, adjust, pivot, source).catch(error => {
      transient = mayRetryKlineHistoryAutomatically(cause, error)
      throw error
    })
    const latest = peekFeed<DayK>(key).data
    if (!latest?.bars.length || latest.source !== source || latest.adjust !== adjust) {
      saveHistory(key, {...pending, status: undefined})
      return
    }
    if (result?.historyExhausted && result.source === source && result.adjustment === adjust && (!result.data || result.data.length === 0)) {
      saveHistory(key, {...pending, status: 'done'})
      return
    }
    if (!result?.data?.length || result.source !== source || result.adjustment !== adjust) throw new Error('历史续页暂未核对成功')
    const code = onlineKlineCode(sym, klt) ?? sym.code
    const projectedPage = projectBars(result.data, klt, code, source, adjust, !!onlineKlineCode(sym, klt), result.sourceIndicators)
    const fullPage = projectedPage.bars
    if (fullPage.length !== result.data.length) throw new Error('历史续页未能核对到原图的首根 K 线')
    // 后端续页已前置最多 250 根预热窗：末尾至多 OLDER_PAGE_SIZE+1 根为新增展示页，前段留作预热缓冲。
    const visibleStart = Math.max(0, fullPage.length - (OLDER_PAGE_SIZE + 1))
    const visiblePage = fullPage.slice(visibleStart)
    const warmupPrefix = fullPage.slice(0, visibleStart)
    const bars = prependKlinePage(current.bars, visiblePage, klt)
    if (!bars) throw new Error('历史续页未能核对到原图的首根 K 线')
    if (bars.length === current.bars.length) {
      saveHistory(key, {...pending, status: 'done'})
      return
    }
    const pageRows = projectedPage.sourceRows && projectedPage.sourceRows.length === fullPage.length
      ? projectedPage.sourceRows
      : undefined
    const warmupRows = pageRows ? pageRows.slice(0, visibleStart) : undefined
    const combinedRows = pageRows && current.sourceRows.length === current.bars.length
      ? [...pageRows.slice(visibleStart, -1), ...current.sourceRows]
      : undefined
    const merged = refreshPagedKline(bars, latest.bars)
    const mergedOffset = merged ? bars.findIndex(bar => barCategory(bar) === barCategory(latest.bars[0])) : -1
    const mergedRows = merged && combinedRows && mergedOffset > 0 && latest.sourceRows.length === latest.bars.length
      ? [...combinedRows.slice(0, mergedOffset), ...latest.sourceRows]
      : undefined
    const qfqContiguous = !current.providerQfqSince ||
      (!!result.providerQfqThrough && result.providerQfqThrough >= current.providerQfqSince)
    const nextSince = result.providerQfq && result.providerQfqSince && qfqContiguous &&
      (!current.providerQfqSince || result.providerQfqSince < current.providerQfqSince)
      ? result.providerQfqSince
      : current.providerQfqSince ?? latest.providerQfqSince
    const exhausted = result.historyExhausted === true && warmupPrefix.length === 0
    saveHistory(key, merged
      ? {
        ...pending,
        pivot: barCategory(merged[0]),
        loaded: expandedDayK(latest, merged, sym, klt, exhausted, warmupPrefix, warmupRows, mergedRows, nextSince),
        status: exhausted ? 'done' : undefined,
      }
      : {...pending, status: undefined})
  } catch {
    saveHistory(key, {...pending, status: 'retry', retryAt: Date.now() + 2000, autoRetry: transient})
  }
}

/** 复盘版同口径的刷新间隔（交易时段 60 秒，其余 10 分钟；切标的/切周期/切复权键变化立即触发）。 */
export function useDayK(sym: SymbolRef | null, klt: Period = DEFAULT_PERIOD, reqAdj?: Adjust): DayKFeed<DayK> {
  const adjust = requestedAdjust(sym, reqAdj, klt)
  const key = sym && supportsLivePeriod(sym.code, klt) ? feedKey(sym.code, adjust, klt) : null
  useOnlineKlineUpdate(sym ? onlineKlineCode(sym, klt) : null, klt, adjust, key)
  const feed = useFeed<DayK>(
    key,
    () => loadDayK(sym!, klt, adjust),
    () => pollMs(60000, 600000),
    // 共享日线可能要取多个历史页，再做复权或聚合。
    sym && onlineKlineCode(sym, klt) ? SNAPSHOT_TIMEOUT_MS : undefined,
  )
  const backfillRechecks = useRef<{key: string | null; count: number}>({key: null, count: 0})
  const awaitingBackfill = Boolean(
    key &&
    klt === '101' &&
    feed.data?.sourceStatus === 'partial' &&
    ((feed.data.sourceNote ?? '').includes('待核对') ||
      feed.data.sourceIssues?.some(i => i.code === 'kline_missing_turnover')),
  )
  useEffect(() => {
    if (backfillRechecks.current.key !== key) {
      backfillRechecks.current = {key, count: 0}
    }
    if (!key || !awaitingBackfill || backfillRechecks.current.count >= 2) return
    const timer = setTimeout(() => {
      backfillRechecks.current.count += 1
      refreshActiveFeed(key)
    }, 4000)
    return () => clearTimeout(timer)
  }, [key, awaitingBackfill, feed.fetchedAt])
  const progress = useStore(dayKHistory, entries => key ? entries[key] : undefined)
  const data = useMemo(() => sym ? withPagedHistory(feed.data, progress?.loaded, sym, klt) : feed.data,
    [feed.data, progress?.loaded, sym?.code, klt])
  const loadOlder = useCallback((cause: KlineHistoryRequestCause = 'gesture') => {
    if (key && sym) void loadOlderDayK(key, sym, klt, cause)
  }, [key, sym?.code, sym?.name, klt])
  if (!key || !sym || thsBoardID(sym.code) || !data?.bars.length || !backend().GetStockKLineHistoryPage || !pageableSource(klt, data.source)) return feed
  const matches = progress?.source === data.source && progress.adjust === data.adjust && progress.pivot === barCategory(data.bars[0])
  const historyStatus = data.historyExhausted ? 'done' : (matches ? progress.status : undefined)
  return {
    ...feed, data, historyStatus, historyAutoRetry: matches && progress.autoRetry,
    loadOlder: historyStatus === 'done' ? undefined : loadOlder,
  }
}

export function peekDayK(code: string, adjust: Adjust = 'qfq', klt: Period = DEFAULT_PERIOD): FeedState<DayK> {
  const key = feedKey(code, adjust, klt)
  const feed = peekFeed<DayK>(key)
  const data = withPagedHistory(feed.data, dayKHistory.get()[key]?.loaded, {code}, klt)
  return data === feed.data ? feed : {...feed, data}
}
