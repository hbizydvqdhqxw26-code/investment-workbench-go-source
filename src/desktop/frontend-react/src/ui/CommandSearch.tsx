import {useState} from 'react'
import {Command} from 'cmdk'
import {Search, X} from 'lucide-react'
import {cn} from '../lib/cn'

export interface CommandSearchItem {
  id: string
  label: string
  group: string
  keywords?: string
  hint?: string
  badge?: string
  disabled?: boolean
}

export interface CommandSearchProps {
  items: CommandSearchItem[]
  placeholder?: string
  emptyText?: string
  onSelect: (item: CommandSearchItem) => void
  className?: string
  maxHeightClass?: string
  autoFocus?: boolean
}

/** 薄封装 cmdk 命令模糊搜索内核：供 74 字段 + 26 形态块 + 板块秒搜复用。 */
export function CommandSearch({
  items,
  placeholder = '搜索指标、形态积木或板块…',
  emptyText = '没有匹配项，换个关键词试试',
  onSelect,
  className,
  maxHeightClass = 'max-h-[320px]',
  autoFocus = true,
}: CommandSearchProps) {
  const [query, setQuery] = useState('')

  const groups = new Map<string, CommandSearchItem[]>()
  for (const item of items) {
    const arr = groups.get(item.group) ?? []
    arr.push(item)
    groups.set(item.group, arr)
  }

  return (
    <Command
      className={cn('flex flex-col overflow-hidden rounded-panel bg-float text-fg', className)}
      shouldFilter
    >
      <div className="flex items-center gap-2 border-b border-line px-2.5 py-2">
        <Search className="size-3.5 shrink-0 text-faint" />
        <Command.Input
          autoFocus={autoFocus}
          value={query}
          onValueChange={setQuery}
          placeholder={placeholder}
          className="w-full bg-transparent text-[12px] text-fg placeholder:text-faint outline-none"
        />
        {query && (
          <button
            type="button"
            onClick={() => setQuery('')}
            aria-label="清空搜索"
            className="text-faint hover:text-fg"
          >
            <X className="size-3.5" />
          </button>
        )}
      </div>
      <Command.List className={cn('overflow-y-auto p-1.5', maxHeightClass)}>
        <Command.Empty className="py-6 text-center text-[12px] text-faint">{emptyText}</Command.Empty>
        {[...groups.entries()].map(([groupName, groupItems]) => (
          <Command.Group
            key={groupName}
            heading={groupName}
            className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1 [&_[cmdk-group-heading]]:text-[10.5px] [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-faint"
          >
            {groupItems.map(item => (
              <Command.Item
                key={item.id}
                value={`${item.label} ${item.keywords ?? ''} ${item.group} ${item.hint ?? ''}`}
                disabled={item.disabled}
                onSelect={() => {
                  if (!item.disabled) onSelect(item)
                }}
                className={cn(
                  'flex cursor-pointer items-center justify-between gap-2 rounded-ctl px-2 py-1.5 text-[12px] outline-none',
                  'data-[selected=true]:bg-row-on data-[selected=true]:text-fg',
                  item.disabled && 'cursor-not-allowed opacity-50',
                )}
              >
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium text-fg">{item.label}</div>
                  {item.hint && <div className="truncate text-[10.5px] text-faint">{item.hint}</div>}
                </div>
                {item.badge && (
                  <span className="shrink-0 rounded-ctl border border-line bg-tile px-1.5 py-0.5 text-[10px] text-muted">
                    {item.badge}
                  </span>
                )}
              </Command.Item>
            ))}
          </Command.Group>
        ))}
      </Command.List>
    </Command>
  )
}
