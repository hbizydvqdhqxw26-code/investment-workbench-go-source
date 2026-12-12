import test from 'node:test'
import assert from 'node:assert/strict'
import {
  activeRuleGroupsOf,
  addRuleGroup,
  appendDraftGroups,
  appendTopLevelAndRule,
  budgetTableColumns,
  buildBlockRule,
  compareNullableMetric,
  extractActiveRuleColumnIds,
  extractBlockRulePayload,
  formatEnteredClock,
  hasPatternOrSourceRule,
  SCENARIO_PRESETS,
  dedupeScenarioPresets,
  formatRuleChip,
  isSpecDirty,
  relaxRuleOneStep,
  ruleGroupsLogicText,
  groupUnionCount,
  parseChineseNumber,
  parseCodesInput,
  parseNaturalQueryToDraft,
  removeRule,
  removeRuleGroup,
  resolveSpecExclusions,
  screenSpecFingerprint,
  screenerStatusNote,
  sortScreenerRowsLocal,
  toEditableNumber,
  toggleRuleEnabled,
  updateRuleGroup,
  updateSpecExclusions,
  upsertHistogramRangeRule,
  upsertRule,
} from './model.ts'

test('parseChineseNumber handles 亿/万/% and scaleHint=yi', () => {
  assert.equal(parseChineseNumber('5亿', 'yi'), 5e8)
  assert.equal(parseChineseNumber('5000万', 'yi'), 5e7)
  assert.equal(parseChineseNumber('10', 'yi'), 10e8)
  assert.equal(parseChineseNumber('3.5%', 'pct'), 3.5)
  assert.equal(parseChineseNumber('abc', 'raw'), null)
  assert.equal(toEditableNumber(3e8, 'yi'), '3')
})

test('formatRuleChip formats numeric, yi, bool, between, block and expr rules cleanly', () => {
  assert.equal(
    formatRuleChip(
      {id: '1', field: 'amount', op: '>=', value: 3e8, enabled: true},
      {id: 'amount', label: '成交额', category: '规模资金', kind: 'number', scaleHint: 'yi', ops: ['>=']},
    ),
    '成交额 ≥ 3.00亿',
  )
  assert.equal(
    formatRuleChip(
      {id: '2', field: 'in_zt', op: '==', value: false, enabled: true},
      {id: 'in_zt', label: '今日涨停', category: '短线连板', kind: 'bool', ops: ['==']},
    ),
    '非今日涨停',
  )
  assert.equal(
    formatRuleChip(
      {id: '3', field: 'change_pct', op: 'between', value: 2, value2: 7, enabled: true},
      {id: 'change_pct', label: '涨跌幅', category: '实时量价', kind: 'number', scaleHint: 'pct', ops: ['between']},
    ),
    '涨跌幅 2% ~ 7%',
  )
  const blk = {
    id: 'vol_breakout_high',
    name: '放量突破前高',
    category: '突破量价',
    description: '突破',
    historyMode: 'point_in_time',
    defaultExpr: 'close > hhv(ref(high, 1), 20)',
    params: [
      {key: 'n', label: '天数', default: 20, min: 5, max: 120, unit: '日', integer: true},
      {key: 'vol_mult', label: '倍数', default: 1.8, min: 1.1, max: 5, unit: '倍'},
    ],
  }
  const blkRule = buildBlockRule(blk, {n: 60, vol_mult: 2.0}, 'r_b1')
  assert.equal(formatRuleChip(blkRule, undefined, blk), '放量突破前高(60日/2倍)')
  assert.deepEqual(extractBlockRulePayload(blkRule), {blockId: 'vol_breakout_high', params: {n: 60, vol_mult: 2}})
  assert.equal(
    formatRuleChip({id: '4', field: 'expr', op: 'eval', value: 'close > ma(close, 20)', enabled: true}),
    '公式: close > ma(close, 20)',
  )
})

test('toggleRuleEnabled and upsertHistogramRangeRule mutate spec immutably', () => {
  const base = {
    id: 's1',
    name: '测试',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [{id: 'r1', field: 'change_pct', op: '>=', value: 3, enabled: true}],
  }
  const toggled = toggleRuleEnabled(base, 'r1')
  assert.equal(toggled.rules[0].enabled, false)
  assert.equal(base.rules[0].enabled, true)

  const updated = upsertHistogramRangeRule(toggled, 'change_pct', 'between', 4, 8)
  assert.equal(updated.rules.length, 1)
  assert.equal(updated.rules[0].enabled, true)
  assert.equal(updated.rules[0].op, 'between')
  assert.equal(updated.rules[0].value, 4)
  assert.equal(updated.rules[0].value2, 8)
})

