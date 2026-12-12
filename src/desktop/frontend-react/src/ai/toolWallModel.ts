import type {ToolLine} from './stepTrace.ts'
import {toolDisplayLabel} from './toolLabels.ts'

// 按工具名归类调用，逐条保留状态、时点与耗时。失败或被拒的调用单列。

/** 明确失败的状态（Go 的 tool 事件 status；denied = 用户拒绝执行，unavailable = 没取到）。 */
const FAILURE_STATUS = new Set(['error', 'unavailable', 'denied'])
/** 已知的非失败状态：空串＝旧步骤行只认得出「调用过」；truncated＝结果被截断，调用本身成功。 */
const NON_FAILURE_STATUS = new Set(['', 'ok', 'running', 'empty', 'done', 'truncated', 'partial', 'stale', 'cancelled', 'incomplete'])

const TOOL_STATUS: Record<string, string> = {
  ok: '已返回',
  partial: '已返回部分数据',
  stale: '已返回旧数据',
  empty: '无匹配数据',
  unavailable: '未取到数据',
  error: '失败',
  running: '调用中',
  cancelled: '已停止',
  incomplete: '未完成',
  done: '完成',
  denied: '被拒绝',
  truncated: '结果截断',
}

export function toolStatusText(status: string | null | undefined): string {
  const key = String(status ?? '').trim()
  return key ? TOOL_STATUS[key] ?? key : '状态未知'
}

/** 这一次调用是不是失败/被拒：已知失败状态直接算；没见过的非空状态按失败处理（未知与成功不可互换）。 */
export function isToolFailure(line: Pick<ToolLine, 'status'> | null | undefined): boolean {
  const s = String(line?.status ?? '').trim()
  if (!s) return false
  if (FAILURE_STATUS.has(s)) return true
  return !NON_FAILURE_STATUS.has(s)
}

export interface ToolGroup {
  /** 工具原名（Go 的精确名） */
  name: string
  /** 中文显示名（toolLabels 的唯一映射） */
  label: string
  /** 合并了几次 */
  count: number
  /** 每一次的原始行，展开时逐条列 */
  items: ToolLine[]
}

export interface ToolWall {
  /** 按工具名归类，顺序为该工具第一次出现的位置。 */
  groups: ToolGroup[]
  /** 失败/被拒：逐条单列，不合并 */
  failures: ToolLine[]
  /** 合并前的调用总条数＝各组 count 之和＋失败条数（展开后总数不丢账） */
  total: number
}

/** 一轮的工具行 → 合并后的工具墙。失败行只按原顺序单列，不并入任何组。 */
export function toolWallOf(lines: readonly ToolLine[] | null | undefined): ToolWall {
  const groups: ToolGroup[] = []
  const failures: ToolLine[] = []
  const byName = new Map<string, ToolGroup>()
  for (const line of Array.isArray(lines) ? lines : []) {
    if (!line || !line.name) continue
    if (isToolFailure(line)) {
      failures.push(line)
      continue
    }
    let g = byName.get(line.name)
    if (!g) {
      g = {name: line.name, label: toolDisplayLabel(line.name), count: 0, items: []}
      byName.set(line.name, g)
      groups.push(g)
    }
    g.items.push(line)
    g.count += 1
  }
  const total = groups.reduce((n, g) => n + g.count, 0) + failures.length
  return {groups, failures, total}
}

const SUMMARY_STATUS = new Set(['partial', 'stale', 'empty', 'running', 'cancelled', 'incomplete', 'truncated'])

/** 工具计数保留所有调用，摘要注明影响解读的数据状态与未完成的调用。 */
export function toolGroupLabel(group: ToolGroup): string {
  const notable = new Set(group.items
    .map(item => item.status)
    .filter(status => SUMMARY_STATUS.has(status))
    .map(toolStatusText))
  const details = [...notable].join('、')
  return group.label + ' ×' + group.count + (details ? '（' + details + '）' : '')
}

/** 常驻横条上的工具摘要。 */
export function toolWallSummary(wall: ToolWall): string {
  const parts = wall.groups.map(toolGroupLabel)
  for (const f of wall.failures) parts.push(`${toolDisplayLabel(f.name)}（失败）`)
  return parts.join(' · ')
}

/** 失败项的一句话原因：Go 带的 error 原文优先；没有就写状态（不编原因）。 */
export function failureReasonOf(line: ToolLine): string {
  const err = String(line.error ?? '').trim()
  if (err) return err
  const status = String(line.status ?? '').trim()
  return status || '状态未知'
}
