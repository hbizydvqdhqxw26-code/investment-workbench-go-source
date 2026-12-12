import type {
  ScreenRuleGroupWire,
  ScreenRuleNodeWire,
  ScreenRuleWire,
  ScreenSpecWire,
} from '../../core/screenerWire'

export const MAX_TREE_DEPTH = 5
export const MAX_TREE_NODES = 50

let nodeSeq = 0
export function nextNodeId(prefix = 'n'): string {
  nodeSeq = (nodeSeq + 1) % 46656
  return `${prefix}_${Date.now().toString(36)}_${nodeSeq.toString(36)}`
}

export function makeRuleLeaf(rule: ScreenRuleWire): ScreenRuleNodeWire {
  return {
    id: `nr_${rule.id}`,
    kind: 'rule',
    enabled: Boolean(rule.enabled),
    rule: {...rule},
  }
}

export function makeBranchNode(
  kind: 'all' | 'any',
  children: ScreenRuleNodeWire[],
  id = nextNodeId(kind === 'any' ? 'any' : 'all'),
  name?: string,
  enabled = true,
): ScreenRuleNodeWire {
  return {id, kind, name, enabled, children}
}

function cloneNode(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
  if (node.kind === 'rule' && node.rule) {
    return {...node, enabled: Boolean(node.rule.enabled), rule: {...node.rule}, children: undefined}
  }
  return {
    ...node,
    kind: node.kind === 'any' ? 'any' : 'all',
    enabled: node.enabled !== false,
    rule: undefined,
    children: (node.children ?? []).map(cloneNode),
  }
}

export function effectiveRuleTree(spec: ScreenSpecWire): ScreenRuleNodeWire {
  if (spec.where && (spec.where.kind === 'all' || spec.where.kind === 'any' || spec.where.kind === 'rule')) {
    const cloned = cloneNode(spec.where)
    if (cloned.kind === 'rule') {
      return makeBranchNode('all', [cloned], 'root')
    }
    return cloned
  }
  const flat = (spec.rules ?? []).map(r => ({...r}))
  const groups = (spec.ruleGroups ?? []).map(g => ({
    ...g,
    logic: (g.logic || 'and').toLowerCase() === 'or' ? 'or' : 'and',
    enabled: g.enabled !== false,
    rules: (g.rules ?? []).map(r => ({...r})),
  }))

  if (!groups.length) {
    return makeBranchNode('all', flat.map(makeRuleLeaf), 'root')
  }

  const children: ScreenRuleNodeWire[] = []
  if (flat.length) {
    for (const r of flat) children.push(makeRuleLeaf(r))
  }
  for (const g of groups) {
    const kind = g.logic === 'or' ? 'any' : 'all'
    if (kind === 'all' && g.enabled && groups.length === 1 && !flat.length) {
      for (const r of g.rules) children.push(makeRuleLeaf(r))
    } else {
      children.push(makeBranchNode(kind, g.rules.map(makeRuleLeaf), g.id || nextNodeId(kind), g.name, g.enabled))
    }
  }
  return makeBranchNode('all', children, 'root')
}

export function treeDepth(node: ScreenRuleNodeWire, depth = 1): number {
  if (node.kind === 'rule' || !node.children?.length) return depth
  let maxD = depth
  for (const c of node.children) {
    const d = treeDepth(c, depth + 1)
    if (d > maxD) maxD = d
  }
  return maxD
}

export function treeNodeCount(node: ScreenRuleNodeWire): number {
  if (node.kind === 'rule') return 1
  return 1 + (node.children ?? []).reduce((sum, c) => sum + treeNodeCount(c), 0)
}

export function normalizeRuleTree(root: ScreenRuleNodeWire, keepEmptyNodeId?: string): ScreenRuleNodeWire {
  function norm(node: ScreenRuleNodeWire, isRoot: boolean): ScreenRuleNodeWire | null {
    if (node.kind === 'rule') {
      if (!node.rule) return null
      return {...node, enabled: Boolean(node.rule.enabled), rule: {...node.rule}}
    }
    const kind: 'all' | 'any' = node.kind === 'any' ? 'any' : 'all'
    const out: ScreenRuleNodeWire[] = []
    for (const rawChild of node.children ?? []) {
      const child = norm(rawChild, false)
      if (!child) continue
      if (child.kind === kind && child.enabled && node.enabled && child.id !== keepEmptyNodeId) {
        out.push(...(child.children ?? []))
      } else {
        out.push(child)
      }
    }
    if (!isRoot && out.length === 0 && node.id !== keepEmptyNodeId) {
      return null
    }
    if (!isRoot && out.length === 1 && node.enabled && node.id !== keepEmptyNodeId) {
      return out[0]
    }
    if (isRoot && out.length === 1 && out[0].kind !== 'rule' && out[0].enabled) {
      return {...out[0], id: node.id || 'root'}
    }
    return {...node, kind, enabled: node.enabled !== false, children: out}
  }
  const res = norm(cloneNode(root), true)
  if (!res || res.kind === 'rule') {
    return makeBranchNode('all', res ? [res] : [], 'root')
  }
  return res
}

