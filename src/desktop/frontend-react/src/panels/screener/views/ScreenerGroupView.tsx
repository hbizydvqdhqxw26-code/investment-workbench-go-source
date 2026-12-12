import {ArrowUpRight, Layers} from 'lucide-react'
import type {ScreenerGroupAggregateWire} from '../../../core/screenerWire'
import {DivergingBar, MeterBar, SegmentedBar} from '../../../views/Bars'
import {cn} from '../../../lib/cn'
import {dirClass, fmtPct} from '../../../lib/format'
import {GROUP_BY_OPTIONS, formatYi} from '../model'

export interface ScreenerGroupViewProps {
  groupBy: string
  groups: ScreenerGroupAggregateWire[]
  totalMatched: number
  onChangeGroupBy: (nextGroupBy: string) => void
  onDrillDownGroup: (group: ScreenerGroupAggregateWire, groupBy: string) => void
  onOpenGroupSamples: (group: ScreenerGroupAggregateWire) => void
  onJumpLeader: (code: string, name: string) => void
}

function canExactDrillDown(group: ScreenerGroupAggregateWire, groupBy: string): boolean {
  if (groupBy === 'board') return ['主板', '创业板', '科创板', '北交所'].includes(group.key)
  if (groupBy === 'industry') return Boolean(group.key && group.key !== '未分类' && group.key !== '其他行业')
  if (groupBy === 'board_type') return Boolean(group.key && group.key !== '非涨停/未知' && group.key !== '非涨停')
  if (groupBy === 'board_count') {
    const m = /^(\d+)(?:板)?$/.exec(group.key)
    return Boolean(m && Number(m[1]) >= 1)
  }
  return false
}

