import {useEffect, useMemo, useRef, useState} from 'react'
import {ChartNoAxesCombined, Check, ChevronDown, Plus} from 'lucide-react'
import {loadBoardCatalog, type BoardCatalogEntry} from '../../core/boardCatalog'
import {cn} from '../../lib/cn'
import {PopoverPanel} from '../../ui/HoverCard'
import {ToolbarButton} from '../../ui/Toolbar'

const VISIBLE_LIMIT = 24
const NAME_ALIASES: Readonly<Record<string, string>> = {BK1136: '光模块'}

function SectorOptions({selected, onSelect}: {
  selected: BoardCatalogEntry | null
  onSelect: (sector: BoardCatalogEntry | null) => void
}) {
  const searchRef = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [catalog, setCatalog] = useState<Awaited<ReturnType<typeof loadBoardCatalog>> | null>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => searchRef.current?.focus({preventScroll: true}), [])
  useEffect(() => {
    let active = true
    void loadBoardCatalog().then(
      result => { if (active) setCatalog(result) },
      () => { if (active) setCatalog({entries: [], incomplete: true}) },
    )
    return () => { active = false }
  }, [attempt])

  const filtered = useMemo(() => {
    const terms = query.toLowerCase().trim().split(/\s+/).filter(Boolean)
    return (catalog?.entries ?? []).filter(item => {
      const text = [item.name, item.bk, NAME_ALIASES[item.bk]].join(' ').toLowerCase()
      return terms.every(term => text.includes(term))
    })
  }, [catalog, query])
  const visible = filtered.slice(0, VISIBLE_LIMIT)

  return (
    <div className="flex flex-col gap-2">
      <input
        ref={searchRef}
        type="search"
        aria-label="搜索板块"
        placeholder="搜索行业、概念或板块代码"
        className="h-8 w-full rounded-[6px] border border-field-line bg-field px-2 text-[12px] text-fg placeholder:text-faint"
        value={query}
        onChange={event => setQuery(event.currentTarget.value)}
      />
      {!catalog && <p className="px-1 text-muted" role="status">正在加载板块目录…</p>}
      {catalog?.incomplete && (
        <div className="flex items-center justify-between gap-2 px-1 text-warn">
          <p role="status">{catalog.entries.length ? '部分板块目录暂未取到' : '板块目录暂未取到'}</p>
          <ToolbarButton onClick={() => {
            setCatalog(null)
            setAttempt(n => n + 1)
            searchRef.current?.focus({preventScroll: true})
          }}>重试</ToolbarButton>
        </div>
      )}
      {catalog && !visible.length && (!catalog.incomplete || catalog.entries.length > 0) && (
        <p className="px-1 text-muted" role="status">没有匹配的板块</p>
      )}
      {visible.length > 0 && (
        <ul className="max-h-[min(210px,36dvh)] overflow-y-auto px-0.5 py-0.5" aria-label="板块搜索结果">
          {visible.map(sector => {
            const current = sector.bk === selected?.bk
            return (
              <li key={sector.bk}>
                <button
                  type="button"
                  aria-pressed={current}
                  onClick={() => onSelect(sector)}
                  className={cn(
                    'flex w-full items-center gap-2 rounded-[6px] px-2 py-1.5 text-left text-fg hover:bg-hover focus-visible:outline-offset-[-1px]',
                    current && 'bg-row-on text-accent',
                  )}
                >
                  <span className="min-w-0 flex-1 truncate" title={sector.name}>{sector.name}</span>
                  <span className="flex-none text-faint">{sector.kind === 'industry' ? '行业' : '概念'}</span>
                  {current && <Check size={12} aria-hidden />}
                </button>
              </li>
            )
          })}
        </ul>
      )}
      {filtered.length > VISIBLE_LIMIT && <p className="px-1 text-[11px] text-faint">输入名称或代码缩小范围</p>}
      {selected && (
        <div className="border-t border-row-line pt-1">
          <ToolbarButton onClick={() => onSelect(null)}>移除对照</ToolbarButton>
        </div>
      )}
    </div>
  )
}

export function MinuteSectorPicker({selected, status, onSelect}: {
  selected: BoardCatalogEntry | null
  status: string | null
  onSelect: (sector: BoardCatalogEntry | null) => void
}) {
  const label = selected && status ? `${selected.name} · ${status}` : selected ? '板块对照' : '叠加板块'
  return (
    <PopoverPanel
      ariaLabel="选择对照板块"
      width={270}
      trigger={({open, toggle, ref}) => (
        <ToolbarButton
          ref={ref}
          variant="subtle"
          aria-label={selected ? '更换或移除对照板块' : '叠加板块'}
          aria-description={selected ? [selected.name, status].filter(Boolean).join('，') : undefined}
          title={selected ? [selected.name, status].filter(Boolean).join(' · ') : label}
          onClick={toggle}
          className={cn('max-w-full', open && 'bg-hover text-fg')}
        >
          {selected ? <ChartNoAxesCombined size={12} aria-hidden /> : <Plus size={12} aria-hidden />}
          <span className="max-w-[150px] truncate">{label}</span>
          {selected && <ChevronDown size={11} aria-hidden />}
        </ToolbarButton>
      )}
    >
      {close => (
        <SectorOptions selected={selected} onSelect={sector => {
          close()
          onSelect(sector)
        }} />
      )}
    </PopoverPanel>
  )
}
