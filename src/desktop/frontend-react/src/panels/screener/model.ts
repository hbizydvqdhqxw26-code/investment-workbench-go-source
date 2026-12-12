import {normalizeCode} from '../../lib/contract.ts'
import type {
  PatternBlockWire,
  RuleFunnelStatWire,
  ScreenExclusionsWire,
  ScreenFieldDefWire,
  ScreenRuleGroupWire,
  ScreenRuleWire,
  ScreenSpecWire,
  ScreenerCatalogWire,
  ScreenerRowWire,
} from '../../core/screenerWire'
import {
  collectTreeRules,
  effectiveRuleTree,
  makeBranchNode,
  makeRuleLeaf,
  nextNodeId,
  removeRuleFromTree,
  ruleTreeLogicText,
  ruleTreeNodeFingerprint,
  withRuleTree,
} from './ruleTree.ts'

// 选股筛选器纯逻辑层（零 React/DOM 依赖，单测直接覆盖）

export const DOMAIN_LABELS: Record<string, string> = {
  quote_valuation: '行情估值',
  financials: '财务基本面',
  capital_chips: '资金筹码',
  technical_pattern: '技术形态',
  sentiment_pool: '情绪四池',
  basic_events: '基础事件',
}

export const BOARD_OPTIONS = ['主板', '创业板', '科创板', '北交所'] as const

export const GROUP_BY_OPTIONS: readonly {key: string; label: string}[] = [
  {key: 'industry', label: '按行业'},
  {key: 'board', label: '按板块'},
  {key: 'board_count', label: '按连板梯队'},
  {key: 'board_type', label: '按涨停板型'},
  {key: 'reason', label: '按涨停原因'},
]

export const SCOPE_OPTIONS: readonly {kind: string; value: string; label: string}[] = [
  {kind: 'all', value: '', label: '全部 A 股'},
  {kind: 'market', value: '主板', label: '沪深主板'},
  {kind: 'market', value: '创业板', label: '创业板'},
  {kind: 'market', value: '科创板', label: '科创板'},
  {kind: 'market', value: '北交所', label: '北交所'},
  {kind: 'pool', value: 'zt', label: '今日涨停池'},
  {kind: 'pool', value: 'yzt', label: '昨日涨停池'},
  {kind: 'pool', value: 'zb', label: '今日炸板池'},
  {kind: 'pool', value: 'dt', label: '今日跌停池'},
  {kind: 'group', value: '0', label: '我的全部自选'},
]

export interface ScenarioPreset {
  id: string
  label: string
  desc: string
  build: () => ScreenSpecWire
}

export const SCENARIO_PRESETS: readonly ScenarioPreset[] = [
  {
    id: 'preset_bull_breakout',
    label: '多头放量突破',
    desc: '均线多头排列 + 放量突破前高 + 成交额 ≥ 5 亿',
    build: () => ({
      id: '',
      name: '多头放量突破',
      description: '均线多头排列且放量突破前高，剔除 ST、停牌与 60 日内次新',
      scope: {kind: 'all'},
      mode: 'live',
      excludeSt: true,
      exclude: {excludeSt: true, excludeSuspended: true, excludeNewDays: 60},
      rules: [
        {id: 'p_blk_bull', field: 'block', op: 'eval', value: 'ma_bull_align', enabled: true},
        {id: 'p_blk_brk', field: 'block', op: 'eval', value: 'vol_breakout_high', enabled: true},
        {id: 'p_amt', field: 'amount', op: '>=', value: 5e8, enabled: true},
      ],
      sortBy: 'change_pct',
      sortDir: 'desc',
      groupBy: 'industry',
      limit: 500,
    }),
  },
  {
    id: 'preset_zt_pullback',
    label: '涨停基因回踩',
    desc: '近期有涨停基因 + 缩量回踩均线',
    build: () => ({
      id: '',
      name: '涨停基因回踩',
      description: '近 20 日出现涨停后缩量回踩均线企稳',
      scope: {kind: 'all'},
      mode: 'live',
      excludeSt: true,
      exclude: {excludeSt: true, excludeSuspended: true},
      rules: [
        {id: 'p_blk_rzt', field: 'block', op: 'eval', value: 'recent_zt', enabled: true},
        {id: 'p_blk_pb', field: 'block', op: 'eval', value: 'pullback_ma', enabled: true},
      ],
      sortBy: 'zt_count_20d',
      sortDir: 'desc',
      groupBy: 'industry',
      limit: 500,
    }),
  },
  {
    id: 'preset_first_board',
    label: '首板强封',
    desc: '今日涨停池首板 + 封单额 ≥ 1 亿',
    build: () => ({
      id: '',
      name: '首板强封',
      description: '今日首板涨停且封单充足，排除 ST 与北交所',
      scope: {kind: 'pool', value: 'zt'},
      mode: 'live',
      excludeSt: true,
      exclude: {excludeSt: true, excludeSuspended: true, excludeBoards: ['北交所']},
      rules: [
        {id: 'p_bc', field: 'board_count', op: '==', value: 1, enabled: true},
        {id: 'p_seal', field: 'seal_fund', op: '>=', value: 1e8, enabled: true},
      ],
      sortBy: 'seal_fund',
      sortDir: 'desc',
      groupBy: 'reason',
      limit: 500,
    }),
  },
  {
    id: 'preset_lhb_capital',
    label: '龙虎榜主力抢筹',
    desc: '当日上龙虎榜 + 龙虎榜净买额 ≥ 5000 万',
    build: () => ({
      id: '',
      name: '龙虎榜主力抢筹',
      description: '上榜且净买额靠前的资金共振标的',
      scope: {kind: 'all'},
      mode: 'live',
      excludeSt: true,
      exclude: {excludeSt: true, excludeSuspended: true},
      rules: [
        {id: 'p_lhb', field: 'in_lhb', op: '==', value: true, enabled: true},
        {id: 'p_lhb_net', field: 'lhb_net_buy', op: '>=', value: 5e7, enabled: true},
      ],
      sortBy: 'lhb_net_buy',
      sortDir: 'desc',
      groupBy: 'industry',
      limit: 500,
    }),
  },
  {
    id: 'preset_value_growth',
    label: '高ROE绩优成长',
    desc: 'ROE ≥ 15% + 净利同比 ≥ 20% + PE 0~35倍',
    build: () => ({
      id: '',
      name: '高ROE绩优成长',
      description: '盈利能力与业绩增速兼备、估值合理',
      scope: {kind: 'all'},
      mode: 'live',
      excludeSt: true,
      exclude: {excludeSt: true, excludeSuspended: true},
      rules: [
        {id: 'p_roe', field: 'roe', op: '>=', value: 15, enabled: true},
        {id: 'p_py', field: 'profit_yoy', op: '>=', value: 20, enabled: true},
        {id: 'p_pe', field: 'pe_ttm', op: 'between', value: 0, value2: 35, enabled: true},
      ],
      sortBy: 'profit_yoy',
      sortDir: 'desc',
      groupBy: 'industry',
      limit: 500,
    }),
  },
]

export function scopeKey(scope?: {kind?: string; value?: string}): string {
  return `${scope?.kind || 'all'}:${scope?.value || ''}`
}

export function parseScopeKey(key: string): {kind: string; value: string} {
  const idx = key.indexOf(':')
  if (idx < 0) return {kind: key || 'all', value: ''}
  return {kind: key.slice(0, idx) || 'all', value: key.slice(idx + 1)}
}

export function resolveSpecExclusions(spec: ScreenSpecWire): Required<ScreenExclusionsWire> {
  const ex = spec.exclude ?? {}
  return {
    // 对齐 Go NormalizeSpec：顶层 excludeSt 与嵌套 exclude.excludeSt 取 OR 语义
    excludeSt: Boolean(spec.excludeSt || ex.excludeSt),
    excludeSuspended: Boolean(ex.excludeSuspended),
    excludeNewDays: ex.excludeNewDays ?? 0,
    excludeBoards: ex.excludeBoards ? [...ex.excludeBoards] : [],
  }
}

