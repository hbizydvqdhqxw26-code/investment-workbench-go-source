// 分时数据的来源和快照契约。槽位与价格计算与独立分时图共用同一套实现。

import type {MinuteSparkWire} from '../../core/boardContextWire.ts'
import {normalizeAsOf, thsBoardID, num} from '../../lib/contract.ts'
import {hhmm, isIndexCode, minutePct, type MinutePoint, type MinuteSeries} from '../../lib/minuteSeries.ts'

export {SLOTS, hhmm, isIndexCode, minutePct, minuteScale, minuteSlots, slotIndex} from '../../lib/minuteSeries.ts'
export type {MinutePoint, MinuteScale, MinuteSlot} from '../../lib/minuteSeries.ts'

export type MinuteSource = 'eastmoney' | 'tencent' | 'tickflow' | 'ths' | 'tdx' | 'unknown'
export const minuteSourceLabel: Record<MinuteSource, string> = {
  eastmoney: '东财',
  tencent: '腾讯',
  tickflow: 'TickFlow',
  ths: '同花顺',
  tdx: '通达信',
  unknown: '来源未知',
}
/** hands=源明确按手；unknown=源没注明单位（通达信），值一律置 null */
export type MinuteVolumeUnit = 'hands' | 'unknown'

export interface Minute extends MinuteSeries {
  showAvg: boolean
  source: MinuteSource
  volumeUnit: MinuteVolumeUnit
  points: MinutePoint[]
}

/** 共享分时返回已归一的分钟量，通达信旧协议的单位仍保持未知。 */
export function minuteFromSpark(r: MinuteSparkWire, code: string): Minute {
  const pc = num(r.pre_close)
  let source: MinuteSource
  switch (r.provider) {
    case '东财':
    case 'eastmoney':
    case 'eastmoney-trends2': source = 'eastmoney'; break
    case '腾讯':
    case 'tencent':
    case 'tencent-minute': source = 'tencent'; break
    case 'TickFlow':
    case 'tickflow':
    case 'tickflow-index-minute': source = 'tickflow'; break
    case '同花顺':
    case 'ths-board-minute': source = 'ths'; break
    case '通达信':
    case 'tdx': source = 'tdx'; break
    default: source = 'unknown'
  }
  const volumeUnit = source === 'tdx' || source === 'ths' || source === 'unknown' ? 'unknown' : 'hands'
  return {
    date: normalizeAsOf(r.date),
    preClose: pc != null && pc > 0 ? pc : null,
    showAvg: !isIndexCode(code) && thsBoardID(code) === null,
    source,
    volumeUnit,
    points: (r.points ?? []).map(p => ({
      t: hhmm(p.time), price: num(p.price), avg: null, volume: volumeUnit === 'hands' ? num(p.volume) : null,
    })),
  }
}

/** 交给模型的 data：点 + 源/日期/昨收/均价口径/量单位。派生涨幅在这里算一次，与视图同一函数。 */
export function minutePacketData(code: string, d: Minute | null) {
  if (!d) return null
  return {
    code,
    date: d.date,
    pre_close: d.preClose,
    show_avg: d.showAvg,
    source: d.source,
    volume_unit: d.volumeUnit === 'hands' ? '手' : null,
    count: d.points.length,
    points: d.points.map(p => ({
      time: p.t,
      price: p.price,
      avg: p.avg,
      volume: p.volume,
      change_pct: minutePct(p.price, d.preClose),
    })),
  }
}
