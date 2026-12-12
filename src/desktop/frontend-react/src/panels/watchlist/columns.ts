// 自选字段库与列运算（复盘版 `watchlist/columns.js` 的现行版）：
// 默认表头仍是 P0_DEFAULT 的 10 列/列序/格式；可选字段只列 `WatchRow` 真有的 23 项，
// 不搬复盘版里新版没有数据的 P1/P2 列。表头浮层只做选择、排序与预设，格式仍由这里统一。
// 值取不到一律 '—'，绝不写 0（v2.1 §8）。
import {dirClass, fmtHandsShort, fmtMoneySummary, num} from '../../lib/format.ts'
import type {WatchRow} from './projection'

export const DASH = '—'

export type ColKind = 'text' | 'price' | 'pct' | 'num' | 'amount' | 'vol'
export type ColCat = 'base' | 'quote' | 'self' | 'meta'

export interface WatchColumn {
  key: string
  title: string
  /** 默认宽度（复盘版同值） */
  w: number
  align: 'left' | 'right'
  kind: ColKind
  /** 涨跌走色（正红负绿，跟随设置里的涨跌色映射） */
  tone?: boolean
  /** 表头浮层的归类；只用于分组显示 */
  cat: ColCat
  /** 字段来源名（浮层里的灰字）；不是行情源，行情的具体来源由 provider 列给出 */
  src: string
  value(r: WatchRow): unknown
}

export interface ColumnCategory {
  key: ColCat | 'all'
  title: string
}

export const CATEGORIES: ColumnCategory[] = [
  {key: 'all', title: '全部'},
  {key: 'base', title: '基础'},
  {key: 'quote', title: '行情'},
  {key: 'self', title: '自选'},
  {key: 'meta', title: '元信息'},
]

// 字段库的完整顺序：基础 → 行情 → 自选 → 元信息。默认表头从 DEFAULT_KEYS 取，
// 不用这个顺序，保持复盘版 P0_DEFAULT 的列序。
export const COLUMNS: WatchColumn[] = [
  {key: 'name', title: '名称', w: 96, align: 'left', kind: 'text', cat: 'base', src: '自选', value: r => r.name},
  {key: 'code', title: '代码', w: 74, align: 'left', kind: 'text', cat: 'base', src: '自选', value: r => r.code},

  {key: 'price', title: '现价', w: 62, align: 'right', kind: 'price', cat: 'quote', src: '实时', value: r => r.price},
  {key: 'pct', title: '涨幅', w: 64, align: 'right', kind: 'pct', tone: true, cat: 'quote', src: '实时', value: r => r.pct},
  {key: 'change', title: '涨跌额', w: 58, align: 'right', kind: 'price', tone: true, cat: 'quote', src: '实时', value: r => r.change},
  {key: 'open', title: '今开', w: 56, align: 'right', kind: 'price', cat: 'quote', src: '实时', value: r => r.open},
  {key: 'high', title: '最高', w: 56, align: 'right', kind: 'price', cat: 'quote', src: '实时', value: r => r.high},
  {key: 'low', title: '最低', w: 56, align: 'right', kind: 'price', cat: 'quote', src: '实时', value: r => r.low},
  {key: 'preClose', title: '昨收', w: 56, align: 'right', kind: 'price', cat: 'quote', src: '实时', value: r => r.preClose},
  {key: 'openPct', title: '开盘涨幅', w: 70, align: 'right', kind: 'pct', tone: true, cat: 'quote', src: '实时', value: r => r.openPct},
  {key: 'amplitude', title: '振幅', w: 58, align: 'right', kind: 'pct', cat: 'quote', src: '实时', value: r => r.amplitude},
  {key: 'bidRate', title: '委比', w: 56, align: 'right', kind: 'pct', tone: true, cat: 'quote', src: '实时', value: r => r.bidRate},
  {key: 'bidVolume', title: '委买量', w: 72, align: 'right', kind: 'vol', cat: 'quote', src: '实时', value: r => r.bidVolume},
  {key: 'askVolume', title: '委卖量', w: 72, align: 'right', kind: 'vol', cat: 'quote', src: '实时', value: r => r.askVolume},
  {key: 'amount', title: '成交额', w: 70, align: 'right', kind: 'amount', cat: 'quote', src: '实时', value: r => r.amount},
  {key: 'volume', title: '成交量', w: 70, align: 'right', kind: 'vol', cat: 'quote', src: '实时', value: r => r.volume},
  {key: 'volumeRatio', title: '量比', w: 52, align: 'right', kind: 'num', cat: 'quote', src: '实时', value: r => r.volumeRatio},

  {key: 'addPrice', title: '自选价格', w: 70, align: 'right', kind: 'price', cat: 'self', src: '自选', value: r => r.addPrice},
  {key: 'addTime', title: '自选时间', w: 118, align: 'left', kind: 'text', cat: 'self', src: '自选', value: r => r.addTime},
  {key: 'addReturn', title: '自选收益', w: 70, align: 'right', kind: 'pct', tone: true, cat: 'self', src: '自选', value: r => r.addReturn},

  {key: 'date', title: '日期', w: 86, align: 'left', kind: 'text', cat: 'meta', src: '实时', value: r => r.date},
  {key: 'time', title: '时间', w: 80, align: 'left', kind: 'text', cat: 'meta', src: '实时', value: r => r.time},
  {key: 'provider', title: '来源', w: 58, align: 'left', kind: 'text', cat: 'meta', src: '实时', value: r => r.provider},
]

