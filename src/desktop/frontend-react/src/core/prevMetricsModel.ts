import {normalizeAsOf} from '../lib/contract.ts'
import type {FeedResult} from './feed.ts'
import type {PrevMetricsWire} from './indicators.ts'

export function prevMetricsResult(res: PrevMetricsWire): FeedResult<PrevMetricsWire> {
  const metrics = Array.isArray(res?.metrics) ? res.metrics : []
  const errors = res?.errors && Object.keys(res.errors).length ? res.errors : null
  const failure = errors ? Object.values(errors).join('；') : null
  if (!metrics.length && errors) throw new Error(failure!)
  const asOf = normalizeAsOf(res?.as_of)
  return {data: {...res, metrics}, asOf: asOf ?? null, partial: failure, retryError: res?.retry_error ?? null}
}