test('updateSpecExclusions syncs legacy excludeSt and structured exclude together', () => {
  const base = {id: 's1', name: 't', scope: {kind: 'all'}, excludeSt: true, rules: []}
  const s1 = updateSpecExclusions(base, {excludeSt: false, excludeSuspended: true, excludeNewDays: 60, excludeBoards: ['北交所']})
  assert.equal(s1.excludeSt, false)
  assert.equal(s1.exclude?.excludeSt, false)
  assert.equal(s1.exclude?.excludeSuspended, true)
  assert.equal(s1.exclude?.excludeNewDays, 60)
  assert.deepEqual(resolveSpecExclusions(s1).excludeBoards, ['北交所'])
})

test('AND/OR ruleGroups lifecycle stays clean and collapses back to flat rules when single AND group', () => {
  const base = {
    id: 's1',
    name: 't',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [{id: 'r1', field: 'change_pct', op: '>=', value: 3, enabled: true}],
  }
  const withOr = addRuleGroup(base, 'or')
  assert.equal(activeRuleGroupsOf(withOr).length, 2)
  const orGroupId = activeRuleGroupsOf(withOr)[1].id
  const withOrRule = upsertRule(withOr, {id: 'r2', field: 'in_lhb', op: '==', value: true, enabled: true}, orGroupId)
  assert.equal(activeRuleGroupsOf(withOrRule)[1].rules.length, 1)

  const flipped = updateRuleGroup(withOrRule, orGroupId, {logic: 'and'})
  assert.equal(activeRuleGroupsOf(flipped)[1].logic, 'and')

  const removedRule = removeRule(flipped, 'r2')
  assert.equal(activeRuleGroupsOf(removedRule).length, 1)
  assert.equal(removedRule.ruleGroups, undefined)
  assert.equal(removedRule.rules.length, 1)

  const removedGrp = removeRuleGroup(withOrRule, orGroupId)
  assert.equal(removedGrp.ruleGroups, undefined)
  assert.equal(removedGrp.rules.length, 1)
})

test('parseCodesInput normalizes prefixes and deduplicates codes', () => {
  assert.deepEqual(
    parseCodesInput('300750, sh688981 002371\n832982 300750 invalid'),
    ['sz300750', 'sh688981', 'sz002371', 'bj832982'],
  )
})

test('parseCodesInput uses C02 segments and preserves suffix/secid dots', () => {
  assert.deepEqual(
    parseCodesInput('510300 900901 113050 920001 000001.SZ 1.600000'),
    ['sh510300', 'sh900901', 'sh113050', 'bj920001', 'sz000001', 'sh600000'],
  )
  assert.deepEqual(parseCodesInput('(300750) 004001 invalid'), ['sz300750'])
})

test('compareNullableMetric always sorts null/empty/NaN last in both asc and desc', () => {
  const arr = [null, '', 5, -2, undefined, NaN, 10]
  const desc = [...arr].sort((a, b) => compareNullableMetric(a, b, 'desc'))
  assert.deepEqual(desc.slice(0, 3), [10, 5, -2])
  const asc = [...arr].sort((a, b) => compareNullableMetric(a, b, 'asc'))
  assert.deepEqual(asc.slice(0, 3), [-2, 5, 10])
})

