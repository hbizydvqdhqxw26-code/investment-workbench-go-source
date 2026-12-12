import test from 'node:test'
import assert from 'node:assert/strict'
import {
  addOrBranchAtRoot,
  collectTreeRules,
  effectiveRuleTree,
  removeBranch,
  removeNodeFromTree,
  removeRuleFromTree,
  ruleTreeLogicText,
  ruleTreeNodeFingerprint,
  toggleBranchEnabled,
  toggleBranchLogic,
  toggleConnectorBetween,
  toggleRuleEnabledInTree,
  unwrapBranch,
  upsertRuleAtNodeId,
  upsertRuleInTree,
} from './ruleTree.ts'

const rA = {id: 'a', field: 'roe', op: '>=', value: 15, enabled: true}
const rB = {id: 'b', field: 'profit_yoy', op: '>=', value: 20, enabled: true}
const rC = {id: 'c', field: 'pe_ttm', op: '<=', value: 30, enabled: true}
const rD = {id: 'd', field: 'in_zt', op: '==', value: true, enabled: true}

const base = (rules = [rA, rB]) => ({
  id: 's1',
  name: '测试',
  scope: {kind: 'all'},
  excludeSt: true,
  rules,
})

const labelOf = r => r.id.toUpperCase()

test('effectiveRuleTree lifts legacy flat rules and ruleGroups losslessly', () => {
  const t1 = effectiveRuleTree(base([rA, rB]))
  assert.equal(t1.kind, 'all')
  assert.equal(t1.children.length, 2)
  assert.equal(ruleTreeLogicText(t1, labelOf), 'A 且 B')

  const legacyMixed = {
    ...base([rA]),
    ruleGroups: [{id: 'g_or', logic: 'or', enabled: true, rules: [rB, rC]}],
  }
  const t2 = effectiveRuleTree(legacyMixed)
  assert.equal(ruleTreeLogicText(t2, labelOf), 'A 且 （B 或 C）')
})

test('toggleConnectorBetween flips 2-rule AND to OR and back seamlessly', () => {
  const s0 = base([rA, rB])
  const root0 = effectiveRuleTree(s0)
  const s1 = toggleConnectorBetween(s0, root0.id, 0)
  assert.equal(ruleTreeLogicText(effectiveRuleTree(s1), labelOf), 'A 或 B')
  assert.equal(s1.where.kind, 'any')

  const s2 = toggleConnectorBetween(s1, effectiveRuleTree(s1).id, 0)
  assert.equal(ruleTreeLogicText(effectiveRuleTree(s2), labelOf), 'A 且 B')
  assert.equal(s2.where.kind, 'all')
})

test('toggleConnectorBetween on 3-rule AND wraps pair into OR subgroup and unwraps cleanly when flipped back', () => {
  const s0 = base([rA, rB, rC])
  const root0 = effectiveRuleTree(s0)
  const s1 = toggleConnectorBetween(s0, root0.id, 1)
  const t1 = effectiveRuleTree(s1)
  assert.equal(ruleTreeLogicText(t1, labelOf), 'A 且 （B 或 C）')

  const orBranch = t1.children.find(c => c.kind === 'any')
  assert.ok(orBranch)
  const s2 = toggleConnectorBetween(s1, orBranch.id, 0)
  assert.equal(ruleTreeLogicText(effectiveRuleTree(s2), labelOf), 'A 且 B 且 C')
})

