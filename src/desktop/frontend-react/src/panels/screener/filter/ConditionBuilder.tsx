import {useMemo} from 'react'
import {Check, ChevronDown, ChevronUp, Library, Plus, Trash2, Ungroup, X} from 'lucide-react'
import type {
  CustomIndicatorSpecWire,
  PatternBlockWire,
  ScreenFieldDefWire,
  ScreenRuleNodeWire,
  ScreenRuleWire,
  ScreenSpecWire,
  ScreenerCatalogWire,
  ScreenerHistogramWire,
  ScreenerResultWire,
  TermGlossaryWire,
} from '../../../core/screenerWire'
import {Segmented} from '../../../ui/Segmented'
import {cn} from '../../../lib/cn'
import {IndicatorGlossaryTip} from '../../superchartShowroom/IndicatorGlossaryTip'
import {termGlossaryToTipEntry} from '../../superchartShowroom/customIndicatorStore'
import {
  buildFunnelLookup,
  extractBlockRulePayload,
  formatRelaxedRuleAction,
  formatRuleChip,
  groupUnionCount,
  relaxRuleOneStep,
  ruleGroupsLogicText,
} from '../model'
import {
  addOrBranchAtRoot,
  collectTreeRules,
  effectiveRuleTree,
  findRuleInTree,
  removeBranch,
  removeRuleFromTree,
  toggleBranchEnabled,
  toggleBranchLogic,
  toggleConnectorBetween,
  toggleRuleEnabledInTree,
  unwrapBranch,
  upsertRuleInTree,
} from '../ruleTree'
import {QuickPickMatrix} from './QuickPickMatrix'
import {RuleEditorFields} from './RuleEditorFields'
import {ScopeGuardRow, type BkOption, type WatchGroupOption} from './ScopeGuardRow'
import {UnknownItemsPopover} from './UnknownItemsPopover'

export interface ConditionBuilderProps {
  spec: ScreenSpecWire
  catalog: ScreenerCatalogWire | null
  result: ScreenerResultWire | null
  stale: boolean
  watchGroups: WatchGroupOption[]
  bkOptions: BkOption[]
  libraryOpen: boolean
  onToggleLibrary: () => void
  quickPickOpen: boolean
  onToggleQuickPick: () => void
  onOpenLibraryForGroup: (groupId: string) => void
  editingRuleId: string | null
  onEditingRuleChange: (id: string | null) => void
  targetGroupId: string | null
  onTargetGroupChange: (id: string | null) => void
  onChangeSpec: (next: ScreenSpecWire) => void
  onOpenStock?: (code: string, name: string) => void
  squeezed?: boolean
}

function hasAnyBranchOrOrLogic(root: ScreenRuleNodeWire): boolean {
  if (root.kind === 'any') return true
  return (root.children ?? []).some(c => c.kind !== 'rule')
}