test('parseNaturalQueryToDraft parses Chinese intent and structured JSON safely', () => {
  const base = {id: 'old', name: 'old', scope: {kind: 'all'}, excludeSt: true, rules: []}
  const cat = {
    fields: [],
    scopes: ['all'],
    futureLayers: [],
    blocks: [{id: 'ma_bull_align', name: '均线多头排列', category: '均线趋势', description: '', historyMode: 'point_in_time', defaultExpr: 'close > ma(close, 20)'}],
  }
  const {spec} = parseNaturalQueryToDraft('均线多头排列 涨幅>3 成交额>10亿 排除北交所', base, cat)
  assert.equal(spec.id, '')
  assert.ok(spec.rules.some(r => r.field === 'block' && r.value === 'ma_bull_align'))
  assert.ok(spec.rules.some(r => r.field === 'change_pct' && r.value === 3))
  assert.ok(spec.rules.some(r => r.field === 'amount' && r.value === 10e8))
  assert.deepEqual(spec.exclude?.excludeBoards, ['北交所'])

  const jsonDraft = parseNaturalQueryToDraft('{"name":"AI测试","scope":{"kind":"pool","value":"zt"},"rules":[]}', base, cat)
  assert.equal(jsonDraft.spec.name, 'AI测试')
  assert.equal(jsonDraft.spec.scope.kind, 'pool')
  assert.equal(jsonDraft.spec.id, '')

  // Blocker regression: JSON ST OR semantics (excludeSt: true + exclude.excludeSt: false => true)
  const stOrDraft = parseNaturalQueryToDraft('{"excludeSt":true,"exclude":{"excludeSt":false},"rules":[]}', base, cat)
  assert.equal(stOrDraft.spec.excludeSt, true)
  assert.equal(stOrDraft.spec.exclude?.excludeSt, true)
  assert.equal(resolveSpecExclusions({id: 'x', name: 'x', scope: {kind: 'all'}, excludeSt: true, exclude: {excludeSt: false}, rules: []}).excludeSt, true)

  // Blocker regression: 封单额>1亿 parsed into seal_fund, and unknown numeric comparison flagged in unparsed
  const sealDraft = parseNaturalQueryToDraft('首板 封单额>1亿 排除北交所', base, cat)
  assert.equal(sealDraft.unparsed.length, 0)
  assert.ok(sealDraft.spec.rules.some(r => r.field === 'board_count' && r.value === 1))
  assert.ok(sealDraft.spec.rules.some(r => r.field === 'seal_fund' && r.op === '>' && r.value === 1e8))
  assert.deepEqual(sealDraft.spec.exclude?.excludeBoards, ['北交所'])

  const unknownNumDraft = parseNaturalQueryToDraft('首板 未知神秘指标>50', base, cat)
  assert.ok(unknownNumDraft.unparsed.length > 0)

  // Round-2 Blocker regression: 总市值 -> total_mv (never silently rewritten to float_mv), unknown suffix blocked
  const totalMvDraft = parseNaturalQueryToDraft('首板 总市值>100亿', base, cat)
  assert.equal(totalMvDraft.unparsed.length, 0)
  assert.ok(totalMvDraft.spec.rules.some(r => r.field === 'total_mv' && r.op === '>' && r.value === 100e8))
  assert.ok(!totalMvDraft.spec.rules.some(r => r.field === 'float_mv'))

  const suffixDraft = parseNaturalQueryToDraft('自由流通市值>50亿', base, cat)
  assert.ok(suffixDraft.unparsed.length > 0)
  assert.ok(!suffixDraft.spec.rules.some(r => r.field === 'float_mv'))
})

test('toggling AND/OR on a newly added empty group preserves the group during editing', () => {
  const base = {
    id: 'e1',
    name: '空组',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [{id: 'r1', field: 'change_pct', op: '>=', value: 3, enabled: true}],
  }
  const withEmptyOr = addRuleGroup(base, 'or')
  assert.equal(activeRuleGroupsOf(withEmptyOr).length, 2)
  const emptyId = activeRuleGroupsOf(withEmptyOr)[1].id
  const switchedToAnd = updateRuleGroup(withEmptyOr, emptyId, {logic: 'and'})
  assert.equal(activeRuleGroupsOf(switchedToAnd).length, 2)
  assert.equal(activeRuleGroupsOf(switchedToAnd)[1].logic, 'and')
})

