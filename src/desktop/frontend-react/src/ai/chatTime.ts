import {TRADING_TIME_ZONE} from '../lib/tradingWindow.ts'

function rfc3339InZone(at: Date, timeZone: string): string {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', second: '2-digit',
    hourCycle: 'h23', timeZoneName: 'longOffset',
  }).formatToParts(at)
  const part = (type: Intl.DateTimeFormatPartTypes) => parts.find(entry => entry.type === type)?.value ?? ''
  const date = [part('year'), part('month'), part('day')].join('-')
  const time = [part('hour'), part('minute'), part('second')].join(':')
  const offset = part('timeZoneName').slice(3) || '+00:00'
  return date + 'T' + time + offset
}

export function chatTimeContext(at = new Date()): string {
  return [
    '【当前时间】北京时间（' + TRADING_TIME_ZONE + '）：' + rfc3339InZone(at, TRADING_TIME_ZONE),
    '今天、昨天等相对日期默认以此为准；需要刷新时间时再调用 get_current_time。',
  ].join('\n')
}