export function ConditionBuilder({
  spec,
  catalog,
  result,
  stale,
  watchGroups,
  bkOptions,
  libraryOpen,
  onToggleLibrary,
  quickPickOpen,
  onToggleQuickPick,
  onOpenLibraryForGroup,
  editingRuleId,
  onEditingRuleChange,
  targetGroupId,
  onTargetGroupChange,
  onChangeSpec,
  onOpenStock,
  squeezed = false,
}: ConditionBuilderProps) {
  const fieldMap = useMemo(() => new Map((catalog?.fields ?? []).map(f => [f.id, f])), [catalog])
  const blockMap = useMemo(() => new Map((catalog?.blocks ?? []).map(b => [b.id, b])), [catalog])
  const customMap = useMemo(
    () => new Map((catalog?.customIndicators ?? []).map(c => [String(c.id).toLowerCase(), c])),
    [catalog],
  )
  const histMap = useMemo(() => new Map((result?.histograms ?? []).map(h => [h.field, h])), [result?.histograms])
  const funnelMap = useMemo(() => buildFunnelLookup(result?.ruleFunnel), [result?.ruleFunnel])

  const root = useMemo(() => effectiveRuleTree(spec), [spec])
  const allRules = useMemo(() => collectTreeRules(root, false), [root])
  const isComplex = hasAnyBranchOrOrLogic(root)
  const activeTargetId = targetGroupId ?? root.id

  const resolve = (rule: ScreenRuleWire) => {
    const fDef = fieldMap.get(rule.field)
    const bDef = rule.field === 'block' ? blockMap.get(extractBlockRulePayload(rule).blockId) : undefined
    const cDef = rule.field.toLowerCase().startsWith('custom.') ? customMap.get(rule.field.split('.')[1]?.toLowerCase() ?? '') : undefined
    return {fDef, bDef, cDef, label: formatRuleChip(rule, fDef, bDef)}
  }
  const logic = ruleGroupsLogicText(spec, r => resolve(r).label)

  const matrixVisible = quickPickOpen && !squeezed
  const prefilter = (result?.ruleFunnel ?? []).filter(s => s.kind === 'scope' || s.kind === 'exclude')
  const afterExclude = prefilter.length ? prefilter[prefilter.length - 1].afterCount : result?.scopeCount
  const matched = result?.matchedCount
  const zero = matched === 0 && (afterExclude ?? 0) > 0
  const fmtCount = (n: number | undefined) => (n == null ? '—' : n.toLocaleString('en-US'))

  function handleClearAllRules() {
    onEditingRuleChange(null)
    onTargetGroupChange(null)
    onChangeSpec({...spec, rules: [], ruleGroups: undefined, where: undefined})
  }

  function handleAddOrBranch() {
    const {spec: next, addedBranchId} = addOrBranchAtRoot(spec)
    onChangeSpec(next)
    onTargetGroupChange(addedBranchId)
  }

  function renderConnector(parent: ScreenRuleNodeWire, leftIdx: number) {
    const isOr = parent.kind === 'any'
    return (
      <button
        type="button"
        onClick={() => onChangeSpec(toggleConnectorBetween(spec, parent.id, leftIdx))}
        title={isOr ? '当前为「或 (OR)」，点击切换为「且 (AND)」' : '当前为「且 (AND)」，点击切换为「或 (OR)」'}
        className={cn(
          'inline-flex h-[22px] shrink-0 items-center rounded-[5px] border px-1.5 text-[11px] font-medium transition-colors',
          isOr
            ? 'border-accent/50 bg-accent/12 text-accent hover:bg-accent/20'
            : 'border-line bg-tile/70 text-muted hover:border-sel-line hover:bg-hover hover:text-fg',
        )}
      >
        {isOr ? '或' : '且'}
      </button>
    )
  }

  function renderRulePill(node: ScreenRuleNodeWire, rule: ScreenRuleWire, parent: ScreenRuleNodeWire) {
    const {fDef, bDef, cDef, label} = resolve(rule)
    const stat = funnelMap.get(node.id) ?? funnelMap.get(rule.id)
    const editing = editingRuleId === rule.id
    const isOrParent = parent.kind === 'any'
    const parentUnion = isOrParent ? groupUnionCount(result?.ruleFunnel, parent.id) : undefined
    const bottleneck = Boolean(
      rule.enabled &&
        stat &&
        stat.beforeCount > 0 &&
        (isOrParent ? (parentUnion ?? stat.afterCount) === 0 : stat.afterCount === 0),
    )
    const relaxed = bottleneck ? relaxRuleOneStep(rule, fDef) : null
    const glossary: TermGlossaryWire | undefined = bDef?.glossary ?? fDef?.glossary ?? cDef?.glossary

    return (
      <div className="flex min-w-0 items-center gap-1 @max-[620px]:shrink-0">
        <div
          role="group"
          aria-label={label}
          className={cn(
            'group/pill inline-flex h-[30px] max-w-full items-center rounded-[7px] border bg-panel text-[12px] transition-colors',
            editing
              ? 'border-accent bg-row-on ring-2 ring-accent/15'
              : bottleneck
                ? 'border-warn bg-warn-bg/40'
                : 'border-line hover:border-sel-line hover:bg-hover/60',
            !rule.enabled && 'opacity-60',
          )}
        >
          <button
            type="button"
            role="checkbox"
            aria-checked={rule.enabled}
            aria-label={rule.enabled ? `停用条件 ${label}` : `启用条件 ${label}`}
            onClick={() => onChangeSpec(toggleRuleEnabledInTree(spec, rule.id))}
            className="flex h-full items-center pl-2 pr-1"
          >
            <span className={cn('flex size-3.5 items-center justify-center rounded-[4px] border', rule.enabled ? 'border-fg/80 bg-fg text-panel' : 'border-line bg-panel')}>
              {rule.enabled && <Check className="size-2.5" />}
            </span>
          </button>
          <button
            type="button"
            aria-expanded={editing}
            onClick={() => onEditingRuleChange(editing ? null : rule.id)}
            title="点击展开改参"
            className={cn('flex h-full min-w-0 cursor-pointer items-center gap-1 pr-1.5 text-left', !rule.enabled && 'line-through')}
          >
            <span className="truncate font-medium text-fg">{label}</span>
            {rule.enabled && stat && (
              <span
                className={cn('num rounded-[5px] px-1 text-[11px]', bottleneck ? 'bg-warn-bg font-semibold text-warn' : 'bg-tile text-muted', stale && 'opacity-55')}
                title={`步骤前 ${stat.beforeCount} → 通过 ${stat.passCount}（单条独立命中 ${stat.standaloneHit}）`}
              >
                {stat.passCount}
              </span>
            )}
            <ChevronDown className={cn('size-3 shrink-0 text-faint transition-transform group-hover/pill:text-fg', editing && 'rotate-180 text-accent')} />
          </button>
          {rule.enabled && stat && (stat.unknownCount ?? 0) > 0 && (
            <span className="flex h-full items-center pr-1">
              <UnknownItemsPopover
                compact
                count={stat.unknownCount ?? 0}
                items={stat.unknownSamples}
                label={`缺${stat.unknownCount}`}
                heading={`「${label}」缺数标的`}
                onOpenStock={onOpenStock}
              />
            </span>
          )}
          {glossary && (
            <span className="flex h-full items-center">
              <IndicatorGlossaryTip entry={termGlossaryToTipEntry(bDef?.name ?? fDef?.label ?? cDef?.name ?? rule.field, glossary)} compact triggerLabel={`查看 ${label} 术语解释`} align="start" />
            </span>
          )}
          <button
            type="button"
            onClick={() => {
              onChangeSpec(removeRuleFromTree(spec, rule.id))
              if (editing) onEditingRuleChange(null)
            }}
            aria-label={`移除条件 ${label}`}
            className="flex h-full items-center px-1.5 text-faint hover:text-fg"
          >
            <X className="size-3" />
          </button>
        </div>
        {bottleneck && (
          <span className="flex shrink-0 items-center gap-1 text-[11px] text-muted">
            <span className="text-warn">瓶颈</span>
            <button type="button" onClick={() => onChangeSpec(toggleRuleEnabledInTree(spec, rule.id))} className="rounded-[5px] px-1 text-fg underline decoration-line underline-offset-2 hover:bg-hover">
              停用
            </button>
            {relaxed && (
              <button type="button" onClick={() => onChangeSpec(upsertRuleInTree(spec, relaxed, parent.id))} className="rounded-[5px] px-1 text-fg underline decoration-line underline-offset-2 hover:bg-hover">
                {formatRelaxedRuleAction(relaxed, fDef)}
              </button>
            )}
          </span>
        )}
      </div>
    )
  }

  function renderSubBranch(branch: ScreenRuleNodeWire, depth: number, idx: number) {
    const kids = branch.children ?? []
    const isTarget = activeTargetId === branch.id
    const isOr = branch.kind === 'any'
    const branchStat = groupUnionCount(result?.ruleFunnel, branch.id)
    return (
      <div
        className={cn(
          'flex flex-col gap-1.5 rounded-[9px] border px-2.5 py-1.5 transition-colors',
          isTarget ? 'border-sel-line bg-row-on/65' : 'border-inner bg-tile/60',
          !branch.enabled && 'opacity-55',
        )}
      >
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => onTargetGroupChange(branch.id)}
            className="text-left text-[11.5px] font-semibold text-fg"
            title="点击设为快选/条件库添加的目标组"
          >
            {branch.name || `括号组 ${idx + 1}`}
            {isTarget && <span className="ml-1 text-[11px] font-normal text-accent">· 添加到此组</span>}
          </button>
          <Segmented<'all' | 'any'>
            ariaLabel={`${branch.name || `括号组 ${idx + 1}`} 组内逻辑`}
            size="sm"
            value={isOr ? 'any' : 'all'}
            onChange={val => onChangeSpec(toggleBranchLogic(spec, branch.id, val))}
            options={[
              {value: 'all', label: '且'},
              {value: 'any', label: '或'},
            ]}
          />
          {branchStat != null && (
            <span className={cn('num text-[11px] text-muted', stale && 'opacity-55')}>
              {isOr ? '并集' : '交集'} <strong className="text-fg">{branchStat}</strong>
            </span>
          )}
          <div className="ml-auto flex items-center gap-1">
            <button
              type="button"
              onClick={() => {
                onTargetGroupChange(branch.id)
                onOpenLibraryForGroup(branch.id)
              }}
              className="inline-flex items-center gap-0.5 rounded-ctl px-1.5 py-0.5 text-[11px] text-muted hover:bg-hover hover:text-fg"
            >
              <Plus className="size-3" />加条件
            </button>
            <button
              type="button"
              onClick={() => onChangeSpec(toggleBranchEnabled(spec, branch.id))}
              className="rounded-ctl px-1.5 py-0.5 text-[11px] text-muted hover:bg-hover hover:text-fg"
            >
              {branch.enabled ? '停用' : '启用'}
            </button>
            {kids.length > 0 && (
              <button
                type="button"
                title="拆开括号，把组内条件提升到上一层"
                onClick={() => onChangeSpec(unwrapBranch(spec, branch.id))}
                className="ib size-6 rounded-ctl text-faint hover:bg-hover hover:text-fg"
              >
                <Ungroup className="size-3" />
              </button>
            )}
            <button
              type="button"
              aria-label={`删除 ${branch.name || `括号组 ${idx + 1}`}`}
              onClick={() => {
                onChangeSpec(removeBranch(spec, branch.id))
                if (isTarget) onTargetGroupChange(null)
              }}
              className="ib size-6 rounded-ctl text-faint hover:bg-hover hover:text-fg"
            >
              <Trash2 className="size-3" />
            </button>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {kids.length === 0 ? (
            <span className="text-[11px] text-faint">点击下方快选标签或上方「+ 加条件」往此组添加条件</span>
          ) : (
            kids.map((child, ci) => (
              <div key={child.id} className="flex flex-wrap items-center gap-1.5">
                {ci > 0 && renderConnector(branch, ci - 1)}
                {child.kind === 'rule' && child.rule
                  ? renderRulePill(child, child.rule, branch)
                  : renderSubBranch(child, depth + 1, ci)}
              </div>
            ))
          )}
        </div>
      </div>
    )
  }

  function renderActiveEditor() {
    if (!editingRuleId) return null
    const rule = findRuleInTree(root, editingRuleId)
    if (!rule) return null
    const {fDef, bDef} = resolve(rule)
    const hist: ScreenerHistogramWire | undefined = histMap.get(rule.field)
    return (
      <div className="@container mt-1.5 rounded-[9px] border border-sel-line bg-panel p-2.5">
        <RuleEditorFields
          key={rule.id}
          rule={rule}
          field={fDef as ScreenFieldDefWire | undefined}
          block={bDef as PatternBlockWire | undefined}
          histogram={hist}
          glossary={customMapGlossary(rule, customMap)}
          onApply={next => onChangeSpec(upsertRuleInTree(spec, next))}
          onDelete={() => {
            onChangeSpec(removeRuleFromTree(spec, rule.id))
            onEditingRuleChange(null)
          }}
          onClose={() => onEditingRuleChange(null)}
        />
      </div>
    )
  }

  const rootKids = root.children ?? []

  return (
    <section
      aria-label="当前草案条件"
      className={cn(
        'flex shrink-0 flex-col gap-1.5 overflow-y-auto border-b border-line bg-panel px-3 py-2',
        squeezed ? 'max-h-[30%]' : matrixVisible ? 'max-h-[54%]' : 'max-h-[46%]',
      )}
    >
      {!matrixVisible && (
        <ScopeGuardRow
          spec={spec}
          result={result}
          stale={stale}
          watchGroups={watchGroups}
          bkOptions={bkOptions}
          libraryOpen={libraryOpen}
          onToggleLibrary={onToggleLibrary}
          quickPickOpen={quickPickOpen}
          onToggleQuickPick={onToggleQuickPick}
          onChangeSpec={onChangeSpec}
        />
      )}

      {/* 顶部已选条件控制行 */}
      <div className="flex flex-wrap items-center gap-1.5 @max-[620px]:flex-nowrap @max-[620px]:overflow-x-auto">
        <span className="shrink-0 text-[11.5px] font-medium text-muted">已选条件</span>
        {!isComplex ? (
          rootKids.length > 0 ? (
            rootKids.map((child, ci) =>
              child.kind === 'rule' && child.rule ? (
                <div key={child.id} className="flex items-center gap-1.5 @max-[620px]:shrink-0">
                  {ci > 0 && renderConnector(root, ci - 1)}
                  {renderRulePill(child, child.rule, root)}
                </div>
              ) : null,
            )
          ) : (
            <span className="shrink-0 text-[11.5px] text-faint">点击下方标签一键选股</span>
          )
        ) : (
          <span className="min-w-0 truncate rounded-[5px] bg-tile px-2 py-0.5 text-[11.5px] text-fg" title={logic}>
            {logic}
          </span>
        )}

        {allRules.length > 0 && (
          <button
            type="button"
            onClick={handleClearAllRules}
            className="shrink-0 rounded-ctl px-1.5 py-0.5 text-[11px] text-muted hover:bg-hover hover:text-fg"
          >
            清空
          </button>
        )}

        <div className="ml-auto flex shrink-0 items-center gap-1.5">
          {matrixVisible && (
            <div
              className={cn('flex items-center gap-1 whitespace-nowrap text-[11px] text-muted transition-opacity @max-[760px]:hidden', stale && 'opacity-55')}
              title="范围 → 排雷后 → 命中"
            >
              <strong className="num text-[12px] font-semibold text-fg">{fmtCount(result?.scopeCount)}</strong>
              <span>→</span>
              <strong className="num text-[12px] font-semibold text-fg">{fmtCount(afterExclude)}</strong>
              <span>→</span>
              <strong className={cn('num text-[12px] font-semibold', zero ? 'text-warn' : 'text-fg')}>{fmtCount(matched)}</strong>
            </div>
          )}
          <button
            type="button"
            onClick={handleAddOrBranch}
            title="新建一条顶层「或 (OR)」备用路径，支持 (A 且 B) 或 (C 且 D)"
            className="inline-flex h-7 shrink-0 items-center gap-1 rounded-ctl border border-dashed border-line px-2 text-[11px] text-muted hover:border-sel-line hover:bg-hover hover:text-fg"
          >
            <Plus className="size-3" />加「或」分支
          </button>
          {matrixVisible && (
            <>
              <button
                type="button"
                aria-expanded={true}
                onClick={onToggleQuickPick}
                className="btn inline-flex h-7 shrink-0 items-center gap-1 whitespace-nowrap px-2 text-[11.5px]"
              >
                <span>收起快选</span>
                <ChevronUp className="size-3.5 text-muted" />
              </button>
              <button
                type="button"
                aria-pressed={libraryOpen}
                onClick={onToggleLibrary}
                className="btn inline-flex h-7 shrink-0 items-center gap-1 whitespace-nowrap px-2 text-[11.5px]"
              >
                <Library className="size-3.5 text-muted" />
                <span>全部指标</span>
              </button>
            </>
          )}
        </div>
      </div>

      {/* 复杂组合态：显式递归括号树（支持 A 且 (B 或 C) 与 (A 且 B) 或 (C 且 D)） */}
      {isComplex && (
        <div className="flex flex-wrap items-center gap-1.5">
          {rootKids.map((child, ci) => (
            <div key={child.id} className="flex flex-wrap items-center gap-1.5">
              {ci > 0 && renderConnector(root, ci - 1)}
              {child.kind === 'rule' && child.rule
                ? renderRulePill(child, child.rule, root)
                : renderSubBranch(child, 1, ci)}
            </div>
          ))}
        </div>
      )}

      {renderActiveEditor()}

      {matrixVisible && (
        <QuickPickMatrix
          spec={spec}
          catalog={catalog}
          watchGroups={watchGroups}
          bkOptions={bkOptions}
          targetGroupId={activeTargetId}
          onChangeSpec={onChangeSpec}
          onEditRule={id => onEditingRuleChange(id)}
        />
      )}
    </section>
  )
}

function customMapGlossary(rule: ScreenRuleWire, customMap: Map<string, CustomIndicatorSpecWire>): TermGlossaryWire | undefined {
  if (!rule.field.toLowerCase().startsWith('custom.')) return undefined
  return customMap.get(rule.field.split('.')[1]?.toLowerCase() ?? '')?.glossary
}
