import type {SymbolRef} from '../../core/appState'
import type {Backend, KLineSourceResult} from '../../core/backend'
import {normalizeCode, thsBoardID} from '../../lib/contract.ts'
import {isDomesticEtf, isDomesticIndex, periodTitle, type AdjustResult, type Period} from './period.ts'

type StockKlineBackend = Pick<Backend, 'GetStockDailyKLineWithActivity' | 'GetStockKLineWithFallback'>

export function dailyActivityCode(symbol: SymbolRef, period: Period): string | null {
  return period === '101' ? onlineKlineCode(symbol, period) : null
}

export function onlineKlineCode(symbol: SymbolRef, period: Period): string | null {
  const nativeBoard = thsBoardID(symbol.code)
  if (nativeBoard) return period === '101' ? nativeBoard : null
  if ((period !== '101' && period !== '102' && period !== '103') || symbol.type === 'sector') return null
  const code = normalizeCode(symbol.code)
  if (code && (isDomesticIndex(code) || isDomesticEtf(code) || /^(sh(?:60|68)|sz(?:00|30)|bj92)\d{4}$/.test(code))) return code
  return null
}

export async function fetchStockKline(
  backend: StockKlineBackend, symbol: SymbolRef, period: Period, limit: number, adjust: Exclude<AdjustResult, 'unknown'>,
) {
  const nativeBoard = thsBoardID(symbol.code)
  if (nativeBoard && (period !== '101' || !backend.GetStockDailyKLineWithActivity)) {
    throw new Error(`没有取到 ${nativeBoard} 的在线${periodTitle(period)}`)
  }
  const effectiveAdjust = nativeBoard || isDomesticIndex(symbol.code) ? 'none' : adjust
  const code = onlineKlineCode(symbol, period)
  if (code && period === '101' && backend.GetStockDailyKLineWithActivity) {
    const result = await backend.GetStockDailyKLineWithActivity(code, symbol.name ?? '', limit, effectiveAdjust)
    if (!result?.data) throw new Error(daykStatusMessage(result?.note, result?.issues) || `没有取到 ${code} 的在线日K`)
    return result
  }
  const result = await backend.GetStockKLineWithFallback(code ?? symbol.code, symbol.name ?? '', period, limit, effectiveAdjust)
  if (code && period !== '101' && result && !result.data) {
    throw new Error(daykStatusMessage(result.note, result.issues) || `没有取到 ${code} 的在线${periodTitle(period)}`)
  }
  return result
}

export function onlineKlineMetadata(result?: KLineSourceResult | null, managed = false) {
  const banner = daykStatusMessage(result?.note, result?.issues)
  return {
    cached: result?.cached,
    provisional: result?.provisional,
    stale: result?.stale,
    fetchedAt: result?.fetchedAt ?? (result?.cached || result?.stale ? null : undefined),
    partial: managed && !result?.stale && result?.data?.length && banner ? banner : undefined,
    retryError: result?.stale ? (banner || result?.note) : undefined,
  }
}

/** 汇总提示文案：即使旧 note 为空，只要结构化 issues 含说明也正常渲染状态条。 */
export function daykStatusMessage(
  sourceNote?: string | null,
  issues?: KLineSourceResult['issues'],
): string {
  const parts: string[] = []
  const note = sourceNote?.trim() ?? ''
  if (note) parts.push(note)
  for (const iss of issues ?? []) {
    const detail = iss.detail?.trim() ?? ''
    if (!detail) continue
    if (parts.some(p => p.includes(detail))) continue
    parts.push(detail)
  }
  return parts.join('；')
}

/** 按后端结构化 status / issues 判定提示条等级（不再对中文说明做正则，消灭 DS6）。 */
export function daykNoteTone(
  status?: KLineSourceResult['status'],
  issues?: KLineSourceResult['issues'],
): 'partial' | 'info' {
  if (status === 'partial' || status === 'stale' || status === 'unavailable') return 'partial'
  if (issues?.some(i => i.severity === 'warn' || i.severity === 'error')) return 'partial'
  return 'info'
}
