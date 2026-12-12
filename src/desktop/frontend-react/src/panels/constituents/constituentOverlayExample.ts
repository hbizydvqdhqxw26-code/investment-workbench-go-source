import {SESSION_MINUTES, type SeriesPoint} from '../../views/series'

const rows = [
  {code: 'sample-a', name: '示例甲'},
  {code: 'sample-b', name: '示例乙'},
  {code: 'sample-c', name: '示例丙'},
  {code: 'sample-d', name: '示例丁'},
  {code: 'sample-e', name: '示例戊'},
] as const

// 合成涨幅，仅供独立示例使用。第三条线在午间缺一段，校验游标读数和折线的断点。
const series = new Map<string, SeriesPoint[]>(rows.map(({code}, i) => {
  const points = Array.from({length: SESSION_MINUTES + 1}, (_, x): SeriesPoint => ({
    x,
    y: i === 2 && x >= 112 && x < 128
      ? null
      : Number((x / SESSION_MINUTES * (2 - i) + Math.sin(x / 20 + i) * Math.min(x / 20, 1) * 0.3).toFixed(2)),
  }))
  return [code, points]
}))

export const CONSTITUENT_OVERLAY_EXAMPLE = {rows, day: '2026-11-06', series}
