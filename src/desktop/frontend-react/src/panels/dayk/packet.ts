// 交给模型的日K包（R-WB-066）：与 Go `wb_kline` 的 data 同一套键。
// 单独成模块是为了能单测；只做纯映射，不取数、不碰 DOM。
import type {DayK} from './projection'

/** 复权口径中文标签：与 Go `adjustLabel` 同一套（wb_kline 顶层 source 的括号里就用它）；
 *  前端多一档 unknown——命中源没核实过就写「口径未知」，不默认标前复权（WB-PORT-12）。 */
export function adjustLabel(a: string): string {
  return a === 'qfq' ? '前复权' : a === 'hfq' ? '后复权' : a === 'none' ? '不复权' : '口径未知'
}

/** source 与 Go wb_kline 顶层 source **逐字同格式**（WB-AI-CTX-PROVIDER-FE）：
 *  模型拿它和重取回包比对，才判断得出是不是同一份数据、同一个数据商。
 *  title 按当前周期给（日K/周K/月K，WB-PORT-12）；Go wb_kline 目前只有日K，格式不变。 */
export function daykPacketData(code: string, d: DayK | null, title = '日K') {
  if (!d) return null
  return {
    code,
    adjust: d.adjust,
    source: title + '（' + adjustLabel(d.adjust) + '）·' + d.source,
    rows: d.bars.map(b => ({
      day: b.day,
      ...(b.time ? {time: b.time} : {}),
      open: b.open,
      close: b.close,
      high: b.high,
      low: b.low,
      volume: b.volume,
      amount: b.amount,
      change_pct: b.pct,
      turnover: b.turnover,
      open_pct: b.openPct,
      amp: b.amp,
      ma5: b.ma5,
      ma10: b.ma10,
      ma20: b.ma20,
      ma30: b.ma30,
      ma60: b.ma60,
    })),
  }
}
