// 成分股「小图」画法的纯计算：批量分时（Go GetMinuteSparks）→ 每只对昨收的涨幅序列，以及整组共用的纵轴档位。
// 昨收用成分股行情里的「现价 − 涨跌额」，分时接口本身不给昨收。可直接单测。

import type {FeedResult} from '../../core/feed.ts'
import type {MinuteSparksWire} from '../../core/minuteSparksWire.ts'
import {normalizeAsOf} from '../../lib/contract.ts'
import {pctSeries, type SeriesPoint} from '../../views/series.ts'
import {normDate} from '../crossContext/model.ts'
import {hhmm, minutePct, SLOTS, slotIndex} from '../minute/model.ts'

export {sparkHalf} from './sparkScale.ts'

/** 同组小图一次最多画多少只（与 Go MinuteSparkLimit 一致；更多的看表格） */
export const SPARK_LIMIT = 40

export interface SparkMember {
  code: string
  preClose: number | null
  changePct: number | null
}

/** 同日叠加按源分钟落槽。缺分钟保留空值，避免点序错位或折线跨缺口。 */
export function overlaySeries(sparks: MinuteSparksWire | null, day: string | null): Map<string, SeriesPoint[]> {
  const out = new Map<string, SeriesPoint[]>()
  if (!day) return out
  for (const item of sparks?.items ?? []) {
    if (normDate(item.date) !== day || !Number.isFinite(item.pre_close) || item.pre_close <= 0) continue
    const points = SLOTS.map((_, x): SeriesPoint => ({x, y: null}))
    for (const point of item.points ?? []) {
      const pointDay = normDate(point.time)
      const index = slotIndex(hhmm(point.time))
      if (index == null || (pointDay && pointDay !== day)) continue
      const price = point.price
      points[index].y = price != null && Number.isFinite(price) && price > 0 ? minutePct(price, item.pre_close) : null
    }
    if (points.some(p => p.y != null)) out.set(item.code.toLowerCase(), points)
  }
  return out
}

/** 分时小图：代码 → 涨幅序列。昨收用成分股行情里的 pre_close（分时接口不给昨收）。 */
export function sparkSeries(sparks: MinuteSparksWire | null, members: readonly SparkMember[]): Map<string, SeriesPoint[]> {
  const out = new Map<string, SeriesPoint[]>()
  if (!sparks?.items) return out
  const pre = new Map(members.map(m => [m.code, m.preClose]))
  for (const it of sparks.items) {
    const code = String(it.code ?? '').toLowerCase()
    out.set(code, pctSeries((it.points ?? []).map(p => p.price), pre.get(code) ?? it.pre_close ?? null))
  }
  return out
}

/** 按代码判断涨停（近似）：主板 10%、创业板 / 科创板 20%、北交所 30%，留 0.1 个点的四舍五入余量。
 *  ST 股 5% 的板这里认不出（行情里没有 ST 标记），只会少标，不会多标成涨停。 */

export function sparksAsOf(res: MinuteSparksWire | null | undefined): string | null {
  let latest: string | null = null
  for (const item of res?.items ?? []) {
    const day = String(item?.date ?? '').trim()
    if (!day) continue
    let lastTime = ''
    for (const pt of item.points ?? []) {
      if (pt?.price != null && pt.time) lastTime = pt.time
    }
    const candidate = normalizeAsOf(lastTime ? `${day} ${lastTime}` : day)
    if (candidate && (!latest || candidate > latest)) latest = candidate
  }
  return latest
}

/** 把 Go GetMinuteSparks 回包映射成 FeedResult；放行旧分时时保留原日期/时点/取数时刻并透传 stale 与 retryError。 */
export function sparksResult(res: MinuteSparksWire): FeedResult<MinuteSparksWire> {
  const errs = Object.entries(res?.errors ?? {})
  if (!res?.items?.length && errs.length) throw new Error(`分时都没取到：${errs[0][0]} ${errs[0][1]}`)
  const stale = Boolean(res?.stale || res?.items?.some(i => i?.stale))
  const retryError = String(res?.retry_error ?? '').trim()
    || (stale ? '分时来源暂不可用，当前显示旧分时' : '')
    || (errs.length ? `${errs[0][0]} ${errs[0][1]}` : '')
  const partial = errs.length
    ? `${errs.length} 只分时未取到`
    : (stale ? (retryError || '分时暂未更新，沿用旧分时') : null)
  return {
    data: res,
    asOf: sparksAsOf(res),
    fetchedAt: normalizeAsOf(res?.fetched_at),
    stale,
    partial,
    retryError: retryError || null,
  }
}
