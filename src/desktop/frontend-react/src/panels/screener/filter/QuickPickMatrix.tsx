import {useMemo, useState} from 'react'
import {Check, ChevronDown, SlidersHorizontal, X} from 'lucide-react'
import type {
  PatternBlockWire,
  ScreenFieldDefWire,
  ScreenRuleWire,
  ScreenSpecWire,
  ScreenerCatalogWire,
} from '../../../core/screenerWire'
import {CommandSearch, type CommandSearchItem} from '../../../ui/CommandSearch'
import {Popover} from '../../../ui/Popover'
import {cn} from '../../../lib/cn'
import {
  BOARD_OPTIONS,
  buildBlockRule,
  extractBlockRulePayload,
  formatRuleChip,
  parseChineseNumber,
  resolveSpecExclusions,
  toEditableNumber,
  updateSpecExclusions,
} from '../model'
import {effectiveRuleTree, removeNodeFromTree, upsertRuleAtNodeId} from '../ruleTree'
import type {BkOption, WatchGroupOption} from './ScopeGuardRow'

export interface QuickPickMatrixProps {
  spec: ScreenSpecWire
  catalog: ScreenerCatalogWire | null
  watchGroups: WatchGroupOption[]
  bkOptions: BkOption[]
  targetGroupId?: string | null
  onChangeSpec: (next: ScreenSpecWire) => void
  onEditRule?: (ruleId: string) => void
}

interface QuickTagSpec {
  type: 'field' | 'block'
  id: string
  label: string
}

interface QuickRowSpec {
  id: string
  title: string
  items: readonly QuickTagSpec[]
}

