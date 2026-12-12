import {backend} from './backend'
import type {IntradayPulseWire} from './intradayWire'
import {peekFeed, useFeed, type FeedResult, type FeedState} from './feed'
import {pollMs} from './trading'
import {normalizeAsOf} from '../lib/contract'

// 盘中 5 分钟留存（Go GetIntradayPulse，读本机 intraday_market_sample）：今天与前一交易日各一组，
// 涨跌分布（上涨家数）、短线情绪（涨停/炸板）、大盘温度（涨跌中位数）共用这一条取数，
// 用来画「今天的曲线 + 昨日同期虚线」。留存每 5 分钟才多一行：60 秒取一次，盘后 10 分钟。

export const PULSE_KEY = 'intraday:pulse'

async function loadPulse(): Promise<FeedResult<IntradayPulseWire>> {
  const res = await backend().GetIntradayPulse!()
  if (res?.error && !(res.today ?? []).length) throw new Error(res.error)
  return {data: res, fetchedAt: normalizeAsOf(res?.fetched_at), partial: res?.error || null}
}

export function usePulse(): FeedState<IntradayPulseWire> {
  return useFeed<IntradayPulseWire>(PULSE_KEY, loadPulse, () => pollMs(60000, 600000))
}
export const peekPulse = () => peekFeed<IntradayPulseWire>(PULSE_KEY)

export {pulsePrevNote, pulseSeries, type PulseField} from './pulseSeries'
