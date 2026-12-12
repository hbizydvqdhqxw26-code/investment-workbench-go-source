import {memo, useId, useMemo} from 'react'
import {cn} from '../lib/cn'
import {dirClass, fmtPct} from '../lib/format'

export interface MiniCandlePoint {
  day: string
  open: number
  high: number
  low: number
  close: number
  volume: number
  preClose?: number
}

export interface MiniKlineCardItem {
  id?: string
  code: string
  name: string
  price?: number | null
  changePct?: number | null
  turnover?: number | null
  board?: string
  industry?: string
  limitUp?: boolean
  badge?: string
  reasons?: string[]
  keyBarDates?: {date: string; label: string}[]
  bars?: MiniCandlePoint[]
  emptyText?: string
  loading?: boolean
}

export interface MiniKlineWallProps {
  items: MiniKlineCardItem[]
  activeCode?: string
  onPick?: (item: MiniKlineCardItem) => void
  onDoubleClick?: (item: MiniKlineCardItem) => void
  minCardWidth?: number
  /** 显式列数：按虚拟分块行数铺满整行宽度，避免宽屏下 auto-fill 预留空列 */
  columns?: number
  className?: string
}

const EMPTY_BARS: readonly MiniCandlePoint[] = []

function calcMaLine(bars: readonly MiniCandlePoint[], period: number): (number | null)[] {
  const out: (number | null)[] = new Array(bars.length).fill(null)
  let sum = 0
  for (let i = 0; i < bars.length; i++) {
    sum += bars[i].close
    if (i >= period) sum -= bars[i - period].close
    if (i >= period - 1) out[i] = sum / period
  }
  return out
}

interface MiniCandlestickSvgProps {
  bars: readonly MiniCandlePoint[]
  keyDates?: {date: string; label: string}[]
  emptyText?: string
  loading?: boolean
}

