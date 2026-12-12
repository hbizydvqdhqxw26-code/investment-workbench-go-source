import {useEffect, useMemo, useState} from 'react'
import {AlertTriangle, History, Play} from 'lucide-react'
import {backend, type KLineBar} from '../../../core/backend'
import type {
  ScreenSpecDraftValidationWire,
  ScreenSpecWire,
  StudyGroupStatWire,
  StudyHitWire,
  StudyResultWire,
} from '../../../core/screenerWire'
import {chartPalette} from '../../../lib/chartTheme'
import {cn} from '../../../lib/cn'
import {dirClass, fmtPct} from '../../../lib/format'
import {useChartThemeVersion, useEChartsHost} from '../../../views/EChartsHost'
import {MiniKlineWall, type MiniCandlePoint, type MiniKlineCardItem} from '../../../views/MiniKlineWall'

export interface ScreenerStudyViewProps {
  spec: ScreenSpecWire
  study: StudyResultWire | null
  studying: boolean
  studyError: string | null
  validation: ScreenSpecDraftValidationWire | null
  onRunStudy: (opts: {lookbackDays: number; cooldownDays: number; startDate?: string; endDate?: string}) => void
  onJumpHit: (code: string, name: string, day: string) => void
}

function StudyBarChart({
  title,
  groups,
  horizon,
}: {
  title: string
  groups: StudyGroupStatWire[]
  horizon: number
}) {
  const themeVer = useChartThemeVersion()
  const {ref: hostRef, chart} = useEChartsHost({renderer: 'svg'})

  useEffect(() => {
    if (!chart || !groups.length) return
    const pal = chartPalette()
    const labels = groups.map(g => g.key)
    const meanSeries = groups.map(g => {
      const h = g.horizons?.find(x => x.horizon === horizon)
      return h && h.samples > 0 ? Number(h.meanPct.toFixed(2)) : null
    })
    const excessSeries = groups.map(g => {
      const h = g.horizons?.find(x => x.horizon === horizon)
      return h && h.samples > 0 ? Number(h.excessMeanPct.toFixed(2)) : null
    })

    chart.setOption({
      animation: false,
      grid: {left: 44, right: 16, top: 28, bottom: 26},
      tooltip: {
        trigger: 'axis',
        backgroundColor: pal.float,
        borderColor: pal.line,
        textStyle: {color: pal.fg, fontSize: 11},
      },
      legend: {
        top: 0,
        right: 8,
        itemWidth: 10,
        itemHeight: 8,
        textStyle: {color: pal.text, fontSize: 10.5},
      },
      xAxis: {
        type: 'category',
        data: labels,
        axisLine: {lineStyle: {color: pal.line}},
        axisLabel: {color: pal.faint, fontSize: 10.5},
      },
      yAxis: {
        type: 'value',
        splitLine: {lineStyle: {color: pal.grid}},
        axisLabel: {color: pal.faint, fontSize: 10.5, formatter: '{value}%'},
      },
      series: [
        {
          name: `${horizon}日均收益`,
          type: 'bar',
          barMaxWidth: 20,
          data: meanSeries.map(v =>
            v == null
              ? null
              : {
                  value: v,
                  itemStyle: {color: v >= 0 ? pal.up : pal.down},
                },
          ),
        },
        {
          name: '同期超额',
          type: 'line',
          smooth: true,
          symbolSize: 5,
          data: excessSeries,
          lineStyle: {color: pal.accent, width: 1.8},
          itemStyle: {color: pal.accent},
        },
      ],
    }, true)
  }, [chart, groups, horizon, themeVer])

  return (
    <div className="flex flex-col gap-1 rounded-panel border border-line bg-panel p-2.5">
      <div className="flex items-center justify-between text-[11.5px]">
        <span className="font-semibold text-fg">{title}</span>
        <span className="text-[10.5px] text-faint">口径：{horizon}日 T+1开盘</span>
      </div>
      {groups.length === 0 ? (
        <div className="flex h-[170px] items-center justify-center text-[11.5px] text-faint">
          当前窗口无分组统计样本
        </div>
      ) : (
        <div ref={hostRef} className="h-[175px] w-full" />
      )}
    </div>
  )
}