export const COL_MAP: Record<string, WatchColumn> = Object.fromEntries(COLUMNS.map(c => [c.key, c]))

/** 默认表头：与复盘版 P0_DEFAULT 同一组列、同一列序、同一格式。 */
export const DEFAULT_KEYS = [
  'name', 'price', 'pct', 'openPct', 'amount', 'volume', 'volumeRatio', 'amplitude', 'bidRate', 'addReturn',
]

export const DEFAULT_COLUMNS: WatchColumn[] = DEFAULT_KEYS.map(k => COL_MAP[k])

export interface ColsResult {
  cols: string[]
  /** true＝动作被「至少保留一列」挡住，cols 原样返回 */
  blocked: boolean
}

/** 按 key 取列：未知 key 丢弃，重复 key 只留第一次。表头渲染与 prefs 归一都用它。 */
export function colsFromKeys(keys: string[]): WatchColumn[] {
  const seen = new Set<string>()
  const out: WatchColumn[] = []
  for (const k of keys) {
    const c = COL_MAP[k]
    if (!c || seen.has(k)) continue
    seen.add(k)
    out.push(c)
  }
  return out
}

/** 勾选/取消一列；取消最后一列会被挡住。 */
export function toggleColumn(cols: string[], key: string): ColsResult {
  if (!COL_MAP[key]) return {cols, blocked: false}
  const at = cols.indexOf(key)
  if (at < 0) return {cols: [...cols, key], blocked: false}
  if (cols.length <= 1) return {cols, blocked: true}
  return {cols: cols.filter(k => k !== key), blocked: false}
}

/** 移除一列；取消最后一列会被挡住。 */
export function removeColumn(cols: string[], key: string): ColsResult {
  if (!cols.includes(key)) return {cols, blocked: false}
  if (cols.length <= 1) return {cols, blocked: true}
  return {cols: cols.filter(k => k !== key), blocked: false}
}

function catKeys(cat: ColCat | 'all'): string[] {
  return COLUMNS.filter(c => cat === 'all' || c.cat === cat).map(c => c.key)
}

/** 整类加入：按字段库顺序补到末尾，已有的不重复。 */
export function addCategory(cols: string[], cat: ColCat | 'all'): ColsResult {
  const missing = catKeys(cat).filter(k => !cols.includes(k))
  if (missing.length === 0) return {cols, blocked: false}
  return {cols: [...cols, ...missing], blocked: false}
}

/** 整类移除：移除后为空则挡住（至少保留一列）。 */
export function removeCategory(cols: string[], cat: ColCat | 'all'): ColsResult {
  const drop = new Set(catKeys(cat))
  const next = cols.filter(k => !drop.has(k))
  if (next.length === cols.length) return {cols, blocked: false}
  if (next.length === 0) return {cols, blocked: true}
  return {cols: next, blocked: false}
}

/**
 * 拖动重排：把 from 插到 to 前面；to='__end__' 放到末尾。
 * 找不到 from/to 或原地不动时原样返回。
 */
export function moveColumn(cols: string[], from: string, to: string): string[] {
  const i = cols.indexOf(from)
  if (i < 0) return cols
  if (to === '__end__') {
    if (i === cols.length - 1) return cols
    return [...cols.filter(k => k !== from), from]
  }
  const j = cols.indexOf(to)
  if (j < 0 || i === j) return cols
  const next = cols.filter(k => k !== from)
  next.splice(next.indexOf(to), 0, from)
  return next
}

