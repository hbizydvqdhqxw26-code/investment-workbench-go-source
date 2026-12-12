import type {StockInfo} from './backend'
import {num, price, priceDigits} from '../lib/format'

// 从 go-stock StockInfo 派生涨跌：只在这里算一次，盘口、自选与模型快照共用。
// 昨收缺失时涨幅与涨跌额都是未知（null），不能拿 0 当昨收算出「涨了整整一个价格」。

export interface DerivedQuote {
  code: string
  name: string
  digits: number
  price: number | null
  preClose: number | null
  change: number | null
  pct: number | null
  open: number | null
  high: number | null
  low: number | null
  /** 股数；0 是真实的「无成交」，null 是未知 */
  volume: number | null
  /** 元 */
  amount: number | null
  /** 行情日期（源给的 YYYY-MM-DD）；源没给就是 null */
  date: string | null
  time: string | null
}

export function deriveQuote(code: string, q: StockInfo): DerivedQuote {
  const p = price(q['当前价格'])
  const pre = price(q['昨日收盘价'])
  return {
    code,
    name: String(q['股票名称'] || ''),
    digits: priceDigits(code),
    price: p,
    preClose: pre,
    change: p != null && pre != null ? p - pre : null,
    pct: p != null && pre != null ? (p / pre - 1) * 100 : null,
    open: price(q['今日开盘价']),
    high: price(q['今日最高价']),
    low: price(q['今日最低价']),
    volume: num(q['成交的股票数']),
    amount: num(q['成交金额']),
    date: q['日期'] ? String(q['日期']) : null,
    time: q['时间'] ? String(q['时间']) : null,
  }
}
