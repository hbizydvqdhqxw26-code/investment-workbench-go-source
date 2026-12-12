import {Fragment, useId, useMemo, useState, type ComponentPropsWithoutRef, type ReactNode} from 'react'
import {ArrowDown, ChevronRight} from 'lucide-react'
import {usePanelContainerSize} from '../../core/panelBox'
import {cn} from '../../lib/cn'
import {dirClass, fmtMoney, fmtPct, fmtPrice, priceDigits} from '../../lib/format'
import {planColumns, type TableColSpec} from '../../lib/tableCols'
import {fixedStyle} from '../../lib/tableColsUi'
import {ScrollArea} from '../../ui/ScrollArea'
import {LhbSeatDetails, type SeatLoadEntry} from './LhbSeatDetails'
import {boardTagOf, isMultiDayReason, type LhbRow, type SortKey} from './model'

interface RankCol {
  key: 'rank' | 'name' | SortKey | 'reason'
  label: string
  sortable?: SortKey
  left?: boolean
  title?: string
}

const RANK_COLS: readonly RankCol[] = [
  {key: 'rank', label: '#'},
  {key: 'name', label: '股票', left: true},
  {key: 'change', label: '涨跌幅', sortable: 'change'},
  {key: 'close', label: '收盘价', sortable: 'close'},
  {key: 'net', label: '净买额', sortable: 'net', title: '龙虎榜净买额（含榜首比例条）'},
  {key: 'netRatio', label: '占比', sortable: 'netRatio', title: '净买额占总成交额比'},
  {key: 'buy', label: '买入额', sortable: 'buy'},
  {key: 'sell', label: '卖出额', sortable: 'sell'},
  {key: 'turnover', label: '换手率', sortable: 'turnover'},
  {key: 'mv', label: '流通市值', sortable: 'mv'},
  {key: 'reason', label: '榜期/原因', left: true},
]

const RANK_SPECS: TableColSpec[] = [
  {key: 'rank', width: 28, always: true},
  {key: 'name', main: true},
  {key: 'net', width: 96, keep: 1},
  {key: 'change', width: 66, keep: 2},
  {key: 'netRatio', width: 58, keep: 3},
  {key: 'turnover', width: 60, keep: 4},
  {key: 'close', width: 66, keep: 5},
  {key: 'buy', width: 78, keep: 6},
  {key: 'sell', width: 78, keep: 7},
  {key: 'mv', width: 80, keep: 8},
  {key: 'reason', width: 136, keep: 9},
]

const RANK_VIEW_PLAN = planColumns(RANK_SPECS, {mainMin: 124})
const RANK_KEEP_ORDER = RANK_SPECS.filter(s => !s.main && !s.always).map(s => s.key)

export function rankBadgeCls(idx: number): string {
  if (idx === 0) return 'bg-warn-bg font-semibold text-warn'
  if (idx === 1) return 'bg-seg font-semibold text-fg'
  if (idx === 2) return 'bg-warn-bg/60 font-semibold text-warn/85'
  return 'text-faint'
}

export function BoardBadge({code}: {code: string}) {
  const b = boardTagOf(code)
  if (!b) return null
  const cls =
    b.kind === 'cy'
      ? 'bg-accent/10 text-accent'
      : b.kind === 'kc'
        ? 'bg-link-bg text-link'
        : 'bg-warn-bg text-warn'
  return (
    <span className={cn('inline-flex flex-none items-center rounded px-1 py-px text-[10px] font-semibold leading-none', cls)}>
      {b.label}
    </span>
  )
}

function PeriodBadge({reason}: {reason: string}) {
  const multi = isMultiDayReason(reason)
  return (
    <span
      className={cn(
        'inline-flex flex-none items-center rounded px-1 py-px text-[10px] leading-tight',
        multi ? 'bg-link-bg font-medium text-link' : 'bg-seg text-muted',
      )}
    >
      {multi ? '3日' : '当日'}
    </span>
  )
}

export interface LhbRankDecoration {
  rowProps?: Pick<ComponentPropsWithoutRef<'tr'>, 'aria-selected' | 'className' | 'title' | 'onClick' | 'onContextMenu'> & {
    'data-wb-mark'?: 'true'
  }
  beforeName?: ReactNode
  afterName?: ReactNode
}

interface LhbRankTableProps {
  /** 已筛选、已排序的行。点表头只回传排序字段。 */
  rows: readonly LhbRow[]
  order?: {key: SortKey; ascending: boolean; onChange: (key: SortKey) => void}
  seats?: {
    expandedKey: string | null
    entry: (row: LhbRow) => SeatLoadEntry | undefined
    onToggle: (row: LhbRow) => void
    onClose: () => void
  }
  decorateRow?: (row: LhbRow) => LhbRankDecoration
  emptyText?: string
  /** 由工作台滚动区提供可视宽。独立自然高度分支使用共享面板宽或 640px 兜底。 */
  scrollportWidth?: number
  onScrollportWidthChange?: (w: number) => void
}

