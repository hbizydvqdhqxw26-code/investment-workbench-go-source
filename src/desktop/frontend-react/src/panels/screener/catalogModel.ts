import type {
  PatternBlockWire,
  ScreenFieldDefWire,
  ScreenRuleWire,
  ScreenSpecWire,
  ScreenerCatalogWire,
  TermGlossaryWire,
} from '../../core/screenerWire'
import {DOMAIN_LABELS, activeRuleGroupsOf, buildBlockRule, extractBlockRulePayload} from './model.ts'
import {collectTreeRules} from './ruleTree.ts'

// 条件积木库的纯逻辑层：把 catalog（字段 / 形态积木 / 自定义指标输出 / 高级公式）整理成「分类 → 条目」，
// 并给出每个条目的默认规则。计数一律从运行时 catalog 得出，不写死。零 React/DOM 依赖，单测直接覆盖。

export type LibraryEntryKind = 'field' | 'block' | 'custom' | 'expr'

export interface LibraryEntry {
  /** 全库唯一：fld:<fieldId> / blk:<blockId> / cust:custom.<id>.<out> / expr */
  id: string
  kind: LibraryEntryKind
  categoryId: string
  label: string
  /** 卡片首行的口径代码（等宽小字） */
  code: string
  /** 卡片首行代码后的细分类 */
  sub: string
  desc: string
  keywords: string
  disabled: boolean
  glossary?: TermGlossaryWire
  historyMode?: string
  fieldId?: string
  blockId?: string
  /** 自定义输出的字段引用 custom.<id>.<out> */
  customRef?: string
  customId?: string
}

export interface LibraryCategory {
  id: string
  label: string
  count: number
}

export interface BlockLibrary {
  categories: LibraryCategory[]
  entries: LibraryEntry[]
  byId: Map<string, LibraryEntry>
}

export const RECENT_CATEGORY = 'recent'
export const STARTER_CATEGORY = 'starter'
export const GUANLAN_CATEGORY = 'blk:观澜原式'
export const PATTERN_CATEGORY = 'blk:pattern'
export const CUSTOM_CATEGORY = 'custom'
export const EXPR_CATEGORY = 'expr'
export const EXPR_ENTRY_ID = 'expr'
export const RECENT_LIMIT = 8

const STARTER_ENTRY_IDS: readonly string[] = [
  'blk:boxz_breakout_block',
  'blk:ma_bull_align',
  'blk:pullback_ma',
  'blk:vol_breakout_high',
  'fld:in_zt',
  'fld:change_pct',
  'fld:amount',
  'fld:turnover',
  'fld:pe_ttm',
  'fld:roe',
  'fld:profit_yoy',
]

const GUANLAN_BLOCK_CATEGORY = '观澜原式'

function fieldDesc(f: ScreenFieldDefWire): string {
  return (
    f.glossary?.summary ||
    f.presets?.[0]?.label ||
    (f.historyMode === 'snapshot_only' ? '实时截面指标' : '支持历史回放')
  )
}

function fieldEntry(f: ScreenFieldDefWire): LibraryEntry {
  const domainLabel = DOMAIN_LABELS[f.domain ?? ''] ?? f.category
  return {
    id: `fld:${f.id}`,
    kind: 'field',
    categoryId: `dom:${f.domain ?? 'other'}`,
    label: f.label,
    code: f.id,
    sub: f.category || domainLabel,
    desc: fieldDesc(f),
    keywords: `${f.id} ${f.label} ${f.category} ${domainLabel} ${f.unit ?? ''}`,
    disabled: f.status === 'planned',
    glossary: f.glossary,
    historyMode: f.historyMode,
    fieldId: f.id,
  }
}

function blockEntry(b: PatternBlockWire): LibraryEntry {
  const guanlan = b.category === GUANLAN_BLOCK_CATEGORY
  return {
    id: `blk:${b.id}`,
    kind: 'block',
    categoryId: guanlan ? GUANLAN_CATEGORY : PATTERN_CATEGORY,
    label: b.name,
    code: b.id,
    sub: b.category,
    desc: b.description || b.glossary?.summary || '',
    keywords: `${b.id} ${b.name} ${b.category} ${b.defaultExpr ?? ''} 形态`,
    disabled: false,
    glossary: b.glossary,
    historyMode: b.historyMode,
    blockId: b.id,
  }
}