/** 预设里的 key 按「当前实际可用」过滤：未知列计入 skipped，重复列静默忽略。 */
export function applyPresetCols(presetKeys: string[], knownKeys: string[] = COLUMNS.map(c => c.key)): {
  cols: string[]
  skipped: number
} {
  const known = new Set(knownKeys)
  const seen = new Set<string>()
  const cols: string[] = []
  let skipped = 0
  for (const k of Array.isArray(presetKeys) ? presetKeys : []) {
    if (typeof k !== 'string' || !known.has(k)) {
      skipped++
      continue
    }
    if (seen.has(k)) continue
    seen.add(k)
    cols.push(k)
  }
  return {cols, skipped}
}

/** 列被移除后，排序键失效回落「原始顺序」，不留一个不存在的排序键。 */
export function sortKeyAfterCols(cols: string[], sortKey: string): string {
  if (!sortKey) return ''
  return cols.includes(sortKey) ? sortKey : ''
}

/** 表头浮层预设提示：0 列可用时不报「已应用」，也不清空表头。 */
export function presetToast(kept: number, skipped: number): string {
  if (kept <= 0) return '这个预设的列都还没接上数据'
  return skipped > 0 ? `已应用 ${kept} 列，另 ${skipped} 列待接入` : `已应用 ${kept} 列`
}

/** 表体最小宽度：当前列的列宽合计 + 26px（保留复盘版的横向滚动线，列少了就相应变窄）。 */
export function tableMinWidth(widths: Record<string, number>, cols: WatchColumn[] = DEFAULT_COLUMNS): number {
  return cols.reduce((s, c) => s + Math.max(minColumnWidth(c), widths[c.key] || c.w), 0) + 26
}

/** 列的最小可读宽度（前端视图层规范 §4.1 第 5 条）：数字列永不省略，下限就是它的声明宽度；
 *  名称列守 64px；其余文本列可拖到 40px（截断有 title 兜底）。 */
export function minColumnWidth(col: WatchColumn): number {
  if (col.kind !== 'text') return col.w
  return col.key === 'name' ? 64 : 40
}


/** 单元格文本：未知一律 '—'。格式与复盘版 formatCell 逐条一致（价格≥1000 只留 1 位）。 */
export function formatCell(col: WatchColumn, value: unknown): string {
  if (value === undefined || value === null || value === '') return DASH
  const n = Number(value)
  switch (col.kind) {
    case 'price':
      return Number.isFinite(n) ? n.toFixed(n >= 1000 ? 1 : 2) : DASH
    case 'num':
      return Number.isFinite(n) ? (Math.abs(n) >= 1000 ? n.toFixed(0) : n.toFixed(2)) : DASH
    case 'pct':
      return Number.isFinite(n) ? (n > 0 ? '+' : '') + n.toFixed(2) + '%' : DASH
    case 'amount':
      return Number.isFinite(n) ? fmtMoneySummary(n) : DASH
    case 'vol':
      return Number.isFinite(n) ? fmtHandsShort(n, true) + '手' : DASH
    default:
      return String(value)
  }
}

/** 排序取值：数按数比，文本按中文拼音序；未知返回 null（排序时未知永远排最后）。 */
export function sortValue(col: WatchColumn, r: WatchRow): number | string | null {
  const v = col.value(r)
  if (v === undefined || v === null || v === '') return null
  if (col.kind === 'text') return String(v)
  const n = Number(v)
  return Number.isFinite(n) ? n : null
}

/** 表头排序：同一列点一次升序、再点降序（复盘版 sortBy）；未知值不分升降都排最后。 */
export function sortRows(rows: WatchRow[], sortKey: string, sortDir: 1 | -1): WatchRow[] {
  const col = COL_MAP[sortKey]
  if (!col) return rows
  return [...rows].sort((a, b) => {
    const av = sortValue(col, a)
    const bv = sortValue(col, b)
    if (av === null && bv === null) return 0
    if (av === null) return 1
    if (bv === null) return -1
    const c = typeof av === 'string' ? av.localeCompare(String(bv), 'zh-CN') : av - (bv as number)
    return c * (sortDir || 1)
  })
}

/** 涨跌色类：走 lib 的 dirClass，未知 faint、真实 0 平色，两者不合并。 */
export function cellTone(col: WatchColumn, value: unknown): string {
  if (!col.tone) return ''
  return dirClass(num(value))
}

/** 复制/导出文本：表头 + 每行按当前列序的单元格文本（制表符分隔，不带 BOM）。 */
export function tableText(rows: WatchRow[], cols: WatchColumn[]): string {
  if (cols.length === 0) return ''
  const head = cols.map(c => c.title).join('\t')
  const lines = rows.map(r => cols.map(c => {
    if (c.key === 'name') return r.name || r.code || DASH
    return formatCell(c, c.value(r))
  }).join('\t'))
  return [head, ...lines].join('\n')
}