export function updateSpecExclusions(
  spec: ScreenSpecWire,
  patch: Partial<ScreenExclusionsWire>,
): ScreenSpecWire {
  const cur = resolveSpecExclusions(spec)
  const nextSt = patch.excludeSt !== undefined ? Boolean(patch.excludeSt) : cur.excludeSt
  const next: ScreenExclusionsWire = {
    excludeSt: nextSt,
    excludeSuspended: patch.excludeSuspended !== undefined ? Boolean(patch.excludeSuspended) : cur.excludeSuspended,
    excludeNewDays: patch.excludeNewDays !== undefined ? patch.excludeNewDays : cur.excludeNewDays,
    excludeBoards: patch.excludeBoards !== undefined ? [...patch.excludeBoards] : cur.excludeBoards,
  }
  return {
    ...spec,
    excludeSt: nextSt,
    exclude: next,
  }
}

/** 提取 block 规则的积木 ID 与参数映射（兼容字符串与 {id, params} 对象两种载荷）。 */
export function extractBlockRulePayload(rule: ScreenRuleWire): {
  blockId: string
  params: Record<string, number>
} {
  const params: Record<string, number> = {}
  let blockId = ''
  if (typeof rule.value === 'string') {
    blockId = rule.value.trim()
  } else if (rule.value && typeof rule.value === 'object') {
    const obj = rule.value as Record<string, unknown>
    blockId = String(obj.id ?? obj.blockId ?? '').trim()
    const rawParams = (obj.params ?? rule.value2) as Record<string, unknown> | undefined
    if (rawParams && typeof rawParams === 'object') {
      for (const [k, v] of Object.entries(rawParams)) {
        const n = Number(v)
        if (Number.isFinite(n)) params[k] = n
      }
    }
  }
  if (rule.value2 && typeof rule.value2 === 'object' && !Array.isArray(rule.value2)) {
    for (const [k, v] of Object.entries(rule.value2 as Record<string, unknown>)) {
      const n = Number(v)
      if (Number.isFinite(n)) params[k] = n
    }
  }
  return {blockId, params}
}

export function buildBlockRule(
  block: PatternBlockWire,
  params?: Record<string, number>,
  existingId?: string,
): ScreenRuleWire {
  const resolved: Record<string, number> = {}
  for (const p of block.params ?? []) {
    const v = params?.[p.key] ?? p.default
    resolved[p.key] = p.integer ? Math.round(v) : v
  }
  const hasParams = Object.keys(resolved).length > 0
  return {
    id: existingId ?? `r_blk_${block.id}_${Date.now().toString(36)}`,
    field: 'block',
    op: 'eval',
    value: block.id,
    value2: hasParams ? resolved : undefined,
    enabled: true,
  }
}

/** 解析中文单位数值（支持 `5亿` / `5000万` / `3.5%`；scaleHint='yi' 时裸数字按亿元换算为元）。 */
export function parseChineseNumber(raw: string, scaleHint?: string): number | null {
  const s = String(raw ?? '').trim().replace(/,/g, '')
  if (!s) return null
  const m = /^([+-]?\d+(?:\.\d+)?)\s*(亿|万|%|倍|板|次|元|天|日)?$/.exec(s)
  if (!m) return null
  const num = Number(m[1])
  if (!Number.isFinite(num)) return null
  const unit = m[2]
  let scaled = num
  if (unit === '亿') scaled = num * 1e8
  else if (unit === '万') scaled = num * 1e4
  else if (unit === '%' || unit === '倍' || unit === '板' || unit === '次' || unit === '元' || unit === '天' || unit === '日') {
    scaled = num
  } else if (scaleHint === 'yi') scaled = num * 1e8
  else if (scaleHint === 'wan') scaled = num * 1e4
  return Number.isFinite(scaled) ? scaled : null
}

/** 将内部原始数值转回适合输入框编辑的字符串（如 3e8 + yi -> "3"）。 */
export function toEditableNumber(val: unknown, scaleHint?: string): string {
  const n = Number(val)
  if (!Number.isFinite(n)) return ''
  if (scaleHint === 'yi') {
    const yi = n / 1e8
    return Number.isInteger(yi) ? String(yi) : yi.toFixed(2).replace(/\.?0+$/, '')
  }
  if (scaleHint === 'wan') {
    const wan = n / 1e4
    return Number.isInteger(wan) ? String(wan) : wan.toFixed(2).replace(/\.?0+$/, '')
  }
  return Number.isInteger(n) ? String(n) : n.toFixed(2).replace(/\.?0+$/, '')
}

export function formatYi(v: number | null | undefined): string {
  if (v == null || !Number.isFinite(v)) return '—'
  const abs = Math.abs(v)
  if (abs >= 1e8) return `${(v / 1e8).toFixed(abs >= 100e8 ? 0 : 2)}亿`
  if (abs >= 1e4) return `${(v / 1e4).toFixed(0)}万`
  return v.toFixed(0)
}

export function formatValueWithField(val: unknown, field?: ScreenFieldDefWire): string {
  if (typeof val === 'boolean') return val ? '是' : '否'
  if (Array.isArray(val)) return val.join('/')
  const n = Number(val)
  if (field?.kind === 'number' && Number.isFinite(n)) {
    if (field.scaleHint === 'yi') return formatYi(n)
    if (field.scaleHint === 'wan') return `${(n / 1e4).toFixed(0)}万`
    if (field.scaleHint === 'pct') return `${n}%`
    return `${n}${field.unit ?? ''}`
  }
  return String(val ?? '')
}

const OP_LABEL: Record<string, string> = {
  '>=': '≥',
  '<=': '≤',
  '>': '>',
  '<': '<',
  '==': '=',
  '!=': '≠',
  between: '介于',
  in: '属于',
  contains: '包含',
  not_contains: '不含',
  eval: '',
}

/** 将单条 ScreenRule 渲染为简洁可读的条件胶囊标签（支持字段、形态积木、原始公式）。 */
export function formatRuleChip(
  rule: ScreenRuleWire,
  field?: ScreenFieldDefWire,
  block?: PatternBlockWire,
): string {
  if (rule.field === 'block') {
    const {blockId, params} = extractBlockRulePayload(rule)
    const name = block?.name ?? blockId
    const pDefs = block?.params ?? []
    const customParts = pDefs
      .filter(p => params[p.key] !== undefined && params[p.key] !== p.default)
      .map(p => `${params[p.key]}${p.unit ?? ''}`)
    return customParts.length ? `${name}(${customParts.join('/')})` : name
  }
  if (rule.field === 'expr') {
    const text = String(rule.value ?? '').trim()
    return text.length > 26 ? `公式: ${text.slice(0, 26)}…` : `公式: ${text || '空'}`
  }
  const label = field?.label ?? rule.field
  if (field?.kind === 'bool') {
    const truthy = rule.value === true || rule.value === 'true'
    return truthy ? label : `非${label}`
  }
  if (rule.op === 'between') {
    return `${label} ${formatValueWithField(rule.value, field)} ~ ${formatValueWithField(rule.value2, field)}`
  }
  const opText = OP_LABEL[rule.op] ?? rule.op
  return `${label} ${opText} ${formatValueWithField(rule.value, field)}`
}

/** 返回当前生效的完整规则组结构：对齐 Go ActiveRuleGroups，rules 与 ruleGroups 共存时两套均保留。 */
export function activeRuleGroupsOf(spec: ScreenSpecWire): ScreenRuleGroupWire[] {
  const flat = spec.rules ?? []
  const explicit = spec.ruleGroups ?? []
  if (explicit.length > 0 && flat.length > 0) {
    return [
      {
        id: 'g_flat',
        name: '基础条件（且）',
        logic: 'and',
        enabled: true,
        rules: flat,
      },
      ...explicit,
    ]
  }
  if (explicit.length > 0) {
    return explicit
  }
  return [
    {
      id: 'g_main',
      name: '主条件组',
      logic: 'and',
      enabled: true,
      rules: flat,
    },
  ]
}

