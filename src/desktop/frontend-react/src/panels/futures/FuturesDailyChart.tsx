import {useEffect, useMemo, useRef, useState, type ReactNode} from 'react'
import {CandlestickSeries, ColorType, createChart, type IChartApi, type ISeriesApi, type MouseEventParams, type Time} from 'lightweight-charts'
import {chartPalette} from '../../lib/chartTheme'
import {cn} from '../../lib/cn'
import {fmtPrice} from '../../lib/format'
import {MeterBar} from '../../views/Bars'
import {QuoteHeadline} from '../../views/QuoteHeadline'
import {calcRangePosition} from '../crossContext/model'
import type {DailyBar} from './projection'

export interface FuturesDailyReading {
  bar: DailyBar
  changePct: number | null
  digits: number
}

interface FuturesDailyChartProps {
  code: string
  bars: readonly DailyBar[]
  name?: string
  fill?: boolean
  stale?: boolean
  slots?: {
    contractPicker?: ReactNode
    readingContext?: (reading: FuturesDailyReading) => ReactNode
    details?: ReactNode
    plot?: (plot: ReactNode) => ReactNode
  }
}

function barDigits(bar?: DailyBar | null): number {
  if (!bar) return 2
  return [bar.open, bar.high, bar.low, bar.close]
    .some(value => Math.abs(value * 100 - Math.round(value * 100)) > 1e-4) ? 4 : 2
}

function FuturesCandles({bars, code, fill, onHoverDate}: {
  bars: readonly DailyBar[]
  code: string
  fill: boolean
  onHoverDate: (date: string | null) => void
}) {
  const target = useRef<HTMLDivElement>(null)
  const chartRef = useRef<IChartApi | null>(null)
  const seriesRef = useRef<ISeriesApi<'Candlestick'> | null>(null)

  useEffect(() => {
    if (!target.current) return
    const palette = chartPalette()
    const crosshairLabelBg = palette.dark ? '#303136' : '#27272a'
    const chart = createChart(target.current, {
      autoSize: true,
      hoveredSeriesOnTop: false,
      layout: {background: {type: ColorType.Solid, color: palette.panel}, textColor: palette.text},
      grid: {vertLines: {color: palette.grid}, horzLines: {color: palette.grid}},
      crosshair: {
        vertLine: {labelBackgroundColor: crosshairLabelBg},
        horzLine: {labelBackgroundColor: crosshairLabelBg},
      },
      rightPriceScale: {borderColor: palette.line},
      timeScale: {borderColor: palette.line, timeVisible: false},
      localization: {locale: 'zh-CN', dateFormat: 'yyyy-MM-dd'},
    })
    const candles = chart.addSeries(CandlestickSeries, {
      upColor: palette.up,
      downColor: palette.down,
      wickUpColor: palette.up,
      wickDownColor: palette.down,
      borderVisible: false,
    })
    chartRef.current = chart
    seriesRef.current = candles

    const onMove = ({time, point}: MouseEventParams<Time>) => {
      const date = typeof time === 'string' ? time : typeof time === 'object'
        ? `${time.year}-${String(time.month).padStart(2, '0')}-${String(time.day).padStart(2, '0')}`
        : null
      onHoverDate(point ? date : null)
    }
    chart.subscribeCrosshairMove(onMove)

    const updatePalette = () => {
      const next = chartPalette()
      const nextLabelBg = next.dark ? '#303136' : '#27272a'
      chart.applyOptions({
        layout: {background: {type: ColorType.Solid, color: next.panel}, textColor: next.text},
        grid: {vertLines: {color: next.grid}, horzLines: {color: next.grid}},
        crosshair: {
          vertLine: {labelBackgroundColor: nextLabelBg},
          horzLine: {labelBackgroundColor: nextLabelBg},
        },
        rightPriceScale: {borderColor: next.line},
        timeScale: {borderColor: next.line},
      })
      candles.applyOptions({upColor: next.up, downColor: next.down, wickUpColor: next.up, wickDownColor: next.down})
    }
    const observer = new MutationObserver(updatePalette)
    observer.observe(document.documentElement, {attributes: true, attributeFilter: ['data-theme', 'data-updown', 'data-palette']})
    return () => {
      observer.disconnect()
      chart.unsubscribeCrosshairMove(onMove)
      chart.remove()
      chartRef.current = null
      seriesRef.current = null
    }
  }, [onHoverDate])

  useEffect(() => {
    const chart = chartRef.current
    const candles = seriesRef.current
    if (!chart || !candles) return
    const visible = chart.timeScale().getVisibleLogicalRange()
    candles.setData(bars.map(({date, ...prices}) => ({time: date, ...prices})))
    chart.timeScale().setVisibleLogicalRange(visible ?? {from: Math.max(0, bars.length - 90), to: bars.length + 3})
  }, [bars])

  return <div ref={target} className={cn('min-h-0', fill ? 'flex-1' : 'h-64 flex-none')} aria-label={code + ' 日 K 图'} role="img" />
}

