import {useState} from 'react'
import {cn} from '../lib/cn'
import {linePath, SESSION_MINUTES, spreadLabels, symmetricDomain, zeroY, type SeriesPoint} from './series'

// ⑬ 强调式线族（《看板信息架构》第四节）：多条累计线放在同一把尺子上，只给前后几名上色、其余灰色，
// 末端写名字；悬停任一条（线或名字）才把它提亮。解决「25 条线挤在一张图里颜色分不清」。
// 只管画法：哪几条强调、用什么色由调用方给（emphasis 里的 cls）。

export interface EmphasisLine {
  key: string
  label: string
  points: readonly SeriesPoint[]
  /** 强调色（text-* 类）；不给就是灰色背景线 */
  cls?: string
}

const W = 480

export function EmphasisLines({
  lines,
  height = 180,
  format,
  onPick,
  onOpen,
  className,
}: {
  lines: readonly EmphasisLine[]
  height?: number
  format: (v: number) => string
  onPick?: (key: string) => void
  onOpen?: (key: string) => void
  className?: string
}) {
  const [hover, setHover] = useState<string | null>(null)
  const H = height
  const {lo, hi} = symmetricDomain(lines.flatMap(l => l.points.map(p => p.y)), 1)
  const ends = lines.map(l => {
    const last = [...l.points].reverse().find(p => p.y != null) ?? null
    return {key: l.key, y: last ? H - ((Math.min(hi, Math.max(lo, last.y as number)) - lo) / (hi - lo)) * H : null, v: last?.y ?? null}
  })
  const labelled = lines.filter((l, i) => (l.cls || l.key === hover) && ends[i].y != null)
  const spread = spreadLabels(labelled.map(l => ends[lines.indexOf(l)].y as number), H, 13)
  // 背景线先画、强调线后画，悬停的最后画（压在最上面）
  const order = [...lines].sort((a, b) => Number(!!a.cls) - Number(!!b.cls) || Number(a.key === hover) - Number(b.key === hover))
  return (
    <div className={cn('relative flex min-w-0', className)} style={{height: H}}>
      <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="block h-full min-w-0 flex-1" onMouseLeave={() => setHover(null)}>
        <line x1="0" x2={W} y1={zeroY(H, lo, hi)} y2={zeroY(H, lo, hi)} className="stroke-[var(--line)]" strokeWidth="1" vectorEffect="non-scaling-stroke" />
        <line x1={W / 2} x2={W / 2} y1="0" y2={H} className="stroke-[var(--inner-line)]" strokeWidth="1" vectorEffect="non-scaling-stroke" strokeDasharray="2 3" />
        {order.map(l => {
          const d = linePath(l.points, W, H, lo, hi, SESSION_MINUTES)
          if (!d) return null
          const on = hover === l.key
          const dim = hover != null && !on
          return (
            <g key={l.key} className={l.cls ?? 'text-[var(--line)]'} onMouseEnter={() => setHover(l.key)}
              onClick={onPick ? () => onPick(l.key) : undefined} onDoubleClick={onOpen ? () => onOpen(l.key) : undefined}
              style={{cursor: onPick || onOpen ? 'pointer' : undefined}}>
              <title>{`${l.label} ${format([...l.points].reverse().find(p => p.y != null)?.y ?? 0)}`}</title>
              <path d={d} fill="none" stroke="transparent" strokeWidth="8" vectorEffect="non-scaling-stroke" />
              <path d={d} fill="none" stroke="currentColor" strokeWidth={on ? 2.2 : l.cls ? 1.5 : 1} opacity={dim ? 0.25 : 1} vectorEffect="non-scaling-stroke" />
            </g>
          )
        })}
      </svg>
      <div className="relative w-[78px] flex-none">
        {labelled.map((l, k) => {
          const v = ends[lines.indexOf(l)].v
          return (
            <button
              key={l.key}
              type="button"
              className={cn('absolute left-1 right-0 flex -translate-y-1/2 items-baseline gap-1 truncate text-left text-[10.5px] leading-[12px]', l.cls ?? 'text-muted', hover === l.key && 'font-semibold')}
              style={{top: spread[k]}}
              onMouseEnter={() => setHover(l.key)}
              onMouseLeave={() => setHover(null)}
              onClick={onPick ? () => onPick(l.key) : undefined}
              onDoubleClick={onOpen ? () => onOpen(l.key) : undefined}
              title={`${l.label} ${v == null ? '—' : format(v)}`}
            >
              <span className="min-w-0 truncate">{l.label}</span>
            </button>
          )
        })}
      </div>
    </div>
  )
}
