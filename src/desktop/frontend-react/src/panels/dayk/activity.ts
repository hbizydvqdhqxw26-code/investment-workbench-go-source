import type {KLineBar} from '../../core/backend'
import {num} from '../../lib/contract.ts'
import {isDomesticEtf, isDomesticIndex, isTDXDailyHistorySource, type AdjustResult} from './period.ts'
import {daykVolumeUnit, isAShareStock, volumeToHands, type VolumeUnit} from './volumeUnits.ts'

function nonnegative(raw: unknown): number | null {
  const value = num(raw)
  return value != null && value >= 0 ? value : null
}

function positive(raw: unknown): number | null {
  const value = num(raw)
  return value != null && value > 0 ? value : null
}

/** 业务与样板共用字段归一。只有已知单位、已证实同一价格口径时才能用量额反算均价。 */
export function klineActivityOf(bar: KLineBar, source: string, code: string, adjust: AdjustResult, managed = false) {
  const unit: VolumeUnit | null = bar.volumeUnit === 'shares' ? {div: 100, from: '股'}
    : bar.volumeUnit === 'hands' ? {div: 1, from: '手'}
    : managed ? null : daykVolumeUnit(source, code)
  const volumeAdjusted = bar.volumeAdjusted === true
  const rawVolume = volumeAdjusted ? null : nonnegative(bar.volume)
  const volume = volumeToHands(rawVolume, unit)
  const amount = nonnegative(bar.amount)
  const validAmount = amount === 0 && rawVolume != null && rawVolume > 0 ? null : amount
  const rawOpen = positive(bar.rawOpen)
  const rawHigh = positive(bar.rawHigh)
  const rawLow = positive(bar.rawLow)
  const rawClose = positive(bar.rawClose)
  const completeRaw = rawOpen != null && rawHigh != null && rawLow != null && rawClose != null
  const index = isDomesticIndex(code)
  // 通达信旧接线用当前流通股本回算整段历史，无法校验逐日换手。
  const estimatedTurnover = !managed && (source === 'tdx' || source === 'tdx-mac' || source === 'tdx-mac-ex')
  const avgPrice = index || volumeAdjusted ? null : positive(bar.avgPrice) ?? (
    adjust === 'none' && !isTDXDailyHistorySource(source) && isAShareStock(code) && source !== 'mock' && !source.endsWith('-simulated')
      && volume != null && volume > 0 && validAmount != null && validAmount > 0
      ? validAmount / (volume * 100)
      : null
  )
  return {
    volume,
    amount: validAmount,
    turnover: index || isDomesticEtf(code) || estimatedTurnover || volumeAdjusted ? null : nonnegative(bar.turnoverRate),
    avgPrice,
    avgPriceEstimated: avgPrice != null && bar.avgPriceEstimated === true,
    rawOpen: completeRaw ? rawOpen : null,
    rawHigh: completeRaw ? rawHigh : null,
    rawLow: completeRaw ? rawLow : null,
    rawClose: completeRaw ? rawClose : null,
    preClose: completeRaw || adjust === 'none' ? positive(bar.preClose) : null,
  }
}