function tryProjectToLegacy(root: ScreenRuleNodeWire): {rules: ScreenRuleWire[]; ruleGroups?: ScreenRuleGroupWire[]} | null {
  if (root.kind === 'rule' && root.rule) {
    return {rules: [{...root.rule}]}
  }
  const kids = root.children ?? []
  if (!kids.length) {
    return {rules: []}
  }
  if (root.kind === 'any') {
    if (kids.every(c => c.kind === 'rule' && c.rule)) {
      return {
        rules: [],
        ruleGroups: [{
          id: root.id || 'g_or',
          name: root.name || '任一满足组',
          logic: 'or',
          enabled: root.enabled !== false,
          rules: kids.map(c => ({...c.rule!})),
        }],
      }
    }
    return null
  }
  if (kids.every(c => c.kind === 'rule' && c.rule)) {
    return {rules: kids.map(c => ({...c.rule!}))}
  }
  const groups: ScreenRuleGroupWire[] = []
  let loose: ScreenRuleWire[] = []
  const flushLoose = () => {
    if (!loose.length) return
    groups.push({id: `g_and_${groups.length + 1}`, logic: 'and', enabled: true, rules: loose})
    loose = []
  }
  for (const c of kids) {
    if (c.kind === 'rule' && c.rule) {
      loose.push({...c.rule})
      continue
    }
    if ((c.children ?? []).every(gc => gc.kind === 'rule' && gc.rule)) {
      flushLoose()
      groups.push({
        id: c.id,
        name: c.name,
        logic: c.kind === 'any' ? 'or' : 'and',
        enabled: c.enabled !== false,
        rules: (c.children ?? []).map(gc => ({...gc.rule!})),
      })
      continue
    }
    return null
  }
  flushLoose()
  return {rules: [], ruleGroups: groups}
}

export function withRuleTree(spec: ScreenSpecWire, nextRoot: ScreenRuleNodeWire, keepEmptyNodeId?: string): ScreenSpecWire {
  const normalized = normalizeRuleTree(nextRoot, keepEmptyNodeId)
  const legacy = tryProjectToLegacy(normalized)
  if (legacy) {
    return {
      ...spec,
      rules: legacy.rules,
      ruleGroups: legacy.ruleGroups,
      where: normalized,
    }
  }
  return {
    ...spec,
    rules: [],
    ruleGroups: undefined,
    where: normalized,
  }
}

export function collectTreeRules(node: ScreenRuleNodeWire | null | undefined, enabledOnly = false): ScreenRuleWire[] {
  if (!node) return []
  if (enabledOnly && !node.enabled) return []
  if (node.kind === 'rule') {
    if (!node.rule) return []
    if (enabledOnly && !node.rule.enabled) return []
    return [node.rule]
  }
  const out: ScreenRuleWire[] = []
  for (const c of node.children ?? []) {
    out.push(...collectTreeRules(c, enabledOnly))
  }
  return out
}

export function findRuleInTree(node: ScreenRuleNodeWire, ruleId: string): ScreenRuleWire | undefined {
  if (node.kind === 'rule') return node.rule?.id === ruleId ? node.rule : undefined
  for (const c of node.children ?? []) {
    const hit = findRuleInTree(c, ruleId)
    if (hit) return hit
  }
  return undefined
}

export function upsertRuleInTree(
  spec: ScreenSpecWire,
  rule: ScreenRuleWire,
  targetBranchId?: string | null,
): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  let updated = false
  function replace(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule') {
      if (node.rule?.id === rule.id) {
        updated = true
        return makeRuleLeaf(rule)
      }
      return node
    }
    return {...node, children: (node.children ?? []).map(replace)}
  }
  const replaced = replace(root)
  if (updated) return withRuleTree(spec, replaced)

  let inserted = false
  function insert(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule') return node
    if (targetBranchId && node.id === targetBranchId) {
      inserted = true
      return {...node, children: [...(node.children ?? []), makeRuleLeaf(rule)]}
    }
    return {...node, children: (node.children ?? []).map(insert)}
  }
  const withTarget = targetBranchId ? insert(replaced) : replaced
  if (inserted) return withRuleTree(spec, withTarget, targetBranchId ?? undefined)

  const appended: ScreenRuleNodeWire = {
    ...withTarget,
    children: [...(withTarget.children ?? []), makeRuleLeaf(rule)],
  }
  return withRuleTree(spec, appended)
}