test('coexisting flat rules + ruleGroups never drop flat rules, and disabled AND group stays disabled after rule removal', () => {
  const mixed = {
    id: 'm1',
    name: '混合',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [{id: 'r_flat', field: 'price', op: '>=', value: 10, enabled: true}],
    ruleGroups: [
      {id: 'g_or', logic: 'or', enabled: true, rules: [{id: 'r_or1', field: 'in_zt', op: '==', value: true, enabled: true}]},
    ],
  }
  assert.equal(activeRuleGroupsOf(mixed).length, 2)
  const afterAdd = addRuleGroup(mixed, 'or')
  const allIds = activeRuleGroupsOf(afterAdd).flatMap(g => g.rules.map(r => r.id))
  assert.ok(allIds.includes('r_flat'))
  assert.ok(allIds.includes('r_or1'))

  // Disabled single AND group must NOT collapse into enabled top-level rules on delete
  const disabledGrpSpec = {
    id: 'd1',
    name: '停用组',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [],
    ruleGroups: [
      {
        id: 'g_off',
        logic: 'and',
        enabled: false,
        rules: [
          {id: 'a', field: 'price', op: '>=', value: 5, enabled: true},
          {id: 'b', field: 'turnover', op: '>=', value: 2, enabled: true},
        ],
      },
    ],
  }
  const afterDel = removeRule(disabledGrpSpec, 'a')
  assert.equal(afterDel.ruleGroups?.length, 1)
  assert.equal(afterDel.ruleGroups?.[0].enabled, false)
  assert.equal(afterDel.rules.length, 0)
})

test('appendTopLevelAndRule narrows OR-only specs via a new AND group instead of widening an OR branch', () => {
  const orOnly = {
    id: 'o1',
    name: 'OR',
    scope: {kind: 'group', value: '3'},
    excludeSt: true,
    rules: [],
    ruleGroups: [
      {
        id: 'g_or',
        logic: 'or',
        enabled: true,
        rules: [{id: 'r1', field: 'in_zt', op: '==', value: true, enabled: true}],
      },
    ],
  }
  const drilled = appendTopLevelAndRule(orOnly, {id: 'r_drill_ind', field: 'industry', op: '==', value: '银行', enabled: true})
  assert.deepEqual(drilled.scope, {kind: 'group', value: '3'})
  assert.equal(drilled.ruleGroups?.length, 2)
  assert.equal(drilled.ruleGroups?.[0].logic, 'or')
  assert.equal(drilled.ruleGroups?.[0].rules.length, 1)
  assert.equal(drilled.ruleGroups?.[1].logic, 'and')
  assert.equal(drilled.ruleGroups?.[1].rules[0].field, 'industry')
})

test('screenSpecFingerprint ignores name/forceRefresh and tracks sort/rules deterministically', () => {
  const a = {
    id: 'b1',
    name: '放量活跃股',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [{id: 'r1', field: 'turnover', op: '>=', value: 5, enabled: true}],
    sortBy: 'amount',
    sortDir: 'desc',
    forceRefresh: false,
  }
  const sameRenamed = {...a, name: '重命名测试', forceRefresh: true}
  const diffSort = {...a, sortBy: 'turnover'}
  assert.equal(screenSpecFingerprint(a), screenSpecFingerprint(sameRenamed))
  assert.notEqual(screenSpecFingerprint(a), screenSpecFingerprint(diffSort))
})

test('sortScreenerRowsLocal matches backend null-last & code tie-break order', () => {
  const rows = [
    {code: 'sz000002', name: 'B', turnover: null, industry: ''},
    {code: 'sz002771', name: '真视通', turnover: 62.33, industry: '计算机软件'},
    {code: 'sh600410', name: '华胜天成', turnover: 31.33, industry: '计算机软件'},
    {code: 'sz000001', name: 'A', turnover: 62.33, industry: '银行'},
  ]
  const desc = sortScreenerRowsLocal(rows, 'turnover', 'desc')
  assert.deepEqual(desc.map(r => r.code), ['sz000001', 'sz002771', 'sh600410', 'sz000002'])
  const asc = sortScreenerRowsLocal(rows, 'turnover', 'asc')
  assert.deepEqual(asc.map(r => r.code), ['sh600410', 'sz000001', 'sz002771', 'sz000002'])
  const byInd = sortScreenerRowsLocal(rows, 'industry', 'asc')
  assert.equal(byInd[byInd.length - 1].code, 'sz000002')
})

test('formatEnteredClock extracts HH:MM from both standard and legacy malformed timestamps', () => {
  assert.equal(formatEnteredClock('2026-11-25 14:30:05', '2026-11-25'), '14:30')
  assert.equal(formatEnteredClock('2026-1111-26 00:43:30', '2026-11-25'), '00:43')
  assert.equal(formatEnteredClock('', '2026-11-25'), '11-25')
})

