import {useMemo, useState} from 'react'
import {LhbRankTable} from './LhbRankTable'
import type {SeatLoadEntry} from './LhbSeatDetails'
import {rowFrom, sortRows, type LhbRow, type SortKey} from './model'

const DATE = '2026-11-06'
const ROWS = [
  {
    SECURITY_NAME_ABBR: '示例科技', SECUCODE: '300701.SZ', TRADE_DATE: DATE,
    CHANGE_RATE: 20, CLOSE_PRICE: 33.6, BILLBOARD_NET_AMT: 25870000, BILLBOARD_BUY_AMT: 36100000,
    BILLBOARD_SELL_AMT: 10230000, BILLBOARD_DEAL_AMT: 46330000, TURNOVERRATE: 4.8, FREE_MARKET_CAP: 15500000000,
    EXPLANATION: '三个交易日内收盘价格涨幅偏离值累计达到规定标准',
  },
  {
    SECURITY_NAME_ABBR: '示例精密', SECUCODE: '688702.SH', TRADE_DATE: DATE,
    CHANGE_RATE: 8.73, BILLBOARD_NET_AMT: 0, BILLBOARD_DEAL_AMT: 35000000,
  },
  {
    SECURITY_NAME_ABBR: '示例新材', SECUCODE: '920703.BJ', TRADE_DATE: DATE,
    CHANGE_RATE: -1.2, CLOSE_PRICE: 12.35, BILLBOARD_NET_AMT: -12030000, BILLBOARD_BUY_AMT: 3600000,
    BILLBOARD_SELL_AMT: 15630000, BILLBOARD_DEAL_AMT: 19230000, TURNOVERRATE: 9.45,
  },
].map(rowFrom).filter((row): row is LhbRow => row != null)

const SEATS: Record<string, SeatLoadEntry> = {
  '300701': {
    state: 'ok',
    data: {
      code: '300701', date: DATE, explanation: null,
      buy: [
        {name: '示例机构席位', type: '机构', amount: 18740000, ratio: 40.45, hotMoney: null, note: null},
        {name: '示例营业部', type: '营业部', amount: null, ratio: null, hotMoney: null, note: null},
      ],
      sell: [{name: '示例机构席位', type: '机构', amount: 10230000, ratio: 22.08, hotMoney: null, note: null}],
    },
  },
  '688702': {state: 'ok', data: {code: '688702', date: DATE, explanation: null, buy: [], sell: []}},
  '920703': {state: 'error', error: '示例席位数据不可用'},
}

export function LhbRankExample() {
  const [sort, setSort] = useState<{key: SortKey; asc: boolean}>({key: 'net', asc: false})
  const [expandedKey, setExpandedKey] = useState<string | null>(null)
  const rows = useMemo(() => sortRows(ROWS, sort.key, sort.asc), [sort])
  return (
    <LhbRankTable
      rows={rows}
      order={{
        key: sort.key,
        ascending: sort.asc,
        onChange: key => setSort(prev => ({key, asc: key === prev.key && !prev.asc})),
      }}
      seats={{
        expandedKey,
        entry: row => SEATS[row.code6],
        onToggle: row => setExpandedKey(prev => prev === row.key ? null : row.key),
        onClose: () => setExpandedKey(null),
      }}
    />
  )
}