const QUICK_ROWS: readonly QuickRowSpec[] = [
  {
    id: 'guanlan',
    title: '观澜特色',
    items: [
      {type: 'field', id: 'boxz_breakout', label: '箱体Z·突破☆'},
      {type: 'field', id: 'boxz_resonance', label: '箱体Z·共振◆'},
      {type: 'field', id: 'boxz_tight', label: '箱体Z·五线粘合'},
      {type: 'field', id: 'td_yellow', label: '顶底·黄K趋势'},
      {type: 'field', id: 'td_bottom_confirm', label: '顶底·底确认'},
      {type: 'field', id: 'td_yellow_out', label: '顶底·黄转出'},
      {type: 'field', id: 'pvol_is_heap', label: 'PVOL·堆量'},
      {type: 'field', id: 'pvol_liang_wang', label: 'PVOL·量王'},
      {type: 'field', id: 'pvol_v5_up', label: 'PVOL·五倍量涨'},
      {type: 'field', id: 'pvol_shrink', label: 'PVOL·缩倍量'},
      {type: 'field', id: 'pvol_vol_yin_y', label: 'PVOL·黄K放量阴'},
      {type: 'field', id: 'pvol_fake_yin', label: 'PVOL·假阴真阳'},
      {type: 'field', id: 'fish_gold', label: '捕捞·金叉'},
      {type: 'field', id: 'fish_big_fish', label: '捕捞·大鱼'},
      {type: 'field', id: 'fish_level', label: '捕捞·叠柱'},
    ],
  },
  {
    id: 'capital',
    title: '资金行为',
    items: [
      {type: 'field', id: 'sina_net_amount', label: '新浪净流入'},
      {type: 'field', id: 'sina_net_pct', label: '新浪净占比'},
      {type: 'field', id: 'main_net', label: '主力净额'},
      {type: 'field', id: 'main_net_pct', label: '主力净占比'},
      {type: 'field', id: 'in_lhb', label: '当日龙虎榜'},
      {type: 'field', id: 'lhb_net_buy', label: '龙虎榜净买'},
      {type: 'field', id: 'margin_net_buy', label: '融资净买入'},
      {type: 'field', id: 'margin_balance', label: '融资余额'},
      {type: 'field', id: 'northbound_ratio', label: '北向持股'},
      {type: 'field', id: 'chip_profit_ratio', label: '筹码获利盘'},
    ],
  },
  {
    id: 'technical',
    title: '技术形态',
    items: [
      {type: 'block', id: 'ma_bull_align', label: '均线多头'},
      {type: 'block', id: 'pullback_ma', label: '缩量回踩'},
      {type: 'block', id: 'vol_breakout_high', label: '放量突破前高'},
      {type: 'block', id: 'new_high', label: '创60日新高'},
      {type: 'block', id: 'macd_golden_cross', label: 'MACD金叉'},
      {type: 'block', id: 'macd_golden_above_zero', label: '水上金叉'},
      {type: 'block', id: 'kdj_low_golden_cross', label: 'KDJ低位金叉'},
      {type: 'block', id: 'boll_break_upper', label: '破布林上轨'},
      {type: 'field', id: 'drawdown_20d', label: '20日回撤'},
      {type: 'field', id: 'bias_20', label: '20日乖离'},
    ],
  },
  {
    id: 'financial',
    title: '公司财务',
    items: [
      {type: 'field', id: 'roe', label: '加权ROE'},
      {type: 'field', id: 'profit_yoy', label: '净利增速'},
      {type: 'field', id: 'revenue_yoy', label: '营收增速'},
      {type: 'field', id: 'gross_margin', label: '毛利率'},
      {type: 'field', id: 'dividend_yield', label: '高股息'},
      {type: 'field', id: 'pe_ttm', label: '市盈率'},
      {type: 'field', id: 'pb', label: '市净率'},
      {type: 'field', id: 'pe_percentile_3y', label: '3年PE分位'},
      {type: 'field', id: 'net_profit', label: '归母净利'},
    ],
  },
  {
    id: 'quote',
    title: '行情表现',
    items: [
      {type: 'field', id: 'change_pct', label: '涨跌幅'},
      {type: 'field', id: 'amount', label: '成交额'},
      {type: 'field', id: 'turnover', label: '换手率'},
      {type: 'field', id: 'float_mv', label: '流通市值'},
      {type: 'field', id: 'total_mv', label: '总市值'},
      {type: 'field', id: 'volume_ratio', label: '量比'},
      {type: 'field', id: 'price', label: '现价'},
      {type: 'field', id: 'amplitude', label: '振幅'},
      {type: 'field', id: 'pct_5d', label: '5日涨幅'},
      {type: 'field', id: 'pct_20d', label: '20日涨幅'},
      {type: 'field', id: 'pos_60d', label: '60日分位'},
    ],
  },
  {
    id: 'short_events',
    title: '短线公告',
    items: [
      {type: 'field', id: 'in_zt', label: '今日涨停'},
      {type: 'field', id: 'in_yzt', label: '昨日涨停'},
      {type: 'field', id: 'in_zb', label: '今日炸板'},
      {type: 'field', id: 'board_count', label: '连板数'},
      {type: 'field', id: 'seal_fund', label: '封单额'},
      {type: 'field', id: 'first_seal', label: '首封时间'},
      {type: 'field', id: 'hot_rank', label: '人气热榜'},
      {type: 'field', id: 'zt_count_10d', label: '10日涨停'},
      {type: 'field', id: 'earnings_forecast_type', label: '业绩预告'},
      {type: 'field', id: 'forecast_profit_yoy', label: '预告增幅'},
      {type: 'field', id: 'buyback_active', label: '正在回购'},
      {type: 'field', id: 'inst_survey_30d', label: '30日调研'},
    ],
  },
]

const MARKET_SCOPES: readonly {kind: string; value: string; label: string}[] = [
  {kind: 'all', value: '', label: '全部A股'},
  {kind: 'market', value: '主板', label: '主板'},
  {kind: 'market', value: '创业板', label: '创业板'},
  {kind: 'market', value: '科创板', label: '科创板'},
  {kind: 'market', value: '北交所', label: '北交所'},
  {kind: 'pool', value: 'zt', label: '今日涨停池'},
  {kind: 'pool', value: 'yzt', label: '昨日涨停池'},
]

