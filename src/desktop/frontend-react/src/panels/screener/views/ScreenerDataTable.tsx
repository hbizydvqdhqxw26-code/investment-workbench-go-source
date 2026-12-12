import {useMemo, useRef} from 'react'
import {
  columnVisibilityFeature,
  tableFeatures,
  useTable,
  type ColumnDef,
  type ColumnVisibilityState,
} from '@tanstack/react-table'
import {useVirtualizer} from '@tanstack/react-virtual'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Star,
} from 'lucide-react'
import {usePanelContainerSize} from '../../../core/panelBox'
import type {
  DynamicBoardMemberWire,
  KeyBarRefWire,
  ScreenSpecWire,
  ScreenerRowWire,
} from '../../../core/screenerWire'
import {ROW_MARK_CLASS} from '../../../core/uiState'
import {cn} from '../../../lib/cn'
import {dirClass, fmtPct, normalizeCode} from '../../../lib/format'
import {screenerEmptyMessage} from '../emptyState'
import {
  SCREENER_TABLE_COLUMNS,
  budgetTableColumns,
  extractActiveRuleColumnIds,
  formatEnteredClock,
  formatYi,
  hasPatternOrSourceRule,
  type TableColumnOption,
} from '../model'

const TABLE_FEATURES = tableFeatures({
  columnVisibilityFeature,
})

const VIRTUAL_THRESHOLD = 80

export interface BottleneckRecoveryAction {
  label: string
  relaxLabel?: string
  onDisable: () => void
  onRelax?: () => void
}

export interface ScreenerDataTableProps {
  rows: ScreenerRowWire[]
  loading?: boolean
  spec: ScreenSpecWire
  availableWidth?: number
  columnVisibility: ColumnVisibilityState
  selectedCodes: Set<string>
  markedCodes: Set<string>
  followedSet: Set<string>
  activeCode: string
  boardMembers?: Record<string, DynamicBoardMemberWire>
  targetDate?: string
  bottleneckRecovery?: BottleneckRecoveryAction | null
  onSort: (colKey: string) => void
  onToggleSelect: (code: string) => void
  onToggleSelectAll: () => void
  onPickRow: (row: ScreenerRowWire, focusDay?: string | null) => void
  onContextMenuRow: (e: React.MouseEvent, row: ScreenerRowWire) => void
}

const SIGNED_PCT_COLS = new Set([
  'change_pct',
  'speed',
  'pct_5d',
  'pct_10d',
  'pct_20d',
  'pct_60d',
  'drawdown_20d',
  'drawdown_60d',
  'bias_20',
])

const SIGNED_YI_COLS = new Set(['main_net', 'sina_net_amount', 'lhb_net_buy', 'margin_net_buy'])

const DIR_PCT_COLS = new Set([
  'roe',
  'revenue_yoy',
  'revenue_qoq',
  'profit_yoy',
  'profit_qoq',
  'forecast_profit_yoy',
  'main_net_pct',
  'sina_net_pct',
])

function renderMetricCell(row: ScreenerRowWire, col: TableColumnOption) {
  const raw = (row as unknown as Record<string, unknown>)[col.id]
  if (raw === null || raw === undefined || raw === '') {
    return <span className="text-faint">—</span>
  }
  if (SIGNED_PCT_COLS.has(col.id)) {
    const n = Number(raw)
    if (!Number.isFinite(n)) return <span className="text-faint">—</span>
    return <span className={cn('num font-medium', dirClass(n))}>{fmtPct(n)}</span>
  }
  if (col.id === 'price') {
    const n = Number(raw)
    return <span className="num text-fg">{Number.isFinite(n) ? n.toFixed(2) : '—'}</span>
  }
  if (typeof raw === 'boolean') {
    return (
      <span className={cn('text-[11px]', raw ? 'font-medium text-fg' : 'text-faint')}>
        {raw ? '是' : '否'}
      </span>
    )
  }
  if (col.scaleHint === 'yi') {
    const n = Number(raw)
    if (!Number.isFinite(n)) return <span className="text-faint">—</span>
    const color = SIGNED_YI_COLS.has(col.id) ? dirClass(n) : 'text-fg'
    return <span className={cn('num', color)}>{formatYi(n)}</span>
  }
  if (col.scaleHint === 'pct') {
    const n = Number(raw)
    if (!Number.isFinite(n)) return <span className="text-faint">—</span>
    const color = DIR_PCT_COLS.has(col.id) ? dirClass(n) : 'text-muted'
    return <span className={cn('num', color)}>{`${n.toFixed(2)}%`}</span>
  }
  if (typeof raw === 'number') {
    if (!Number.isFinite(raw)) return <span className="text-faint">—</span>
    return (
      <span className="num text-muted">
        {Number.isInteger(raw) ? raw : raw.toFixed(2)}
        {col.unit ?? ''}
      </span>
    )
  }
  return <span className="truncate text-muted">{String(raw)}</span>
}