/** 由 catalog 生成积木库；recentIds 为本机最近添加过的条目 ID（取不到就传空数组）。 */
export function buildBlockLibrary(catalog: ScreenerCatalogWire | null, recentIds: readonly string[] = []): BlockLibrary {
  const entries: LibraryEntry[] = []
  const domainOrder = Object.keys(DOMAIN_LABELS)
  const fields = [...(catalog?.fields ?? [])].sort(
    (a, b) => rank(domainOrder, a.domain) - rank(domainOrder, b.domain),
  )
  for (const f of fields) entries.push(fieldEntry(f))
  for (const b of catalog?.blocks ?? []) entries.push(blockEntry(b))
  for (const c of catalog?.customIndicators ?? []) {
    const id = String(c.id ?? '').toLowerCase()
    for (const o of c.outputs ?? []) {
      if (o.type === 'none') continue
      const ref = `custom.${id}.${o.key}`
      entries.push({
        id: `cust:${ref}`,
        kind: 'custom',
        categoryId: CUSTOM_CATEGORY,
        label: `${c.abbr || c.name} · ${o.label || o.key}`,
        code: ref,
        sub: c.name || c.abbr || id,
        desc: c.glossary?.summary || o.label || o.key,
        keywords: `${id} ${c.name} ${c.abbr} ${o.key} ${o.label} ${ref} 自定义`,
        disabled: false,
        glossary: c.glossary,
        customRef: ref,
        customId: id,
      })
    }
  }
  entries.push({
    id: EXPR_ENTRY_ID,
    kind: 'expr',
    categoryId: EXPR_CATEGORY,
    label: '自定义时间序列公式',
    code: 'expr',
    sub: '高级公式',
    desc: '白名单函数 ma / ema / macd / kdj / rsi / hhv / cross_up，以及 custom.<id>.<out>',
    keywords: 'expr formula 公式 表达式 ma macd kdj custom',
    disabled: false,
  })

  const byId = new Map(entries.map(e => [e.id, e]))
  const counts = new Map<string, number>()
  for (const e of entries) counts.set(e.categoryId, (counts.get(e.categoryId) ?? 0) + 1)

  const categories: LibraryCategory[] = []
  const starterIds = resolveStarterIds(entries, byId)
  if (starterIds.length) categories.push({id: STARTER_CATEGORY, label: '常用', count: starterIds.length})
  const recent = recentIds.filter(id => byId.has(id))
  if (recent.length) categories.push({id: RECENT_CATEGORY, label: '最近使用', count: recent.length})
  for (const d of domainOrder) {
    const id = `dom:${d}`
    if (counts.has(id)) categories.push({id, label: DOMAIN_LABELS[d], count: counts.get(id) ?? 0})
  }
  for (const id of counts.keys()) {
    if (id.startsWith('dom:') && !categories.some(c => c.id === id)) {
      categories.push({id, label: id.slice(4), count: counts.get(id) ?? 0})
    }
  }
  if (counts.has(GUANLAN_CATEGORY)) categories.push({id: GUANLAN_CATEGORY, label: '观澜原式', count: counts.get(GUANLAN_CATEGORY) ?? 0})
  if (counts.has(PATTERN_CATEGORY)) categories.push({id: PATTERN_CATEGORY, label: '形态积木', count: counts.get(PATTERN_CATEGORY) ?? 0})
  // 自定义指标分类即使没有输出也要出现：它是新建 / 粘贴通达信公式的入口
  categories.push({id: CUSTOM_CATEGORY, label: '自定义指标', count: counts.get(CUSTOM_CATEGORY) ?? 0})
  categories.push({id: EXPR_CATEGORY, label: '高级公式', count: 1})
  return {categories, entries, byId}
}

function rank(order: string[], key?: string): number {
  const i = order.indexOf(key ?? '')
  return i < 0 ? order.length : i
}

function resolveStarterIds(entries: readonly LibraryEntry[], byId: Map<string, LibraryEntry>): string[] {
  const picked: string[] = []
  const seen = new Set<string>()
  const push = (id: string) => {
    const e = byId.get(id)
    if (!e || e.disabled || seen.has(id)) return
    seen.add(id)
    picked.push(id)
  }
  for (const id of STARTER_ENTRY_IDS) push(id)
  for (const e of entries) {
    if (picked.length >= 8) break
    if (e.kind === 'block' && !e.disabled) push(e.id)
  }
  for (const e of entries) {
    if (picked.length >= 8) break
    if (e.kind === 'field' && !e.disabled) push(e.id)
  }
  return picked.slice(0, 8)
}

export function entriesOfCategory(lib: BlockLibrary, categoryId: string, recentIds: readonly string[] = []): LibraryEntry[] {
  if (categoryId === STARTER_CATEGORY) {
    return resolveStarterIds(lib.entries, lib.byId)
      .map(id => lib.byId.get(id))
      .filter((e): e is LibraryEntry => Boolean(e))
  }
  if (categoryId === RECENT_CATEGORY) {
    return recentIds.map(id => lib.byId.get(id)).filter((e): e is LibraryEntry => Boolean(e))
  }
  return lib.entries.filter(e => e.categoryId === categoryId)
}