test('OR 组并集读后端组级 passCount，不把组内各条命中数相加', () => {
  const funnel = [
    {id: 'r_a', groupId: 'g_or', groupLogic: 'or', kind: 'rule', label: 'A', beforeCount: 500, passCount: 51, missCount: 0, afterCount: 51, standaloneHit: 51},
    {id: 'r_b', groupId: 'g_or', groupLogic: 'or', kind: 'rule', label: 'B', beforeCount: 500, passCount: 38, missCount: 0, afterCount: 38, standaloneHit: 38},
    {id: 'g_or', groupId: 'g_or', groupLogic: 'or', kind: 'group', label: '任一满足', beforeCount: 500, passCount: 73, missCount: 427, afterCount: 73, standaloneHit: 73},
  ]
  assert.equal(groupUnionCount(funnel, 'g_or'), 73)
  assert.notEqual(groupUnionCount(funnel, 'g_or'), 51 + 38)
  assert.equal(groupUnionCount(funnel, 'g_missing'), null)
  assert.equal(groupUnionCount(undefined, 'g_or'), null)
})

test('放宽一档：下限往小、上限往大，已是最宽或无分档时为 null', () => {
  const field = {id: 'amount', label: '成交额', kind: 'number', presets: [
    {label: '≥3亿', op: '>=', value: 3e8}, {label: '≥5亿', op: '>=', value: 5e8}, {label: '≥20亿', op: '>=', value: 2e9},
    {label: '≤1亿', op: '<=', value: 1e8}, {label: '≤2亿', op: '<=', value: 2e8},
  ]}
  const r = {id: 'r', field: 'amount', op: '>=', value: 2e9, enabled: true}
  assert.equal(relaxRuleOneStep(r, field).value, 5e8)
  assert.equal(relaxRuleOneStep({...r, value: 5e8}, field).value, 3e8)
  assert.equal(relaxRuleOneStep({...r, value: 3e8}, field), null)
  assert.equal(relaxRuleOneStep({...r, op: '<=', value: 1e8}, field).value, 2e8)
  assert.equal(relaxRuleOneStep(r, {...field, presets: []}), null)
  assert.equal(relaxRuleOneStep({...r, op: 'between', value: 1, value2: 2}, field), null)
})

test('中文逻辑式只列启用的组与条件，OR 组括起来', () => {
  const spec = {
    id: '', name: 't', scope: {kind: 'all'}, excludeSt: true, exclude: {excludeSt: true}, rules: [],
    ruleGroups: [
      {id: 'g1', logic: 'and', enabled: true, rules: [
        {id: 'a', field: 'x', op: '>=', value: 1, enabled: true},
        {id: 'off', field: 'y', op: '>=', value: 1, enabled: false},
      ]},
      {id: 'g2', logic: 'or', enabled: true, rules: [
        {id: 'b', field: 'b', op: '>=', value: 1, enabled: true},
        {id: 'c', field: 'c', op: '>=', value: 1, enabled: true},
      ]},
      {id: 'g3', logic: 'and', enabled: false, rules: [{id: 'd', field: 'd', op: '>=', value: 1, enabled: true}]},
    ],
  }
  assert.equal(ruleGroupsLogicText(spec, r => r.id.toUpperCase()), '范围 且 排雷 且 A 且 （B 或 C）')
})

test('未保存判定：新草案为真；与已存版本条件或名称不同为真；相同为假', () => {
  const saved = {id: 'b1', name: '放量', scope: {kind: 'all'}, excludeSt: true, rules: [{id: 'r', field: 'x', op: '>=', value: 1, enabled: true}]}
  assert.equal(isSpecDirty({...saved, id: ''}, null), true)
  assert.equal(isSpecDirty({...saved}, saved), false)
  assert.equal(isSpecDirty({...saved, name: '放量2'}, saved), true)
  assert.equal(isSpecDirty({...saved, rules: [{...saved.rules[0], value: 2}]}, saved), true)
})

test('场景模板去重：与内置板块同名或仅词序不同的不再列出', () => {
  const boards = [{name: '放量突破多头', builtIn: true}, {name: '高ROE绩优成长', builtIn: true}, {name: '涨停基因回踩', builtIn: false}]
  const kept = dedupeScenarioPresets(SCENARIO_PRESETS, boards).map(p => p.label)
  assert.ok(!kept.includes('多头放量突破'))
  assert.ok(!kept.includes('高ROE绩优成长'))
  assert.ok(kept.includes('涨停基因回踩'), '非内置板块不参与去重')
})

