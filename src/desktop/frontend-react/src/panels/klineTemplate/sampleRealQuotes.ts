import type {KLineBar} from '../../core/backend'
import {SAMPLE_QUOTE_ARCHIVE} from './sampleRealQuotesArchive.ts'

const asText = (value: number | null): string => value == null ? '' : String(value)

/** 固定日线档案适配器，价格和成交均价选用同一个复权口径。 */
export function realSampleKline(code: string, adjustment: 'qfq' | 'none' = 'qfq'): KLineBar[] | null {
  const rows = SAMPLE_QUOTE_ARCHIVE[code.toLowerCase()]
  if (!rows) return null
  const unadjusted = adjustment === 'none'
  return rows.map((row, index) => {
    const [day, qfqOpen, qfqHigh, qfqLow, qfqClose, volume, amount, pct, turnover,
      rawOpen, rawHigh, rawLow, rawClose, preClose, rawAvgPrice, qfqAvgPrice] = row
    const [open, high, low, close] = unadjusted
      ? [rawOpen, rawHigh, rawLow, rawClose]
      : [qfqOpen, qfqHigh, qfqLow, qfqClose]
    const previous = unadjusted ? preClose : (rows[index - 1]?.[4] ?? null)
    return {
      day,
      open: asText(open),
      high: asText(high),
      low: asText(low),
      close: asText(close),
      rawOpen: asText(rawOpen),
      rawHigh: asText(rawHigh),
      rawLow: asText(rawLow),
      rawClose: asText(rawClose),
      preClose: asText(preClose),
      avgPrice: asText(unadjusted ? rawAvgPrice : qfqAvgPrice),
      volume: asText(volume),
      amount: asText(amount),
      changePercent: asText(pct),
      changeValue: close != null && previous != null ? (close - previous).toFixed(3) : '',
      amplitude: previous != null && previous > 0 && high != null && low != null
        ? (((high - low) / previous) * 100).toFixed(2)
        : '',
      turnoverRate: asText(turnover),
    }
  })
}
