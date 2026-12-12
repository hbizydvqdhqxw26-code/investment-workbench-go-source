import {fmtMoney, fmtNum} from '../lib/format.ts'
import type {PacketStatus} from '../core/panels'

export type Unit = '%' | '百分点' | '只' | '元' | ''
export interface Column {key: string; label: string; unit: Unit}
export type Cell = number | string | null
export interface Evidence {label: string; source: string; revision: string; pointer: string}
export interface ComparisonRow {
  label: string; before: number | null; after: number | null; change: number | null
  unit: Unit; changeUnit: Unit; scope: string; evidence: Evidence[]
  domain?: [number, number]
}
export type ResultBlock =
  | {kind: 'metrics'; title: string; rows: ComparisonRow[]}
  | {kind: 'distribution'; title: string; rows: ComparisonRow[]}
  | {kind: 'table'; title: string; columns: Column[]; rows: {id: string; cells: Record<string, Cell>; evidence: Evidence[]}[]}
export interface ResultDocument {
  title: string; beforeLabel: string; afterLabel: string
  provider: string | null; asOf: string | null; status: PacketStatus
  notes: string[]; blocks: ResultBlock[]
}

export function formatCell(value: Cell, unit: Unit = ''): string {
  if (value === null) return '—'
  if (typeof value === 'string') return value
  if (!Number.isFinite(value)) return '—'
  if (unit === '元') return fmtMoney(value)
  return fmtNum(value, unit === '只' ? 0 : 2) + unit
}

// 图与表共用这些行。这里只映射显示，不重算分档、分母或业务差值。
export function distributionDataset(rows: ComparisonRow[]) {
  return rows.map(row => [row.label, row.before, row.after])
}

// 仅决定图形刻度；不改变取数、分母或后端计算的差值。
export function metricScale(row: Pick<ComparisonRow, 'before' | 'after' | 'domain'>) {
  const values = [row.before, row.after].filter((v): v is number => v !== null && Number.isFinite(v))
  const nice = (value: number) => {
    if (!value) return 0
    const power = 10 ** Math.floor(Math.log10(value)), scaled = value / power
    return (scaled <= 1 ? 1 : scaled <= 2 ? 2 : scaled <= 5 ? 5 : 10) * power
  }
  const min = Math.min(row.domain?.[0] ?? 0, -nice(Math.max(0, ...values.map(v => -v)))) || 0
  const max = Math.max(row.domain?.[1] ?? 0, nice(Math.max(0, ...values)))
  const end = max === min ? min + 1 : max
  return {min, max: end, position: (value: number) => (value - min) / (end - min)}
}
