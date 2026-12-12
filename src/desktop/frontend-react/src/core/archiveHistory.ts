import {backend} from './backend'
import {useFeed} from './feed'
import type {Packet} from './panels'

export const DATA_COVERAGE = 'data_coverage'

interface DateSpan {
  start_date: string | null
  end_date: string | null
}

export interface FuturesHistoryQuery {
  contract: string
  start_date: string
  end_date: string
}

export interface FuturesContractCoverage extends DateSpan {
  contract: string
  variety: string
  futures_rows: number
  query_example: FuturesHistoryQuery
}

export interface BarCoverage {
  status: string
  source: string
  reason?: string
  effective_observed_date_span?: DateSpan
  effective_observed_trading_day_count?: number
  manifest?: {date_span: DateSpan; observed_trading_day_count: number}
  response_quality?: {
    missing_response_entries: number
    empty_response_entries: number
  }
}

type ArchiveStatus = 'ok' | 'empty' | 'partial' | 'unavailable' | 'unconfigured' | 'unreadable'

interface PoolDay {
  date: string
  fetched_at: string | null
  status: ArchiveStatus
  pools: Record<string, {status: ArchiveStatus; rows: number | null}>
  observed_securities: number | null
  errors?: Record<string, string>
}

export interface CoverageState {
  pool_snapshot: {status: ArchiveStatus; dates: PoolDay[] | null}
  anomaly_process: {
    status: ArchiveStatus
    dates: {date: string; records: number; securities: number}[] | null
    records: number | null
    invalid_records: number | null
  }
  historical_bars: Record<'1d' | '5m', BarCoverage>
  fund_flow_history: {
    status: ArchiveStatus
    kinds: (DateSpan & {kind: string; fund_flow_rows: number; complete_rows: number; observed_trading_day_count: number})[]
  }
  policy_news_archive: DateSpan & {
    status: ArchiveStatus
    policy_news_rows: number | null
    sources: {name: string; policy_news_rows: number}[]
  }
  futures_history: {status: ArchiveStatus; contracts: FuturesContractCoverage[]}
}

type CoveragePacket = Packet<{current_state: CoverageState; gaps: string[]}>
type FuturesCoveragePacket = Packet<{current_state: CoverageState['futures_history']; gaps: string[]}>

const STATUSES = ['ok', 'empty', 'partial', 'stale', 'unavailable']

function archiveWire<T extends CoveragePacket | FuturesCoveragePacket>(raw: string, projection: string): T {
  const packet: T = JSON.parse(raw)
  if (packet?.projection !== projection || !STATUSES.includes(packet.status)) {
    throw new Error('归档回包格式无效')
  }
  if (packet.status === 'unavailable') {
    throw new Error(Object.values(packet.errors).join(' · ') || '归档不可用')
  }
  if (!packet.data?.current_state || !Array.isArray(packet.data.gaps)) {
    throw new Error('归档回包缺少查询结果')
  }
  return packet
}

async function loadCoverage() {
  const read = backend().ReadDataCoverage
  if (!read) throw new Error('当前程序未接入本机数据覆盖')
  const packet = archiveWire<CoveragePacket>(await read(), DATA_COVERAGE)
  if (!packet.data?.current_state.futures_history) throw new Error('归档回包缺少覆盖目录')
  return {data: packet, asOf: packet.as_of, fetchedAt: packet.fetched_at}
}

export function useDataCoverage(enabled: boolean) {
  return useFeed(enabled ? DATA_COVERAGE : null, loadCoverage, () => 1_800_000, 60_000)
}

export function useFuturesCoverage() {
  const read = backend().ReadFuturesCoverage
  const current = useFeed(read ? 'futures_coverage' : null, async () => {
    if (!read) throw new Error('当前程序未接入期指合约目录')
    const packet = archiveWire<FuturesCoveragePacket>(await read(), 'futures_coverage')
    return {data: packet.data!.current_state}
  }, () => 1_800_000)
  const legacy = useDataCoverage(!read)
  return read ? current : {
    data: legacy.data?.data?.current_state.futures_history,
    error: legacy.error ?? legacy.data?.errors.futures_history,
  }
}