export function removeRuleFromTree(spec: ScreenSpecWire, ruleId: string): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  function strip(node: ScreenRuleNodeWire): ScreenRuleNodeWire | null {
    if (node.kind === 'rule') return node.rule?.id === ruleId ? null : node
    const children = (node.children ?? []).map(strip).filter((c): c is ScreenRuleNodeWire => Boolean(c))
    return {...node, children}
  }
  const next = strip(root) ?? makeBranchNode('all', [], 'root')
  return withRuleTree(spec, next)
}

/** 按唯一节点 ID 更新或向指定分支插入规则（不会误伤其他分支里的同字段或同 rule.id 节点）。 */
export function upsertRuleAtNodeId(
  spec: ScreenSpecWire,
  nodeId: string | null | undefined,
  rule: ScreenRuleWire,
  targetBranchId?: string | null,
): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  if (nodeId) {
    let updated = false
    function replaceNode(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
      if (node.kind === 'rule') {
        if (node.id === nodeId) {
          updated = true
          return {...node, enabled: rule.enabled !== false, rule: {...rule}}
        }
        return node
      }
      return {...node, children: (node.children ?? []).map(replaceNode)}
    }
    const replaced = replaceNode(root)
    if (updated) return withRuleTree(spec, replaced)
  }

  let inserted = false
  function insert(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule') return node
    if (targetBranchId && node.id === targetBranchId) {
      inserted = true
      return {...node, children: [...(node.children ?? []), makeRuleLeaf(rule)]}
    }
    return {...node, children: (node.children ?? []).map(insert)}
  }
  const withTarget = targetBranchId ? insert(root) : root
  if (inserted) return withRuleTree(spec, withTarget, targetBranchId ?? undefined)
  return withRuleTree(spec, {...withTarget, children: [...(withTarget.children ?? []), makeRuleLeaf(rule)]})
}

/** 按唯一节点 ID 删除单个条件节点（不会影响其他分支中可能共享 rule.id 的节点）。 */
export function removeNodeFromTree(spec: ScreenSpecWire, nodeId: string): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  function strip(node: ScreenRuleNodeWire): ScreenRuleNodeWire | null {
    if (node.kind === 'rule') return node.id === nodeId ? null : node
    const children = (node.children ?? []).map(strip).filter((c): c is ScreenRuleNodeWire => Boolean(c))
    return {...node, children}
  }
  const next = strip(root) ?? makeBranchNode('all', [], 'root')
  return withRuleTree(spec, next)
}

export function toggleRuleEnabledInTree(spec: ScreenSpecWire, ruleId: string): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  function flip(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule' && node.rule?.id === ruleId) {
      const enabled = !node.rule.enabled
      return {...node, enabled, rule: {...node.rule, enabled}}
    }
    if (node.kind === 'rule') return node
    return {...node, children: (node.children ?? []).map(flip)}
  }
  return withRuleTree(spec, flip(root))
}

/**
 * 切换某父分支下第 `leftIdx` 与 `leftIdx + 1` 两个相邻子节点之间的逻辑连接符（且 ⇄ 或）：
 * - 若父分支仅含 2 个子节点，直接翻转父分支的 kind（all ⇄ any）；
 * - 若父分支含 3+ 个子节点，把这两个相邻节点括成异类子分支（如 A 且 B 且 C → A 且 (B 或 C)），并受最大深度约束。
 */
export function toggleConnectorBetween(
  spec: ScreenSpecWire,
  branchId: string,
  leftIdx: number,
): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  function transform(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule') return node
    const kids = node.children ?? []
    if (node.id === branchId && leftIdx >= 0 && leftIdx + 1 < kids.length) {
      const opposite: 'all' | 'any' = node.kind === 'any' ? 'all' : 'any'
      if (kids.length === 2) {
        return {...node, kind: opposite}
      }
      const wrapped = makeBranchNode(opposite, [kids[leftIdx], kids[leftIdx + 1]])
      const nextKids = [...kids.slice(0, leftIdx), wrapped, ...kids.slice(leftIdx + 2)]
      return {...node, children: nextKids}
    }
    return {...node, children: kids.map(transform)}
  }
  const candidate = normalizeRuleTree(transform(root))
  if (treeDepth(candidate) > MAX_TREE_DEPTH || treeNodeCount(candidate) > MAX_TREE_NODES) {
    return spec
  }
  return withRuleTree(spec, candidate)
}