test('supports nested (A AND B) OR (C AND D) construction, editing, disable, unwrap, and removal', () => {
  const s0 = base([rA, rB])
  const {spec: s1, addedBranchId} = addOrBranchAtRoot(s0)
  const s2 = upsertRuleInTree(upsertRuleInTree(s1, rC, addedBranchId), rD, addedBranchId)
  const t2 = effectiveRuleTree(s2)
  assert.equal(t2.kind, 'any')
  assert.equal(ruleTreeLogicText(t2, labelOf), '（A 且 B） 或 （C 且 D）')
  assert.deepEqual(collectTreeRules(t2, true).map(r => r.id), ['a', 'b', 'c', 'd'])

  // Disabling one branch changes fingerprint and hides it from logic text
  const sDisabled = toggleBranchEnabled(s2, addedBranchId)
  assert.notEqual(
    JSON.stringify(ruleTreeNodeFingerprint(effectiveRuleTree(s2))),
    JSON.stringify(ruleTreeNodeFingerprint(effectiveRuleTree(sDisabled))),
  )
  assert.equal(ruleTreeLogicText(effectiveRuleTree(sDisabled), labelOf), '（A 且 B）')

  // Toggling rule enabled inside nested tree
  const sOffD = toggleRuleEnabledInTree(s2, 'd')
  assert.equal(ruleTreeLogicText(effectiveRuleTree(sOffD), labelOf), '（A 且 B） 或 C')

  // Removing a rule inside nested branch simplifies single-child branch
  const sRmD = removeRuleFromTree(s2, 'd')
  assert.equal(ruleTreeLogicText(effectiveRuleTree(sRmD), labelOf), '（A 且 B） 或 C')

  // Switching branch logic & unwrapping
  const sFlip = toggleBranchLogic(s2, addedBranchId, 'any')
  assert.equal(ruleTreeLogicText(effectiveRuleTree(sFlip), labelOf), '（A 且 B） 或 C 或 D')

  const leftId = effectiveRuleTree(s2).children[0].id
  const sUnwrapped = unwrapBranch(s2, leftId)
  assert.equal(ruleTreeLogicText(effectiveRuleTree(sUnwrapped), labelOf), 'A 或 B 或 （C 且 D）')

  const sRemoved = removeBranch(s2, addedBranchId)
  assert.equal(ruleTreeLogicText(effectiveRuleTree(sRemoved), labelOf), 'A 且 B')
})

test('upsertRuleAtNodeId and removeNodeFromTree isolate edits by unique nodeId across nested branches', () => {
  const nested = {
    id: 's2',
    name: '嵌套隔离测试',
    scope: {kind: 'all'},
    excludeSt: true,
    rules: [],
    where: {
      id: 'root',
      kind: 'any',
      enabled: true,
      children: [
        {
          id: 'inner_and',
          kind: 'all',
          enabled: true,
          children: [
            {id: 'n_dup_1', kind: 'rule', enabled: true, rule: {id: 'shared_id', field: 'change_pct', op: '>=', value: 3, enabled: true}},
            {id: 'n_amt', kind: 'rule', enabled: true, rule: {id: 'amt', field: 'amount', op: '>=', value: 5e8, enabled: true}},
          ],
        },
        {id: 'n_dup_2', kind: 'rule', enabled: true, rule: {id: 'shared_id', field: 'change_pct', op: '>=', value: 7, enabled: true}},
      ],
    },
  }
  // Inserting a new rule into outer OR root does NOT overwrite inner_and's change_pct
  const addedOuter = upsertRuleAtNodeId(
    nested,
    null,
    {id: 'outer_new', field: 'change_pct', op: '>=', value: 8, enabled: true},
    'root',
  )
  const rootAfterAdd = effectiveRuleTree(addedOuter)
  assert.equal(rootAfterAdd.children.length, 3)
  assert.equal(rootAfterAdd.children[0].children[0].rule.value, 3)
  assert.equal(rootAfterAdd.children[2].rule.value, 8)

  // Removing n_dup_2 by nodeId leaves n_dup_1 untouched even though both share rule.id='shared_id'
  const afterRemove = removeNodeFromTree(nested, 'n_dup_2')
  const remainingRules = collectTreeRules(effectiveRuleTree(afterRemove), true)
  assert.equal(remainingRules.length, 2)
  assert.equal(remainingRules[0].value, 3)
})