/** 将编辑后的完整组列表无损写回 spec：仅当唯一组为启用态 AND 组时折叠回扁平 rules；编辑期保留显式空组。 */
function commitGroupsToSpec(
  spec: ScreenSpecWire,
  groups: ScreenRuleGroupWire[],
  pruneEmpty = false,
): ScreenSpecWire {
  const list = pruneEmpty
    ? groups.filter((g, idx) => g.rules.length > 0 || idx === 0 || !g.enabled)
    : groups
  if (list.length === 0) {
    return {...spec, rules: [], ruleGroups: undefined}
  }
  if (
    list.length === 1 &&
    list[0].enabled &&
    (list[0].logic || 'and').toLowerCase() === 'and'
  ) {
    return {...spec, rules: list[0].rules, ruleGroups: undefined}
  }
  return {...spec, rules: [], ruleGroups: list}
}

export function toggleRuleEnabled(spec: ScreenSpecWire, ruleId: string): ScreenSpecWire {
  const groups = activeRuleGroupsOf(spec).map(g => ({
    ...g,
    rules: g.rules.map(r => (r.id === ruleId ? {...r, enabled: !r.enabled} : r)),
  }))
  return commitGroupsToSpec(spec, groups, false)
}

export function removeRule(spec: ScreenSpecWire, ruleId: string): ScreenSpecWire {
  const groups = activeRuleGroupsOf(spec).map(g => ({
    ...g,
    rules: g.rules.filter(r => r.id !== ruleId),
  }))
  return commitGroupsToSpec(spec, groups, true)
}

export function upsertRule(spec: ScreenSpecWire, nextRule: ScreenRuleWire, groupId?: string): ScreenSpecWire {
  const groups = activeRuleGroupsOf(spec)
  let found = false
  const updated = groups.map(g => {
    if (g.rules.some(r => r.id === nextRule.id)) {
      found = true
      return {...g, rules: g.rules.map(r => (r.id === nextRule.id ? nextRule : r))}
    }
    return g
  })
  if (found) return commitGroupsToSpec(spec, updated)

  const targetId = groupId || updated[0]?.id
  const appended = updated.map(g =>
    g.id === targetId ? {...g, rules: [...g.rules, nextRule]} : g,
  )
  return commitGroupsToSpec(spec, appended)
}

/** 严格以顶层 AND 语义追加/替换条件（用于分组下钻等窄化场景，同时覆盖 where 递归树与旧版 ruleGroups）。 */
export function appendTopLevelAndRule(spec: ScreenSpecWire, nextRule: ScreenRuleWire): ScreenSpecWire {
  if (spec.where) {
    const cleanedSpec = removeRuleFromTree(spec, nextRule.id)
    const root = effectiveRuleTree(cleanedSpec)
    const leaf = makeRuleLeaf(nextRule)
    if (root.kind === 'all' && root.enabled) {
      return withRuleTree(cleanedSpec, {
        ...root,
        children: [...(root.children ?? []), leaf],
      })
    }
    return withRuleTree(
      cleanedSpec,
      makeBranchNode('all', [root, leaf], '条件组合'),
    )
  }
  const groups = activeRuleGroupsOf(spec)
  const cleaned = groups.map(g => ({
    ...g,
    rules: g.rules.filter(r => r.id !== nextRule.id),
  }))
  const andIdx = cleaned.findIndex(g => g.enabled && (g.logic || 'and').toLowerCase() === 'and')
  if (andIdx >= 0) {
    cleaned[andIdx] = {...cleaned[andIdx], rules: [...cleaned[andIdx].rules, nextRule]}
    return commitGroupsToSpec(spec, cleaned)
  }
  const drillGroup: ScreenRuleGroupWire = {
    id: `g_and_${Date.now().toString(36)}`,
    name: '下钻限定（且）',
    logic: 'and',
    enabled: true,
    rules: [nextRule],
  }
  return commitGroupsToSpec(spec, [...cleaned, drillGroup])
}

export function addRuleGroup(spec: ScreenSpecWire, logic: 'and' | 'or' = 'or'): ScreenSpecWire {
  const existing = activeRuleGroupsOf(spec).map(g => ({...g, rules: [...g.rules]}))
  const nextGroup: ScreenRuleGroupWire = {
    id: `g_${Date.now().toString(36)}`,
    name: logic === 'or' ? `任一满足组 ${existing.length}` : `附加条件组 ${existing.length}`,
    logic,
    enabled: true,
    rules: [],
  }
  return {
    ...spec,
    rules: [],
    ruleGroups: [...existing, nextGroup],
  }
}

export function updateRuleGroup(
  spec: ScreenSpecWire,
  groupId: string,
  patch: Partial<Pick<ScreenRuleGroupWire, 'logic' | 'enabled' | 'name'>>,
): ScreenSpecWire {
  const groups = activeRuleGroupsOf(spec).map(g => (g.id === groupId ? {...g, ...patch} : g))
  return commitGroupsToSpec(spec, groups)
}

export function removeRuleGroup(spec: ScreenSpecWire, groupId: string): ScreenSpecWire {
  const remaining = activeRuleGroupsOf(spec).filter(g => g.id !== groupId)
  return commitGroupsToSpec(spec, remaining)
}

/** 直方图区间点击/快速筛选：替换同字段已有区间规则或追加新规则。 */
export function upsertHistogramRangeRule(
  spec: ScreenSpecWire,
  field: string,
  op: '>=' | '<=' | 'between',
  value: number,
  value2?: number,
): ScreenSpecWire {
  const allRules = activeRuleGroupsOf(spec).flatMap(g => g.rules)
  const existing = allRules.find(r => r.field === field)
  const next: ScreenRuleWire = {
    id: existing?.id ?? `r_${field}_${Date.now().toString(36)}`,
    field,
    op,
    value,
    value2: op === 'between' ? value2 : undefined,
    enabled: true,
  }
  return upsertRule(spec, next)
}

/** 从任意粘贴文本（逗号/空格/换行分隔）提取去重 A 股代码。 */
export function parseCodesInput(raw: string): string[] {
  const tokens = raw.split(/[\s,，;；\t\r\n]+/).map(s => s.trim()).filter(Boolean)
  const seen = new Set<string>()
  const out: string[] = []
  for (const tok of tokens) {
    const cleaned = tok.replace(/^[^a-z0-9]+|[^a-z0-9]+$/gi, '')
    const code = normalizeCode(cleaned)
    if (!code) continue
    if (!seen.has(code)) {
      seen.add(code)
      out.push(code)
    }
  }
  return out
}

/** 排序比较器：null / undefined / NaN / '' 永远排在最后，避免 Number('') === 0 顶到最前。 */
export function compareNullableMetric(a: unknown, b: unknown, dir: 'asc' | 'desc'): number {
  const toVal = (v: unknown): number | string | null => {
    if (v === null || v === undefined || v === '') return null
    if (typeof v === 'boolean') return v ? 1 : 0
    if (typeof v === 'number') return Number.isFinite(v) ? v : null
    const num = Number(v)
    if (Number.isFinite(num)) return num
    return String(v)
  }
  const va = toVal(a)
  const vb = toVal(b)
  if (va === null && vb === null) return 0
  if (va === null) return 1
  if (vb === null) return -1
  const mul = dir === 'asc' ? 1 : -1
  if (typeof va === 'number' && typeof vb === 'number') {
    return (va - vb) * mul
  }
  return String(va).localeCompare(String(vb), 'zh-CN') * mul
}

/** 构造漏斗索引表，便于条件胶囊实时展示单条通过数与未知数。 */
/** OR 组并集：只读后端漏斗 kind=group 的 passCount（已去重）；没有组级统计时返回 null，前端不把各条命中数相加。 */
export function groupUnionCount(funnel: RuleFunnelStatWire[] | undefined, groupId: string): number | null {
  const stat = (funnel ?? []).find(f => f.kind === 'group' && (f.groupId === groupId || f.id === groupId))
  return stat ? stat.passCount : null
}

export function buildFunnelLookup(funnel?: RuleFunnelStatWire[]): Map<string, RuleFunnelStatWire> {
  const map = new Map<string, RuleFunnelStatWire>()
  for (const f of funnel ?? []) {
    map.set(f.id, f)
  }
  return map
}