function toMiniBars(raw: KLineBar[] | null | undefined): MiniCandlePoint[] {
  if (!raw?.length) return []
  return raw
    .map(b => ({
      day: b.day,
      open: Number(b.open),
      high: Number(b.high),
      low: Number(b.low),
      close: Number(b.close),
      volume: Number(b.volume) || 0,
      preClose: Number(b.preClose) || undefined,
    }))
    .filter(b => Number.isFinite(b.open) && Number.isFinite(b.close))
}

function sliceSignalWindow(bars: MiniCandlePoint[], signalDate: string): {bars: MiniCandlePoint[]; outsideWindow: boolean} {
  if (!bars.length || !signalDate) return {bars: [], outsideWindow: false}
  const idx = bars.findIndex(b => b.day === signalDate)
  if (idx < 0) {
    return {bars: [], outsideWindow: true}
  }
  const start = Math.max(0, idx - 32)
  const end = Math.min(bars.length, idx + 16)
  return {bars: bars.slice(start, end), outsideWindow: false}
}

/** 视图 4：历史命中研究（byYear / bySignalDate ECharts + 1/3/5/10/20日分布 + 典型案例K线 + 诚实免责）。 */
export function ScreenerStudyView({
  study,
  studying,
  studyError,
  validation,
  onRunStudy,
  onJumpHit,
}: ScreenerStudyViewProps) {
  const [lookbackDays, setLookbackDays] = useState(120)
  const [cooldownDays, setCooldownDays] = useState(10)
  const [startDate, setStartDate] = useState('')
  const [endDate, setEndDate] = useState('')
  const [chartHorizon, setChartHorizon] = useState(5)
  const [sampleWindows, setSampleWindows] = useState<Record<string, {bars: MiniCandlePoint[]; outsideWindow: boolean}>>({})

  const sampleHits = useMemo(() => {
    const tradable = (study?.hits ?? []).filter(h => h.tradable && h.returns?.[String(chartHorizon)] !== undefined)
    if (!tradable.length) return []
    const sorted = [...tradable].sort(
      (a, b) => (b.returns?.[String(chartHorizon)] ?? 0) - (a.returns?.[String(chartHorizon)] ?? 0),
    )
    const picks: {id: string; tag: string; hit: StudyHitWire}[] = []
    picks.push({id: `best:${sorted[0].code}@${sorted[0].signalDate}`, tag: '最佳案例', hit: sorted[0]})
    if (sorted.length >= 3) {
      const mid = sorted[Math.floor(sorted.length / 2)]
      picks.push({id: `mid:${mid.code}@${mid.signalDate}`, tag: '中位案例', hit: mid})
    }
    if (sorted.length >= 2) {
      const worst = sorted[sorted.length - 1]
      picks.push({id: `worst:${worst.code}@${worst.signalDate}`, tag: '最差案例', hit: worst})
    }
    return picks
  }, [study, chartHorizon])

  useEffect(() => {
    if (!sampleHits.length) return
    let alive = true
    const be = backend()
    void Promise.all(
      sampleHits.map(async s => {
        try {
          const res = await be.GetStockKLineWithFallback(s.hit.code, s.hit.name, '101', 250, '1')
          if (!alive) return
          const win = sliceSignalWindow(toMiniBars(res?.data), s.hit.signalDate)
          setSampleWindows(prev => ({...prev, [s.id]: win}))
        } catch {
          // ignore
        }
      }),
    )
    return () => {
      alive = false
    }
  }, [sampleHits])

  const selectedHorizon = study?.horizons?.find(h => h.horizon === chartHorizon)
  const hasHorizonSamples = Boolean(selectedHorizon && selectedHorizon.samples > 0)

  const sampleCards: MiniKlineCardItem[] = sampleHits.map(({id, tag, hit}) => {
    const win = sampleWindows[id]
    return {
      id,
      code: hit.code,
      name: hit.name,
      price: hit.signalClose,
      changePct: hit.returns?.[String(chartHorizon)] ?? null,
      badge: tag,
      industry: `触发 ${hit.signalDate}`,
      keyBarDates: hit.keyBars ?? [{date: hit.signalDate, label: '信号日'}],
      bars: win?.bars,
      emptyText: win?.outsideWindow ? `信号日 ${hit.signalDate} 早于近250根K线窗口` : '暂无日K数据',
    }
  })

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {/* 研究参数条 */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-inner bg-panel/50 px-3 py-2 text-[11.5px]">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-faint">回看窗口</span>
          <div className="inline-flex gap-1">
            {[60, 120, 250, 500].map(d => (
              <button
                key={d}
                type="button"
                onClick={() => setLookbackDays(d)}
                className={cn(
                  'rounded-ctl border px-2 py-0.5 text-[11px]',
                  lookbackDays === d
                    ? 'border-sel-line bg-row-on font-medium text-fg'
                    : 'border-line bg-panel text-muted hover:bg-hover',
                )}
              >
                {d}日
              </button>
            ))}
          </div>

          <span className="ml-1 text-faint">冷却去重</span>
          <div className="inline-flex gap-1">
            {[1, 5, 10, 20].map(cd => (
              <button
                key={cd}
                type="button"
                onClick={() => setCooldownDays(cd)}
                className={cn(
                  'rounded-ctl border px-2 py-0.5 text-[11px]',
                  cooldownDays === cd
                    ? 'border-sel-line bg-row-on font-medium text-fg'
                    : 'border-line bg-panel text-muted hover:bg-hover',
                )}
              >
                {cd}日
              </button>
            ))}
          </div>

          <input
            type="date"
            value={startDate}
            onChange={e => setStartDate(e.target.value)}
            aria-label="研究开始日期"
            className="field num h-6 px-1.5 text-[11px]"
          />
          <span className="text-faint">至</span>
          <input
            type="date"
            value={endDate}
            onChange={e => setEndDate(e.target.value)}
            aria-label="研究结束日期"
            className="field num h-6 px-1.5 text-[11px]"
          />
        </div>

        <button
          type="button"
          disabled={studying || Boolean(validation && !validation.historyCompatible)}
          title={
            validation && !validation.historyCompatible
              ? '当前条件或排雷包含历史回放暂不支持的项，请先调整后再运行'
              : undefined
          }
          onClick={() =>
            onRunStudy({
              lookbackDays,
              cooldownDays,
              startDate: startDate || undefined,
              endDate: endDate || undefined,
            })
          }
          className="btn btn-pri inline-flex h-7 items-center gap-1.5 whitespace-nowrap px-3 text-[12px] disabled:cursor-not-allowed disabled:opacity-50"
        >
          <Play className="size-3.5 shrink-0" />
          <span>{studying ? '历史回放中…' : '运行同引擎历史验证'}</span>
        </button>
      </div>

      {/* 历史兼容性提示（来自 ValidateScreenSpecDraft） */}
      {validation && !validation.historyCompatible && validation.historyBlockers?.length ? (
        <div className="flex items-start gap-2 border-b border-warn/35 bg-warn-bg/50 px-3 py-2 text-[11.5px] text-warn">
          <AlertTriangle className="mt-0.5 size-4 shrink-0" />
          <div>
            <span className="font-semibold">当前条件或排雷暂不完全兼容历史回放：</span>
            <span>{validation.historyBlockers.join('；')}</span>
          </div>
        </div>
      ) : null}

      {studyError && (
        <div className="flex items-start gap-2 border-b border-warn/40 bg-warn-bg/60 px-3 py-2 text-[12px] text-warn">
          <AlertTriangle className="mt-0.5 size-4 shrink-0" />
          <span>历史验证失败：{studyError}</span>
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-auto p-3">
        {!study ? (
          <div className="flex h-56 flex-col items-center justify-center gap-2 text-center">
            <History className="size-7 text-faint" />
            <div className="text-[13px] font-medium text-fg">尚未运行历史命中研究</div>
            <div className="max-w-[440px] text-[11.5px] text-faint">
              点击右上角「运行同引擎历史验证」，按定点前复权 + T+1 开盘基准 + 一字板/停牌可买性过滤，检验这套条件在历史行情里的胜率、超额与跨年稳定性。
            </div>
          </div>
        ) : (
          <div className="flex flex-col gap-3">
            {/* 顶部 4 张 KPI 卡片 */}
            <div className="grid grid-cols-2 gap-2.5 @[900px]:grid-cols-4">
              <div className="rounded-panel border border-line bg-panel p-2.5">
                <div className="text-[11px] text-faint">可成交样本（去重 / 原始）</div>
                <div className="num mt-1 text-[17px] font-semibold text-fg">
                  {study.tradableSignals}
                  <span className="ml-1.5 text-[11.5px] font-normal text-muted">
                    / {study.dedupSignals} / {study.rawSignals}
                  </span>
                </div>
                <div className="mt-0.5 text-[10.5px] text-faint">
                  剔除不可买 {study.untradableCount} · 冷却 {study.cooldownDays}日
                </div>
              </div>

              <div className="rounded-panel border border-line bg-panel p-2.5">
                <div className="flex items-center justify-between text-[11px] text-faint">
                  <span>{chartHorizon}日上涨概率</span>
                  <div className="flex gap-1">
                    {[1, 3, 5, 10, 20].map(h => (
                      <button
                        key={h}
                        type="button"
                        onClick={() => setChartHorizon(h)}
                        className={cn(
                          'rounded-ctl px-1 text-[10px]',
                          chartHorizon === h ? 'bg-row-on font-medium text-fg ring-1 ring-inset ring-sel-line' : 'bg-tile text-muted',
                        )}
                      >
                        {h}d
                      </button>
                    ))}
                  </div>
                </div>
                <div className="num mt-1 text-[17px] font-semibold text-fg">
                  {hasHorizonSamples && selectedHorizon ? `${selectedHorizon.winRatePct.toFixed(1)}%` : '—'}
                </div>
                <div className="mt-0.5 text-[10.5px] text-faint">
                  {hasHorizonSamples && selectedHorizon
                    ? `盈利 ${selectedHorizon.winCount} / 有效 ${selectedHorizon.samples}`
                    : '该持有期暂无已满期样本'}
                </div>
              </div>

              <div className="rounded-panel border border-line bg-panel p-2.5">
                <div className="text-[11px] text-faint">{chartHorizon}日平均 / 中位收益</div>
                <div className={cn('num mt-1 text-[17px] font-semibold', hasHorizonSamples ? dirClass(selectedHorizon?.meanPct ?? null) : 'text-faint')}>
                  {hasHorizonSamples && selectedHorizon ? fmtPct(selectedHorizon.meanPct) : '—'}
                  <span className="ml-1.5 text-[12px] font-normal text-muted">
                    中位 {hasHorizonSamples && selectedHorizon ? fmtPct(selectedHorizon.medianPct) : '—'}
                  </span>
                </div>
                <div className="mt-0.5 num text-[10.5px] text-faint">
                  P10 {hasHorizonSamples && selectedHorizon ? fmtPct(selectedHorizon.p10Pct) : '—'} ~ P90 {hasHorizonSamples && selectedHorizon ? fmtPct(selectedHorizon.p90Pct) : '—'}
                </div>
              </div>

              <div className="rounded-panel border border-line bg-panel p-2.5">
                <div className="text-[11px] text-faint">{chartHorizon}日同期超额（相对等权全市场）</div>
                <div className={cn('num mt-1 text-[17px] font-semibold', hasHorizonSamples ? dirClass(selectedHorizon?.excessMeanPct ?? null) : 'text-faint')}>
                  {hasHorizonSamples && selectedHorizon ? fmtPct(selectedHorizon.excessMeanPct) : '—'}
                </div>
                <div className="mt-0.5 text-[10.5px] text-faint">
                  区间 {study.startDate} ~ {study.endDate}（{study.entryBenchmark}）
                </div>
              </div>
            </div>

            {study.warmupWarning && (
              <div className="rounded-ctl border border-warn/35 bg-warn-bg/45 px-3 py-1.5 text-[11.5px] text-warn">
                {study.warmupWarning}
              </div>
            )}

            {/* 跨年份 + 按信号日双 ECharts 柱图 */}
            <div className="grid gap-2.5 @[900px]:grid-cols-2">
              <StudyBarChart
                title="跨年份表现（检验牛熊稳定性）"
                groups={study.byYear ?? []}
                horizon={chartHorizon}
              />
              <StudyBarChart
                title="按信号日聚合表现（消除同日重叠相关性）"
                groups={study.bySignalDate ?? []}
                horizon={chartHorizon}
              />
            </div>

            {/* 各持仓周期收益矩阵表 */}
            <div className="overflow-x-auto rounded-panel border border-line bg-panel">
              <table className="tbl w-full border-collapse text-[12px]">
                <thead className="border-b border-line bg-tile/50 text-muted">
                  <tr>
                    <th className="px-3 py-1.5 text-left font-medium">持有周期</th>
                    <th className="px-3 py-1.5 text-right font-medium">有效样本</th>
                    <th className="px-3 py-1.5 text-right font-medium">胜率</th>
                    <th className="px-3 py-1.5 text-right font-medium">平均收益</th>
                    <th className="px-3 py-1.5 text-right font-medium">中位数</th>
                    <th className="px-3 py-1.5 text-right font-medium">P10</th>
                    <th className="px-3 py-1.5 text-right font-medium">P90</th>
                    <th className="px-3 py-1.5 text-right font-medium">全市场均益</th>
                    <th className="px-3 py-1.5 text-right font-medium">同期超额</th>
                  </tr>
                </thead>
                <tbody>
                  {study.horizons.map(h => {
                    const ok = h.samples > 0
                    return (
                      <tr key={h.horizon} className="border-b border-inner/60 last:border-b-0">
                        <td className="px-3 py-1.5 font-medium text-fg">T+{h.horizon}日</td>
                        <td className="num px-3 py-1.5 text-right text-muted">{h.samples}</td>
                        <td className="num px-3 py-1.5 text-right text-fg">{ok ? `${h.winRatePct.toFixed(1)}%` : '—'}</td>
                        <td className={cn('num px-3 py-1.5 text-right font-medium', ok ? dirClass(h.meanPct) : 'text-faint')}>
                          {ok ? fmtPct(h.meanPct) : '—'}
                        </td>
                        <td className={cn('num px-3 py-1.5 text-right', ok ? dirClass(h.medianPct) : 'text-faint')}>
                          {ok ? fmtPct(h.medianPct) : '—'}
                        </td>
                        <td className={cn('num px-3 py-1.5 text-right', ok ? dirClass(h.p10Pct) : 'text-faint')}>
                          {ok ? fmtPct(h.p10Pct) : '—'}
                        </td>
                        <td className={cn('num px-3 py-1.5 text-right', ok ? dirClass(h.p90Pct) : 'text-faint')}>
                          {ok ? fmtPct(h.p90Pct) : '—'}
                        </td>
                        <td className="num px-3 py-1.5 text-right text-muted">{ok ? fmtPct(h.marketMeanPct) : '—'}</td>
                        <td className={cn('num px-3 py-1.5 text-right font-semibold', ok ? dirClass(h.excessMeanPct) : 'text-faint')}>
                          {ok ? fmtPct(h.excessMeanPct) : '—'}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>

            {/* 典型案例 K 线抽样（最佳 / 中位 / 最差） */}
            {sampleCards.length > 0 && (
              <div className="flex flex-col gap-1.5">
                <div className="text-[12px] font-semibold text-fg">
                  案例图集（按 {chartHorizon} 日收益
                  {study.hitsTruncated ? `从当前返回的 ${study.hits.length} 条样本内` : ''}
                  抽样：最佳 / 中位 / 最差，单击跳转历史K线）
                </div>
                <MiniKlineWall
                  items={sampleCards}
                  minCardWidth={240}
                  onPick={card => {
                    const hit = sampleHits.find(s => s.id === card.id)?.hit
                    if (hit) onJumpHit(hit.code, hit.name, hit.signalDate)
                  }}
                />
              </div>
            )}

            {/* 历史命中明细表 */}
            <div className="overflow-x-auto rounded-panel border border-line bg-panel">
              <div className="flex items-center justify-between border-b border-line px-3 py-1.5 text-[11.5px]">
                <span className="font-semibold text-fg">历史触发明细（点击行定位至当日K线）</span>
                <span className="num text-faint">展示 {study.hits.length} 条{study.hitsTruncated ? '（已截断）' : ''}</span>
              </div>
              <table className="tbl w-full border-collapse text-[11.5px]">
                <thead className="border-b border-inner bg-tile/40 text-muted">
                  <tr>
                    <th className="px-2.5 py-1.5 text-left font-medium">标的</th>
                    <th className="px-2.5 py-1.5 text-left font-medium">信号日</th>
                    <th className="px-2.5 py-1.5 text-right font-medium">信号收盘</th>
                    <th className="px-2.5 py-1.5 text-right font-medium">T+1</th>
                    <th className="px-2.5 py-1.5 text-right font-medium">T+5</th>
                    <th className="px-2.5 py-1.5 text-right font-medium">T+10</th>
                    <th className="px-2.5 py-1.5 text-left font-medium">成交状态</th>
                  </tr>
                </thead>
                <tbody>
                  {study.hits.slice(0, 50).map((hit, idx) => (
                    <tr
                      key={`${hit.code}-${hit.signalDate}-${idx}`}
                      onClick={() => onJumpHit(hit.code, hit.name, hit.signalDate)}
                      className="cursor-pointer border-b border-inner/50 hover:bg-hover/60"
                    >
                      <td className="px-2.5 py-1.5 font-medium text-fg">
                        {hit.name} <span className="num text-faint">{hit.code.replace(/^(sh|sz|bj)/i, '')}</span>
                      </td>
                      <td className="num px-2.5 py-1.5 text-muted">{hit.signalDate}</td>
                      <td className="num px-2.5 py-1.5 text-right text-fg">{hit.signalClose.toFixed(2)}</td>
                      <td className={cn('num px-2.5 py-1.5 text-right', dirClass(hit.returns?.['1'] ?? null))}>
                        {hit.returns?.['1'] != null ? fmtPct(hit.returns['1']) : '—'}
                      </td>
                      <td className={cn('num px-2.5 py-1.5 text-right font-medium', dirClass(hit.returns?.['5'] ?? null))}>
                        {hit.returns?.['5'] != null ? fmtPct(hit.returns['5']) : '—'}
                      </td>
                      <td className={cn('num px-2.5 py-1.5 text-right', dirClass(hit.returns?.['10'] ?? null))}>
                        {hit.returns?.['10'] != null ? fmtPct(hit.returns['10']) : '—'}
                      </td>
                      <td className="px-2.5 py-1.5">
                        {hit.tradable ? (
                          <span className="text-up">可买</span>
                        ) : (
                          <span className="text-warn">{hit.untradableReason || '不可成交'}</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            {/* 固定诚实口径声明 */}
            <div className="rounded-ctl border border-inner bg-tile/40 px-3 py-2 text-[11px] leading-relaxed text-faint">
              统计说明：历史回放采用定点前复权与 T+1 开盘价基准，未扣除佣金、印花税与冲击滑点；同日多股触发存在横截面相关性，非独立样本；历史分布仅用于验证条件有效性，不构成未来收益承诺。
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