/** 视图 3：板块/分组聚合视图（复用 views/Bars.tsx 的 MeterBar / DivergingBar / SegmentedBar，精确下钻与样本入口分离）。 */
export function ScreenerGroupView({
  groupBy,
  groups,
  totalMatched,
  onChangeGroupBy,
  onDrillDownGroup,
  onOpenGroupSamples,
  onJumpLeader,
}: ScreenerGroupViewProps) {
  const activeKey = groupBy || 'industry'
  const maxCount = Math.max(1, ...groups.map(g => g.count))
  const maxAbsAvg = Math.max(
    1,
    ...groups.map(g => Math.abs(g.avgChangePct ?? 0)),
  )

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {/* 聚合维度切换栏 */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-inner bg-panel/50 px-3 py-2 text-[11.5px]">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="flex items-center gap-1 text-faint">
            <Layers className="size-3.5" /> 聚合维度
          </span>
          {GROUP_BY_OPTIONS.map(opt => (
            <button
              key={opt.key}
              type="button"
              onClick={() => onChangeGroupBy(opt.key)}
              className={cn(
                'rounded-ctl border px-2.5 py-0.5 text-[11.5px] transition-colors',
                activeKey === opt.key
                  ? 'border-sel-line bg-row-on font-medium text-fg'
                  : 'border-line bg-panel text-muted hover:bg-hover hover:text-fg',
              )}
            >
              {opt.label}
            </button>
          ))}
        </div>
        <span className="num text-faint">
          共 {groups.length} 个分组 · {totalMatched} 只命中（点击分组行可下钻筛选）
        </span>
      </div>

      {/* 分组聚合表 */}
      <div className="min-h-0 flex-1 overflow-auto p-3">
        {groups.length === 0 ? (
          <div className="flex h-44 items-center justify-center text-[12.5px] text-faint">
            暂无分组聚合数据（请确认筛选命中数大于 0）。
          </div>
        ) : (
          <div className="flex flex-col gap-1.5">
            {groups.map(g => {
              const drillable = canExactDrillDown(g, activeKey)
              return (
              <div
                key={g.key}
                role={drillable ? 'button' : undefined}
                tabIndex={drillable ? 0 : undefined}
                onClick={drillable ? () => onDrillDownGroup(g, activeKey) : undefined}
                onKeyDown={drillable ? e => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    onDrillDownGroup(g, activeKey)
                  }
                } : undefined}
                className={cn(
                  'grid grid-cols-[minmax(120px,1.2fr)_minmax(130px,1.2fr)_minmax(130px,1.1fr)_minmax(120px,1fr)_90px_minmax(150px,1.3fr)] items-center gap-3 rounded-panel border border-line bg-panel px-3 py-2 text-[12px] transition-colors',
                  drillable && 'cursor-pointer hover:border-field-line hover:bg-hover/50',
                )}
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="truncate font-semibold text-fg">{g.label || g.key}</span>
                    {g.limitUpCount > 0 && (
                      <span className="shrink-0 rounded-ctl bg-up-bg px-1.5 py-0 text-[10px] font-medium text-up">
                        {g.limitUpCount}涨停
                      </span>
                    )}
                  </div>
                  <div className="num text-[10.5px] text-faint">占比 {g.sharePct.toFixed(1)}%</div>
                </div>

                {/* 命中数条 */}
                <div className="flex flex-col gap-1">
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="text-faint">命中</span>
                    <span className="num font-semibold text-fg">{g.count} 只</span>
                  </div>
                  <MeterBar
                    value={g.count}
                    max={maxCount}
                    fillClass="bg-fg/35"
                    className="h-1.5 w-full rounded-full"
                  />
                </div>

                {/* 均涨幅正负条 */}
                <div className="flex flex-col gap-1">
                  <div className="flex items-center justify-between text-[11px]">
                    <span className="text-faint">均涨跌</span>
                    <span className={cn('num font-semibold', dirClass(g.avgChangePct ?? null))}>
                      {fmtPct(g.avgChangePct ?? null)}
                    </span>
                  </div>
                  <DivergingBar
                    value={g.avgChangePct ?? null}
                    maxAbs={maxAbsAvg}
                    posClass="bg-up"
                    negClass="bg-down"
                    className="h-1.5 w-full rounded-full"
                  />
                </div>

                {/* 涨/平/跌分布条 */}
                <div className="flex flex-col gap-1">
                  <div className="flex items-center justify-between text-[10.5px] num">
                    <span className="text-up">涨{g.upCount}</span>
                    <span className="text-faint">平{g.flatCount}</span>
                    <span className="text-down">跌{g.downCount}</span>
                  </div>
                  <SegmentedBar
                    parts={[
                      {key: 'up', value: g.upCount, className: 'bg-up'},
                      {key: 'flat', value: g.flatCount, className: 'bg-faint/40'},
                      {key: 'down', value: g.downCount, className: 'bg-down'},
                    ]}
                    className="h-1.5 w-full rounded-full"
                  />
                </div>

                {/* 总成交额 */}
                <div className="text-right">
                  <div className="text-[10.5px] text-faint">成交额</div>
                  <div className="num font-medium text-fg">{formatYi(g.totalAmount)}</div>
                </div>

                {/* 领涨龙头 + 非精确桶显式样本入口 */}
                <div className="flex items-center justify-end gap-1.5">
                  {!drillable && g.sampleCodes && g.sampleCodes.length > 0 && (
                    <button
                      type="button"
                      onClick={e => {
                        e.stopPropagation()
                        onOpenGroupSamples(g)
                      }}
                      title={`该分组为聚合标签，仅查看前 ${g.sampleCodes.length} 只代表样本（共 ${g.count} 只）`}
                      className="rounded-ctl border border-line bg-panel px-1.5 py-1 text-[10.5px] text-muted hover:border-accent hover:text-fg"
                    >
                      前{g.sampleCodes.length}样本
                    </button>
                  )}
                  {g.leaderCode && g.leaderName ? (
                    <button
                      type="button"
                      onClick={e => {
                        e.stopPropagation()
                        onJumpLeader(g.leaderCode!, g.leaderName!)
                      }}
                      className="inline-flex items-center gap-1 rounded-ctl border border-line bg-tile/70 px-2 py-1 text-[11px] hover:border-accent"
                    >
                      <span className="max-w-[66px] truncate font-medium text-fg">{g.leaderName}</span>
                      <span className={cn('num font-semibold', dirClass(g.leaderChangePct ?? null))}>
                        {fmtPct(g.leaderChangePct ?? null)}
                      </span>
                      <ArrowUpRight className="size-3 text-faint" />
                    </button>
                  ) : (
                    <span className="text-faint">—</span>
                  )}
                </div>
              </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