/** 将中文选股意图或粘贴的 JSON ScreenSpec 快速转译为可校验草案（始终交由 ValidateScreenSpecDraft 校验）。 */
export function parseNaturalQueryToDraft(
  rawText: string,
  baseSpec: ScreenSpecWire,
  catalog?: ScreenerCatalogWire | null,
): {spec: ScreenSpecWire; notes: string[]; unparsed: string[]} {
  const text = rawText.trim()
  if (!text) return {spec: baseSpec, notes: [], unparsed: []}

  // 若直接粘贴 AI/MCP 生成的 JSON ScreenSpec
  if (text.startsWith('{') && text.endsWith('}')) {
    try {
      const parsed = JSON.parse(text) as Partial<ScreenSpecWire>
      const hasExplicitSt = parsed.excludeSt !== undefined || parsed.exclude?.excludeSt !== undefined
      // 对齐 Go NormalizeSpec：两处 excludeSt 取 OR 语义，绝不让嵌套 false 反转顶层 true
      const mergedSt = hasExplicitSt
        ? Boolean(parsed.excludeSt || parsed.exclude?.excludeSt)
        : false
      const merged: ScreenSpecWire = {
        ...baseSpec,
        ...parsed,
        id: '',
        builtIn: false,
        name: parsed.name || 'AI 选股草案',
        scope: parsed.scope ?? {kind: 'all'},
        excludeSt: mergedSt,
        exclude: {...(parsed.exclude ?? {}), excludeSt: mergedSt},
        rules: Array.isArray(parsed.rules) ? parsed.rules : [],
        ruleGroups: Array.isArray(parsed.ruleGroups) ? parsed.ruleGroups : undefined,
        where: parsed.where,
      }
      return {spec: merged, notes: ['已解析结构化 JSON 草案'], unparsed: []}
    } catch {
      return {spec: baseSpec, notes: [], unparsed: ['JSON 格式非法，请检查引号或括号']}
    }
  }

  const rules: ScreenRuleWire[] = []
  const notes: string[] = []
  const unparsed: string[] = []
  let residual = text
  let scope = {kind: 'all', value: ''}
  const exclude: ScreenExclusionsWire = {excludeSt: true, excludeSuspended: true, excludeBoards: []}

  if (/涨停池|今日涨停/.test(text)) {
    scope = {kind: 'pool', value: 'zt'}
    notes.push('范围：今日涨停池')
  } else if (/昨日涨停/.test(text)) {
    scope = {kind: 'pool', value: 'yzt'}
    notes.push('范围：昨日涨停池')
  } else if (/炸板/.test(text)) {
    scope = {kind: 'pool', value: 'zb'}
    notes.push('范围：今日炸板池')
  } else if (/科创板/.test(text) && !/排除科创|非科创|不要科创/.test(text)) {
    scope = {kind: 'market', value: '科创板'}
  } else if (/创业板/.test(text) && !/排除创业|非创业|不要创业/.test(text)) {
    scope = {kind: 'market', value: '创业板'}
  } else if (/主板/.test(text) && !/排除主板/.test(text)) {
    scope = {kind: 'market', value: '主板'}
  }

  if (/排除北交|非北交|不要北交/.test(text)) exclude.excludeBoards!.push('北交所')
  if (/排除科创|非科创|不要科创/.test(text)) exclude.excludeBoards!.push('科创板')
  if (/排除创业|非创业|不要创业/.test(text)) exclude.excludeBoards!.push('创业板')
  if (/排除次新|非次新/.test(text)) exclude.excludeNewDays = 60

  // 匹配中文形态积木关键词
  for (const blk of catalog?.blocks ?? []) {
    if (
      text.includes(blk.name) ||
      (blk.id === 'ma_bull_align' && /多头排列|均线多头/.test(text)) ||
      (blk.id === 'vol_breakout_high' && /放量突破/.test(text)) ||
      (blk.id === 'pullback_ma' && /回踩均线|缩量回踩/.test(text)) ||
      (blk.id === 'new_high' && /创新高|新高/.test(text)) ||
      (blk.id === 'macd_golden_cross' && /macd\s*金叉/i.test(text)) ||
      (blk.id === 'recent_zt' && /涨停基因|近期涨停/.test(text)) ||
      (blk.id === 'engulf_prev_bear' && /阳包阴|反包/.test(text))
    ) {
      if (!rules.some(r => r.field === 'block' && r.value === blk.id)) {
        rules.push(buildBlockRule(blk))
        notes.push(`形态：${blk.name}`)
      }
    }
  }

  // 匹配常见数值条件（完整词边界前瞻，避免「总市值」误匹配为「市值(流通市值)」后缀）
  const B = '(?<![\\u4e00-\\u9fa5A-Za-z0-9_])'
  const numMatchers: {re: RegExp; field: string; label: string; scaleHint?: string; defaultOp: string}[] = [
    {re: new RegExp(`${B}总市值\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?\\s*[亿万]?)`), field: 'total_mv', label: '总市值', scaleHint: 'yi', defaultOp: '>='},
    {re: new RegExp(`${B}(?:流通)?市值\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?\\s*[亿万]?)`), field: 'float_mv', label: '流通市值', scaleHint: 'yi', defaultOp: '<='},
    {re: new RegExp(`${B}涨跌?幅\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*([+-]?\\d+(?:\\.\\d+)?)\\s*%?`), field: 'change_pct', label: '涨跌幅', scaleHint: 'pct', defaultOp: '>='},
    {re: new RegExp(`${B}换手率?\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?)\\s*%?`), field: 'turnover', label: '换手率', scaleHint: 'pct', defaultOp: '>='},
    {re: new RegExp(`${B}成交额?\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?\\s*[亿万]?)`), field: 'amount', label: '成交额', scaleHint: 'yi', defaultOp: '>='},
    {re: new RegExp(`${B}封单(?:金?额)?\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?\\s*[亿万]?)`), field: 'seal_fund', label: '封单额', scaleHint: 'yi', defaultOp: '>='},
    {re: new RegExp(`${B}主力净流入\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*([+-]?\\d+(?:\\.\\d+)?\\s*[亿万]?)`), field: 'main_net', label: '主力净流入', scaleHint: 'yi', defaultOp: '>='},
    {re: new RegExp(`${B}(?:现价|股价)\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?)\\s*元?`), field: 'price', label: '现价', defaultOp: '<='},
    {re: new RegExp(`${B}振幅\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?)\\s*%?`), field: 'amplitude', label: '振幅', scaleHint: 'pct', defaultOp: '>='},
    {re: new RegExp(`${B}量比\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?)`), field: 'volume_ratio', label: '量比', defaultOp: '>='},
    {re: new RegExp(`${B}ROE\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?)\\s*%?`, 'i'), field: 'roe', label: 'ROE', scaleHint: 'pct', defaultOp: '>='},
    {re: new RegExp(`${B}(?:市盈率|PE)\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?)`, 'i'), field: 'pe_ttm', label: '市盈率', defaultOp: '<='},
    {re: new RegExp(`${B}净利(?:润)?(?:同比|增速)?\\s*(>=|<=|>|<|≥|≤|大于|小于|高于|低于)?\\s*(\\d+(?:\\.\\d+)?)\\s*%?`), field: 'profit_yoy', label: '净利同比', scaleHint: 'pct', defaultOp: '>='},
  ]
  for (const mDef of numMatchers) {
    const m = mDef.re.exec(residual)
    if (!m) continue
    residual = residual.replace(m[0], ' ')
    const rawOp = m[1] || ''
    const op = rawOp === '<' || rawOp === '小于' || rawOp === '低于'
      ? '<'
      : rawOp === '<=' || rawOp === '≤'
        ? '<='
        : rawOp === '>' || rawOp === '大于' || rawOp === '高于'
          ? '>'
          : rawOp === '>=' || rawOp === '≥'
            ? '>='
            : mDef.defaultOp
    const val = parseChineseNumber(m[2], mDef.scaleHint)
    if (val != null) {
      rules.push({id: `nl_${mDef.field}`, field: mDef.field, op, value: val, enabled: true})
      notes.push(`条件：${mDef.label} ${op} ${m[2]}`)
    }
  }

  // 检测剩余文本中是否包含未能识别的数值比较条件，防止静默丢失门槛
  const leftoverCmp = residual.match(/[\u4e00-\u9fa5A-Za-z0-9_]+\s*(?:>=|<=|>|<|≥|≤|==|=|大于|小于|高于|低于)\s*[+-]?\d+(?:\.\d+)?\s*[亿万%倍板次元天日]?/g)
  if (leftoverCmp) {
    for (const seg of leftoverCmp) {
      unparsed.push(`未能识别数值条件「${seg.trim()}」，请使用指标搜索或改写标准字段`)
    }
  }

  if (/首板/.test(text)) {
    rules.push({id: 'nl_first_board', field: 'board_count', op: '==', value: 1, enabled: true})
    notes.push('条件：首板（连板数 = 1）')
  } else if (/连板/.test(text)) {
    rules.push({id: 'nl_multi_board', field: 'board_count', op: '>=', value: 2, enabled: true})
    notes.push('条件：连板（连板数 ≥ 2）')
  }
  if (/龙虎榜/.test(text)) {
    rules.push({id: 'nl_lhb', field: 'in_lhb', op: '==', value: true, enabled: true})
    notes.push('条件：当日上龙虎榜')
  }
  if (/放量/.test(text) && !rules.some(r => r.field === 'volume_ratio' || r.value === 'vol_breakout_high')) {
    rules.push({id: 'nl_vol_ratio', field: 'volume_ratio', op: '>=', value: 1.5, enabled: true})
    notes.push('条件：量比 ≥ 1.5')
  }

  return {
    spec: {
      id: '',
      name: text.length > 18 ? `${text.slice(0, 18)}…` : text,
      description: `由自然语言草案转译：${text}`,
      scope,
      mode: 'live',
      excludeSt: true,
      exclude,
      rules,
      sortBy: 'change_pct',
      sortDir: 'desc',
      groupBy: 'industry',
      limit: 500,
    },
    notes,
    unparsed,
  }
}