let ruleSeq = 0
function nextRuleId(prefix: string, now: number): string {
  ruleSeq = (ruleSeq + 1) % 1296
  return `r_${prefix}_${now.toString(36)}${ruleSeq.toString(36)}`
}

/** 条目加入草案时的默认规则：有语义分档取第一档，否则按字段类型给保守默认值。planned 条目返回 null。 */
export function defaultRuleForEntry(
  entry: LibraryEntry,
  catalog: ScreenerCatalogWire | null,
  now: number = Date.now(),
  presetIdx = 0,
): ScreenRuleWire | null {
  if (entry.disabled) return null
  if (entry.kind === 'expr') {
    return {id: nextRuleId('expr', now), field: 'expr', op: 'eval', value: 'ma(close, 5) > ma(close, 20)', enabled: true}
  }
  if (entry.kind === 'custom' && entry.customRef) {
    return {id: nextRuleId('cust', now), field: entry.customRef, op: '>', value: 0, enabled: true}
  }
  if (entry.kind === 'block' && entry.blockId) {
    const blk = catalog?.blocks?.find(b => b.id === entry.blockId)
    if (!blk) return null
    return buildBlockRule(blk, undefined, nextRuleId(`blk_${blk.id}`, now))
  }
  if (entry.kind === 'field' && entry.fieldId) {
    const def = catalog?.fields.find(f => f.id === entry.fieldId)
    if (!def) return null
    const id = nextRuleId(def.id, now)
    const preset = def.presets?.[presetIdx] ?? def.presets?.[0]
    if (preset) return {id, field: def.id, op: preset.op, value: preset.value, value2: preset.value2, enabled: true}
    if (def.kind === 'bool') return {id, field: def.id, op: '==', value: true, enabled: true}
    if (def.kind === 'enum') {
      return {id, field: def.id, op: def.ops[0] ?? 'in', value: def.enumOptions?.[0] ? [def.enumOptions[0]] : [], enabled: true}
    }
    if (def.kind === 'number') {
      const value = def.scaleHint === 'yi' ? 3e8 : def.scaleHint === 'pct' ? 3 : 1
      return {id, field: def.id, op: def.ops[0] ?? '>=', value, enabled: true}
    }
    return {id, field: def.id, op: 'contains', value: '', enabled: true}
  }
  return null
}

function ruleMatchesEntry(rule: ScreenRuleWire, entry: LibraryEntry): boolean {
  switch (entry.kind) {
    case 'field':
      return rule.field === entry.fieldId
    case 'block':
      return rule.field === 'block' && extractBlockRulePayload(rule).blockId === entry.blockId
    case 'custom':
      return rule.field.toLowerCase() === (entry.customRef ?? '').toLowerCase()
    case 'expr':
      return rule.field === 'expr'
  }
}

/** 当前草案里引用该条目的规则条数（积木卡片上的「已加 N」）。 */
export function countEntryUsage(spec: ScreenSpecWire, entry: LibraryEntry): number {
  let n = 0
  const rules = spec.where ? collectTreeRules(spec.where, false) : activeRuleGroupsOf(spec).flatMap(g => g.rules)
  for (const r of rules) if (ruleMatchesEntry(r, entry)) n++
  return n
}

function specReferencesCustom(spec: ScreenSpecWire, customId: string): boolean {
  const prefix = `custom.${customId.toLowerCase()}.`
  if ((spec.sortExpr ?? '').toLowerCase().includes(prefix)) return true
  const rules = spec.where ? collectTreeRules(spec.where, false) : activeRuleGroupsOf(spec).flatMap(g => g.rules)
  for (const r of rules) {
    if (r.field.toLowerCase().startsWith(prefix)) return true
    if (r.field === 'expr' && String(r.value ?? '').toLowerCase().includes(prefix)) return true
  }
  return false
}

/** 删除自定义指标前的引用检查：列出仍在使用它的已存板块（后端删除不查引用）。 */
export function findCustomIndicatorReferences(
  specs: readonly ScreenSpecWire[],
  customId: string,
): {id: string; name: string}[] {
  return specs.filter(s => specReferencesCustom(s, customId)).map(s => ({id: s.id, name: s.name}))
}

export function draftReferencesCustom(draft: ScreenSpecWire | null, customId: string): boolean {
  return Boolean(draft && specReferencesCustom(draft, customId))
}

/** 最近使用：新加的放最前，去重，截断到 RECENT_LIMIT。 */
export function pushRecent(list: readonly string[], id: string, limit = RECENT_LIMIT): string[] {
  return [id, ...list.filter(x => x !== id)].slice(0, limit)
}