export function LhbRankTable({rows, order, seats, decorateRow, emptyText = '当日没有上榜记录。', scrollportWidth, onScrollportWidthChange}: LhbRankTableProps) {
  const {w: panelW} = usePanelContainerSize()
  const [scrollW, setScrollW] = useState(0)
  const tableW = scrollW > 0 ? scrollW : panelW || 640
  const width = scrollportWidth ?? tableW
  const detailId = useId()
  const plan = RANK_VIEW_PLAN
  const sortKey = order?.key
  const columns = useMemo(() => {
    const vis = new Set(plan.visibleAt(width))
    if (sortKey && sortKey !== 'name' && sortKey !== 'deal' && !vis.has(sortKey)) {
      const shownOpt = RANK_KEEP_ORDER.filter(k => vis.has(k))
      if (shownOpt.length) vis.delete(shownOpt[shownOpt.length - 1])
      vis.add(sortKey)
    }
    return RANK_COLS.filter(c => vis.has(c.key))
  }, [plan, width, sortKey])
  const reasonColShown = columns.some(col => col.key === 'reason')
  const maxAbsNet = useMemo(() => rows.reduce((max, row) => Math.max(max, Math.abs(row.netAmt ?? 0)), 1), [rows])
  const table = (
    <table className="tbl" aria-label="龙虎榜">
      <thead className="sticky top-0 z-(--z-sticky) bg-panel">
        <tr>
          {columns.map(c => {
            const sorted = !!c.sortable && c.sortable === order?.key
            const alignLeft = c.left
            const alignCenter = c.key === 'rank'
            return (
              <th
                key={c.key}
                data-align={alignLeft ? 'left' : undefined}
                aria-sort={c.sortable && order ? (sorted ? (order.ascending ? 'ascending' : 'descending') : 'none') : undefined}
                title={c.title}
                style={fixedStyle(plan, c.key)}
                className={cn(
                  'group/th',
                  c.key === 'name' && 'min-w-0',
                  alignLeft && 'text-left',
                  alignCenter && '!px-1 text-center',
                )}
              >
                {c.sortable && order ? (
                  <button
                    type="button"
                    onClick={() => order.onChange(c.sortable!)}
                    title={`点击按${c.label}${sorted ? (order.ascending ? '改为降序' : '改为升序') : '排序'}`}
                    className={cn(
                      'flex w-full items-center gap-0.5 whitespace-nowrap transition-colors hover:text-fg',
                      sorted && 'font-semibold text-fg',
                      alignLeft ? 'justify-start' : 'justify-end',
                    )}
                  >
                    <span>{c.label}</span>
                    {sorted ? (
                      <ArrowDown
                        size={11}
                        className={cn(
                          'flex-none text-accent transition-transform duration-200 ease-[var(--ease-snappy)]',
                          order.ascending && 'rotate-180',
                        )}
                      />
                    ) : (
                      <ArrowDown
                        size={10}
                        className="flex-none text-faint opacity-0 transition-opacity group-hover/th:opacity-50"
                      />
                    )}
                  </button>
                ) : c.label}
              </th>
            )
          })}
        </tr>
      </thead>
      <tbody>
        {rows.length === 0 && (
          <tr>
            <td colSpan={columns.length} data-align="left" className="text-left text-muted">
              {emptyText}
            </td>
          </tr>
        )}
        {rows.map((r, idx) => {
          const decoration = decorateRow?.(r)
          const isExpanded = seats?.expandedKey === r.key
          const barPct = r.netAmt == null || r.netAmt === 0
            ? 0
            : Math.max(3, Math.min(100, (Math.abs(r.netAmt) / maxAbsNet) * 100))
          const netPositive = (r.netAmt ?? 0) >= 0

          return (
            <Fragment key={r.key}>
              <tr {...decoration?.rowProps} title={decoration?.rowProps?.title ?? (r.reason || undefined)}>
                {columns.map(c => {
                  if (c.key === 'rank') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className="!px-1 text-center">
                        <span className={cn('num inline-grid size-[18px] place-items-center rounded-full text-[10px]', rankBadgeCls(idx))}>
                          {idx + 1}
                        </span>
                      </td>
                    )
                  }
                  if (c.key === 'name') {
                    const stockName = r.name || r.code
                    return (
                      <td
                        key={c.key}
                        data-align="left"
                        style={fixedStyle(plan, c.key)}
                        className="min-w-0 text-left"
                        data-superchart-code={r.code}
                        data-superchart-name={r.name}
                      >
                        <div className="@container/lhb-name min-w-0">
                          <div className="flex min-w-0 items-center gap-1">
                            {seats && (
                              <button
                                type="button"
                                title={isExpanded ? '收起席位明细' : '展开席位明细'}
                                aria-label={stockName + '席位明细'}
                                aria-expanded={isExpanded}
                                aria-controls={isExpanded ? detailId : undefined}
                                onClick={e => { e.stopPropagation(); seats.onToggle(r) }}
                                className={cn(
                                  'inline-grid size-6 flex-none cursor-pointer place-items-center rounded-[5px] text-muted transition-colors hover:bg-seg hover:text-fg focus-visible:outline-2 focus-visible:outline-accent active:bg-seg',
                                  isExpanded && 'bg-accent/10 text-accent',
                                )}
                              >
                                <ChevronRight
                                  aria-hidden
                                  size={13}
                                  className={cn('motion-safe:transition-transform motion-safe:duration-150', isExpanded && 'rotate-90')}
                                />
                              </button>
                            )}
                            {decoration?.beforeName}
                            <span className="min-w-[3em] truncate font-medium" title={stockName}>{stockName}</span>
                            <span className={cn(
                              'num flex-none text-[10.5px] text-faint',
                              seats ? '@max-[116px]/lhb-name:hidden' : '@max-[88px]/lhb-name:hidden',
                            )}>
                              {r.code6}
                            </span>
                            <div className={cn(
                              'flex flex-none items-center gap-1 empty:hidden',
                              seats ? '@max-[160px]/lhb-name:hidden' : '@max-[132px]/lhb-name:hidden',
                            )}>
                              <BoardBadge code={r.code} />
                              {decoration?.afterName}
                              {!reasonColShown && isMultiDayReason(r.reason) && <PeriodBadge reason={r.reason} />}
                            </div>
                          </div>
                        </div>
                      </td>
                    )
                  }
                  if (c.key === 'net') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className="num whitespace-nowrap">
                        <span className="relative block py-0.5">
                          {barPct > 0 && (
                            <span
                              aria-hidden
                              className={cn(
                                'pointer-events-none absolute inset-y-0 right-0 rounded-[3px]',
                                netPositive ? 'bg-up/14' : 'bg-down/14',
                              )}
                              style={{width: `${barPct}%`}}
                            />
                          )}
                          <span className={cn('relative block pr-1 font-medium', dirClass(r.netAmt))}>
                            {fmtMoney(r.netAmt)}
                          </span>
                        </span>
                      </td>
                    )
                  }
                  if (c.key === 'netRatio') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className="num whitespace-nowrap text-muted">
                        {r.netRatio == null ? '—' : `${r.netRatio >= 0 ? '+' : ''}${r.netRatio.toFixed(1)}%`}
                      </td>
                    )
                  }
                  if (c.key === 'close') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className={cn('num whitespace-nowrap', dirClass(r.changeRate))}>
                        {fmtPrice(r.closePrice, priceDigits(r.code))}
                      </td>
                    )
                  }
                  if (c.key === 'change') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className={cn('num whitespace-nowrap', dirClass(r.changeRate))}>
                        {fmtPct(r.changeRate)}
                      </td>
                    )
                  }
                  if (c.key === 'buy') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className="num whitespace-nowrap text-muted">
                        {fmtMoney(r.buyAmt)}
                      </td>
                    )
                  }
                  if (c.key === 'sell') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className="num whitespace-nowrap text-muted">
                        {fmtMoney(r.sellAmt)}
                      </td>
                    )
                  }
                  if (c.key === 'turnover') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className="num whitespace-nowrap">
                        {r.turnoverRate == null ? '—' : `${r.turnoverRate.toFixed(2)}%`}
                      </td>
                    )
                  }
                  if (c.key === 'mv') {
                    return (
                      <td key={c.key} style={fixedStyle(plan, c.key)} className="num whitespace-nowrap">
                        {fmtMoney(r.freeMarketCap)}
                      </td>
                    )
                  }
                  if (c.key === 'reason') {
                    return (
                      <td key={c.key} data-align="left" style={fixedStyle(plan, c.key)} className="text-left" title={r.reason || undefined}>
                        <div className="flex min-w-0 items-center gap-1.5">
                          <PeriodBadge reason={r.reason} />
                          <span className="truncate text-muted">{r.reason || '—'}</span>
                        </div>
                      </td>
                    )
                  }
                  return null
                })}
              </tr>
              {seats && isExpanded && (
                <tr data-lhb-seat-row={r.key} className="bg-tile/60 hover:!bg-tile/60">
                  <td colSpan={columns.length} data-align="left" className="!p-0 text-left">
                    <LhbSeatDetails
                      row={r}
                      id={detailId}
                      entry={seats.entry(r)}
                      onClose={seats.onClose}
                    />
                  </td>
                </tr>
              )}
            </Fragment>
          )
        })}
      </tbody>
    </table>
  )
  if (scrollportWidth !== undefined) {
    return <ScrollArea onWidthChange={onScrollportWidthChange ?? setScrollW}>{table}</ScrollArea>
  }
  return (
    <div className="@container min-w-0">
      <div className="wb-scroll-x overflow-x-auto">{table}</div>
    </div>
  )
}