export interface TableColumnOption {
  id: string
  label: string
  domain: string
  align: 'left' | 'right'
  scaleHint?: string
  unit?: string
  defaultVisible?: boolean
}

export const SCREENER_TABLE_COLUMNS: readonly TableColumnOption[] = [
  {id: 'price', label: '现价', domain: 'quote_valuation', align: 'right', defaultVisible: true},
  {id: 'change_pct', label: '涨跌幅', domain: 'quote_valuation', align: 'right', scaleHint: 'pct', defaultVisible: true},
  {id: 'turnover', label: '换手率', domain: 'quote_valuation', align: 'right', scaleHint: 'pct', defaultVisible: true},
  {id: 'amount', label: '成交额', domain: 'quote_valuation', align: 'right', scaleHint: 'yi', defaultVisible: true},
  {id: 'float_mv', label: '流通市值', domain: 'quote_valuation', align: 'right', scaleHint: 'yi', defaultVisible: true},
  {id: 'total_mv', label: '总市值', domain: 'quote_valuation', align: 'right', scaleHint: 'yi'},
  {id: 'volume_ratio', label: '量比', domain: 'quote_valuation', align: 'right', defaultVisible: true},
  {id: 'amplitude', label: '振幅', domain: 'quote_valuation', align: 'right', scaleHint: 'pct'},
  {id: 'speed', label: '涨速', domain: 'quote_valuation', align: 'right', scaleHint: 'pct'},
  {id: 'limit_up_dist_pct', label: '距涨停', domain: 'quote_valuation', align: 'right', scaleHint: 'pct'},
  {id: 'pe_ttm', label: 'PE(TTM)', domain: 'quote_valuation', align: 'right'},
  {id: 'pe_static', label: '静态PE', domain: 'quote_valuation', align: 'right'},
  {id: 'pb', label: 'PB', domain: 'quote_valuation', align: 'right'},
  {id: 'pe_percentile_3y', label: '3年PE分位', domain: 'quote_valuation', align: 'right', scaleHint: 'pct'},
  {id: 'pb_percentile_3y', label: '3年PB分位', domain: 'quote_valuation', align: 'right', scaleHint: 'pct'},
  {id: 'pos_60d', label: '60日分位', domain: 'quote_valuation', align: 'right', scaleHint: 'pct'},
  {id: 'roe', label: 'ROE', domain: 'financials', align: 'right', scaleHint: 'pct'},
  {id: 'revenue_yoy', label: '营收同比', domain: 'financials', align: 'right', scaleHint: 'pct'},
  {id: 'revenue_qoq', label: '营收环比', domain: 'financials', align: 'right', scaleHint: 'pct'},
  {id: 'profit_yoy', label: '净利同比', domain: 'financials', align: 'right', scaleHint: 'pct'},
  {id: 'profit_qoq', label: '净利环比', domain: 'financials', align: 'right', scaleHint: 'pct'},
  {id: 'gross_margin', label: '毛利率', domain: 'financials', align: 'right', scaleHint: 'pct'},
  {id: 'net_profit', label: '归母净利', domain: 'financials', align: 'right', scaleHint: 'yi'},
  {id: 'revenue', label: '营业收入', domain: 'financials', align: 'right', scaleHint: 'yi'},
  {id: 'eps', label: 'EPS', domain: 'financials', align: 'right'},
  {id: 'bps', label: 'BPS', domain: 'financials', align: 'right'},
  {id: 'op_cash_per_share', label: '每股现金流', domain: 'financials', align: 'right'},
  {id: 'dividend_yield', label: '股息率', domain: 'financials', align: 'right', scaleHint: 'pct'},
  {id: 'main_net', label: '主力净流入', domain: 'capital_chips', align: 'right', scaleHint: 'yi'},
  {id: 'main_net_pct', label: '主力净占比', domain: 'capital_chips', align: 'right', scaleHint: 'pct'},
  {id: 'sina_net_amount', label: '新浪净额', domain: 'capital_chips', align: 'right', scaleHint: 'yi'},
  {id: 'sina_net_pct', label: '新浪净占比', domain: 'capital_chips', align: 'right', scaleHint: 'pct'},
  {id: 'in_lhb', label: '上龙虎榜', domain: 'capital_chips', align: 'left'},
  {id: 'lhb_net_buy', label: '龙虎榜净买', domain: 'capital_chips', align: 'right', scaleHint: 'yi'},
  {id: 'lhb_deal_ratio', label: '龙虎榜占比', domain: 'capital_chips', align: 'right', scaleHint: 'pct'},
  {id: 'margin_balance', label: '融资余额', domain: 'capital_chips', align: 'right', scaleHint: 'yi'},
  {id: 'margin_net_buy', label: '融资净买', domain: 'capital_chips', align: 'right', scaleHint: 'yi'},
  {id: 'northbound_ratio', label: '北向占比', domain: 'capital_chips', align: 'right', scaleHint: 'pct'},
  {id: 'chip_profit_ratio', label: '获利盘', domain: 'capital_chips', align: 'right', scaleHint: 'pct'},
  {id: 'pct_5d', label: '5日涨跌', domain: 'technical_pattern', align: 'right', scaleHint: 'pct'},
  {id: 'pct_10d', label: '10日涨跌', domain: 'technical_pattern', align: 'right', scaleHint: 'pct'},
  {id: 'pct_20d', label: '20日涨跌', domain: 'technical_pattern', align: 'right', scaleHint: 'pct'},
  {id: 'pct_60d', label: '60日涨跌', domain: 'technical_pattern', align: 'right', scaleHint: 'pct'},
  {id: 'drawdown_20d', label: '20日回撤', domain: 'technical_pattern', align: 'right', scaleHint: 'pct'},
  {id: 'drawdown_60d', label: '60日回撤', domain: 'technical_pattern', align: 'right', scaleHint: 'pct'},
  {id: 'vol_ratio_5d', label: '5日量比', domain: 'technical_pattern', align: 'right'},
  {id: 'vol_ratio_20d', label: '20日量比', domain: 'technical_pattern', align: 'right'},
  {id: 'bias_20', label: '20日乖离', domain: 'technical_pattern', align: 'right', scaleHint: 'pct'},
  {id: 'atr14_pct', label: 'ATR14%', domain: 'technical_pattern', align: 'right', scaleHint: 'pct'},
  {id: 'consec_up', label: '连阳', domain: 'technical_pattern', align: 'right', unit: '天'},
  {id: 'zt_count_10d', label: '10日涨停', domain: 'technical_pattern', align: 'right', unit: '次'},
  {id: 'zt_count_20d', label: '20日涨停', domain: 'technical_pattern', align: 'right', unit: '次'},
  {id: 'in_zt', label: '今日涨停', domain: 'sentiment_pool', align: 'left'},
  {id: 'in_yzt', label: '昨日涨停', domain: 'sentiment_pool', align: 'left'},
  {id: 'in_zb', label: '今日炸板', domain: 'sentiment_pool', align: 'left'},
  {id: 'in_dt', label: '今日跌停', domain: 'sentiment_pool', align: 'left'},
  {id: 'board_count', label: '连板', domain: 'sentiment_pool', align: 'right', unit: '板'},
  {id: 'prev_board', label: '昨连板', domain: 'sentiment_pool', align: 'right', unit: '板'},
  {id: 'seal_breaks', label: '炸板次', domain: 'sentiment_pool', align: 'right', unit: '次'},
  {id: 'seal_fund', label: '封单额', domain: 'sentiment_pool', align: 'right', scaleHint: 'yi'},
  {id: 'seal_amount_ratio', label: '封成比', domain: 'sentiment_pool', align: 'right', scaleHint: 'pct'},
  {id: 'seal_mv_ratio', label: '封流比', domain: 'sentiment_pool', align: 'right', scaleHint: 'pct'},
  {id: 'first_seal', label: '首封时间', domain: 'sentiment_pool', align: 'left'},
  {id: 'board_type', label: '板型', domain: 'sentiment_pool', align: 'left'},
  {id: 'hot_rank', label: '人气排名', domain: 'sentiment_pool', align: 'right', unit: '名'},
  {id: 'industry', label: '行业', domain: 'basic_events', align: 'left', defaultVisible: true},
  {id: 'board', label: '板块', domain: 'basic_events', align: 'left'},
  {id: 'list_days', label: '上市天数', domain: 'basic_events', align: 'right', unit: '天'},
  {id: 'index_tags', label: '指数成分', domain: 'basic_events', align: 'left'},
  {id: 'concept_tags', label: '所属概念', domain: 'basic_events', align: 'left'},
  {id: 'earnings_forecast_type', label: '业绩预告', domain: 'basic_events', align: 'left'},
  {id: 'forecast_profit_yoy', label: '预告增幅', domain: 'basic_events', align: 'right', scaleHint: 'pct'},
  {id: 'unlock_days', label: '距解禁', domain: 'basic_events', align: 'right', unit: '天'},
  {id: 'pledge_ratio', label: '质押比例', domain: 'basic_events', align: 'right', scaleHint: 'pct'},
  {id: 'inst_survey_30d', label: '30日调研', domain: 'basic_events', align: 'right', unit: '次'},
  {id: 'reduce_plan', label: '减持计划', domain: 'basic_events', align: 'left'},
  {id: 'buyback_active', label: '正在回购', domain: 'basic_events', align: 'left'},
]