let quickSeq = 0
function nextQuickRuleId(prefix: string): string {
  quickSeq = (quickSeq + 1) % 1296
  return `r_qp_${prefix}_${Date.now().toString(36)}${quickSeq.toString(36)}`
}

function findNodeById(
  node: ReturnType<typeof effectiveRuleTree>,
  nodeId: string,
): ReturnType<typeof effectiveRuleTree> | undefined {
  if (node.id === nodeId) return node
  for (const child of node.children ?? []) {
    const hit = findNodeById(child, nodeId)
    if (hit) return hit
  }
  return undefined
}

function findMatchingNode(
  spec: ScreenSpecWire,
  item: QuickTagSpec,
  targetGroupId?: string | null,
): {nodeId: string; rule: ScreenRuleWire} | undefined {
  const root = effectiveRuleTree(spec)
  const scopeNode = targetGroupId ? findNodeById(root, targetGroupId) ?? root : root
  for (const child of scopeNode.children ?? []) {
    if (child.kind !== 'rule' || !child.rule || !child.rule.enabled) continue
    const r = child.rule
    if (item.type === 'field' && r.field === item.id) return {nodeId: child.id, rule: r}
    if (item.type === 'block' && r.field === 'block' && extractBlockRulePayload(r).blockId === item.id) {
      return {nodeId: child.id, rule: r}
    }
  }
  return undefined
}

function shortValueHint(rule: ScreenRuleWire, fDef?: ScreenFieldDefWire, bDef?: PatternBlockWire): string {
  const full = formatRuleChip(rule, fDef, bDef)
  const label = fDef?.label ?? bDef?.name ?? ''
  if (label && full.startsWith(label)) {
    return full.slice(label.length).trim()
  }
  return ''
}