export function FuturesDailyChart({code, bars, name = code, fill = false, stale = false, slots}: FuturesDailyChartProps) {
  const [hoverDate, setHoverDate] = useState<string | null>(null)
  const last = bars.at(-1) ?? null
  const hovered = hoverDate ? bars.find(bar => bar.date === hoverDate) ?? null : null
  const active = hovered ?? last
  const activeIndex = active ? bars.indexOf(active) : -1
  const previous = activeIndex > 0 ? bars[activeIndex - 1].close : active?.open
  const changePct = active && previous != null && previous > 0 ? (active.close / previous - 1) * 100 : null
  const digits = useMemo(() => bars.some(bar => barDigits(bar) > 2) ? 4 : 2, [bars])
  const range = useMemo(() => calcRangePosition(bars, 60, active?.close), [bars, active?.close])
  const plot = bars.length
    ? <FuturesCandles key={code} bars={bars} code={code} fill={fill} onHoverDate={setHoverDate} />
    : <div className="flex min-h-24 flex-1 items-center justify-center px-3.5 text-[12px] text-muted">暂无日 K 记录</div>

  return (
    <section aria-label="期货日 K" className={cn('@container flex min-w-0 flex-col', fill ? 'flex-1' : '')}>
      {/* 固定两行定高头部：鼠标悬停历史 K 线时「期现对照」显隐绝不引起换行或画布高度跳动 */}
      <div className="flex flex-none flex-col gap-1 border-b border-row-line/70 px-3.5 py-1.5">
        <div className="flex h-[24px] min-w-0 flex-nowrap items-center justify-between gap-2 overflow-hidden">
          <div className="flex min-w-0 flex-nowrap items-baseline gap-2 overflow-hidden">
            {slots?.contractPicker}
            <div className={cn('flex-none items-baseline gap-1.5 whitespace-nowrap', slots?.contractPicker ? 'hidden @min-[460px]:inline-flex' : 'inline-flex')}>
              <span className="text-[12.5px] font-semibold text-fg">{name} 日 K</span>
              <span className="num text-[11px] text-faint">{code}</span>
            </div>
            {active && (
              <QuoteHeadline price={active.close} changePct={changePct} digits={digits} density="compact" />
            )}
            {active && (
              <span className={cn(
                'num flex-none rounded px-1.5 py-px text-center text-[11px] whitespace-nowrap',
                stale ? 'min-w-[15ch]' : 'min-w-[11ch]',
                hovered ? 'bg-row-on font-medium text-accent' : stale ? 'font-medium text-warn' : 'text-faint',
              )}>{stale && !hovered ? `旧图 · ${active.date}` : active.date}</span>
            )}
          </div>
          <div className="flex flex-none items-center gap-1.5 whitespace-nowrap">
            {active && slots?.readingContext?.({bar: active, changePct, digits})}
          </div>
        </div>

        <div className="flex h-[18px] min-w-0 flex-nowrap items-center justify-between gap-2 overflow-hidden text-[11px] text-muted">
          <div className="flex min-w-0 flex-nowrap items-center gap-x-2.5 overflow-hidden whitespace-nowrap">
            {range && (
              <span className="hidden items-center gap-1.5 @min-[500px]:inline-flex"
                title={`近 ${range.samples} 日高低区间：${fmtPrice(range.low, digits)} – ${fmtPrice(range.high, digits)}`}>
                <span>60日位</span>
                <MeterBar className="h-[5px] w-11 rounded-full" value={range.pct} max={100} minVisible={2} fillClass="bg-accent/75" />
                <b className="num font-normal text-fg">{range.pct}%</b>
              </span>
            )}
            {active && (
              <div className="flex items-baseline gap-2 whitespace-nowrap">
                <span>开 <b className="num font-normal text-fg">{fmtPrice(active.open, digits)}</b></span>
                <span>高 <b className="num font-normal text-up">{fmtPrice(active.high, digits)}</b></span>
                <span>低 <b className="num font-normal text-down">{fmtPrice(active.low, digits)}</b></span>
              </div>
            )}
          </div>
          <div className="flex-none whitespace-nowrap">
            {slots?.details}
          </div>
        </div>
      </div>
      {slots?.plot ? slots.plot(plot) : plot}
    </section>
  )
}