const STUDY_ALIAS_MAP: Readonly<Record<string, string>> = {
  MA: 'ma',
  EMA: 'ema',
  BOLL: 'boll',
  VWAP: 'vwap',
  SUPERTREND: 'supertrend',
  SAR: 'sar',
  BBI: 'bbi',
  DONCHIAN: 'donchian',
  PRICE_CHANNEL: 'donchian',
  TD: 'tdSignal',
  TDSIGNAL: 'tdSignal',
  BOXZ: 'boxZ',
  VOL: 'vol',
  PVOL: 'perfectVol',
  PERFECTVOL: 'perfectVol',
  FISH: 'fish',
  MACD: 'macd',
  KDJ: 'kdj',
  RSI: 'rsi',
  WR: 'wr',
  CCI: 'cci',
  ATR: 'atr',
  OBV: 'obv',
  DMI: 'dmi',
  BIAS: 'bias',
  ROC: 'roc',
  VR: 'vr',
}

function normalizeStudyId(raw?: string): string | null {
  const s = (raw ?? '').trim()
  if (!s) return null
  if (s.startsWith('custom:')) return s
  const hit = STUDY_ALIAS_MAP[s.toUpperCase()]
  return hit ?? s
}

/**
 * 提取当前 ScreenSpec 实际用到的全部超级图表内置与自定义指标 ID（供点击命中跳转超级图表自动挂载）。
 * 自定义指标以 `custom:<id>` 形式返回。
 */