export function QuickPickMatrix({
  spec,
  catalog,
  watchGroups,
  bkOptions,
  targetGroupId,
  onChangeSpec,
  onEditRule,
}: QuickPickMatrixProps) {
  const [openKey, setOpenKey] = useState<string | null>(null)
  const [boardPopOpen, setBoardPopOpen] = useState(false)
  const [groupPopOpen, setGroupPopOpen] = useState(false)
  const [exclPopOpen, setExclPopOpen] = useState(false)

  const fieldMap = useMemo(() => new Map((catalog?.fields ?? []).map(f => [f.id, f])), [catalog])
  const blockMap = useMemo(() => new Map((catalog?.blocks ?? []).map(b => [b.id, b])), [catalog])

  const ex = resolveSpecExclusions(spec)
  const extraExclCount = (ex.excludeNewDays > 0 ? 1 : 0) + ex.excludeBoards.length

  const bkItems = useMemo<CommandSearchItem[]>(
    () => bkOptions.map(b => ({id: b.code, label: b.name, group: '行业/概念板块', hint: b.code, keywords: `${b.code} ${b.name}`})),
    [bkOptions],
  )
  const activeBoardName = useMemo(() => {
    if (spec.scope?.kind !== 'board') return null
    const hit = bkOptions.find(b => b.code === spec.scope?.value)
    return hit?.name ?? spec.scope?.value ?? null
  }, [spec.scope, bkOptions])
  const activeGroupName = useMemo(() => {
    if (spec.scope?.kind !== 'group') return null
    if (!spec.scope.value || spec.scope.value === '0') return '全部自选'
    return watchGroups.find(g => String(g.ID) === spec.scope?.value)?.name ?? `自选#${spec.scope.value}`
  }, [spec.scope, watchGroups])

  const tagBtn = (active: boolean) =>
    cn(
      'inline-flex h-[24px] shrink-0 items-center gap-0.5 rounded-[5px] border px-1.5 text-[11.5px] transition-colors',
      active
        ? 'border-sel-line bg-row-on font-medium text-fg'
        : 'border-transparent text-muted hover:border-line hover:bg-hover hover:text-fg',
    )

  return (
    <div aria-label="高频快选矩阵" className="flex flex-col gap-1 border-t border-inner pt-1.5">
      {/* Row 0: 股票市场与排雷 */}
      <div className="flex items-start gap-2">
        <span className="mt-[3px] w-[66px] shrink-0 border-l-2 border-sel-line pl-1.5 text-[11px] font-semibold text-muted">
          股票市场
        </span>
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1 gap-y-1">
          {MARKET_SCOPES.map(s => {
            const on = (spec.scope?.kind || 'all') === s.kind && (spec.scope?.value || '') === s.value
            return (
              <button
                key={`${s.kind}:${s.value}`}
                type="button"
                aria-pressed={on}
                onClick={() => onChangeSpec({...spec, scope: {kind: s.kind, value: s.value || undefined}})}
                className={tagBtn(on)}
              >
                {on && <Check className="size-3 shrink-0 text-accent" />}
                <span>{s.label}</span>
              </button>
            )
          })}

          {watchGroups.length > 0 && (
            <Popover
              open={groupPopOpen}
              onOpenChange={setGroupPopOpen}
              className="w-[200px] p-1"
              trigger={
                <button type="button" className={tagBtn(Boolean(activeGroupName))}>
                  {activeGroupName && <Check className="size-3 shrink-0 text-accent" />}
                  <span>{activeGroupName ? `自选:${activeGroupName}` : '自选分组'}</span>
                  <ChevronDown className="size-3 text-faint" />
                </button>
              }
            >
              <div className="flex max-h-[220px] flex-col gap-0.5 overflow-y-auto">
                <button
                  type="button"
                  onClick={() => {
                    onChangeSpec({...spec, scope: {kind: 'group', value: '0'}})
                    setGroupPopOpen(false)
                  }}
                  className="rounded-ctl px-2 py-1 text-left text-[11.5px] text-fg hover:bg-hover"
                >
                  我的全部自选
                </button>
                {watchGroups.map(g => (
                  <button
                    key={g.ID}
                    type="button"
                    onClick={() => {
                      onChangeSpec({...spec, scope: {kind: 'group', value: String(g.ID)}})
                      setGroupPopOpen(false)
                    }}
                    className="rounded-ctl px-2 py-1 text-left text-[11.5px] text-fg hover:bg-hover"
                  >
                    {g.name}
                  </button>
                ))}
              </div>
            </Popover>
          )}

          {bkItems.length > 0 && (
            <Popover
              open={boardPopOpen}
              onOpenChange={setBoardPopOpen}
              className="w-[260px] p-0"
              trigger={
                <button type="button" className={tagBtn(Boolean(activeBoardName))}>
                  {activeBoardName && <Check className="size-3 shrink-0 text-accent" />}
                  <span className="max-w-[96px] truncate">{activeBoardName ? `板块:${activeBoardName}` : '选择板块'}</span>
                  <ChevronDown className="size-3 text-faint" />
                </button>
              }
            >
              <CommandSearch
                items={bkItems}
                placeholder="搜索行业 / 概念板块…"
                onSelect={item => {
                  onChangeSpec({...spec, scope: {kind: 'board', value: item.id}})
                  setBoardPopOpen(false)
                }}
              />
            </Popover>
          )}

          <span className="mx-0.5 h-3.5 w-px bg-inner" aria-hidden="true" />

          <button
            type="button"
            aria-pressed={ex.excludeSt}
            onClick={() => onChangeSpec(updateSpecExclusions(spec, {excludeSt: !ex.excludeSt}))}
            className={tagBtn(ex.excludeSt)}
          >
            {ex.excludeSt && <Check className="size-3 shrink-0 text-accent" />}
            <span>除ST</span>
          </button>
          <button
            type="button"
            aria-pressed={ex.excludeSuspended}
            onClick={() => onChangeSpec(updateSpecExclusions(spec, {excludeSuspended: !ex.excludeSuspended}))}
            className={tagBtn(ex.excludeSuspended)}
          >
            {ex.excludeSuspended && <Check className="size-3 shrink-0 text-accent" />}
            <span>除停牌</span>
          </button>
          <Popover
            open={exclPopOpen}
            onOpenChange={setExclPopOpen}
            className="w-[250px]"
            trigger={
              <button type="button" className={tagBtn(extraExclCount > 0)}>
                <span>剔除股票{extraExclCount > 0 ? `(${extraExclCount})` : ''}</span>
                <ChevronDown className="size-3 text-faint" />
              </button>
            }
          >
            <div className="flex flex-col gap-2 text-[11.5px]">
              <div>
                <div className="mb-1 text-[11px] font-medium text-muted">排除上市不足天数（次新股）</div>
                <div className="flex flex-wrap gap-1">
                  {[0, 30, 60, 120, 250].map(days => (
                    <button
                      key={days}
                      type="button"
                      onClick={() => onChangeSpec(updateSpecExclusions(spec, {excludeNewDays: days}))}
                      className={cn(
                        'rounded-ctl border px-2 py-0.5 text-[11px]',
                        ex.excludeNewDays === days
                          ? 'border-sel-line bg-row-on font-medium text-fg'
                          : 'border-line bg-panel text-muted hover:bg-hover',
                      )}
                    >
                      {days === 0 ? '不限' : `<${days}天`}
                    </button>
                  ))}
                </div>
              </div>
              <div>
                <div className="mb-1 text-[11px] font-medium text-muted">排除板块</div>
                <div className="flex flex-wrap gap-1">
                  {BOARD_OPTIONS.map(board => {
                    const checked = ex.excludeBoards.includes(board)
                    return (
                      <button
                        key={board}
                        type="button"
                        onClick={() =>
                          onChangeSpec(
                            updateSpecExclusions(spec, {
                              excludeBoards: checked
                                ? ex.excludeBoards.filter(x => x !== board)
                                : [...ex.excludeBoards, board],
                            }),
                          )
                        }
                        className={cn(
                          'rounded-ctl border px-2 py-0.5 text-[11px]',
                          checked
                            ? 'border-sel-line bg-row-on font-medium text-fg'
                            : 'border-line bg-panel text-muted hover:bg-hover',
                        )}
                      >
                        排除{board}
                      </button>
                    )
                  })}
                </div>
              </div>
            </div>
          </Popover>
        </div>
      </div>

      {/* Rows 1-6: 业务域语义标签矩阵 */}
      {QUICK_ROWS.map(row => {
        const available = row.items.filter(item =>
          item.type === 'field' ? fieldMap.has(item.id) : blockMap.has(item.id),
        )
        if (!available.length) return null
        return (
          <div key={row.id} className="flex items-start gap-2">
            <span className="mt-[3px] w-[66px] shrink-0 border-l-2 border-inner pl-1.5 text-[11px] font-semibold text-muted">
              {row.title}
            </span>
            <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-1 gap-y-1">
              {available.map(item => {
                const key = `${item.type}:${item.id}`
                const matchedNode = findMatchingNode(spec, item, targetGroupId)
                const matched = matchedNode?.rule
                const fDef = item.type === 'field' ? fieldMap.get(item.id) : undefined
                const bDef = item.type === 'block' ? blockMap.get(item.id) : undefined
                const isDirectToggle =
                  (item.type === 'field' && fDef?.kind === 'bool') ||
                  (item.type === 'block' && !(bDef?.params?.length))

                if (isDirectToggle) {
                  return (
                    <button
                      key={key}
                      type="button"
                      aria-pressed={Boolean(matched)}
                      title={fDef?.glossary?.summary || bDef?.description || item.label}
                      onClick={() => {
                        if (matchedNode) {
                          onChangeSpec(removeNodeFromTree(spec, matchedNode.nodeId))
                          return
                        }
                        const rule: ScreenRuleWire =
                          item.type === 'field'
                            ? {id: nextQuickRuleId(item.id), field: item.id, op: '==', value: true, enabled: true}
                            : buildBlockRule(bDef!, undefined, nextQuickRuleId(`blk_${item.id}`))
                        onChangeSpec(upsertRuleAtNodeId(spec, null, rule, targetGroupId ?? undefined))
                      }}
                      className={tagBtn(Boolean(matched))}
                    >
                      {matched && <Check className="size-3 shrink-0 text-accent" />}
                      <span>{item.label}</span>
                    </button>
                  )
                }

                const hint = matched ? shortValueHint(matched, fDef, bDef) : ''
                return (
                  <Popover
                    key={key}
                    open={openKey === key}
                    onOpenChange={open => setOpenKey(open ? key : null)}
                    className="w-[260px]"
                    trigger={
                      <button
                        type="button"
                        aria-pressed={Boolean(matched)}
                        title={fDef?.glossary?.summary || bDef?.description || item.label}
                        className={tagBtn(Boolean(matched))}
                      >
                        {matched && <Check className="size-3 shrink-0 text-accent" />}
                        <span>{item.label}</span>
                        {hint && <span className="num text-[11px] text-accent">{hint}</span>}
                        <ChevronDown className="size-3 shrink-0 text-faint" />
                      </button>
                    }
                  >
                    <QuickTagPopoverBody
                      field={fDef}
                      block={bDef}
                      matched={matched}
                      onApply={rule => {
                        onChangeSpec(upsertRuleAtNodeId(spec, matchedNode?.nodeId, rule, targetGroupId ?? undefined))
                        setOpenKey(null)
                      }}
                      onRemove={() => {
                        if (matchedNode) onChangeSpec(removeNodeFromTree(spec, matchedNode.nodeId))
                        setOpenKey(null)
                      }}
                      onOpenInlineEditor={
                        matched && onEditRule
                          ? () => {
                              setOpenKey(null)
                              onEditRule(matched.id)
                            }
                          : undefined
                      }
                    />
                  </Popover>
                )
              })}
            </div>
          </div>
        )
      })}
    </div>
  )
}

