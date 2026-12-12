import {useEffect, useRef, useState} from 'react'
import {cn} from '../../lib/cn'

// 实时对比度采样卡：将任意 CSS 语义色（hex / rgb / color-mix）在离屏 1×1 画布上合成并计算 WCAG 2.x 对比度，
// 主题与涨跌色切换时自动重算，正文对比度低于 4.5:1 自动标示警示色。

function toRgb(color: string, backdrop = '#ffffff'): [number, number, number] | null {
  if (typeof document === 'undefined') return null
  const canvas = document.createElement('canvas')
  canvas.width = 1
  canvas.height = 1
  const ctx = canvas.getContext('2d', {willReadFrequently: true})
  if (!ctx) return null
  ctx.fillStyle = backdrop
  ctx.fillRect(0, 0, 1, 1)
  ctx.fillStyle = color
  ctx.fillRect(0, 0, 1, 1)
  const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data
  return [r, g, b]
}

function toHex([r, g, b]: [number, number, number]): string {
  return `#${[r, g, b].map(v => v.toString(16).padStart(2, '0')).join('')}`
}

function luminance([r, g, b]: [number, number, number]): number {
  const [R, G, B] = [r, g, b].map(v => {
    const s = v / 255
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * R + 0.7152 * G + 0.0722 * B
}

function contrastRatio(a: [number, number, number], b: [number, number, number]): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

export function ColorPair({
  name,
  background,
  foreground,
  note,
  className,
}: {
  name: string
  background: string
  foreground: string
  note?: string
  className?: string
}) {
  const sampleRef = useRef<HTMLDivElement>(null)
  const [info, setInfo] = useState<{ratio: number; bgHex: string; fgHex: string} | null>(null)

  useEffect(() => {
    const el = sampleRef.current
    if (!el) return
    const measure = () => {
      const style = getComputedStyle(el)
      const pageBg = getComputedStyle(document.body).backgroundColor || '#ffffff'
      const bg = toRgb(style.backgroundColor, pageBg)
      if (!bg) return
      const bgHex = toHex(bg)
      const fg = toRgb(style.color, bgHex)
      if (!fg) return
      setInfo({ratio: contrastRatio(bg, fg), bgHex, fgHex: toHex(fg)})
    }
    measure()
    const observer = new MutationObserver(measure)
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme', 'data-updown', 'class', 'style'],
    })
    return () => observer.disconnect()
  }, [background, foreground])

  const level = !info
    ? ''
    : info.ratio >= 7
      ? 'AAA'
      : info.ratio >= 4.5
        ? 'AA'
        : info.ratio >= 3
          ? 'AA Large'
          : 'Fail'
  const belowBodyFloor = info != null && info.ratio < 4.5

  return (
    <div className={cn('flex min-w-0 flex-col overflow-hidden rounded-[10px] bg-tile/55', className)}>
      <div
        ref={sampleRef}
        style={{backgroundColor: `var(--${background})`, color: `var(--${foreground})`}}
        className="flex h-16 items-end justify-between gap-2 px-3 py-2.5"
      >
        <span className="text-[18px] leading-none font-semibold">Aa</span>
        {info && (
          <span
            className={cn(
              'num rounded-full border border-current/25 px-1.5 py-0.5 text-[11px] leading-none font-medium',
              belowBodyFloor && 'bg-warn-bg text-warn border-warn/40',
            )}
          >
            {info.ratio.toFixed(2)} {level}
          </span>
        )}
      </div>
      <div className="flex flex-col gap-0.5 bg-tile/40 px-3 py-2 text-[11px]">
        <div className="flex items-baseline justify-between gap-2">
          <span className="truncate font-medium text-fg">{name}</span>
          {info && <span className="num flex-none text-faint">{info.fgHex} / {info.bgHex}</span>}
        </div>
        <span className="num truncate text-muted">--{background} · --{foreground}</span>
        {note && <span className="truncate text-faint">{note}</span>}
      </div>
    </div>
  )
}