test('AI 草案追加为新条件组：保留组内逻辑，只合并条件，ID 不冲突', () => {
  const cur = {id: 'b', name: '现', scope: {kind: 'pool', value: 'zt'}, excludeSt: true, rules: [{id: 'r1', field: 'x', op: '>=', value: 1, enabled: true}]}
  const draft = {id: '', name: 'AI', scope: {kind: 'all'}, excludeSt: false, rules: [], ruleGroups: [
    {id: 'g', logic: 'or', enabled: true, rules: [{id: 'r1', field: 'a', op: '>=', value: 1, enabled: true}, {id: 'r2', field: 'b', op: '>=', value: 1, enabled: true}]},
  ]}
  const next = appendDraftGroups(cur, draft, 7)
  const groups = activeRuleGroupsOf(next)
  assert.equal(groups.length, 2)
  assert.equal(groups[1].logic, 'or')
  assert.deepEqual(next.scope, cur.scope, '范围沿用当前草案')
  const ids = groups.flatMap(g => g.rules.map(r => r.id))
  assert.equal(new Set(ids).size, ids.length)
  assert.equal(appendDraftGroups(cur, {...draft, ruleGroups: []}), cur, '空草案不改动')
})

test('窄宽列预算：宽屏全显示；窄宽保留涨跌幅、现价与当前排序列，按优先级让位', () => {
  const user = ['price', 'change_pct', 'turnover', 'amount', 'float_mv', 'volume_ratio', 'industry', 'roe']
  const wide = budgetTableColumns(user, 1300)
  assert.equal(wide.visible.size, user.length)
  assert.equal(wide.showEvidence, true)
  const narrow = budgetTableColumns(user, 310, 'roe')
  assert.ok(narrow.visible.has('change_pct') && narrow.visible.has('price') && narrow.visible.has('roe'))
  assert.equal(narrow.showEvidence, false)
  assert.equal(narrow.hidden, user.length - narrow.visible.size)
  const mid = budgetTableColumns(user, 900)
  assert.ok(mid.visible.has('amount'), '成交额优先级高于流通市值')
  assert.ok(mid.visible.size < user.length && mid.visible.size > narrow.visible.size)
  assert.ok(!budgetTableColumns(['price'], 310).visible.has('change_pct'), '用户关掉的列不会被预算加回来')
})

test('结果状态条：只读结构化字段，多状态合并、按严重度取色调', () => {
  assert.equal(screenerStatusNote(null, null), null)
  assert.equal(screenerStatusNote({dataStatus: 'ok', rows: []}, null), null)
  assert.deepEqual(screenerStatusNote(null, '超时'), {tone: 'error', text: '超时'})
  assert.equal(screenerStatusNote({dataStatus: 'ok', pendingSettlement: true, rows: []}, null).tone, 'info')
  const n = screenerStatusNote({dataStatus: 'stale', truncated: true, matchedCount: 900, rows: new Array(500), archiveMissing: 2, asOf: '2026-11-25 15:00'}, null)
  assert.equal(n.tone, 'stale')
  assert.ok(n.text.includes('900') && n.text.includes('500') && n.text.includes('2 个交易日'))
  assert.equal(n.asOf, '2026-11-25 15:00')
  assert.equal(screenerStatusNote({dataStatus: 'unavailable', rows: []}, null).tone, 'error')
})

test('screenSpecFingerprint tracks group enabled toggle (B1 regression)', () => {
  const enabledSpec = {
    id: 'b_grp',
    name: '停用组测试',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [],
    ruleGroups: [
      {id: 'g1', logic: 'and', enabled: true, rules: [{id: 'r1', field: 'change_pct', op: '>=', value: 3, enabled: true}]},
      {id: 'g2', logic: 'or', enabled: true, rules: [{id: 'r2', field: 'turnover', op: '>=', value: 5, enabled: true}]},
    ],
  }
  const disabledSpec = {
    ...enabledSpec,
    ruleGroups: [enabledSpec.ruleGroups[0], {...enabledSpec.ruleGroups[1], enabled: false}],
  }
  assert.notEqual(screenSpecFingerprint(enabledSpec), screenSpecFingerprint(disabledSpec))
})

