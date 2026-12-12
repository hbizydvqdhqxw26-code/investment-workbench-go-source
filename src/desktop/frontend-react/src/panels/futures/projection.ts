import {backend} from '../../core/backend'
import {peekFeed, useFeed} from '../../core/feed'
import {pollMs} from '../../core/trading'
import type {Snapshot} from '../../core/panels'

export const FUTURES_DAILY = 'futures_daily'

export const FUTURES_PRODUCTS = [
  {code: 'IF0', name: '沪深300', group: '股指'},
  {code: 'IH0', name: '上证50', group: '股指'},
  {code: 'IC0', name: '中证500', group: '股指'},
  {code: 'IM0', name: '中证1000', group: '股指'},
  {code: 'AU0', name: '黄金', group: '商品'},
  {code: 'CU0', name: '沪铜', group: '商品'},
  {code: 'RB0', name: '螺纹钢', group: '商品'},
  {code: 'M0', name: '豆粕', group: '商品'},
  {code: 'SC0', name: '原油', group: '商品'},
  {code: 'TA0', name: 'PTA', group: '商品'},
  {code: 'LC0', name: '碳酸锂', group: '商品'},
]

export interface DailyBar {
  date: string
  open: number
  high: number
  low: number
  close: number
}

interface DailySeries {
  code: string
  provider: string
  bars: DailyBar[]
}

const keyFor = (code: string) => FUTURES_DAILY + ':' + code

export function selectedFuturesCode(params?: Record<string, unknown>) {
  const raw = params?.symbol ?? params?.contract
  const code = typeof raw === 'string' ? raw.trim().toUpperCase() : ''
  return /^[A-Z]{1,2}(0|\d{2}(0[1-9]|1[0-2]))$/.test(code) ? code : 'IF0'
}

export function useFuturesDaily(code: string) {
  return useFeed(keyFor(code), async () => {
    const read = backend().ReadFuturesDaily
    if (!read) throw new Error('当前桌面版本未接入期货日 K')
    const packet: DailySeries = JSON.parse(await read(code))
    if (packet.code !== code || !Array.isArray(packet.bars)) throw new Error('期货日 K 与所选合约不符')
    return {data: packet, asOf: packet.bars.at(-1)?.date ?? null}
  }, () => pollMs(300_000, 1_800_000))
}

export function futuresSnapshot(code: string): Snapshot {
  const feed = peekFeed<DailySeries>(keyFor(code))
  const series = feed?.data
  return {
    type: 'futures',
    source: 'live',
    projection: FUTURES_DAILY,
    params: {code, series: code.endsWith('0') ? 'continuous' : 'contract'},
    asOf: feed?.asOf ?? null,
    fetchedAt: feed?.fetchedAt ?? null,
    provider: series?.provider ?? null,
    status: feed?.error ? (series ? 'stale' : 'unavailable') : series ? (series.bars.length ? 'ok' : 'empty') : 'unavailable',
    errors: feed?.error ? {daily: feed.error} : {},
    note: code.endsWith('0') ? '新浪主力连续未复权，换月可能跳空。' : '按确切合约读取新浪日 K。',
    units: {},
    data: series ?? null,
  }
}
