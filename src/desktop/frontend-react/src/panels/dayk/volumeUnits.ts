// 日K 成交量的单位换算（WB-049）：照抄 Go `wbKLineVolumeDiv` 的「市场 + 源」表。
//
// 口径不是文档抄来的，是 2026-11-08 拿同一根 2026-11-06 的日K 逐源实测的
// （判据：amount/close/volume ≈ 1 说明量是股，≈ 100 说明量是手）：
//
//   A股 sz300750  tdx-mac  57164792 → 股
//   A股 sz300750  tdx      57164792 → 股
//   A股 sz300750  sina     57164793 → 股（不给成交额，按量交叉比对）
//   A股 sz300750  eastmoney 571648  → 手
//   A股 sz300750  tencent   571648  → 手
//   港股 hk00700  MAC       296055  → 手
//
// 坑：港股走 MAC 时包层 source 仍是 tdx-mac，必须按「市场 + 源」判；
// 指数使用逐根回包提供的单位；旧回包缺单位时保留空值。
import {normalizeCode} from '../../lib/contract.ts'
import {isDomesticIndex} from './period.ts'

export interface VolumeUnit {
  /** 源单位 → 手的除数：100 = 源给股，1 = 源即手 */
  div: number
  /** 源原始单位，写进 note */
  from: '股' | '手'
}

/** A 股交易代码（含基金、可转债和 B 股）：只接受已带市场前缀的 C02 代码，排除指数。 */
export function isAShareStock(code: string): boolean {
  const c = String(code ?? '').trim().toLowerCase()
  return normalizeCode(c) === c && !isDomesticIndex(c)
}

/** (市场, 源) → 换算单位；null = 没核实过，出包时 volume 写 null。 */
export function daykVolumeUnit(source: string, code: string): VolumeUnit | null {
  const src = String(source ?? '').trim().toLowerCase()
  const c = String(code ?? '').trim().toLowerCase()
  if (isDomesticIndex(c)) return null
  if (isAShareStock(c)) {
    if (src === 'tdx-mac' || src === 'tdx' || src === 'tdx-cache' || src === 'tdx-online' || src === 'sina') return {div: 100, from: '股'}
    // 腾讯日K 科创板（sh688/sh689）返回股，其余 A 股返回手（与后端 tencent_daily.go 对齐）。
    if (src === 'tencent' && (c.startsWith('sh688') || c.startsWith('sh689'))) return {div: 100, from: '股'}
    if (src === 'eastmoney' || src === 'tencent' || src === 'tickflow' || src === 'sample-aligned'
      || src === 'sample-adjust-simulated' || src === 'sample-minute-simulated') return {div: 1, from: '手'}
    // 浏览器测试实例的合成源：mock 的量按股生成（amount≈volume×close），可核对。
    // 真机上不会出现；除它之外，未列出的源都按「没核实过」处理。
    if (src === 'mock') return {div: 100, from: '股'}
    return null
  }
  // 港股：只有 MAC 两档核实过是手，其它源不猜
  if (c.startsWith('hk') && (src === 'tdx-mac' || src === 'tdx-mac-ex')) return {div: 1, from: '手'}
  return null
}

/** 源原始量 → 手：两位小数，1,000 股以下不抹成 0；单位未知或量缺失/为负一律 null。 */
export function volumeToHands(raw: number | null, unit: VolumeUnit | null): number | null {
  if (unit == null || raw == null || !(raw >= 0)) return null
  return Math.round((raw / unit.div) * 100) / 100
}

/** 包 note 里的成交量口径说明；与 Go `wbKline` 的三句同一含义。 */
export function volumeNote(source: string, unit: VolumeUnit | null): string {
  if (unit == null) return `源=${source} 的日K 成交量单位没核实过，volume 一律留 null（不猜）`
  if (unit.div === 1) return '日K 成交量源即手，未换算'
  return `日K 成交量已由源换算为手（源=${source}，原始单位=${unit.from}，÷${unit.div}）`
}
