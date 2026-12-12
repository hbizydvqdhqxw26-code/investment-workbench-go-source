// Go `capability.BoardContext` / `market.MinuteSparks` 的线上形状（snake_case，与 json tag 一一对应）。
// 只放类型：取数在 panels/boardctx/projection.ts，这里供 core/backend.ts 与 mock 共用。

import type {Packet} from './panels'

export type FundFlowHistoryPacket = Packet<{
  current_state: {
    code: string; kind: string; rows: number; complete_days: number; partial_days: number
    missing_dates: string[]; calendar_unknown_dates: string[]
  }
  process: {date: string; name: string; net_inflow: number | null; complete: boolean; fetched_at: string | null}[]
  evidence: unknown
  gaps: string[]
}>

export interface BoardContextQuoteWire {
  price: number | null
  change_pct: number | null
  main_net: number | null
  main_pct: number | null
  up_count: number | null
  down_count: number | null
  amount: number | null
  leader?: string
  leader_code?: string
  leader_pct: number | null
}

export interface BoardTrendPointWire { time: string; pct: number | null }
export interface BoardFlowPointWire { time: string; main_net: number }
export interface BoardDayWire { date: string; change_pct: number | null; amount: number | null; main_net: number | null }

export interface BoardMemberWire {
  code: string
  name: string
  price: number | null
  pre_close: number | null
  change_pct: number | null
  amount: number | null
  turnover: number | null
  main_net: number | null
  limit_up: boolean
  broken: boolean
  board_count: number | null
  reason?: string
}

export interface BoardMemberSummaryWire {
  count: number
  up: number
  down: number
  flat: number
  follow: number
  limit_up: number
  broken: number
}

export interface BoardEventWire {
  time: string
  kind: 'anchor' | 'limit_up' | string
  dir?: string
  code?: string
  name?: string
  text: string
}

export interface BoardContextWire {
  code: string
  name: string
  kind: string
  trade_date: string
  phase: string
  as_of: string
  fetched_at: string
  provider?: string
  quote: BoardContextQuoteWire | null
  amount_avg20: number | null
  amount_ratio: number | null
  amount_note?: string
  trend_date?: string
  trend: BoardTrendPointWire[] | null
  flow: BoardFlowPointWire[] | null
  days: BoardDayWire[] | null
  fund_flow_history?: FundFlowHistoryPacket | null
  members: BoardMemberWire[] | null
  member_total: number
  member_status: string
  summary: BoardMemberSummaryWire
  events: BoardEventWire[] | null
  errors?: Record<string, string> | null
}

export interface MinuteSparkWire {
  code: string
  date: string
  pre_close: number
  points: {time: string; price: number | null; volume?: number | null}[] | null
  provider?: string
  stale?: boolean
  fetched_at?: string
}
export interface MinuteSparksWire {
  items: MinuteSparkWire[] | null
  errors?: Record<string, string> | null
  fetched_at: string
  trade_date?: string
  stale?: boolean
  retry_error?: string
}
