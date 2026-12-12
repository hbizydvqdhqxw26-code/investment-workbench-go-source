import {useMemo, useState} from 'react'
import {FeedGate, PanelFoot, PanelStatusBar} from '../../canvas/PanelStates'
import {MetricCell} from '../../components/MetricCell'
import {panelLink} from '../../core/appState'
import {execute} from '../../core/commands'
import type {MetricRow} from '../../core/indicators'
import {usePulse} from '../../core/intradayPulse'
import type {PanelProps} from '../../core/panels'
import {usePanelContainerSize} from '../../core/panelBox'
import {useSentimentMetrics} from '../../core/prevMetrics'
import {pulseSeries} from '../../core/pulseSeries'
import {cn} from '../../lib/cn'
import {fmtMoneySummary, normalizeCode} from '../../lib/format'
import {
  SEAL_BUCKET_LABELS,
  SEAL_BUCKET_TITLES,
  type PoolData,
} from '../pool/model'
import {errorDetail, errorText, sourceLine, usePool} from '../pool/projection'
import {ScrollArea} from '../../ui/ScrollArea'
import {MeterBar} from '../../views/Bars'
import {PromotionLadder, type YztOutcomeSummary} from '../../views/PromotionLadder'
import {StackedSeries} from '../../views/StackedSeries'
import {pulseSealRateSeries} from './derived'
import {sentimentMetrics} from './metrics'

// 短线情绪：顶部 5 项核心指标 + 封板结构/首封节奏/封单王/高标摘要；
// 主体自适应双栏：左列连板晋级阶梯与昨涨停今日去向，右列主线题材/行业切换与盘中情绪脉冲曲线。
// 未知不写 0：单池缺失走 PanelStatusBar 局部提示，其余已取池照常展示。

/** 今日值的语义色（MetricCell 的 tone）：TradingView 信息层次——5 个核心大数全部归主墨，靠字号字重作主角，变化量承载红绿方向。 */
export function heatTone(id: string): string {
  if (id === 'dt_count' || id === 'zb_count') return 'text-muted'
  return 'text-fg'
}

function QuietTabSwitch<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: T
  options: readonly {value: T; label: string}[]
  onChange: (next: T) => void
}) {
  return (
    <div role="group" aria-label={label} className="inline-flex items-center gap-2 text-[11px]">
      {options.map(opt => {
        const active = opt.value === value
        return (
          <button
            key={opt.value}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(opt.value)}
            className={cn(
              'cursor-pointer pb-0.5 leading-none focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-accent',
              active ? 'border-b border-fg font-semibold text-fg' : 'text-faint hover:text-muted',
            )}
          >
            {opt.label}
          </button>
        )
      })}
    </div>
  )
}

export function SentimentView({panel}: PanelProps) {
  const feed = usePool()
  const prevFeed = useSentimentMetrics()
  const link = panelLink(panel)

  return (
    <div className="@container relative flex min-h-0 min-w-0 flex-1 flex-col">
      <FeedGate feed={feed} loading="正在取池子快照…">
        {d => <Body d={d} metrics={sentimentMetrics(d, prevFeed.data)} link={link} panelId={panel.id} />}
      </FeedGate>
    </div>
  )
}

