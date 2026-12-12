import {useEffect, useMemo, useRef, useState} from 'react'
import {Command} from 'cmdk'
import {ArrowLeft, ArrowRight, Pencil, Plus, Search, Sparkles, Trash2, X} from 'lucide-react'
import type {CustomIndicatorSpecWire, ScreenRuleWire, ScreenSpecWire, ScreenerCatalogWire} from '../../../core/screenerWire'
import {cn} from '../../../lib/cn'
import {
  CUSTOM_CATEGORY,
  RECENT_CATEGORY,
  STARTER_CATEGORY,
  buildBlockLibrary,
  countEntryUsage,
  defaultRuleForEntry,
  draftReferencesCustom,
  entriesOfCategory,
  findCustomIndicatorReferences,
  pushRecent,
  type LibraryEntry,
} from '../catalogModel'

export interface BlockLibraryPanelProps {
  spec: ScreenSpecWire
  catalog: ScreenerCatalogWire | null
  boardSpecs: readonly ScreenSpecWire[]
  targetGroupLabel?: string | null
  onAddRule: (rule: ScreenRuleWire, entry: LibraryEntry) => void
  onSwitchToAi?: () => void
  onClose: () => void
  onNewCustom: () => void
  onEditCustom: (spec: CustomIndicatorSpecWire) => void
  onDeleteCustom: (id: string) => Promise<void>
}

const RECENT_KEY = 'guanlan.screener.recentBlocks'

function readRecent(): string[] {
  try {
    const raw = JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]')
    return Array.isArray(raw) ? raw.filter((x): x is string => typeof x === 'string') : []
  } catch {
    return []
  }
}

function writeRecent(list: string[]): void {
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify(list))
  } catch {
    // 忽略本机存储不可用
  }
}

const HISTORY_LABEL: Record<string, string> = {
  point_in_time: '支持历史研究：按当时已可见的数据回放',
  snapshot_only: '仅实时截面：历史研究中不可用',
}

