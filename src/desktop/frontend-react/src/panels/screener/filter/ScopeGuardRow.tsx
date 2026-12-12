import {useMemo, useState} from 'react'
import {ChevronDown, ChevronUp, Library, ListPlus, ShieldAlert} from 'lucide-react'
import type {ScreenSpecWire, ScreenerResultWire} from '../../../core/screenerWire'
import {CommandSearch, type CommandSearchItem} from '../../../ui/CommandSearch'
import {Popover} from '../../../ui/Popover'
import {cn} from '../../../lib/cn'
import {BOARD_OPTIONS, SCOPE_OPTIONS, parseCodesInput, resolveSpecExclusions, updateSpecExclusions} from '../model'

export interface WatchGroupOption {
  ID: number
  name: string
}

export interface BkOption {
  code: string
  name: string
}

export interface ScopeGuardRowProps {
  spec: ScreenSpecWire
  result: ScreenerResultWire | null
  /** 结果尚未对应当前草案（指纹不一致）时，范围漏斗数字降透明 */
  stale: boolean
  watchGroups: WatchGroupOption[]
  bkOptions: BkOption[]
  libraryOpen: boolean
  onToggleLibrary: () => void
  quickPickOpen?: boolean
  onToggleQuickPick?: () => void
  onChangeSpec: (next: ScreenSpecWire) => void
}

const fmtCount = (n: number | undefined) => (n == null ? '—' : n.toLocaleString('en-US'))

