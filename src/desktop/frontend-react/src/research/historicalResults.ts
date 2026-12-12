import {z} from 'zod'
import type {ComparisonRow, Evidence, ResultDocument, Unit} from './resultModel.ts'

const numeric = z.number().finite().nullable()
const envelope = z.object({
  projection: z.string(), provider: z.string().nullable(), as_of: z.string().nullable(),
  status: z.enum(['ok', 'empty', 'partial', 'stale', 'unavailable']),
  note: z.string().nullable(), errors: z.record(z.string(), z.string()), data: z.unknown(),
})
const snapshot = z.object({
  as_of: z.string(), source_file: z.string(), source_sha256: z.string(),
  timezone: z.string(), mode: z.string(),
  full_market: z.object({value: z.unknown(), reason: z.string().nullable()}),
})
const coverage = z.object({requested_symbols: numeric, covered_symbols: numeric, missing_symbols: numeric})
const side = z.object({
  up_pct_including_flat: numeric, median_return_pct: numeric, covered_amount_yuan: numeric,
  return_bin_counts: z.record(z.string(), numeric).nullable(),
})
const comparison = z.object({
  earlier_snapshot: snapshot, later_snapshot: snapshot,
  common_sample: z.object({
    return_coverage: coverage, amount_coverage: coverage, earlier: side, later: side,
    deltas: z.object({
      up_pct_including_flat_delta: numeric, median_return_pct_delta: numeric,
      covered_amount_yuan_delta: numeric, return_bin_counts_delta: z.record(z.string(), numeric).nullable(),
    }),
  }),
})
type Snapshot = z.infer<typeof snapshot>
function evidence(s: Snapshot, pointer: string, label: string): Evidence {
  return {label, source: s.source_file, revision: s.source_sha256, pointer}
}
function readableError(message: string): string {
  const messages: Record<string, string> = {
    'Dates must be adjacent in both frozen source observation calendars.': '当前查询仅支持相邻快照，请使用两份快照对比模式。',
    'Comparison requires strictly increasing dates.': '对比日期必须晚于起始日期。',
  }
  return messages[message] ?? message
}
function base(raw: unknown, projection: string): ResultDocument {
  const p = envelope.parse(raw)
  if (p.projection !== projection && p.status !== 'unavailable') throw new Error('结果类型不匹配：' + p.projection)
  return {
    title: '历史样本比较', beforeLabel: '', afterLabel: '',
    provider: p.provider, asOf: p.as_of, status: p.status,
    notes: [...new Set([p.note, ...Object.values(p.errors)].filter((x): x is string => !!x).map(readableError))], blocks: [],
  }
}
function context(doc: ResultDocument, before: Snapshot, after: Snapshot): void {
  doc.beforeLabel = before.as_of + ' · ' + before.timezone
  doc.afterLabel = after.as_of + ' · ' + after.timezone
  doc.notes.push(
    before.mode === 'retrospective' || after.mode === 'retrospective'
      ? '事后还原的固定样本，不代表完整历史全市场，也不代表当时已知信息。'
      : '仅覆盖登记样本，信息可知边界以来源记录为准。',
    ...[before.full_market.reason, after.full_market.reason].filter((x): x is string => !!x),
  )
  doc.notes = [...new Set(doc.notes)]
}
function scope(c: z.infer<typeof coverage>): string {
  const show = (v: number | null) => v === null ? '未知' : String(v)
  return '两日共同有效 ' + show(c.covered_symbols) + ' / 请求 ' + show(c.requested_symbols) + ' 只；缺口 ' + show(c.missing_symbols) + ' 只'
}