/** 纯 SVG + React.memo 微 K 线：归一化 viewBox 零 ResizeObserver 开销，底部 36% 留给量柱，支持关键K标点。 */
export const MiniCandlestickSvg = memo(function MiniCandlestickSvg({
  bars,
  keyDates,
  emptyText = '暂无日K数据',
  loading,
}: MiniCandlestickSvgProps) {
  const clipId = useId()

  const geom = useMemo(() => {
    const slice = bars.length > 48 ? bars.slice(-48) : bars
    if (!slice.length) return null

    let minP = Infinity
    let maxP = -Infinity
    let maxV = 0
    for (const b of slice) {
      if (Number.isFinite(b.low) && b.low < minP) minP = b.low
      if (Number.isFinite(b.high) && b.high > maxP) maxP = b.high
      if (Number.isFinite(b.volume) && b.volume > maxV) maxV = b.volume
    }
    if (!Number.isFinite(minP) || !Number.isFinite(maxP)) return null
    const pSpan = maxP - minP || Math.max(maxP * 0.02, 0.01)
    const padMin = minP - pSpan * 0.06
    const padMax = maxP + pSpan * 0.08
    const padSpan = padMax - padMin || 1

    const W = 100
    const H = 56
    const priceTop = 3
    const priceBottom = 36
    const volTop = 39
    const volBottom = 55
    const n = slice.length
    const step = W / Math.max(n, 1)
    const bodyW = Math.max(0.75, Math.min(2.4, step * 0.66))

    const yPrice = (p: number) => priceBottom - ((p - padMin) / padSpan) * (priceBottom - priceTop)
    const ma5 = calcMaLine(slice, 5)
    const ma20 = calcMaLine(slice, 20)

    const keySet = new Map<string, string>()
    for (const kb of keyDates ?? []) {
      if (kb.date) keySet.set(kb.date, kb.label)
    }

    const candles = slice.map((b, i) => {
      const cx = i * step + step * 0.5
      const prev = i > 0 ? slice[i - 1].close : (b.preClose ?? b.open)
      // 一字涨跌停（open === close）按 prevClose 判涨跌色
      const isUp = Math.abs(b.close - b.open) < 1e-6 ? b.close >= prev : b.close >= b.open
      const yH = yPrice(b.high)
      const yL = yPrice(b.low)
      const yO = yPrice(b.open)
      const yC = yPrice(b.close)
      const top = Math.min(yO, yC)
      const h = Math.max(0.8, Math.abs(yC - yO))
      const vRatio = maxV > 0 ? Math.max(0, b.volume) / maxV : 0
      const vH = Math.max(1.2, vRatio * (volBottom - volTop))
      const keyLabel = keySet.get(b.day)
      return {
        day: b.day,
        cx,
        bodyX: cx - bodyW / 2,
        bodyW,
        top,
        h,
        yH,
        yL,
        volY: volBottom - vH,
        volH: vH,
        isUp,
        keyLabel,
      }
    })

    const buildPath = (arr: (number | null)[]) => {
      let d = ''
      let started = false
      for (let i = 0; i < arr.length; i++) {
        const v = arr[i]
        if (v == null || !Number.isFinite(v)) {
          started = false
          continue
        }
        const x = (i * step + step * 0.5).toFixed(2)
        const y = yPrice(v).toFixed(2)
        d += `${started ? 'L' : 'M'}${x},${y}`
        started = true
      }
      return d
    }

    return {
      candles,
      ma5Path: buildPath(ma5),
      ma20Path: buildPath(ma20),
      priceBottom,
      volTop,
      H,
    }
  }, [bars, keyDates])

  if (loading && !geom) {
    return (
      <div className="flex h-[108px] w-full items-center justify-center rounded-ctl bg-tile/60 text-[11px] text-faint">
        加载日K…
      </div>
    )
  }

  if (!geom) {
    return (
      <div className="wb-hatch flex h-[108px] w-full items-center justify-center rounded-ctl border border-inner text-[11px] text-faint">
        {emptyText}
      </div>
    )
  }

  return (
    <svg
      viewBox="0 0 100 56"
      preserveAspectRatio="none"
      className="block h-[108px] w-full select-none"
      aria-hidden="true"
    >
      <defs>
        <clipPath id={clipId}>
          <rect x="0" y="0" width="100" height="56" />
        </clipPath>
      </defs>
      <g clipPath={`url(#${clipId})`}>
        <line
          x1="0"
          y1={geom.volTop - 1.5}
          x2="100"
          y2={geom.volTop - 1.5}
          stroke="var(--inner)"
          strokeWidth="1"
          vectorEffect="non-scaling-stroke"
        />
        {geom.candles.map(c => (
          <g key={c.day}>
            {c.keyLabel && (
              <rect
                x={c.bodyX - c.bodyW * 0.6}
                y={1}
                width={c.bodyW * 2.2}
                height={geom.priceBottom}
                fill="var(--accent)"
                opacity="0.14"
              />
            )}
            <line
              x1={c.cx}
              y1={c.yH}
              x2={c.cx}
              y2={c.yL}
              stroke={c.isUp ? 'var(--up)' : 'var(--down)'}
              strokeWidth="1"
              vectorEffect="non-scaling-stroke"
            />
            <rect
              x={c.bodyX}
              y={c.top}
              width={c.bodyW}
              height={c.h}
              fill={c.isUp ? 'var(--up)' : 'var(--down)'}
            />
            <rect
              x={c.bodyX}
              y={c.volY}
              width={c.bodyW}
              height={c.volH}
              fill={c.isUp ? 'var(--up)' : 'var(--down)'}
              opacity="0.34"
            />
            {c.keyLabel && (
              <circle cx={c.cx} cy={Math.max(2.2, c.yH - 1.6)} r="1.2" fill="var(--accent)" />
            )}
          </g>
        ))}
        {geom.ma5Path && (
          <path
            d={geom.ma5Path}
            fill="none"
            stroke="var(--chart-sc-ma5)"
            strokeWidth="1"
            vectorEffect="non-scaling-stroke"
            opacity="0.78"
          />
        )}
        {geom.ma20Path && (
          <path
            d={geom.ma20Path}
            fill="none"
            stroke="var(--chart-sc-ma10)"
            strokeWidth="1"
            vectorEffect="non-scaling-stroke"
            opacity="0.68"
          />
        )}
      </g>
    </svg>
  )
})