function Body({d, metrics, link, panelId}: {d: PoolData; metrics: MetricRow[]; link: string; panelId: string}) {
  const pulse = usePulse()
  const [groupMode, setGroupMode] = useState<'theme' | 'industry'>('theme')
  const [pulseMode, setPulseMode] = useState<'count' | 'seal'>('count')
  const [pickNote, setPickNote] = useState<string | null>(null)
  const panelBox = usePanelContainerSize()
  const bodyH = panelBox.h > 0 ? panelBox.h : 460
  const compactCard = bodyH < 660

  // 保留事实指标头部空间，其余高度用于盘中脉冲。
  const headerReserve = 405
  const pulseChartH = Math.max(54, Math.min(320, Math.round(bodyH - headerReserve)))

  const errZt = !!d.errors.ZT
  const errYzt = !!d.errors.YZT
  const derived = d.derived

  // 所有衍生读数全部直接消费后端 PoolSnapshot.derived（前端零金融计算，避免与后端/MCP 口径分裂）。
  const rungs = errZt ? [] : (derived?.promotionRungs ?? [])
  const yztData = errYzt ? null : (derived?.yztOutcome ?? null)
  const yztOutcome: YztOutcomeSummary | null = yztData
    ? {
        total: yztData.total,
        limitUp: yztData.limitUp,
        red: yztData.red,
        green: yztData.green,
        limitDown: yztData.limitDown,
        avgPct: yztData.avgPct,
        redRate: yztData.redRate,
      }
    : null
  const yztRisk = yztData ? {drop5: yztData.drop5, limitOrDrop98: yztData.limitOrDrop98} : null
  const seal = errZt ? null : (derived?.sealStructure ?? null)
  const buckets = errZt ? null : (derived?.firstSealBuckets ?? null)
  const themes = errZt ? [] : (derived?.themes.slice(0, 5) ?? [])
  const themeUnavailable = !errZt && Boolean(d.errors.THS || derived?.themeUnavailable)
  const themeMissingCount = errZt ? 0 : (derived?.themeMissingCount ?? 0)
  const industries = errZt ? [] : (derived?.industries.slice(0, 5) ?? [])
  const indMissingCount = errZt ? 0 : (derived?.industryMissingCount ?? 0)
  const themeMax = Math.max(1, ...themes.map(t => t.count))
  const indMax = Math.max(1, ...industries.map(i => i.count))
  const themeConc = errZt ? null : (derived?.top3ThemeSharePct ?? null)
  const indConc = errZt ? null : (derived?.top3IndustrySharePct ?? null)
  const sealKing = errZt ? null : (derived?.sealKing ?? null)
  const highStocks = errZt ? [] : (derived?.highBoardStocks.slice(0, 2) ?? [])

  const ztToday = useMemo(() => pulseSeries(pulse.data?.today, 'zt'), [pulse.data?.today])
  const zbToday = useMemo(() => pulseSeries(pulse.data?.today, 'zb'), [pulse.data?.today])
  const ztPrev = useMemo(() => pulseSeries(pulse.data?.prev, 'zt'), [pulse.data?.prev])
  const sealToday = useMemo(() => pulseSealRateSeries(pulse.data?.today), [pulse.data?.today])
  const sealPrev = useMemo(() => pulseSealRateSeries(pulse.data?.prev), [pulse.data?.prev])

  const errs = errorText(d.errors)
  const errsRaw = errorDetail(d.errors)

  const linkStock = (code: string, name: string, hint: string) => {
    const full = normalizeCode(code)
    if (full && link !== 'none') {
      void execute('link.setSymbol', {link, panelId, code: full, name, type: 'stock'})
      setPickNote(`已联动至联动组：${name} (${full}) · ${hint}`)
    } else {
      setPickNote(`选中代表股：${name} (${code}) · ${hint}`)
    }
  }

  return (
    <>
      {errs && (
        <PanelStatusBar tone="partial" title={errsRaw || undefined}>
          {errs}（其余已取池照常展示）
        </PanelStatusBar>
      )}

      <div className="flex min-h-0 flex-1 flex-col">
        <ScrollArea>
          <div className={cn('flex min-h-full flex-col px-3.5', compactCard ? 'gap-2.5 py-2' : 'gap-3.5 py-3')}>
            {/* 顶部 5 核心指标 + 封板结构/首封节奏/封单王/高标元信息 */}
            <section className="flex flex-col gap-2">
              <div className="grid grid-cols-[repeat(auto-fit,minmax(92px,1fr))] gap-x-4 gap-y-2">
                {metrics.map(m => (
                  <MetricCell
                    key={m.id}
                    row={m}
                    tone={heatTone(m.id)}
                    showPosition
                    title={m.id === 'max_board' ? (d.counts.maxNames ?? []).join('、') : null}
                  />
                ))}
              </div>

              {(seal || highStocks.length > 0 || sealKing) && (
                <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-t border-row-line pt-1.5 text-[11px] text-muted">
                  <div className="num flex flex-wrap items-center gap-x-3 gap-y-0.5">
                    {seal && (
                      <span>
                        封板结构：
                        {seal.known > 0 ? (
                          <>
                            未开板 <b className="font-medium text-fg">{seal.open}</b>
                            <span className="mx-1 text-faint">/</span>
                            回封 <b className="font-medium text-fg">{seal.back}</b>
                            {seal.unknown > 0 && (
                              <>
                                <span className="mx-1 text-faint">/</span>
                                未知 <b className="font-medium text-muted">{seal.unknown}</b>
                              </>
                            )}
                          </>
                        ) : (
                          <span className="text-faint">开板次数未知（{seal.unknown}家）</span>
                        )}
                        {seal.broken != null && (
                          <>
                            <span className="mx-1 text-faint">/</span>
                            炸板 <b className="font-medium text-fg">{seal.broken}</b>
                          </>
                        )}
                      </span>
                    )}
                    {buckets && (
                      <span className="text-faint" title={SEAL_BUCKET_TITLES.map((t, i) => `${t} ${buckets[i]}家`).join(' · ')}>
                        首封{' '}
                        {SEAL_BUCKET_LABELS.map((lb, i) => (
                          <span key={lb} className="mr-1.5 last:mr-0">
                            {lb} <b className="font-medium text-muted">{buckets[i]}</b>
                          </span>
                        ))}
                      </span>
                    )}
                    {yztRisk && ((yztRisk.drop5 ?? 0) > 0 || (yztRisk.limitOrDrop98 ?? 0) > 0 || yztRisk.drop5 == null || yztRisk.limitOrDrop98 == null) && (
                      <span className="text-faint" title="昨涨停池中：今日跌幅≥5%；今日在跌停池或跌幅≥9.8%。两个统计集合可重叠，后者不等同于严格跌停家数。">
                        昨板跌幅≥5% <b className="font-medium text-down">{yztRisk.drop5 ?? '—'}</b>
                        <span className="mx-1 text-faint">/</span>
                        跌停或跌幅≥9.8% <b className="font-medium text-down">{yztRisk.limitOrDrop98 ?? '—'}</b>
                      </span>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
                    {sealKing && (
                      <button
                        type="button"
                        onClick={() => linkStock(sealKing.code, sealKing.name, `封单 ${fmtMoneySummary(sealKing.sealFund)}`)}
                        className="num inline-flex cursor-pointer items-center gap-1 text-muted hover:text-fg"
                      >
                        <span className="text-faint">封单王</span>
                        <span className="font-medium text-fg">{sealKing.name}</span>
                        <span className="text-muted">{fmtMoneySummary(sealKing.sealFund)}</span>
                      </button>
                    )}
                    {highStocks.length > 0 && (
                      <span className="inline-flex items-center gap-1.5">
                        <span className="text-faint">高标</span>
                        {highStocks.map(st => (
                          <button
                            key={st.code}
                            type="button"
                            onClick={() => linkStock(st.code, st.name, `${st.boards}板高标`)}
                            className="cursor-pointer font-medium text-fg hover:underline"
                          >
                            {st.name}
                          </button>
                        ))}
                      </span>
                    )}
                  </div>
                </div>
              )}
            </section>

            {pickNote && (
              <div className="flex items-center justify-between rounded-[6px] bg-link-bg px-2.5 py-1 text-[11px] text-link">
                <span className="truncate">{pickNote}</span>
                <button type="button" className="ml-2 text-faint hover:text-fg" onClick={() => setPickNote(null)}>关闭</button>
              </div>
            )}

            {/* 容器自适应左右双栏（≥640px 并排，窄容器单列堆叠） */}
            <div className="grid flex-1 grid-cols-1 gap-5 border-t border-row-line pt-3 @[640px]:grid-cols-12">
              {/* 左栏：连板晋级阶梯 + 昨涨停今日去向（紧凑相连，不靠 justify-between 劈出中段空洞） */}
              <div className="flex min-w-0 flex-col @[640px]:col-span-6 @[640px]:border-r @[640px]:border-row-line @[640px]:pr-5">
                <PromotionLadder
                  className="gap-4"
                  rungs={rungs}
                  yztOutcome={yztOutcome}
                  emptyText={errZt ? '涨停池未取到' : '当日没有涨停'}
                  onPickRung={boards => {
                    const target = rungs.find(r => r.boards === boards)
                    const repCode = target?.codes[0]
                    const repName = target?.names?.[0]
                    if (target && repCode && repName) {
                      linkStock(repCode, repName, `${target.label}梯队代表`)
                    }
                  }}
                  onPickOutcome={seg => {
                    const labels: Record<string, string> = {
                      limit_up: '昨涨停今日继续连板',
                      red: '昨涨停今日红盘溢价',
                      green: '昨涨停今日水下回落',
                      limit_down: '昨涨停今日跌幅≥9.8%',
                      all: '全部昨涨停',
                    }
                    setPickNote(`已定位分组：${labels[seg] ?? seg}`)
                  }}
                />
              </div>

              {/* 右栏：上主线题材/行业，下自适应盘中情绪脉冲 */}
              <div className="flex min-w-0 flex-col gap-4 @[640px]:col-span-6">
                <section className="flex flex-col gap-1.5">
                  <div className="flex items-baseline justify-between gap-2">
                    <div className="flex items-baseline gap-2">
                      <span className="text-[11px] font-medium text-muted">
                        {groupMode === 'theme' ? '涨停主线题材' : '涨停行业分布'}
                      </span>
                      <span className="num text-[11px] text-faint">
                        {groupMode === 'theme'
                          ? themeConc != null ? `前 3 占 ${themeConc.toFixed(0)}%` : ''
                          : indConc != null ? `前 3 占 ${indConc.toFixed(0)}%` : ''}
                      </span>
                    </div>
                    <QuietTabSwitch
                      label="涨停归组口径"
                      value={groupMode}
                      onChange={setGroupMode}
                      options={[
                        {value: 'theme', label: '题材'},
                        {value: 'industry', label: '行业'},
                      ]}
                    />
                  </div>

                  {groupMode === 'theme' ? (
                    themes.length === 0 ? (
                      themeUnavailable ? (
                        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-row-line bg-tile/60 px-2.5 py-2 text-[11px] text-muted">
                          <span title={errsRaw || undefined}>同花顺涨停原因未取到，暂无法按题材归组</span>
                          <button
                            type="button"
                            onClick={() => setGroupMode('industry')}
                            className="cursor-pointer rounded-[4px] border border-line px-1.5 py-0.5 text-[10.5px] font-medium text-fg hover:bg-hover"
                          >
                            切到行业
                          </button>
                        </div>
                      ) : (
                        <div className="flex h-12 items-center text-[11px] text-faint">
                          {errZt ? '涨停池未取到' : '当日暂无涨停题材'}
                        </div>
                      )
                    ) : (
                      <div className="flex flex-col gap-0.5">
                        {themes.map((t, idx) => (
                          <div key={t.name} className="grid h-[24px] grid-cols-[minmax(0,92px)_36px_minmax(0,1fr)_24px_minmax(0,72px)] items-center gap-2 text-[11.5px] @max-[380px]:grid-cols-[minmax(0,76px)_32px_minmax(0,1fr)_22px]">
                            <span className="truncate font-medium text-fg" title={t.name}>{t.name}</span>
                            <span className={cn('num text-right text-[11px]', idx === 0 ? 'font-medium text-up' : 'text-muted')}>
                              {t.maxBoard != null ? (t.maxBoard === 1 ? '首板' : `${t.maxBoard}板`) : '—'}
                            </span>
                            <MeterBar
                              className="h-[5px] rounded-[2px]"
                              value={t.count}
                              max={themeMax}
                              minVisible={4}
                              fillClass={idx === 0 ? 'bg-up/70' : 'bg-fg/25'}
                            />
                            <b className="num text-right text-[11.5px] font-medium text-fg">{t.count}</b>
                            {t.leaderCode && t.leaderName ? (
                              <button
                                type="button"
                                onClick={() => linkStock(t.leaderCode, t.leaderName, `「${t.name}」领涨龙头`)}
                                className="cursor-pointer truncate text-right text-[11px] text-muted hover:text-accent @max-[380px]:hidden"
                                title={`点击联动：${t.leaderName}`}
                              >
                                {t.leaderName}
                              </button>
                            ) : (
                              <span className="text-right text-faint @max-[380px]:hidden">—</span>
                            )}
                          </div>
                        ))}
                        {themeMissingCount > 0 && (
                          <div className="pt-0.5 text-[10.5px] text-faint">另有 {themeMissingCount} 家未披露涨停原因（不计入主线排榜）</div>
                        )}
                      </div>
                    )
                  ) : industries.length === 0 ? (
                    <div className="flex h-12 items-center text-[11px] text-faint">
                      {errZt ? '涨停池未取到' : '当日暂无涨停行业'}
                    </div>
                  ) : (
                    <div className="flex flex-col gap-0.5">
                      {industries.map((it, idx) => (
                        <div key={it.name} className="grid h-[24px] grid-cols-[minmax(0,92px)_minmax(0,1fr)_28px] items-center gap-2 text-[11.5px]">
                          <span className="truncate text-muted" title={it.name}>{it.name}</span>
                          <MeterBar
                            className="h-[5px] rounded-[2px]"
                            value={it.count}
                            max={indMax}
                            minVisible={4}
                            fillClass={idx === 0 ? 'bg-up/70' : 'bg-fg/25'}
                          />
                          <b className="num text-right font-medium text-fg">{it.count}</b>
                        </div>
                      ))}
                      {indMissingCount > 0 && (
                        <div className="pt-0.5 text-[10.5px] text-faint">另有 {indMissingCount} 家未归属行业</div>
                      )}
                    </div>
                  )}
                </section>

                <section className="flex flex-1 flex-col gap-1.5 border-t border-row-line pt-2.5">
                  <div className="flex items-baseline justify-between gap-2">
                    <span className="text-[11px] font-medium text-muted">盘中情绪脉冲</span>
                    <QuietTabSwitch
                      label="短线情绪盘中曲线"
                      value={pulseMode}
                      onChange={setPulseMode}
                      options={[
                        {value: 'count', label: '涨停/炸板'},
                        {value: 'seal', label: '封板率'},
                      ]}
                    />
                  </div>
                  {pulseMode === 'count' ? (
                    <StackedSeries
                      chartH={pulseChartH}
                      rows={[{
                        key: 'zb',
                        label: '涨停 / 炸板',
                        points: [],
                        format: v => `${Math.round(v)}家`,
                        domain: 'fit',
                        lines: [
                          {key: 'zt', label: '涨停', points: ztToday, cls: 'text-up'},
                          {key: 'zb', label: '炸板', points: zbToday, cls: 'text-warn'},
                        ],
                        ref: ztPrev,
                        refLabel: '昨同刻涨停',
                      }]}
                    />
                  ) : (
                    <StackedSeries
                      chartH={pulseChartH}
                      rows={[{
                        key: 'seal-rate',
                        label: '封板率',
                        points: sealToday,
                        format: v => `${v.toFixed(0)}%`,
                        domain: 'fit',
                        ref: sealPrev,
                        refLabel: '昨同刻封板率',
                      }]}
                    />
                  )}
                </section>
              </div>
            </div>
          </div>
        </ScrollArea>
      </div>

      <PanelFoot
        left={errs ? <span className="text-warn" title={errsRaw || undefined}>{errs}</span> : d.note}
        right={<span title={[sourceLine(d), d.note].filter(Boolean).join('；')}>{sourceLine(d, true)}</span>}
      />
    </>
  )
}
