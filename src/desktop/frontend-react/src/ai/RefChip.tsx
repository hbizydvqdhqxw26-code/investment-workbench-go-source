import {X} from 'lucide-react'
import {cn} from '../lib/cn'
import {asOfLabel} from '../lib/format'

// 关注项显示名称。历史引用有时点时继续展示。

export function RefChip({title, asOf, asOfDate, fetchedAt, onRemove, fresh}: {title: string; asOf?: string | null; asOfDate?: string | null; fetchedAt?: string | null; onRemove?: () => void; fresh?: boolean}) {
  return (
    <span className={cn('inline-flex h-[22px] items-center gap-1.5 rounded-[6px] border border-field-line bg-panel px-1.5 text-[11.5px] whitespace-nowrap', fresh && 'anim-pop')}>
      <i className="size-1.5 flex-none rounded-[2px] bg-accent" />
      {title}
      {(asOf || fetchedAt || asOfDate) && <span className="num text-[10.5px] text-faint">{asOfLabel(asOf, fetchedAt, asOfDate)}</span>}
      {onRemove && (
        <button type="button" aria-label={`移除关注项 ${title}`} onClick={onRemove} className="-mr-0.5 grid size-3.5 place-items-center rounded text-faint hover:bg-hover hover:text-fg">
          <X size={9} strokeWidth={2.5} />
        </button>
      )}
    </span>
  )
}
