import {AlertCircle} from 'lucide-react'
import type {ScreenerUnknownItemWire} from '../../../core/screenerWire'
import {cn} from '../../../lib/cn'
import {PopoverPanel} from '../../../ui/HoverCard'

export interface UnknownItemsPopoverProps {
  count: number
  items?: readonly ScreenerUnknownItemWire[]
  label: string
  heading: string
  compact?: boolean
  align?: 'start' | 'end'
  className?: string
  onOpenStock?: (code: string, name: string) => void
}

export function UnknownItemsPopover({
  count,
  items,
  label,
  heading,
  compact = false,
  align = 'start',
  className,
  onOpenStock,
}: UnknownItemsPopoverProps) {
  const list = items ?? []
  const grouped = new Map<string, number>()
  for (const it of list) {
    const k = it.reason || it.fieldLabel || '数据缺失'
    grouped.set(k, (grouped.get(k) ?? 0) + 1)
  }

  return (
    <PopoverPanel
      ariaLabel={heading}
      align={align}
      width={360}
      trigger={({open, toggle, ref}) => (
        <button
          ref={ref}
          type="button"
          aria-expanded={open}
          onClick={e => {
            e.stopPropagation()
            toggle()
          }}
          title={`点击查看 ${count} 只缺数/未知标的明细`}
          className={cn(
            'inline-flex cursor-pointer items-center gap-0.5 rounded-[5px] bg-warn-bg text-[11px] text-warn transition-colors hover:bg-warn/20',
            compact ? 'px-1 py-0' : 'rounded-ctl px-1.5 py-0.5',
            open && 'ring-1 ring-warn/50',
            className,
          )}
        >
          <AlertCircle className="size-3 shrink-0" />
          <span className="num whitespace-nowrap">{label}</span>
        </button>
      )}
    >
      {close => (
        <div className="flex flex-col gap-2 text-[11.5px]">
          <div className="flex items-center justify-between gap-2 border-b border-inner pb-1.5">
            <span className="font-semibold text-fg">{heading}</span>
            <span className="num text-[11px] text-warn">共 {count} 只</span>
          </div>

          {grouped.size > 0 && (
            <div className="flex flex-wrap gap-1">
              {Array.from(grouped.entries()).slice(0, 4).map(([reason, n]) => (
                <span key={reason} className="rounded bg-warn-bg px-1.5 py-0.5 text-[10.5px] text-warn">
                  {reason} ({n})
                </span>
              ))}
            </div>
          )}

          {list.length === 0 ? (
            <div className="py-2 text-muted">
              当前结果共有 {count} 只标的因前置排雷或条件指标缺数被记为「未知」，暂未返回逐股明细。
            </div>
          ) : (
            <ul className="flex max-h-[260px] flex-col gap-1 overflow-y-auto pr-0.5">
              {list.map((it, idx) => (
                <li
                  key={`${it.code}-${it.field ?? ''}-${idx}`}
                  className="flex items-start justify-between gap-2 rounded-[6px] border border-row-line bg-tile/40 px-2 py-1.5"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      {onOpenStock ? (
                        <button
                          type="button"
                          onClick={() => {
                            onOpenStock(it.code, it.name || it.code)
                            close()
                          }}
                          className="cursor-pointer truncate font-medium text-fg hover:text-accent hover:underline"
                        >
                          {it.name || it.code}
                        </button>
                      ) : (
                        <span className="truncate font-medium text-fg">{it.name || it.code}</span>
                      )}
                      <span className="num shrink-0 text-[10.5px] text-faint">{it.code}</span>
                      {it.fieldLabel && (
                        <span className="truncate rounded bg-panel px-1 py-0.5 text-[10px] text-muted ring-1 ring-line-soft">
                          {it.fieldLabel}
                        </span>
                      )}
                    </div>
                    <div className="mt-0.5 break-words text-[10.5px] leading-snug text-muted">
                      {it.reason}
                    </div>
                  </div>
                </li>
              ))}
            </ul>
          )}

          {list.length > 0 && count > list.length && (
            <div className="text-right text-[10.5px] text-faint">
              仅展示前 {list.length} / {count} 只样例
            </div>
          )}
        </div>
      )}
    </PopoverPanel>
  )
}