/** 视图 1：基于 @tanstack/react-table v9 + @tanstack/react-virtual v3 的 6 域动态列虚拟大表。 */
export function ScreenerDataTable({
  rows,
  loading = false,
  spec,
  availableWidth,
  columnVisibility,
  selectedCodes,
  markedCodes,
  followedSet,
  activeCode,
  boardMembers,
  targetDate,
  bottleneckRecovery,
  onSort,
  onToggleSelect,
  onToggleSelectAll,
  onPickRow,
  onContextMenuRow,
}: ScreenerDataTableProps) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const {w: panelWidth} = usePanelContainerSize()

  const hasSortExpr = Boolean(spec.sortExpr?.trim())

  // 窄宽列预算：消费共享容器宽度（0 个额外 ResizeObserver），不改写用户配置、不用视口断点
  const tableWidth = availableWidth && availableWidth > 0 ? availableWidth : panelWidth
  const allColIds = useMemo(() => new Set(SCREENER_TABLE_COLUMNS.map(c => c.id)), [])
  const activeRuleColIds = useMemo(() => extractActiveRuleColumnIds(spec, allColIds), [spec, allColIds])
  const activeRuleColSet = useMemo(() => new Set(activeRuleColIds), [activeRuleColIds])
  const forceEvidence = useMemo(() => hasPatternOrSourceRule(spec), [spec])
  const budget = useMemo(() => {
    const userVisible = SCREENER_TABLE_COLUMNS.filter(c => columnVisibility[c.id] !== false).map(c => c.id)
    return budgetTableColumns(userVisible, tableWidth, hasSortExpr ? undefined : spec.sortBy, activeRuleColIds, forceEvidence)
  }, [columnVisibility, tableWidth, hasSortExpr, spec.sortBy, activeRuleColIds, forceEvidence])
  const effectiveVisibility = useMemo(() => {
    const out: ColumnVisibilityState = {}
    for (const c of SCREENER_TABLE_COLUMNS) out[c.id] = budget.visible.has(c.id)
    return out
  }, [budget])

  const orderedCols = useMemo(() => {
    const pinned = ['price', 'change_pct']
    const first: TableColumnOption[] = []
    const auto: TableColumnOption[] = []
    const rest: TableColumnOption[] = []
    for (const col of SCREENER_TABLE_COLUMNS) {
      if (pinned.includes(col.id)) first.push(col)
      else if (activeRuleColSet.has(col.id)) auto.push(col)
      else rest.push(col)
    }
    return [...first, ...auto, ...rest]
  }, [activeRuleColSet])

  const columns = useMemo<ColumnDef<typeof TABLE_FEATURES, ScreenerRowWire, unknown>[]>(() => {
    const base: ColumnDef<typeof TABLE_FEATURES, ScreenerRowWire, unknown>[] = []
    if (hasSortExpr) {
      base.push({
        id: 'sort_score',
        header: '打分',
        accessorFn: r => r.sort_score,
        cell: ctx => {
          const v = ctx.getValue() as number | null | undefined
          return <span className="num font-semibold text-fg">{v != null ? v.toFixed(2) : '—'}</span>
        },
        meta: {align: 'right', sortable: false},
      })
    }
    for (const col of orderedCols) {
      const isAutoRule = activeRuleColSet.has(col.id) && columnVisibility[col.id] === false
      base.push({
        id: col.id,
        header: col.label,
        accessorFn: r => (r as unknown as Record<string, unknown>)[col.id],
        cell: ctx => renderMetricCell(ctx.row.original, col),
        meta: {align: col.align, sortable: true, autoRule: isAutoRule},
      })
    }
    return base
  }, [hasSortExpr, orderedCols, activeRuleColSet, columnVisibility])

  const table = useTable<typeof TABLE_FEATURES, ScreenerRowWire, {columnVisibility: ColumnVisibilityState}>(
    {
      features: TABLE_FEATURES,
      data: rows,
      columns,
      state: {columnVisibility: effectiveVisibility},
      getRowId: r => r.code,
    },
    state => ({columnVisibility: state.columnVisibility}),
  )

  const tableRows = table.getRowModel().rows
  const visibleLeafCols = table.getVisibleLeafColumns()
  const useVirtual = tableRows.length > VIRTUAL_THRESHOLD

  const rowVirtualizer = useVirtualizer({
    count: tableRows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 34,
    overscan: 12,
    useFlushSync: false,
    enabled: useVirtual,
  })

  const virtualItems = useVirtual ? rowVirtualizer.getVirtualItems() : null
  const topPad = virtualItems && virtualItems.length > 0 ? virtualItems[0].start : 0
  const bottomPad = virtualItems && virtualItems.length > 0
    ? rowVirtualizer.getTotalSize() - virtualItems[virtualItems.length - 1].end
    : 0
  const renderedRows = virtualItems
    ? virtualItems.map(vi => tableRows[vi.index])
    : tableRows

  const allSelected = rows.length > 0 && selectedCodes.size === rows.length
  const totalColSpan = (budget.showEvidence ? 3 : 2) + visibleLeafCols.length

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {/* 虚拟滚动原生表格 */}
      <div ref={scrollRef} className="min-h-0 flex-1 overflow-auto">
        {rows.length === 0 ? (
          <div className="flex h-48 flex-col items-center justify-center gap-2 px-6 text-center">
            <div className="text-[13px] font-medium text-fg">
              {screenerEmptyMessage(loading, bottleneckRecovery?.label)}
            </div>
            {!loading && <div className="text-[11.5px] text-faint">
              {bottleneckRecovery
                ? '该条件把候选集压缩为 0，可直接停用或放宽一档恢复结果。'
                : '可以点开上方任一条件胶囊放宽阈值、点击胶囊勾选框临时跳过，或切换更大的母集范围。'}
            </div>}
            {!loading && bottleneckRecovery && (
              <div className="mt-1 flex items-center gap-2">
                <button type="button" onClick={bottleneckRecovery.onDisable} className="btn h-7 border-warn/50 bg-warn-bg px-3 text-[11.5px] text-warn hover:opacity-90">
                  停用瓶颈条件
                </button>
                {bottleneckRecovery.onRelax && (
                  <button type="button" onClick={bottleneckRecovery.onRelax} className="btn h-7 px-3 text-[11.5px]">
                    {bottleneckRecovery.relaxLabel || '放宽一档'}
                  </button>
                )}
              </div>
            )}
          </div>
        ) : (
          <table className="tbl tbl-x table-auto text-[12px]">
            <thead className="sticky top-0 z-(--z-sticky) bg-panel shadow-[0_1px_0_var(--line)]">
              <tr>
                <th className="w-8 px-2 py-1.5 text-center">
                  <input
                    type="checkbox"
                    checked={allSelected}
                    onChange={onToggleSelectAll}
                    aria-label="全选当前命中"
                    className="size-3.5 accent-accent"
                  />
                </th>
                <th data-align="left" className="min-w-[148px] px-2 py-1.5 text-left font-medium text-muted @max-[440px]:min-w-[104px]">标的 / 状态</th>
                {table.getFlatHeaders().map(header => {
                  if (!header.column.getIsVisible()) return null
                  const meta = (header.column.columnDef.meta ?? {}) as {align?: 'left' | 'right'; sortable?: boolean; autoRule?: boolean}
                  const isSorted = !hasSortExpr && spec.sortBy === header.column.id
                  return (
                    <th
                      key={header.id}
                      data-align={meta.align === 'left' ? 'left' : undefined}
                      className={cn(
                        'whitespace-nowrap px-2.5 py-1.5 font-medium text-muted',
                        meta.align === 'right' ? 'text-right' : 'text-left',
                        meta.autoRule && 'bg-row-on/45 text-fg',
                      )}
                    >
                      {meta.sortable ? (
                        <button
                          type="button"
                          onClick={() => onSort(header.column.id)}
                          className={cn(
                            'inline-flex items-center gap-1 hover:text-fg',
                            isSorted && 'font-semibold text-accent',
                          )}
                        >
                          {meta.autoRule && (
                            <span className="rounded-[3px] border border-sel-line bg-panel px-1 text-[11px] font-normal text-accent" title="已选条件自动带出列">
                              筛
                            </span>
                          )}
                          <span>{String(header.column.columnDef.header ?? header.column.id)}</span>
                          {isSorted ? (
                            spec.sortDir === 'asc' ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" />
                          ) : (
                            <ArrowUpDown className="size-3 opacity-35" />
                          )}
                        </button>
                      ) : (
                        <span>{String(header.column.columnDef.header ?? header.column.id)}</span>
                      )}
                    </th>
                  )
                })}
                {budget.showEvidence && <th data-align="left" className="min-w-[175px] px-2.5 py-1.5 text-left font-medium text-muted">命中依据 / 关键K</th>}
              </tr>
            </thead>
            <tbody>
              {topPad > 0 && (
                <tr aria-hidden="true">
                  <td colSpan={totalColSpan} style={{height: topPad, padding: 0, border: 0}} />
                </tr>
              )}
              {renderedRows.map(tRow => {
                const row = tRow.original
                const norm = normalizeCode(row.code)
                const isSelected = selectedCodes.has(row.code)
                const isActive = activeCode && normalizeCode(activeCode).toLowerCase() === norm.toLowerCase()
                const isFollowed = followedSet.has(norm.toLowerCase())
                const isMarked = markedCodes.has(norm)
                const member = boardMembers?.[row.code] ?? boardMembers?.[norm]
                const isNewToday = Boolean(member && (!targetDate || member.enterDate === targetDate))
                const keyBars: KeyBarRefWire[] = row.hit_evidence?.flatMap(e => e.keyBars ?? []).slice(0, 2) ?? []

                return (
                  <tr
                    key={tRow.id}
                    data-superchart-code={row.code}
                    data-superchart-name={row.name}
                    onClick={() => onPickRow(row)}
                    onContextMenu={e => onContextMenuRow(e, row)}
                    className={cn(
                      'cursor-pointer border-b border-inner/70 transition-colors hover:bg-hover/70',
                      isActive && 'bg-row-on shadow-[inset_0_1px_0_var(--sel-line),inset_0_-1px_0_var(--sel-line)]',
                      isMarked && ROW_MARK_CLASS,
                    )}
                  >
                    <td
                      className="px-2 py-1.5 text-center"
                      onClick={e => {
                        e.stopPropagation()
                        onToggleSelect(row.code)
                      }}
                    >
                      <input
                        type="checkbox"
                        checked={isSelected}
                        onChange={() => {}}
                        aria-label={`选择 ${row.name}`}
                        className="size-3.5 accent-accent"
                      />
                    </td>
                    <td data-align="left" className="px-2 py-1.5">
                      <div className="flex items-center gap-1.5 whitespace-nowrap">
                        {isFollowed && <Star className="size-3 shrink-0 fill-warn text-warn" />}
                        <span className="font-medium text-fg">{row.name}</span>
                        <span className="num text-[11px] text-faint @max-[440px]:hidden">{norm.replace(/^(sh|sz|bj)/i, '')}</span>
                        {row.in_zt && (
                          <span className="rounded-ctl bg-up-bg px-1 py-0 text-[10px] font-medium text-up">
                            {row.board_count && row.board_count > 1 ? `${row.board_count}板` : '涨停'}
                          </span>
                        )}
                        {isNewToday && member && (
                          <span
                            className="rounded-ctl border border-line bg-seg px-1.5 py-0 text-[10px] font-medium text-muted @max-[640px]:hidden"
                            title={`入池时间 ${member.enteredAt}${member.enterPrice != null ? ` · 入池价 ${member.enterPrice.toFixed(2)}` : ''}`}
                          >
                            新入池 {formatEnteredClock(member.enteredAt, member.enterDate)}
                            {member.enterPrice != null ? ` ¥${member.enterPrice.toFixed(2)}` : ''}
                          </span>
                        )}
                      </div>
                    </td>
                    {tRow.getVisibleCells().map(cell => {
                      const meta = (cell.column.columnDef.meta ?? {}) as {align?: 'left' | 'right'}
                      return (
                        <td
                          key={cell.id}
                          data-align={meta.align === 'left' ? 'left' : undefined}
                          className={cn(
                            'whitespace-nowrap px-2.5 py-1.5',
                            meta.align === 'right' ? 'text-right' : 'text-left',
                          )}
                        >
                          <table.FlexRender cell={cell} />
                        </td>
                      )
                    })}
                    {budget.showEvidence && (
                    <td data-align="left" className="px-2.5 py-1.5">
                      <div className="flex items-center gap-1 whitespace-nowrap">
                        {(row.hit_reasons ?? []).slice(0, 2).map(reason => (
                          <span
                            key={reason}
                            className="rounded-ctl bg-tile px-1.5 py-0.5 text-[10.5px] text-muted"
                          >
                            {reason}
                          </span>
                        ))}
                        {row.reason && !(row.hit_reasons ?? []).length && (
                          <span className="max-w-[140px] truncate rounded-ctl bg-tile px-1.5 py-0.5 text-[10.5px] text-muted">
                            {row.reason}
                          </span>
                        )}
                        {keyBars.map(kb => (
                          <button
                            key={`${kb.date}-${kb.label}`}
                            type="button"
                            onClick={e => {
                              e.stopPropagation()
                              onPickRow(row, kb.date)
                            }}
                            className="rounded-ctl border border-line bg-panel px-1.5 py-0.5 text-[10px] text-muted hover:border-field-line hover:bg-hover hover:text-fg"
                          >
                            {kb.label} {kb.date.slice(5)}
                          </button>
                        ))}
                      </div>
                    </td>
                    )}
                  </tr>
                )
              })}
              {bottomPad > 0 && (
                <tr aria-hidden="true">
                  <td colSpan={totalColSpan} style={{height: bottomPad, padding: 0, border: 0}} />
                </tr>
              )}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}
