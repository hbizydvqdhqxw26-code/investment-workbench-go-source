import {metricRows, type MetricRow, type PrevMetricsWire} from '../../core/indicators.ts'
import {normalizeAsOf} from '../../lib/contract.ts'
import {poolCountsPacket, type PoolData} from '../pool/model.ts'

export function metricsMatchPoolDate(data: PoolData, previous: PrevMetricsWire | null): boolean {
  return !!data.date && normalizeAsOf(data.date) === normalizeAsOf(previous?.trade_date)
}

export function sentimentMetrics(data: PoolData, previous: PrevMetricsWire | null): MetricRow[] {
  const counts = poolCountsPacket(data)
  const values: Record<string, number | null> = {
    zt_count: counts.zt, zb_count: counts.zb, dt_count: counts.dt,
    seal_rate: counts.seal_rate, max_board: counts.max_board,
  }
  const aligned = metricsMatchPoolDate(data, previous)
  return metricRows(aligned ? previous : null, 'sentiment').map(row => {
    const value = values[row.id] ?? null
    const comparable = value != null && row.value === value
    return {
      ...row,
      value,
      value_reason: value == null ? '本次池子未取到该项' : null,
      delta: comparable ? row.delta : null,
      delta_pct: comparable ? row.delta_pct : null,
    }
  })
}