function QuickTagPopoverBody({
  field,
  block,
  matched,
  onApply,
  onRemove,
  onOpenInlineEditor,
}: {
  field?: ScreenFieldDefWire
  block?: PatternBlockWire
  matched?: ScreenRuleWire
  onApply: (rule: ScreenRuleWire) => void
  onRemove: (ruleId: string) => void
  onOpenInlineEditor?: () => void
}) {
  const [op, setOp] = useState<string>(() => matched?.op || field?.ops?.[0] || '>=')
  const [v1, setV1] = useState<string>(() =>
    matched ? toEditableNumber(matched.value, field?.scaleHint) : '',
  )
  const [v2, setV2] = useState<string>(() =>
    matched ? toEditableNumber(matched.value2, field?.scaleHint) : '',
  )
  const [blockParams, setBlockParams] = useState<Record<string, string>>(() => {
    const out: Record<string, string> = {}
    const existing = matched ? extractBlockRulePayload(matched).params : {}
    for (const p of block?.params ?? []) {
      const val = existing[p.key]
      const init = typeof val === 'number' && Number.isFinite(val) ? val : p.default
      out[p.key] = String(init)
    }
    return out
  })
  const [selectedEnums, setSelectedEnums] = useState<string[]>(() => {
    if (!matched) return []
    if (Array.isArray(matched.value)) return matched.value.map(String)
    return matched.value ? [String(matched.value)] : []
  })
  const [err, setErr] = useState<string | null>(null)

  if (block) {
    const applyBlock = () => {
      const parsed: Record<string, number> = {}
      for (const p of block.params ?? []) {
        const raw = (blockParams[p.key] ?? '').trim()
        if (!raw) {
          setErr(`请填写「${p.label}」数值`)
          return
        }
        const n = Number(raw)
        if (!Number.isFinite(n)) {
          setErr(`「${p.label}」须为有效数字`)
          return
        }
        if (typeof p.min === 'number' && n < p.min) {
          setErr(`「${p.label}」不能小于 ${p.min}`)
          return
        }
        if (typeof p.max === 'number' && n > p.max) {
          setErr(`「${p.label}」不能大于 ${p.max}`)
          return
        }
        parsed[p.key] = p.integer ? Math.round(n) : n
      }
      setErr(null)
      onApply(buildBlockRule(block, parsed, matched?.id ?? nextQuickRuleId(`blk_${block.id}`)))
    }
    return (
      <div className="flex flex-col gap-2 text-[11.5px]">
        <div>
          <div className="font-semibold text-fg">{block.name}</div>
          {block.description && <div className="mt-0.5 text-[11px] text-muted">{block.description}</div>}
        </div>
        {(block.params ?? []).length > 0 && (
          <div className="grid grid-cols-2 gap-1.5">
            {(block.params ?? []).map(p => (
              <label key={p.key} className="flex flex-col gap-0.5">
                <span className="text-[11px] text-muted">{p.label}{p.unit ? `(${p.unit})` : ''}</span>
                <input
                  type="number"
                  value={blockParams[p.key] ?? String(p.default)}
                  min={p.min}
                  max={p.max}
                  step={p.step || 1}
                  onChange={e => {
                    setBlockParams(prev => ({...prev, [p.key]: e.target.value}))
                    setErr(null)
                  }}
                  className="field num h-7 px-2 text-[11.5px]"
                />
              </label>
            ))}
          </div>
        )}
        {err && <div className="text-[11px] text-warn">{err}</div>}
        <div className="flex items-center justify-between gap-1.5 border-t border-inner pt-1.5">
          {matched ? (
            <button type="button" onClick={() => onRemove(matched.id)} className="inline-flex items-center gap-0.5 text-[11px] text-muted hover:text-fg">
              <X className="size-3" />取消此条件
            </button>
          ) : (
            <span className="text-[11px] text-faint">按当前参数启用</span>
          )}
          <button
            type="button"
            onClick={applyBlock}
            className="btn btn-pri h-7 px-2.5 text-[11.5px]"
          >
            {matched ? '更新形态' : '确认添加'}
          </button>
        </div>
      </div>
    )
  }

  if (!field) return null

  const ruleId = matched?.id ?? nextQuickRuleId(field.id)

  if (field.kind === 'enum' && field.enumOptions?.length) {
    return (
      <div className="flex flex-col gap-2 text-[11.5px]">
        <div className="font-semibold text-fg">{field.label}</div>
        <div className="flex flex-wrap gap-1">
          {field.enumOptions.map(opt => {
            const on = selectedEnums.includes(opt)
            return (
              <button
                key={opt}
                type="button"
                onClick={() => setSelectedEnums(prev => (on ? prev.filter(x => x !== opt) : [...prev, opt]))}
                className={cn(
                  'rounded-ctl border px-2 py-0.5 text-[11px]',
                  on ? 'border-accent bg-accent/12 font-medium text-accent' : 'border-line bg-panel text-muted hover:bg-hover',
                )}
              >
                {opt}
              </button>
            )
          })}
        </div>
        <div className="flex items-center justify-between border-t border-inner pt-1.5">
          {matched ? (
            <button type="button" onClick={() => onRemove(matched.id)} className="inline-flex items-center gap-0.5 text-[11px] text-muted hover:text-fg">
              <X className="size-3" />取消此条件
            </button>
          ) : <span />}
          <button
            type="button"
            disabled={!selectedEnums.length}
            onClick={() => onApply({id: ruleId, field: field.id, op: 'in', value: selectedEnums, enabled: true})}
            className="btn btn-pri h-7 px-2.5 text-[11.5px] disabled:opacity-45"
          >
            应用
          </button>
        </div>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-2 text-[11.5px]">
      <div className="flex items-center justify-between gap-2">
        <span className="font-semibold text-fg">{field.label}</span>
        {field.unit && (
          <span className="rounded-ctl bg-tile px-1.5 py-0.5 text-[11px] text-muted">
            {field.scaleHint === 'yi' ? '亿元' : field.unit}
          </span>
        )}
      </div>

      {field.presets && field.presets.length > 0 && (
        <div className="flex flex-wrap gap-1">
          {field.presets.map(p => (
            <button
              key={p.label}
              type="button"
              onClick={() => onApply({id: ruleId, field: field.id, op: p.op, value: p.value, value2: p.value2, enabled: true})}
              className="rounded-ctl border border-line bg-tile/60 px-2 py-1 text-[11px] text-fg transition-colors hover:border-accent hover:bg-row-on"
            >
              {p.label}
            </button>
          ))}
        </div>
      )}

      {field.kind === 'number' && (
        <form
          className="flex flex-col gap-1.5 border-t border-inner pt-1.5"
          onSubmit={e => {
            e.preventDefault()
            const n1 = parseChineseNumber(v1, field.scaleHint)
            if (n1 === null) {
              setErr('请输入有效数值')
              return
            }
            if (op === 'between') {
              const n2 = parseChineseNumber(v2, field.scaleHint)
              if (n2 === null) {
                setErr('请输入区间上限')
                return
              }
              onApply({id: ruleId, field: field.id, op: 'between', value: Math.min(n1, n2), value2: Math.max(n1, n2), enabled: true})
            } else {
              onApply({id: ruleId, field: field.id, op, value: n1, enabled: true})
            }
          }}
        >
          <div className="flex items-center gap-1">
            {(['>=', '<=', 'between'] as const).map(o => (
              <button
                key={o}
                type="button"
                onClick={() => setOp(o)}
                className={cn(
                  'rounded-ctl border px-1.5 py-0.5 text-[11px]',
                  op === o ? 'border-accent bg-accent/12 font-medium text-accent' : 'border-line text-muted hover:bg-hover',
                )}
              >
                {o === '>=' ? '≥' : o === '<=' ? '≤' : '区间'}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-1">
            <input
              type="text"
              value={v1}
              onChange={e => {
                setV1(e.target.value)
                setErr(null)
              }}
              placeholder={field.scaleHint === 'yi' ? '如 5（亿）' : '自定义值'}
              className="field num h-7 min-w-0 flex-1 px-2 text-[11.5px]"
            />
            {op === 'between' && (
              <>
                <span className="text-[11px] text-faint">~</span>
                <input
                  type="text"
                  value={v2}
                  onChange={e => {
                    setV2(e.target.value)
                    setErr(null)
                  }}
                  placeholder="上限"
                  className="field num h-7 min-w-0 flex-1 px-2 text-[11.5px]"
                />
              </>
            )}
            <button type="submit" className="btn btn-pri h-7 shrink-0 px-2 text-[11.5px]">
              确定
            </button>
          </div>
          {err && <div className="text-[11px] text-warn">{err}</div>}
        </form>
      )}

      {(matched || onOpenInlineEditor) && (
        <div className="flex items-center justify-between border-t border-inner pt-1.5">
          {matched ? (
            <button type="button" onClick={() => onRemove(matched.id)} className="inline-flex items-center gap-0.5 text-[11px] text-muted hover:text-fg">
              <X className="size-3" />取消此条件
            </button>
          ) : <span />}
          {onOpenInlineEditor && (
            <button type="button" onClick={onOpenInlineEditor} className="inline-flex items-center gap-1 text-[11px] text-accent hover:underline">
              <SlidersHorizontal className="size-3" />直方图精调
            </button>
          )}
        </div>
      )}
    </div>
  )
}