const MiniKlineCard = memo(function MiniKlineCard({
  item,
  active,
  onPick,
  onDoubleClick,
}: {
  item: MiniKlineCardItem
  active: boolean
  onPick?: (item: MiniKlineCardItem) => void
  onDoubleClick?: (item: MiniKlineCardItem) => void
}) {
  const shortCode = item.code.replace(/^(sh|sz|bj)/i, '')
  return (
    <div
      role="button"
      tabIndex={0}
      data-superchart-code={item.code}
      data-superchart-name={item.name}
      onClick={() => onPick?.(item)}
      onDoubleClick={() => onDoubleClick?.(item)}
      onKeyDown={e => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault()
          onPick?.(item)
        }
      }}
      className={cn(
        'group flex cursor-pointer flex-col gap-1.5 rounded-panel border p-2.5 text-left transition-colors outline-none',
        active
          ? 'border-sel-line bg-row-on ring-1 ring-inset ring-sel-line'
          : 'border-line bg-panel hover:border-field-line hover:bg-hover/50',
      )}
    >
      <div className="flex items-baseline justify-between gap-2">
        <div className="flex min-w-0 items-baseline gap-1.5">
          <span className="truncate text-[12.5px] font-semibold text-fg">{item.name}</span>
          <span className="num shrink-0 text-[10.5px] text-faint">{shortCode}</span>
        </div>
        <div className="flex shrink-0 items-baseline gap-1.5">
          <span className="num text-[11.5px] text-muted">
            {item.price != null ? item.price.toFixed(2) : '—'}
          </span>
          <span className={cn('num text-[12px] font-semibold', dirClass(item.changePct ?? null))}>
            {fmtPct(item.changePct ?? null)}
          </span>
        </div>
      </div>

      <MiniCandlestickSvg
        bars={item.bars ?? EMPTY_BARS}
        keyDates={item.keyBarDates}
        emptyText={item.emptyText}
        loading={item.loading}
      />

      <div className="flex h-5 items-center justify-between gap-1.5 overflow-hidden text-[10.5px]">
        <div className="flex min-w-0 items-center gap-1 overflow-hidden whitespace-nowrap">
          {item.badge && (
            <span
              className={cn(
                'shrink-0 rounded-ctl px-1.5 py-0.5 font-medium',
                item.limitUp ? 'bg-up-bg text-up' : 'bg-seg text-muted',
              )}
            >
              {item.badge}
            </span>
          )}
          {item.industry && (
            <span className="shrink-0 rounded-ctl bg-tile px-1.5 py-0.5 text-muted">
              {item.industry}
            </span>
          )}
          {item.reasons?.slice(0, 1).map(r => (
            <span key={r} className="min-w-0 truncate rounded-ctl border border-line px-1.5 py-0.5 text-faint">
              {r}
            </span>
          ))}
        </div>
        {item.turnover != null && (
          <span className="num shrink-0 whitespace-nowrap text-faint">换 {item.turnover.toFixed(1)}%</span>
        )}
      </div>
    </div>
  )
})

/** 无业务状态的 9–12 宫格迷你 K 线墙（views/ 层纯展示组件）。 */
export function MiniKlineWall({
  items,
  activeCode,
  onPick,
  onDoubleClick,
  minCardWidth = 248,
  columns,
  className,
}: MiniKlineWallProps) {
  return (
    <div
      className={cn('grid gap-2.5', className)}
      style={{
        gridTemplateColumns: columns
          ? `repeat(${Math.max(1, columns)}, minmax(0, 1fr))`
          : `repeat(auto-fill, minmax(${minCardWidth}px, 1fr))`,
      }}
    >
      {items.map(item => (
        <MiniKlineCard
          key={item.id ?? item.code}
          item={item}
          active={Boolean(activeCode && activeCode.toLowerCase() === item.code.toLowerCase())}
          onPick={onPick}
          onDoubleClick={onDoubleClick}
        />
      ))}
    </div>
  )
}