/** 条件区首行：范围 · 排雷 · 范围漏斗（范围 → 排雷后 → 命中）· 条件库开关。范围与排雷逻辑原样迁自旧顶栏。 */
export function ScopeGuardRow({
  spec,
  result,
  stale,
  watchGroups,
  bkOptions,
  libraryOpen,
  onToggleLibrary,
  quickPickOpen,
  onToggleQuickPick,
  onChangeSpec,
}: ScopeGuardRowProps) {
  const [scopeOpen, setScopeOpen] = useState(false)
  const [codesOpen, setCodesOpen] = useState(false)
  const [codesText, setCodesText] = useState('')
  const [exclOpen, setExclOpen] = useState(false)
  const ex = resolveSpecExclusions(spec)
  const extraExclCount = (ex.excludeNewDays > 0 ? 1 : 0) + ex.excludeBoards.length

  const scopeLabel = useMemo(() => {
    const kind = spec.scope?.kind || 'all'
    const val = spec.scope?.value || ''
    if (kind === 'codes') return `指定代码 (${spec.scope?.codes?.length ?? 0})`
    if (kind === 'board') {
      const hit = bkOptions.find(b => b.code === val)
      return hit ? `板块: ${hit.name}` : `板块: ${val || '未选'}`
    }
    if (kind === 'group') {
      if (!val || val === '0') return '我的全部自选'
      const g = watchGroups.find(x => String(x.ID) === val)
      return g ? `自选: ${g.name}` : `自选分组 #${val}`
    }
    return SCOPE_OPTIONS.find(o => o.kind === kind && o.value === val)?.label ?? '全部 A 股'
  }, [spec.scope, bkOptions, watchGroups])

  const scopeItems = useMemo<CommandSearchItem[]>(() => {
    const list: CommandSearchItem[] = SCOPE_OPTIONS.map(o => ({
      id: `scope:${o.kind}:${o.value}`,
      label: o.label,
      group: o.kind === 'pool' ? '短线四池' : o.kind === 'market' ? '交易市场' : '基础范围',
      keywords: `${o.kind} ${o.value}`,
    }))
    for (const g of watchGroups) {
      list.push({id: `scope:group:${g.ID}`, label: g.name, group: '自选分组', keywords: `group ${g.ID} 自选`})
    }
    for (const b of bkOptions) {
      list.push({id: `scope:board:${b.code}`, label: b.name, group: '行业/概念板块', hint: b.code, keywords: `${b.code} 板块`})
    }
    list.push({id: 'scope:codes:', label: '自定义代码集（批量导入 / 串联）', group: '高级范围', keywords: 'codes 代码 导入 串联'})
    return list
  }, [watchGroups, bkOptions])

  function handleSelectScope(item: CommandSearchItem) {
    const parts = item.id.split(':')
    const kind = parts[1] || 'all'
    const value = parts.slice(2).join(':')
    setScopeOpen(false)
    if (kind === 'codes') {
      setCodesText((spec.scope?.codes ?? []).join(', '))
      setCodesOpen(true)
      return
    }
    onChangeSpec({...spec, scope: {kind, value: value || undefined}})
  }

  // 范围漏斗只读后端漏斗：scope / exclude 步骤按顺序给出，最后一步的 afterCount 即排雷后母集
  const prefilter = (result?.ruleFunnel ?? []).filter(s => s.kind === 'scope' || s.kind === 'exclude')
  const afterExclude = prefilter.length ? prefilter[prefilter.length - 1].afterCount : result?.scopeCount
  const matched = result?.matchedCount
  const zero = matched === 0 && (afterExclude ?? 0) > 0

  const guard = (on: boolean) =>
    cn(
      'inline-flex h-[27px] shrink-0 items-center gap-1 rounded-[6px] border px-[7px] text-[11.5px] transition-colors',
      on ? 'border-sel-line bg-tile text-fg' : 'border-line bg-panel text-faint hover:bg-hover hover:text-fg',
    )

  return (
    <div className="flex flex-col gap-2">
    <div className="flex flex-wrap items-center gap-2 @max-[620px]:gap-1.5">
      <Popover
        open={scopeOpen}
        onOpenChange={setScopeOpen}
        className="w-[300px] p-0"
        trigger={
          <button
            type="button"
            className="btn inline-flex h-8 min-w-[112px] max-w-[200px] items-center justify-between gap-1.5 whitespace-nowrap px-2.5 text-[12px]"
          >
            <span className="truncate">{scopeLabel}</span>
            <ChevronDown className="size-3.5 shrink-0 text-faint" />
          </button>
        }
      >
        <CommandSearch items={scopeItems} placeholder="搜索市场、四池、自选分组或板块…" onSelect={handleSelectScope} />
      </Popover>

      <div className="flex min-w-0 items-center gap-[5px] @max-[620px]:order-2 @max-[620px]:w-full @max-[620px]:overflow-x-auto">
        <button type="button" aria-pressed={ex.excludeSt} onClick={() => onChangeSpec(updateSpecExclusions(spec, {excludeSt: !ex.excludeSt}))} className={guard(ex.excludeSt)}>
          <span className="text-muted">{ex.excludeSt ? '✓' : '＋'}</span>除ST
        </button>
        <button type="button" aria-pressed={ex.excludeSuspended} onClick={() => onChangeSpec(updateSpecExclusions(spec, {excludeSuspended: !ex.excludeSuspended}))} className={guard(ex.excludeSuspended)}>
          <span className="text-muted">{ex.excludeSuspended ? '✓' : '＋'}</span>除停牌
        </button>
        <Popover
          open={exclOpen}
          onOpenChange={setExclOpen}
          className="w-[270px]"
          trigger={
            <button type="button" className={guard(extraExclCount > 0)}>
              <ShieldAlert className="size-3.5 text-muted" />
              <span>更多排雷{extraExclCount > 0 ? ` ${extraExclCount}` : ''}</span>
            </button>
          }
        >
          <div className="flex flex-col gap-3 text-[12px]">
            <div>
              <div className="mb-1.5 font-medium text-fg">排除上市不足（次新股）</div>
              <div className="flex flex-wrap gap-1.5">
                {[0, 30, 60, 120, 250].map(days => (
                  <button
                    key={days}
                    type="button"
                    onClick={() => onChangeSpec(updateSpecExclusions(spec, {excludeNewDays: days}))}
                    className={cn(
                      'rounded-ctl border px-2 py-0.5 text-[11px]',
                      ex.excludeNewDays === days ? 'border-sel-line bg-row-on font-medium text-fg' : 'border-line bg-panel text-muted hover:bg-hover',
                    )}
                  >
                    {days === 0 ? '不限' : `<${days}天`}
                  </button>
                ))}
              </div>
            </div>
            <div>
              <div className="mb-1.5 font-medium text-fg">排除板块</div>
              <div className="flex flex-wrap gap-1.5">
                {BOARD_OPTIONS.map(board => {
                  const banned = ex.excludeBoards.includes(board)
                  return (
                    <button
                      key={board}
                      type="button"
                      onClick={() =>
                        onChangeSpec(
                          updateSpecExclusions(spec, {
                            excludeBoards: banned ? ex.excludeBoards.filter(b => b !== board) : [...ex.excludeBoards, board],
                          }),
                        )
                      }
                      className={cn(
                        'rounded-ctl border px-2 py-0.5 text-[11px]',
                        banned ? 'border-sel-line bg-row-on font-medium text-fg' : 'border-line bg-panel text-muted hover:bg-hover',
                      )}
                    >
                      {banned ? `已排 ${board}` : board}
                    </button>
                  )
                })}
              </div>
            </div>
          </div>
        </Popover>
      </div>

      <div
        className={cn('ml-auto flex items-center gap-[5px] whitespace-nowrap text-[11px] text-muted transition-opacity', stale && 'opacity-55')}
        title="范围 → 排雷后 → 命中"
      >
        <strong className="num text-[12px] font-semibold text-fg">{fmtCount(result?.scopeCount)}</strong>
        <span>→</span>
        <strong className="num text-[12px] font-semibold text-fg">{fmtCount(afterExclude)}</strong>
        <span>→</span>
        <strong className={cn('num text-[12px] font-semibold', zero ? 'text-warn' : 'text-fg')}>{fmtCount(matched)}</strong>
      </div>

      {onToggleQuickPick && (
        <button
          type="button"
          aria-expanded={quickPickOpen}
          onClick={onToggleQuickPick}
          className="btn inline-flex h-8 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px]"
        >
          <span>{quickPickOpen ? '收起快选' : '展开快选'}</span>
          {quickPickOpen ? <ChevronUp className="size-3.5 shrink-0 text-muted" /> : <ChevronDown className="size-3.5 shrink-0 text-muted" />}
        </button>
      )}

      <button
        type="button"
        aria-pressed={libraryOpen}
        aria-expanded={libraryOpen}
        onClick={onToggleLibrary}
        className={cn('btn inline-flex h-8 items-center gap-1.5 whitespace-nowrap px-2.5 text-[11.5px] font-medium', libraryOpen ? 'border-sel-line bg-row-on text-fg' : 'btn-pri')}
      >
        <Library className="size-3.5 shrink-0" />
        <span>全部指标</span>
      </button>
    </div>
    {codesOpen && (
      <form
        className="flex flex-wrap items-center gap-1.5 rounded-ctl bg-tile px-2 py-1.5"
        onSubmit={e => {
          e.preventDefault()
          const codes = parseCodesInput(codesText)
          onChangeSpec({...spec, scope: codes.length ? {kind: 'codes', codes} : {kind: 'all'}})
          setCodesOpen(false)
        }}
      >
        <ListPlus className="size-3.5 shrink-0 text-muted" />
        <span className="text-[11.5px] text-muted">自定义代码集</span>
        <input
          autoFocus
          value={codesText}
          onChange={e => setCodesText(e.target.value)}
          placeholder="粘贴 6 位代码，逗号或换行分隔，如 300750, 688981"
          aria-label="自定义代码集"
          className="field num h-7 min-w-[160px] flex-1 px-2 text-[12px]"
        />
        <button type="submit" className="btn h-7 px-2.5 text-[11.5px]">设为范围</button>
        <button type="button" onClick={() => setCodesOpen(false)} className="btn h-7 px-2.5 text-[11.5px]">取消</button>
      </form>
    )}
    </div>
  )
}
