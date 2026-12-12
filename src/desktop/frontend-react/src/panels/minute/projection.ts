import {type SymbolRef} from '../../core/appState'
import {backend, type TdxMinuteTimeDataBundle} from '../../core/backend'
import {peekFeed, useFeed, type FeedResult, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS, withTimeout} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {normalizeAsOf, normalizeCode, thsBoardID} from '../../lib/contract'
import {num} from '../../lib/format'
import {emSecid} from '../dayk/projection'
import {hhmm, isIndexCode, minuteFromSpark, type Minute} from './model'

// 沪深北上市证券、指数与同花顺原生板块走共享分时。

export {
  SLOTS,
  slotIndex,
  hhmm,
  isIndexCode,
  minutePct,
  minuteScale,
  minuteSlots,
  minutePacketData,
} from './model'
export type {
  Minute,
  MinutePoint,
  MinuteSource,
  MinuteVolumeUnit,
  MinuteScale,
  MinuteSlot,
} from './model'

/** 通达信标准协议的交易日留空，扩展协议可给实际日期。成交量单位未知。 */
export function minuteFromTdx(b: TdxMinuteTimeDataBundle, code: string): Minute {
  const showAvg = !isIndexCode(code)
  const pc = num(b.preClose)
  return {
    date: normalizeAsOf(b.date),
    preClose: pc != null && pc > 0 ? pc : null,
    showAvg,
    source: 'tdx',
    volumeUnit: 'unknown',
    points: (b.items ?? []).map(i => ({
      t: hhmm(i.time),
      price: num(i.price),
      avg: showAvg ? num(i.avg) : null,
      volume: null,
    })),
  }
}

/** 测试注入：分时取数直接失败，不碰网络（与日K的 ?wb_kline_fail 同做法）。
 *  - 打开页面带 `?wb_minute_fail=sz300750`（或 `1`/`all`）：从首取就失败；
 *  - 页面里写 `window.__wbMinuteFail = ['sz300750']`：之后的取数失败，配合 `workbench.refreshFeeds()`
 *    可验「同一标的刷新失败保留旧图并标 stale」。正常使用两者都不出现。 */
declare global {
  interface Window { __wbMinuteFail?: string[] }
}

function injectedFailure(code: string): string | null {
  const fromUrl = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_minute_fail') : null
  const armed = typeof window !== 'undefined' ? window.__wbMinuteFail ?? [] : []
  const list = (fromUrl ? fromUrl.split(',') : []).concat(armed).map(s => s.trim()).filter(Boolean)
  return list.includes(code) || list.includes('1') || list.includes('all')
    ? `注入的取数失败（?wb_minute_fail=${code}）`
    : null
}

function finish(d: Minute): {data: Minute; asOf: string | null} {
  const last = d.points[d.points.length - 1]
  const t = last?.t || ''
  const asOf = d.date && t ? `${d.date} ${t}` : d.date
  return {data: d, asOf}
}

function bkBoardID(raw: string): string | null {
  const s = String(raw ?? '').trim().toUpperCase()
  return /^BK\d+$/.test(s) ? s : null
}

function sharedMinuteCode(raw: string): string | null {
  return thsBoardID(raw) ?? bkBoardID(raw) ?? normalizeCode(raw)
}

export async function loadMinute(sym: SymbolRef): Promise<FeedResult<Minute>> {
  const injected = injectedFailure(sym.code)
  if (injected) throw new Error(injected)
  const be = backend()
  const unavailable = `没有取到 ${sym.code} 的分时数据`
  const nativeBoard = thsBoardID(sym.code)
  const bkBoard = bkBoardID(sym.code)
  if ((nativeBoard || bkBoard) && be.kind === 'mock') throw new Error(unavailable)
  if (!nativeBoard && !bkBoard && sym.type === 'sector') {
    const trend = await withTimeout(be.GetGlobalIndexTrend(emSecid(sym)), 12000).catch(() => null)
    if (trend?.items?.length) {
      const pc = num(trend.preClose)
      const showAvg = !isIndexCode(sym.code)
      return finish({
        date: trend.date?.trim() || null,
        preClose: pc != null && pc > 0 ? pc : null,
        showAvg,
        source: 'eastmoney',
        volumeUnit: 'hands',
        points: trend.items.map(i => ({
          t: hhmm(i.time), price: num(i.price), avg: showAvg ? num(i.avgPrice) : null, volume: num(i.volume),
        })),
      })
    }
    if (Array.isArray(trend?.items)) {
      return finish({date: null, preClose: null, showAvg: !isIndexCode(sym.code), source: 'eastmoney', volumeUnit: 'hands', points: []})
    }
    throw new Error(unavailable)
  }
  const code = sharedMinuteCode(sym.code)
  if (code) {
    if (!be.GetMinuteSparks) throw new Error(unavailable)
    const response = await be.GetMinuteSparks([code])
    const matchesCode = (value: string) => value.toLowerCase() === code.toLowerCase()
    const item = response?.items?.find(item => matchesCode(item.code))
    const error = Object.entries(response?.errors ?? {}).find(([key]) => matchesCode(key))?.[1]
    const stale = Boolean(item?.stale || response?.stale)
    const retryError = response?.retry_error?.trim() || error || (stale ? '分时来源暂不可用，当前显示旧分时' : null)
    if (!item || !Array.isArray(item.points) || (!item.points.length && retryError)) {
      throw new Error(error || retryError || unavailable)
    }
    return {
      ...finish(minuteFromSpark(item, code)),
      fetchedAt: normalizeAsOf(item.fetched_at || (stale ? null : response?.fetched_at)),
      stale,
      partial: retryError,
      retryError,
    }
  }
  const legacy = await withTimeout(be.GetTdxMinuteTimeData(sym.code), 12000)
  if (Array.isArray(legacy?.items)) return finish(minuteFromTdx(legacy, sym.code))
  throw new Error(unavailable)
}

export const feedKey = (code: string) => `minute:${sharedMinuteCode(code) ?? code}`

/** 复盘版 `usePoll(load, 15000, 300000)` 同档：盘中 15 秒、盘后 5 分钟。切标的 key 变，立即取。 */
export function useMinute(sym: SymbolRef | null): FeedState<Minute> {
  return useFeed<Minute>(sym ? feedKey(sym.code) : null, () => loadMinute(sym!), () => pollMs(15000, 300000), QUERY_TIMEOUT_MS)
}

export const peekMinute = (code: string) => peekFeed<Minute>(feedKey(code))
