// Go `data.IntradayPulse` / `capability.BoardFlowLines` 的线上形状（snake_case，与 json tag 一一对应）。
// 只放类型：取数在各面板的 projection.ts，这里供 core/backend.ts 与 mock 共用。

export interface IntradayPulseRowWire {
  time: string
  up: number | null
  down: number | null
  flat: number | null
  median: number | null
  amount_total: number | null
  sh_index_pct: number | null
  zt: number | null
  zb: number | null
  dt: number | null
  seal_rate: number | null
  max_board: number | null
  y_rate: number | null
  /** 11 档各档家数（涨停 → 跌停）；没留存为 null */
  bins?: number[] | null
}

export interface IntradayPulseWire {
  trade_date: string
  prev_date: string
  phase: string
  today: IntradayPulseRowWire[] | null
  prev: IntradayPulseRowWire[] | null
  fetched_at: string
  today_note?: string
  prev_note?: string
  error?: string
}

export interface BoardFlowLineWire {
  code: string
  name: string
  last: number
  values: (number | null)[] | null
  /** 连续流入（正）/流出（负）的交易日数，今天算一天；旧 exe 没有这个字段 */
  streak?: number
}

export interface BoardFlowLinesWire {
  kind: string
  date: string
  times: string[] | null
  as_of: string
  inflow: BoardFlowLineWire[] | null
  outflow: BoardFlowLineWire[] | null
  total: number
  note?: string
  error?: string
  fetched_at: string
}