export function BlockLibraryPanel({
  spec,
  catalog,
  boardSpecs,
  targetGroupLabel,
  onAddRule,
  onSwitchToAi,
  onClose,
  onNewCustom,
  onEditCustom,
  onDeleteCustom,
}: BlockLibraryPanelProps) {
  const [recent, setRecent] = useState<string[]>(readRecent)
  const lib = useMemo(() => buildBlockLibrary(catalog, recent), [catalog, recent])
  const [category, setCategory] = useState<string>(() => lib.categories[0]?.id ?? '')
  const [query, setQuery] = useState('')
  const [activeId, setActiveId] = useState('')
  const [presetIdx, setPresetIdx] = useState(0)
  const [narrowDetail, setNarrowDetail] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!lib.categories.some(c => c.id === category)) setCategory(lib.categories[0]?.id ?? '')
  }, [lib.categories, category])

  useEffect(() => {
    inputRef.current?.focus()
  }, [])

  const searching = query.trim() !== ''
  const rawVisible = searching ? lib.entries : entriesOfCategory(lib, category, recent)
  const visible = useMemo(() => {
    if (searching || category !== CUSTOM_CATEGORY) return rawVisible
    const seen = new Set<string>()
    const grouped: LibraryEntry[] = []
    for (const e of rawVisible) {
      const key = e.customId ?? e.id
      if (seen.has(key)) continue
      seen.add(key)
      grouped.push(e)
    }
    return grouped
  }, [rawVisible, searching, category])

  const active = lib.byId.get(activeId) ?? visible[0]
  const customSpec = active?.customId
    ? catalog?.customIndicators?.find(c => String(c.id).toLowerCase() === active.customId)
    : undefined
  const fieldCount = catalog?.fields.length ?? 0
  const blockCount = catalog?.blocks?.length ?? 0
  const customCount = catalog?.customIndicators?.length ?? 0

  function selectEntry(id: string, openNarrowDetail = false) {
    setActiveId(id)
    setPresetIdx(0)
    setConfirmDelete(null)
    if (openNarrowDetail) setNarrowDetail(true)
  }

  function add(entry: LibraryEntry, chosenPresetIdx = 0) {
    const rule = defaultRuleForEntry(entry, catalog, Date.now(), chosenPresetIdx)
    if (!rule) return
    onAddRule(rule, entry)
    setActiveId(entry.id)
    const next = pushRecent(recent, entry.id)
    setRecent(next)
    writeRecent(next)
  }

  const refs = confirmDelete ? findCustomIndicatorReferences(boardSpecs, confirmDelete) : []
  const inDraft = confirmDelete ? draftReferencesCustom(spec, confirmDelete) : false

  return (
    <section
      aria-label="条件积木库"
      className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-panel border border-line bg-panel shadow-[var(--panel-shadow)]"
    >
      <Command
        shouldFilter={searching}
        value={active?.id ?? ''}
        onValueChange={id => {
          setActiveId(id)
          setPresetIdx(0)
        }}
        loop
        className="flex min-h-0 flex-1 flex-col"
        onKeyDown={e => {
          if (e.key === 'Escape') {
            e.preventDefault()
            if (narrowDetail) setNarrowDetail(false)
            else onClose()
          }
        }}
      >
        <div className="flex min-h-[42px] flex-wrap items-center gap-1.5 border-b border-inner px-2.5 py-1.5">
          <span className="whitespace-nowrap text-[13px] font-semibold text-fg">条件积木库</span>
          {targetGroupLabel ? (
            <span className="whitespace-nowrap rounded-[5px] bg-row-on px-1.5 py-0.5 text-[11px] font-medium text-accent">
              将添加到：{targetGroupLabel}
            </span>
          ) : (
            <span className="whitespace-nowrap text-[11px] text-muted @max-[620px]:hidden">
              <span className="num">{fieldCount}</span> 个指标字段 · <span className="num">{blockCount}</span> 个中文形态 · <span className="num">{customCount}</span> 个自定义指标
            </span>
          )}
          <label className="flex h-[29px] min-w-[130px] flex-1 items-center gap-1.5 rounded-[7px] border border-field-line bg-field px-2 @max-[620px]:order-3 @max-[620px]:basis-full">
            <Search className="size-3.5 shrink-0 text-faint" />
            <Command.Input
              ref={inputRef}
              value={query}
              onValueChange={v => {
                setQuery(v)
                if (v.trim()) setNarrowDetail(false)
              }}
              placeholder="搜索中文 / 代码，如 BOX-Z、ROE、回踩"
              className="min-w-0 w-full bg-transparent text-[12px] text-fg outline-none placeholder:text-faint"
            />
            {searching && (
              <button type="button" aria-label="清空搜索" onClick={() => setQuery('')} className="text-faint hover:text-fg">
                <X className="size-3.5" />
              </button>
            )}
          </label>
          {onSwitchToAi && (
            <button
              type="button"
              onClick={onSwitchToAi}
              className="btn inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px]"
            >
              <Sparkles className="size-3.5 shrink-0 text-muted" />
              <span>AI 草案</span>
            </button>
          )}
          <button type="button" onClick={onClose} aria-label="收起条件积木库" title="收起（Esc）" className="ib size-7 rounded-ctl text-muted hover:bg-hover hover:text-fg">
            <X className="size-4" />
          </button>
        </div>

        <div className="grid min-h-0 flex-1 grid-cols-[140px_minmax(0,1.25fr)_minmax(230px,.85fr)] @max-[900px]:grid-cols-[112px_minmax(0,1fr)_210px] @max-[620px]:flex @max-[620px]:flex-col">
          <nav
            aria-label="积木分类"
            className={cn(
              'min-h-0 overflow-y-auto border-r border-inner p-[7px] @max-[620px]:flex @max-[620px]:shrink-0 @max-[620px]:gap-[3px] @max-[620px]:overflow-x-auto @max-[620px]:border-r-0 @max-[620px]:border-b @max-[620px]:p-1.5',
              narrowDetail && '@max-[620px]:hidden',
            )}
          >
            {lib.categories.map(c => {
              const on = !searching && c.id === category
              const count = c.id === CUSTOM_CATEGORY ? customCount : c.count
              return (
                <button
                  key={c.id}
                  type="button"
                  aria-pressed={on}
                  onClick={() => {
                    setQuery('')
                    setCategory(c.id)
                    setActiveId('')
                    setPresetIdx(0)
                    setConfirmDelete(null)
                    setNarrowDetail(false)
                  }}
                  className={cn(
                    'flex w-full items-center justify-between gap-2 whitespace-nowrap rounded-[6px] px-2 py-[7px] text-left text-[11.5px] @max-[620px]:w-auto @max-[620px]:shrink-0',
                    on ? 'bg-seg font-semibold text-fg' : 'text-muted hover:bg-hover hover:text-fg',
                  )}
                >
                  <span>{c.id === STARTER_CATEGORY || c.id === RECENT_CATEGORY ? '★ ' : ''}{c.label}</span>
                  <span className="num text-[11px] font-normal text-faint @max-[620px]:hidden">{count}</span>
                </button>
              )
            })}
          </nav>

          <Command.List
            label="积木清单"
            className={cn(
              'min-h-[120px] overflow-y-auto p-[9px] [&_[cmdk-list-sizer]]:grid [&_[cmdk-list-sizer]]:grid-cols-2 [&_[cmdk-list-sizer]]:gap-[7px] @max-[900px]:[&_[cmdk-list-sizer]]:grid-cols-1 @max-[620px]:flex-1 @max-[620px]:p-2 @max-[620px]:[&_[cmdk-list-sizer]]:grid-cols-1',
              narrowDetail && '@max-[620px]:hidden',
            )}
          >
            <Command.Empty className="col-span-full flex h-[160px] flex-col items-center justify-center gap-1.5 text-center">
              <span className="text-[13px] font-medium text-fg">没有匹配的积木</span>
              <span className="text-[11.5px] text-muted">试试「突破」「ROE」或指标缩写</span>
            </Command.Empty>
            {!searching && category === CUSTOM_CATEGORY && (
              <div className="col-span-full flex flex-wrap items-center gap-2 rounded-[8px] border border-dashed border-line px-2.5 py-2 text-[11.5px] text-muted">
                <span>用表单搭建或粘贴通达信多行公式，保存后与超级图表共享</span>
                <button type="button" onClick={onNewCustom} className="btn ml-auto inline-flex h-[26px] items-center gap-1 px-2 text-[11.5px]">
                  <Plus className="size-3.5" />新建 / 粘贴通达信
                </button>
              </div>
            )}
            {visible.map(e => {
              const isGroupedCustom = !searching && category === CUSTOM_CATEGORY && e.kind === 'custom' && Boolean(e.customId)
              const specOfCustom = isGroupedCustom
                ? catalog?.customIndicators?.find(c => String(c.id).toLowerCase() === e.customId)
                : undefined
              const customOutCount = specOfCustom ? (specOfCustom.outputs ?? []).filter(o => o.type !== 'none').length : 0
              const used = isGroupedCustom
                ? rawVisible.filter(x => x.customId === e.customId).reduce((n, x) => n + countEntryUsage(spec, x), 0)
                : countEntryUsage(spec, e)
              const isSelected = active?.id === e.id
              return (
                <Command.Item
                  key={e.id}
                  value={e.id}
                  keywords={[e.label, e.keywords]}
                  disabled={e.disabled}
                  onSelect={() => selectEntry(e.id, true)}
                  onDoubleClick={() => {
                    if (!e.disabled) add(e, 0)
                  }}
                  className={cn(
                    'group/card relative min-h-[76px] cursor-pointer overflow-hidden rounded-[8px] border bg-panel p-[9px] text-left outline-none transition-colors',
                    isSelected ? 'border-sel-line bg-row-on' : 'border-inner hover:border-line hover:bg-hover/50',
                    'data-[disabled=true]:cursor-not-allowed data-[disabled=true]:opacity-55',
                  )}
                >
                  <div className="num mb-1 truncate pr-14 text-[11px] text-faint">
                    {isGroupedCustom ? `${specOfCustom?.id ?? e.customId} · ${customOutCount} 个输出列` : `${e.code} · ${e.sub}`}
                  </div>
                  <div className="truncate pr-14 text-[12.5px] font-medium text-fg">
                    {isGroupedCustom ? (specOfCustom?.name || specOfCustom?.abbr || e.label) : e.label}
                  </div>
                  <div className="mt-1 truncate text-[11px] text-muted">{e.desc}</div>
                  <div className="absolute right-2 top-[7px] flex items-center gap-1">
                    {e.disabled ? (
                      <span className="text-[11px] text-faint">未就绪</span>
                    ) : (
                      <>
                        {used > 0 && <span className="text-[11px] text-muted">已加{used > 1 ? ` ${used}` : ''}</span>}
                        {!isGroupedCustom && (
                          <button
                            type="button"
                            aria-label={`添加 ${e.label}`}
                            title="按默认分档直接加入"
                            onClick={ev => {
                              ev.stopPropagation()
                              add(e, isSelected ? presetIdx : 0)
                            }}
                            className="inline-flex size-5 items-center justify-center rounded-[5px] border border-line bg-panel text-muted hover:border-sel-line hover:bg-hover hover:text-fg"
                          >
                            <Plus className="size-3" />
                          </button>
                        )}
                      </>
                    )}
                  </div>
                </Command.Item>
              )
            })}
          </Command.List>

          <aside
            aria-label="积木口径"
            className={cn(
              'flex min-h-0 flex-col border-l border-inner @max-[620px]:flex-1 @max-[620px]:border-l-0',
              !narrowDetail && '@max-[620px]:hidden',
            )}
          >
            {narrowDetail && (
              <div className="hidden items-center gap-1.5 border-b border-inner px-2.5 py-1.5 @max-[620px]:flex">
                <button
                  type="button"
                  onClick={() => setNarrowDetail(false)}
                  className="btn inline-flex h-7 items-center gap-1 px-2 text-[11.5px]"
                >
                  <ArrowLeft className="size-3.5" />
                  <span>返回积木列表</span>
                </button>
              </div>
            )}
            {active ? (
              <>
                <div className="min-h-0 flex-1 overflow-y-auto px-3 pt-2.5 pb-2">
                  <div className="num truncate text-[11px] text-faint">{active.code} · {active.sub}</div>
                  <div className="mt-0.5 mb-1.5 text-[14px] font-semibold text-fg">
                    {active.kind === 'custom' && customSpec ? customSpec.name : active.label}
                  </div>
                  <p className="m-0 text-[12px] leading-relaxed text-fg">{active.glossary?.summary || active.desc}</p>
                  {active.glossary?.formulaHint && <DetailSection title="公式与口径">{active.glossary.formulaHint}</DetailSection>}
                  {active.glossary?.caveat && <DetailSection title="注意">{active.glossary.caveat}</DetailSection>}
                  {active.historyMode && <DetailSection title="历史研究">{HISTORY_LABEL[active.historyMode] ?? active.historyMode}</DetailSection>}
                  {active.kind === 'field' && (
                    <FieldPresets entry={active} catalog={catalog} selectedIdx={presetIdx} onSelectIdx={setPresetIdx} />
                  )}
                  {active.kind === 'custom' && customSpec && (
                    <DetailSection title="输出列">
                      <div className="mt-1 flex flex-col">
                        {(customSpec.outputs ?? []).filter(o => o.type !== 'none').map(o => {
                          const out = lib.byId.get(`cust:custom.${active.customId}.${o.key}`)
                          return (
                            <div key={o.key} className="flex items-center gap-2 border-b border-row-line py-1.5 text-[11.5px]">
                              <span className="text-fg">{o.label || o.key}</span>
                              <span className="num text-faint">{o.key}</span>
                              {out && (
                                <button type="button" onClick={() => add(out)} className="btn ml-auto h-[24px] px-2 text-[11px]">
                                  ＋ 添加
                                </button>
                              )}
                            </div>
                          )
                        })}
                      </div>
                    </DetailSection>
                  )}
                  {confirmDelete && active.customId === confirmDelete && (
                    <div className="mt-2 rounded-ctl border border-warn/50 bg-warn-bg/60 p-2 text-[11.5px] leading-relaxed text-fg">
                      <div>删除「{customSpec?.name || confirmDelete}」后不可恢复。</div>
                      {refs.length > 0 && (
                        <div className="mt-1 text-warn">
                          仍在使用它的板块：{refs.map(r => r.name).join('、')}。删除后这些板块的相关条件会变为「未知」。
                        </div>
                      )}
                      {inDraft && <div className="mt-1 text-warn">当前草案也在使用它。</div>}
                      <div className="mt-2 flex gap-1.5">
                        <button
                          type="button"
                          disabled={deleting}
                          onClick={async () => {
                            setDeleting(true)
                            try {
                              await onDeleteCustom(confirmDelete)
                              setConfirmDelete(null)
                              setActiveId('')
                              setNarrowDetail(false)
                            } finally {
                              setDeleting(false)
                            }
                          }}
                          className="btn h-[26px] px-2.5 text-[11.5px]"
                        >
                          {deleting ? '删除中…' : '确认删除'}
                        </button>
                        <button type="button" onClick={() => setConfirmDelete(null)} className="btn h-[26px] px-2.5 text-[11.5px]">
                          取消
                        </button>
                      </div>
                    </div>
                  )}
                </div>
                {!(confirmDelete && active.customId === confirmDelete) && (
                  <div className="flex shrink-0 flex-wrap gap-1.5 border-t border-inner bg-panel px-3 py-2">
                    {!active.disabled && (
                      <button type="button" onClick={() => add(active, presetIdx)} className="btn btn-pri inline-flex h-8 items-center gap-1.5 px-3 text-[12px]">
                        {countEntryUsage(spec, active) > 0 ? '再次添加' : '添加并继续'}
                        <ArrowRight className="size-3.5" />
                      </button>
                    )}
                    {active.kind === 'custom' && customSpec && (
                      <>
                        <button type="button" onClick={() => onEditCustom(customSpec)} className="btn inline-flex h-8 items-center gap-1 px-2.5 text-[12px]">
                          <Pencil className="size-3.5" />编辑
                        </button>
                        <button
                          type="button"
                          onClick={() => setConfirmDelete(active.customId ?? null)}
                          aria-label={`删除自定义指标 ${customSpec.name}`}
                          className="btn inline-flex h-8 items-center gap-1 px-2.5 text-[12px] text-muted hover:text-fg"
                        >
                          <Trash2 className="size-3.5" />删除
                        </button>
                      </>
                    )}
                  </div>
                )}
              </>
            ) : !searching && category === CUSTOM_CATEGORY ? (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 text-center text-[11.5px] text-muted">
                <span>还没有自定义指标</span>
                <button type="button" onClick={onNewCustom} className="btn inline-flex h-8 items-center gap-1 px-2.5 text-[12px]">
                  <Plus className="size-3.5" />新建 / 粘贴通达信
                </button>
              </div>
            ) : (
              <div className="flex flex-1 items-center justify-center text-center text-[11.5px] text-muted">选中一个积木查看口径</div>
            )}
          </aside>
        </div>
      </Command>
    </section>
  )
}