export function collectUsedStudyIds(
  spec: ScreenSpecWire,
  catalog: ScreenerCatalogWire | null,
): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  const add = (raw?: string) => {
    const id = normalizeStudyId(raw)
    if (id && !seen.has(id)) {
      seen.add(id)
      out.push(id)
    }
  }
  const fieldMap = new Map((catalog?.fields ?? []).map(f => [f.id, f]))
  const blockMap = new Map((catalog?.blocks ?? []).map(b => [b.id, b]))
  const scanExpr = (expr: string) => {
    for (const m of expr.matchAll(/\bcustom\.([a-z][a-z0-9_]*)\.[a-z0-9_]+\b/gi)) {
      add(`custom:${m[1]!.toLowerCase()}`)
    }
    const lower = expr.toLowerCase()
    if (/\btd_/.test(lower)) add('tdSignal')
    if (/\bboxz_/.test(lower)) add('boxZ')
    if (/\bpvol_/.test(lower)) add('perfectVol')
    if (/\bfish_/.test(lower)) add('fish')
    if (/\bsupertrend/.test(lower)) add('supertrend')
    if (/\bvwap\s*\(/.test(lower)) add('vwap')
    if (/\bdonchian_/.test(lower)) add('donchian')
    if (/\bbbi\s*\(/.test(lower)) add('bbi')
    if (/\bdmi_/.test(lower)) add('dmi')
    if (/\bcci\s*\(/.test(lower)) add('cci')
    if (/\bwr\s*\(/.test(lower)) add('wr')
    if (/\batr\s*\(/.test(lower)) add('atr')
    if (/\bobv\s*\(/.test(lower)) add('obv')
    if (/\bmacd/.test(lower)) add('macd')
    if (/\bkdj/.test(lower)) add('kdj')
    if (/\brsi/.test(lower)) add('rsi')
    if (/\bboll/.test(lower)) add('boll')
  }

  const allRules = spec.where
    ? collectTreeRules(spec.where, true)
    : activeRuleGroupsOf(spec).flatMap(grp => grp.rules.filter(r => r.enabled))
  for (const rule of allRules) {
      if (!rule.enabled) continue
      if (rule.field === 'expr') {
        if (typeof rule.value === 'string') scanExpr(rule.value)
        continue
      }
      if (rule.field === 'block') {
        const blk = blockMap.get(extractBlockRulePayload(rule).blockId)
        if (blk) {
          add(blk.chartOverlay)
          add(blk.chartPane)
          if (blk.defaultExpr) scanExpr(blk.defaultExpr)
        }
        continue
      }
      if (rule.field.toLowerCase().startsWith('custom.')) {
        const parts = rule.field.split('.')
        if (parts.length >= 3 && parts[1]) add(`custom:${parts[1].toLowerCase()}`)
        continue
      }
      const f = fieldMap.get(rule.field)
      if (f) {
        add(f.chartOverlay)
        add(f.chartPane)
      }
  }
  if (spec.sortExpr) scanExpr(spec.sortExpr)
  return out
}

const TEXT_SORT_FIELDS = new Set([
  'code',
  'name',
  'board',
  'industry',
  'concept_tags',
  'index_tags',
  'earnings_forecast_type',
  'reason',
  'board_type',
  'first_seal',
  'last_seal',
  'list_date',
  'lhb_reason',
  'report_date',
  'notice_date',
  'quarter',
  'as_of',
])

/** 规范化选股条件指纹（忽略 name/description/forceRefresh，用于前端切换动态板块与缓存命中判定）。 */
export function screenSpecFingerprint(spec: ScreenSpecWire | null | undefined): string {
  if (!spec) return ''
  const ex = resolveSpecExclusions(spec)
  const normRule = (r: ScreenRuleWire) => ({
    id: r.id,
    field: r.field,
    op: r.op,
    value: r.value ?? null,
    value2: r.value2 ?? null,
    enabled: Boolean(r.enabled),
  })
  const treeOrGroups = spec.where
    ? {where: ruleTreeNodeFingerprint(effectiveRuleTree(spec))}
    : {
        groups: activeRuleGroupsOf(spec).map(g => ({
          logic: g.logic || 'and',
          enabled: Boolean(g.enabled),
          rules: g.rules.map(normRule),
        })),
      }
  return JSON.stringify({
    scope: {
      kind: spec.scope?.kind || 'all',
      value: spec.scope?.value || '',
      codes: spec.scope?.codes ?? [],
    },
    mode: spec.mode || 'live',
    exclude: {
      excludeSt: ex.excludeSt,
      excludeSuspended: ex.excludeSuspended,
      excludeNewDays: ex.excludeNewDays,
      excludeBoards: [...ex.excludeBoards].sort(),
    },
    ...treeOrGroups,
    sortBy: spec.sortBy || 'change_pct',
    sortDir: spec.sortDir === 'asc' ? 'asc' : 'desc',
    sortExpr: spec.sortExpr?.trim() || '',
    groupBy: spec.groupBy || '',
    limit: spec.limit ?? 500,
  })
}

/** 本地排序选股命中行（与后端 sortScreenerRows 口径一致：空值永远垫底，平局按 code 稳定排序）。 */
export function sortScreenerRowsLocal(
  rows: readonly ScreenerRowWire[],
  sortBy: string,
  sortDir: 'asc' | 'desc',
): ScreenerRowWire[] {
  const asc = sortDir === 'asc'
  const isText = TEXT_SORT_FIELDS.has(sortBy)
  return [...rows].sort((a, b) => {
    const rawA = (a as unknown as Record<string, unknown>)[sortBy]
    const rawB = (b as unknown as Record<string, unknown>)[sortBy]
    let missingA = false
    let missingB = false
    let order = 0
    if (isText) {
      const va = typeof rawA === 'string' ? rawA.trim() : ''
      const vb = typeof rawB === 'string' ? rawB.trim() : ''
      missingA = va === ''
      missingB = vb === ''
      if (!missingA && !missingB) {
        order = va < vb ? -1 : va > vb ? 1 : 0
      }
    } else {
      const toNum = (v: unknown): number | null => {
        if (typeof v === 'boolean') return v ? 1 : 0
        if (typeof v === 'number' && Number.isFinite(v)) return v
        return null
      }
      const va = toNum(rawA)
      const vb = toNum(rawB)
      missingA = va === null
      missingB = vb === null
      if (!missingA && !missingB) {
        order = va! < vb! ? -1 : va! > vb! ? 1 : 0
      }
    }
    if (missingA !== missingB) return missingA ? 1 : -1
    if (order === 0) return a.code < b.code ? -1 : a.code > b.code ? 1 : 0
    return asc ? order : -order
  })
}

/** 从入池时间戳提取 HH:MM（兼容历史异常格式 2026-1111-26 00:43:30）。 */
export function formatEnteredClock(enteredAt?: string, enterDate?: string): string {
  const m = /(\d{2}:\d{2})/.exec(enteredAt ?? '')
  if (m) return m[1]
  return (enterDate ?? '').slice(5)
}

// ── 阶段 2：条件区辅助（零 React 依赖） ──

const LOWER_BOUND_OPS = new Set(['>=', '>'])
const UPPER_BOUND_OPS = new Set(['<=', '<'])

/**
 * 0 命中瓶颈「放宽一档」：在该字段的语义分档里，找与当前条件同方向、比当前阈值更宽松的相邻一档。
 * 下限类（≥ / >）往更小值放宽，上限类（≤ / <）往更大值放宽；没有分档、方向不明或已是最宽一档时返回 null。
 */
export function relaxRuleOneStep(rule: ScreenRuleWire, field?: ScreenFieldDefWire): ScreenRuleWire | null {
  const presets = field?.presets ?? []
  const cur = typeof rule.value === 'number' ? rule.value : Number.NaN
  if (!presets.length || !Number.isFinite(cur)) return null
  const lower = LOWER_BOUND_OPS.has(rule.op)
  const upper = UPPER_BOUND_OPS.has(rule.op)
  if (!lower && !upper) return null
  const same = presets.filter(
    p => typeof p.value === 'number' && (lower ? LOWER_BOUND_OPS.has(p.op) : UPPER_BOUND_OPS.has(p.op)),
  ) as {op: string; value: number; value2?: unknown; label: string}[]
  const looser = lower
    ? same.filter(p => p.value < cur).sort((a, b) => b.value - a.value)
    : same.filter(p => p.value > cur).sort((a, b) => a.value - b.value)
  const next = looser[0]
  if (!next) return null
  return {...rule, op: next.op, value: next.value, value2: next.value2 as ScreenRuleWire['value2'], enabled: true}
}

export function formatRelaxedRuleAction(relaxed: ScreenRuleWire, field?: ScreenFieldDefWire): string {
  const full = formatRuleChip(relaxed, field)
  const prefix = field?.label ? `${field.label} ` : ''
  const short = prefix && full.startsWith(prefix) ? full.slice(prefix.length) : full
  return `放宽至 ${short}`
}

/** 中文逻辑式：范围 且 排雷 且 A 且 （B 或 C）。只列启用的组与条件；labelOf 由调用方给出条件胶囊文字。 */
export function ruleGroupsLogicText(
  spec: ScreenSpecWire,
  labelOf: (rule: ScreenRuleWire) => string,
): string {
  const parts: string[] = ['范围']
  const ex = resolveSpecExclusions(spec)
  if (ex.excludeSt || ex.excludeSuspended || ex.excludeNewDays > 0 || ex.excludeBoards.length) parts.push('排雷')
  if (spec.where) {
    const body = ruleTreeLogicText(effectiveRuleTree(spec), labelOf, true)
    if (body) parts.push(body)
    return parts.join(' 且 ')
  }
  for (const g of activeRuleGroupsOf(spec)) {
    if (!g.enabled) continue
    const rules = g.rules.filter(r => r.enabled).map(labelOf)
    if (!rules.length) continue
    const joiner = (g.logic || 'and').toLowerCase() === 'or' ? ' 或 ' : ' 且 '
    parts.push(rules.length === 1 ? rules[0] : `（${rules.join(joiner)}）`)
  }
  return parts.join(' 且 ')
}

/** 是否有未保存改动：从未保存过（无 id 或找不到已存版本）视为有改动；否则比较条件指纹与名称。 */
export function isSpecDirty(draft: ScreenSpecWire, saved?: ScreenSpecWire | null): boolean {
  if (!draft.id || !saved) return true
  return screenSpecFingerprint(draft) !== screenSpecFingerprint(saved) || (draft.name ?? '') !== (saved.name ?? '')
}

function nameKey(name: string): string {
  return [...name.replace(/[\s·・,，、()（）\-]/g, '').toLowerCase()].sort().join('')
}

/** 场景模板去重：与内置板块同名或仅词序不同（如「多头放量突破」与「放量突破多头」）的模板不再单独列出。 */
export function dedupeScenarioPresets(
  presets: readonly ScenarioPreset[],
  boards: readonly Pick<ScreenSpecWire, 'name' | 'builtIn'>[],
): ScenarioPreset[] {
  const taken = new Set(boards.filter(b => b.builtIn).map(b => nameKey(b.name)))
  return presets.filter(p => !taken.has(nameKey(p.label)))
}

/**
 * AI 草案「追加为新条件组」：把草案里的条件组原样（保留组内 AND / OR）追加到当前草案之后，组间仍是 AND。
 * 只合并条件，范围、排雷与排序沿用当前草案；组与条件重新编号，避免与现有 ID 冲突。
 */
export function appendDraftGroups(spec: ScreenSpecWire, draft: ScreenSpecWire, now: number = Date.now()): ScreenSpecWire {
  const stamp = now.toString(36)
  if (spec.where || draft.where) {
    const curTree = effectiveRuleTree(spec)
    const inTree = effectiveRuleTree(draft)
    if (!collectTreeRules(inTree, false).length) return spec
    let seq = 0
    const rekey = (node: typeof inTree): typeof inTree => {
      seq += 1
      if (node.kind === 'rule' && node.rule) {
        const rid = `r_ai_${stamp}_${seq}`
        return {...node, id: `nr_${rid}`, rule: {...node.rule, id: rid}}
      }
      return {
        ...node,
        id: nextNodeId(`ai_${stamp}`),
        name: node.name || `AI 草案组`,
        children: (node.children ?? []).map(rekey),
      }
    }
    const merged = makeBranchNode('all', [curTree, rekey(inTree)], 'root')
    return withRuleTree(spec, merged)
  }
  const incoming = activeRuleGroupsOf(draft)
    .filter(g => g.rules.length > 0)
    .map((g, gi) => ({
      ...g,
      id: `g_ai_${stamp}_${gi}`,
      // activeRuleGroupsOf 给扁平条件补的合成组（g_main / g_flat）不带用户命名，统一改叫 AI 草案组
      name: g.id === 'g_main' || g.id === 'g_flat' || !g.name ? `AI 草案组 ${gi + 1}` : g.name,
      enabled: true,
      rules: g.rules.map((r, ri) => ({...r, id: `r_ai_${stamp}_${gi}_${ri}`})),
    }))
  if (!incoming.length) return spec
  const existing = activeRuleGroupsOf(spec).filter(g => g.rules.length > 0 || !g.enabled)
  return {...spec, rules: [], ruleGroups: [...existing, ...incoming]}
}

// ── 阶段 3：窄宽列预算（按容器宽度，不按视口、不按列序号） ──

/** 窄宽时的保留优先级：越靠前越晚隐藏；未列出的列按列配置原顺序排在后面。 */
export const NARROW_COLUMN_PRIORITY: readonly string[] = ['change_pct', 'price', 'amount', 'turnover', 'volume_ratio', 'float_mv', 'industry']
const ALWAYS_KEEP = ['change_pct', 'price']
const FIXED_COLS_PX = 36 + 152 // 勾选列 + 标的列
const EVIDENCE_COL_PX = 240
const METRIC_COL_PX = 84
export const EVIDENCE_MIN_WIDTH = 760
const FULL_WIDTH = 1100

/**
 * 在用户列配置（userVisible，按配置顺序）之上，按容器宽度决定实际显示哪些指标列与是否显示「命中依据」列。
 * 涨跌幅、现价、当前排序列始终保留；其余按 NARROW_COLUMN_PRIORITY 依次让位。用户的列配置本身不被改写。
 */
export function extractActiveRuleColumnIds(
  spec: ScreenSpecWire,
  availableIds: ReadonlySet<string>,
): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  const add = (id?: string) => {
    if (!id || seen.has(id) || !availableIds.has(id)) return
    seen.add(id)
    out.push(id)
  }
  const rules = spec.where
    ? collectTreeRules(spec.where, true)
    : activeRuleGroupsOf(spec).filter(g => g.enabled).flatMap(g => g.rules.filter(r => r.enabled))
  for (const r of rules) add(r.field)
  if (!spec.sortExpr?.trim() && spec.sortBy) add(spec.sortBy)
  return out
}

export function hasPatternOrSourceRule(spec: ScreenSpecWire): boolean {
  const rules = spec.where
    ? collectTreeRules(spec.where, true)
    : activeRuleGroupsOf(spec).filter(g => g.enabled).flatMap(g => g.rules.filter(r => r.enabled))
  for (const r of rules) {
    if (
      r.field === 'block' ||
      r.field === 'expr' ||
      r.field.startsWith('boxz_') ||
      r.field.startsWith('td_') ||
      r.field.startsWith('pvol_') ||
      r.field.startsWith('fish_') ||
      r.field === 'supertrend_dir' ||
      r.field.toLowerCase().startsWith('custom.')
    ) {
      return true
    }
  }
  return false
}

export function budgetTableColumns(
  userVisible: readonly string[],
  width: number,
  sortBy?: string,
  priorityIds?: readonly string[],
  forceEvidence = false,
): {visible: Set<string>; showEvidence: boolean; hidden: number} {
  const prioritySet = new Set(priorityIds ?? [])
  const merged: string[] = []
  const seen = new Set<string>()
  for (const id of userVisible) {
    if (!seen.has(id)) {
      seen.add(id)
      merged.push(id)
    }
  }
  for (const id of prioritySet) {
    if (!seen.has(id)) {
      seen.add(id)
      merged.push(id)
    }
  }
  if (!(width > 0) || width >= FULL_WIDTH) {
    return {visible: new Set(merged), showEvidence: true, hidden: 0}
  }
  const showEvidence = forceEvidence ? width >= 540 : width >= EVIDENCE_MIN_WIDTH
  const capacity = Math.max(2, Math.floor((width - FIXED_COLS_PX - (showEvidence ? EVIDENCE_COL_PX : 0)) / METRIC_COL_PX))
  const rank = (id: string) => {
    if (ALWAYS_KEEP.includes(id) || id === sortBy || prioritySet.has(id)) return -1
    const i = NARROW_COLUMN_PRIORITY.indexOf(id)
    return i < 0 ? NARROW_COLUMN_PRIORITY.length : i
  }
  const ordered = merged
    .map((id, i) => ({id, r: rank(id), i}))
    .sort((a, b) => a.r - b.r || a.i - b.i)
  const kept = new Set(ordered.filter((c, idx) => c.r < 0 || idx < capacity).map(c => c.id))
  return {visible: kept, showEvidence, hidden: merged.length - kept.size}
}

export interface ScreenerStatusNote {
  tone: 'stale' | 'partial' | 'error' | 'info'
  text: string
  asOf?: string
}

/**
 * 结果区状态条：只读后端结构化字段（error / dataStatus / truncated / archiveMissing / pendingSettlement），不对文案做正则。
 * 多个状态合并成一条，按严重度取色调：error > stale > partial > info；盘后包待定稿属于预期状态，用中性说明。
 */
export function screenerStatusNote(
  result: Pick<ScreenerResultLike, 'dataStatus' | 'truncated' | 'matchedCount' | 'rows' | 'archiveMissing' | 'pendingSettlement' | 'asOf'> | null,
  error: string | null,
): ScreenerStatusNote | null {
  if (error) return {tone: 'error', text: error}
  if (!result) return null
  const parts: string[] = []
  let tone: ScreenerStatusNote['tone'] | null = null
  const bump = (t: ScreenerStatusNote['tone']) => {
    const order = ['info', 'partial', 'stale', 'error']
    if (!tone || order.indexOf(t) > order.indexOf(tone)) tone = t
  }
  if (result.dataStatus === 'unavailable') {
    bump('error')
    parts.push('行情数据暂不可用，命中结果可能不完整')
  } else if (result.dataStatus === 'stale') {
    bump('stale')
    parts.push('刷新未成功，当前展示上一份有效数据')
  } else if (result.dataStatus === 'partial') {
    bump('partial')
    parts.push('部分指标数据缺失，缺数标的已按「未知」处理')
  }
  if (result.truncated) {
    bump('partial')
    parts.push(`共命中 ${result.matchedCount} 只，只返回前 ${result.rows?.length ?? 0} 只；为避免漏存已禁用全量固化，请收紧条件`)
  }
  if ((result.archiveMissing ?? 0) > 0) {
    bump('partial')
    parts.push(`本地历史日线尚缺 ${result.archiveMissing} 个交易日，后台正在补齐`)
  }
  if (result.pendingSettlement) {
    bump('info')
    parts.push('盘后包尚未完全定稿，当前展示最新有效快照')
  }
  if (!tone) return null
  return {tone, text: parts.join('；'), asOf: result.asOf || undefined}
}

interface ScreenerResultLike {
  dataStatus?: string
  truncated?: boolean
  matchedCount?: number
  rows?: unknown[]
  archiveMissing?: number
  pendingSettlement?: boolean
  asOf?: string
}