test('formatEnteredClock extracts HH:MM from both full backend timestamps and mock HH:MM:SS (B3 regression)', () => {
  assert.equal(formatEnteredClock('2026-11-26 09:36:30', '2026-11-26'), '09:36')
  assert.equal(formatEnteredClock('10:15:30', '2026-11-26'), '10:15')
  assert.equal(formatEnteredClock('', '2026-11-26'), '11-26')
})

test('active rule columns auto-surface in budgetTableColumns even when unchecked in default visibility', () => {
  const avail = new Set(['price', 'change_pct', 'turnover', 'roe', 'pe_ttm', 'main_net', 'profit_yoy'])
  const spec = {
    id: 'auto_cols',
    name: '自动带列',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [
      {id: 'r1', field: 'roe', op: '>=', value: 15, enabled: true},
      {id: 'r2', field: 'pe_ttm', op: '<=', value: 30, enabled: true},
      {id: 'r3', field: 'main_net', op: '>=', value: 3e7, enabled: false},
    ],
    sortBy: 'profit_yoy',
    sortDir: 'desc',
  }
  const active = extractActiveRuleColumnIds(spec, avail)
  assert.deepEqual(active, ['roe', 'pe_ttm', 'profit_yoy'])
  const wide = budgetTableColumns(['price', 'change_pct', 'turnover'], 1300, 'profit_yoy', active)
  assert.ok(wide.visible.has('roe') && wide.visible.has('pe_ttm') && wide.visible.has('profit_yoy'))
  const narrow = budgetTableColumns(['price', 'change_pct', 'turnover'], 580, 'profit_yoy', active, true)
  assert.ok(narrow.visible.has('roe') && narrow.visible.has('pe_ttm') && narrow.showEvidence)
  assert.equal(hasPatternOrSourceRule({...spec, rules: [{id: 'b', field: 'boxz_breakout', op: '==', value: true, enabled: true}]}), true)
})

test('appendTopLevelAndRule narrows specs that use recursive where trees and replaces existing drill ID', () => {
  const base = {
    id: 'w1',
    name: '嵌套树下钻',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [],
    where: {
      id: 'root',
      kind: 'any',
      enabled: true,
      children: [
        {id: 'nr_a', kind: 'rule', enabled: true, rule: {id: 'a', field: 'change_pct', op: '>=', value: 3, enabled: true}},
        {id: 'nr_b', kind: 'rule', enabled: true, rule: {id: 'b', field: 'turnover', op: '>=', value: 5, enabled: true}},
      ],
    },
  }
  const drilled = appendTopLevelAndRule(base, {id: 'r_drill_ind', field: 'industry', op: '==', value: '银行', enabled: true})
  assert.equal(drilled.where?.kind, 'all')
  assert.equal(drilled.where?.children?.length, 2)
  assert.equal(drilled.where?.children?.[1]?.rule?.value, '银行')
  assert.notEqual(screenSpecFingerprint(base), screenSpecFingerprint(drilled))

  const redrilled = appendTopLevelAndRule(drilled, {id: 'r_drill_ind', field: 'industry', op: '==', value: '半导体', enabled: true})
  assert.equal(redrilled.where?.kind, 'all')
  assert.equal(redrilled.where?.children?.length, 2)
  assert.equal(redrilled.where?.children?.[1]?.rule?.value, '半导体')
})

test('pasting legacy JSON with rules clears baseSpec.where instead of inheriting it', () => {
  const baseWithWhere = {
    id: 'w2',
    name: '旧树',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [],
    where: {
      id: 'root',
      kind: 'all',
      enabled: true,
      children: [{id: 'nr_1', kind: 'rule', enabled: true, rule: {id: 'r1', field: 'change_pct', op: '>=', value: 3, enabled: true}}],
    },
  }
  const pasted = JSON.stringify({
    name: '换手筛选',
    rules: [{id: 'r_t', field: 'turnover', op: '>=', value: 5, enabled: true}],
  })
  const {spec, unparsed} = parseNaturalQueryToDraft(pasted, baseWithWhere, null)
  assert.equal(unparsed.length, 0)
  assert.equal(spec.where, undefined)
  assert.equal(spec.rules.length, 1)
  assert.equal(spec.rules[0].field, 'turnover')
})

test('parseChineseNumber rejects huge numbers that overflow to Infinity', () => {
  assert.equal(parseChineseNumber('1e400亿'), null)
  assert.equal(parseChineseNumber('9999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999亿'), null)
})