function DetailSection({title, children}: {title: string; children: React.ReactNode}) {
  return (
    <div className="mt-2 border-t border-inner pt-1.5 text-[11.5px] leading-relaxed text-muted">
      <div className="font-medium text-fg">{title}</div>
      <div>{children}</div>
    </div>
  )
}

function FieldPresets({
  entry,
  catalog,
  selectedIdx,
  onSelectIdx,
}: {
  entry: LibraryEntry
  catalog: ScreenerCatalogWire | null
  selectedIdx: number
  onSelectIdx: (idx: number) => void
}) {
  const def = catalog?.fields.find(f => f.id === entry.fieldId)
  const presets = def?.presets ?? []
  if (!presets.length) return null
  return (
    <DetailSection title="语义分档（先选档再添加）">
      <div className="mt-1 flex flex-wrap gap-1">
        {presets.map((p, i) => (
          <button
            key={`${p.label}-${i}`}
            type="button"
            aria-pressed={i === selectedIdx}
            onClick={() => onSelectIdx(i)}
            className={cn(
              'rounded-[5px] border px-1.5 py-[2px] text-[11px] transition-colors',
              i === selectedIdx
                ? 'border-accent bg-accent/12 font-medium text-accent'
                : 'border-line bg-panel text-muted hover:border-sel-line hover:text-fg',
            )}
          >
            {p.label}
          </button>
        ))}
      </div>
      <div className="mt-1 text-[11px] text-faint">点击选定分档，点下方「添加并继续」加入草案</div>
    </DetailSection>
  )
}