export function historicalComparison(raw: unknown): ResultDocument {
  const doc = base(raw, 'market_snapshot.compare')
  if (doc.status === 'unavailable') return doc
  const {data} = envelope.parse(raw)
  const d = comparison.parse(data), c = d.common_sample
  context(doc, d.earlier_snapshot, d.later_snapshot)
  const metric = (key: 'up_pct_including_flat' | 'median_return_pct' | 'covered_amount_yuan',
                  label: string, unit: Unit, changeUnit: Unit): ComparisonRow => ({
    label, before: c.earlier[key], after: c.later[key], change: c.deltas[(key + '_delta') as keyof typeof c.deltas] as number | null,
    unit, changeUnit, scope: scope(key === 'covered_amount_yuan' ? c.amount_coverage : c.return_coverage),
    evidence: [evidence(d.earlier_snapshot, '/data/common_sample/earlier/' + key, doc.beforeLabel),
               evidence(d.later_snapshot, '/data/common_sample/later/' + key, doc.afterLabel)],
  })
  const bins = [
    ['le_neg7', '≤ -7%'], ['neg7_neg5', '(-7%, -5%]'], ['neg5_neg3', '(-5%, -3%]'],
    ['neg3_0', '(-3%, 0)'], ['flat', '= 0'], ['0_3', '(0, 3%)'], ['3_5', '[3%, 5%)'],
    ['5_7', '[5%, 7%)'], ['ge7', '≥ 7%'],
  ]
  const rows: ComparisonRow[] = bins.map(([key, label]) => ({
    label, before: c.earlier.return_bin_counts?.[key] ?? null, after: c.later.return_bin_counts?.[key] ?? null,
    change: c.deltas.return_bin_counts_delta?.[key] ?? null, unit: '只', changeUnit: '只',
    scope: scope(c.return_coverage),
    evidence: [evidence(d.earlier_snapshot, '/data/common_sample/earlier/return_bin_counts/' + key, doc.beforeLabel),
               evidence(d.later_snapshot, '/data/common_sample/later/return_bin_counts/' + key, doc.afterLabel)],
  }))
  doc.blocks = [
    {kind: 'metrics', title: '同一批样本，前后怎样变化', rows: [
      {...metric('up_pct_including_flat', '上涨占比（含平盘）', '%', '百分点'), domain: [0, 100]},
      {...rows[8], label: '日涨幅 ≥ 7%'},
      metric('median_return_pct', '日涨幅中位数', '%', '百分点'),
      metric('covered_amount_yuan', '样本成交额', '元', '元'),
    ]},
    {kind: 'distribution', title: '涨跌幅分布 · 两日共同有效样本', rows},
  ]
  return doc
}
const value = z.object({value: numeric, reason: z.string().nullable().optional()})
const memberSide = z.object({
  return_pct: value, amount_yuan: value,
  evidence: z.object({item_pointer: z.string()}),
}).nullable()
const members = z.object({
  earlier_snapshot: snapshot, later_snapshot: snapshot,
  rows: z.array(z.object({code: z.string(), earlier: memberSide, later: memberSide, return_pct_delta: numeric})),
})
export function historicalMembers(raw: unknown): ResultDocument {
  const doc = base(raw, 'market_snapshot.compare_members')
  doc.title = '样本成员'
  if (doc.status === 'unavailable') return doc
  const p = envelope.parse(raw), d = members.parse(p.data)
  context(doc, d.earlier_snapshot, d.later_snapshot)
  doc.blocks = [{
    kind: 'table', title: '成员明细 · 日涨幅变化不等于持有期收益',
    columns: [{key: 'code', label: '证券代码', unit: ''}, {key: 'before', label: '起始日日涨幅', unit: '%'},
      {key: 'after', label: '对比日日涨幅', unit: '%'}, {key: 'delta', label: '变化', unit: '百分点'},
      {key: 'reason', label: '缺口', unit: ''}],
    rows: d.rows.map(row => ({
      id: row.code, cells: {code: row.code, before: row.earlier?.return_pct.value ?? null,
        after: row.later?.return_pct.value ?? null, delta: row.return_pct_delta,
        reason: [row.earlier?.return_pct.reason, row.later?.return_pct.reason].filter(Boolean).join('；') || null},
      evidence: [
        ...(row.earlier ? [evidence(d.earlier_snapshot, row.earlier.evidence.item_pointer, doc.beforeLabel)] : []),
        ...(row.later ? [evidence(d.later_snapshot, row.later.evidence.item_pointer, doc.afterLabel)] : []),
      ],
    })),
  }]
  return doc
}
export const memberPage = z.object({
  total_rows: z.number().int().nonnegative(), returned_rows: z.number().int().nonnegative(),
  has_more: z.boolean(), next_cursor: z.string().nullable(),
})
export const snapshotCoverage = z.object({
  data: z.object({current_state: z.object({snapshots: z.array(z.object({
    date: z.string(), time: z.string(), status: z.string(),
  }))})}),
})