export function toggleBranchLogic(spec: ScreenSpecWire, branchId: string, logic?: 'all' | 'any'): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  function transform(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule') return node
    if (node.id === branchId) {
      const nextKind: 'all' | 'any' = logic ?? (node.kind === 'any' ? 'all' : 'any')
      return {...node, kind: nextKind}
    }
    return {...node, children: (node.children ?? []).map(transform)}
  }
  return withRuleTree(spec, transform(root))
}

export function toggleBranchEnabled(spec: ScreenSpecWire, branchId: string): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  function transform(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule') return node
    if (node.id === branchId) {
      return {...node, enabled: !node.enabled}
    }
    return {...node, children: (node.children ?? []).map(transform)}
  }
  return withRuleTree(spec, transform(root))
}

export function unwrapBranch(spec: ScreenSpecWire, branchId: string): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  if (root.id === branchId) return spec
  function transform(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule') return node
    const nextKids: ScreenRuleNodeWire[] = []
    for (const c of node.children ?? []) {
      if (c.id === branchId && c.kind !== 'rule') {
        nextKids.push(...(c.children ?? []))
      } else {
        nextKids.push(transform(c))
      }
    }
    return {...node, children: nextKids}
  }
  return withRuleTree(spec, transform(root))
}

export function removeBranch(spec: ScreenSpecWire, branchId: string): ScreenSpecWire {
  const root = effectiveRuleTree(spec)
  if (root.id === branchId) return withRuleTree(spec, makeBranchNode('all', [], 'root'))
  function transform(node: ScreenRuleNodeWire): ScreenRuleNodeWire {
    if (node.kind === 'rule') return node
    return {...node, children: (node.children ?? []).filter(c => c.id !== branchId).map(transform)}
  }
  return withRuleTree(spec, transform(root))
}

/**
 * 在顶层追加一条「或 (OR)」备用路径：
 * - 若当前已有条件（如 A 且 B），自动把原条件包为左分支，右侧新建空组，立刻形成 `(A 且 B) 或 (新条件)`。
 */
export function addOrBranchAtRoot(spec: ScreenSpecWire): {spec: ScreenSpecWire; addedBranchId: string} {
  const root = effectiveRuleTree(spec)
  const newBranch = makeBranchNode('all', [], nextNodeId('branch'), '备用条件组')
  let nextRoot: ScreenRuleNodeWire
  if (root.kind === 'any') {
    nextRoot = {...root, children: [...(root.children ?? []), newBranch]}
  } else if ((root.children ?? []).length === 0) {
    nextRoot = makeBranchNode('any', [newBranch], 'root')
  } else {
    const leftBranch = makeBranchNode('all', root.children ?? [], nextNodeId('branch'), '条件组 1')
    nextRoot = makeBranchNode('any', [leftBranch, newBranch], 'root')
  }
  return {spec: withRuleTree(spec, nextRoot, newBranch.id), addedBranchId: newBranch.id}
}

export function ruleTreeNodeFingerprint(node: ScreenRuleNodeWire): unknown {
  if (node.kind === 'rule' && node.rule) {
    return {
      k: 'rule',
      id: node.rule.id,
      f: node.rule.field,
      o: node.rule.op,
      v: node.rule.value ?? null,
      v2: node.rule.value2 ?? null,
      e: Boolean(node.rule.enabled),
    }
  }
  return {
    k: node.kind === 'any' ? 'any' : 'all',
    e: node.enabled !== false,
    c: (node.children ?? []).map(ruleTreeNodeFingerprint),
  }
}

export function ruleTreeLogicText(
  node: ScreenRuleNodeWire,
  labelOf: (rule: ScreenRuleWire) => string,
  isRoot = true,
): string {
  if (!node.enabled) return ''
  if (node.kind === 'rule') {
    return node.rule && node.rule.enabled ? labelOf(node.rule) : ''
  }
  const joiner = node.kind === 'any' ? ' 或 ' : ' 且 '
  const parts = (node.children ?? [])
    .map(c => ruleTreeLogicText(c, labelOf, false))
    .filter(Boolean)
  if (!parts.length) return ''
  if (parts.length === 1) return parts[0]
  const joined = parts.join(joiner)
  return isRoot ? joined : `（${joined}）`
}
