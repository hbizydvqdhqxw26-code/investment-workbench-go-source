// 自选表的纯派生（分组过滤、分组统计、涨跌家数）。与复盘版同一口径：
// 分组过滤按「分组-股票归属」；排序在 columns.ts（同一份列定义）；分组统计只数当前自选名单里的行。
import type {WatchRow} from './projection'

export interface MemberRef {
  stockCode: string
  groupId: number
}

/** 按分组过滤：groupId 为 0（全部）时原样返回。 */
export function rowsInGroup(rows: WatchRow[], memberships: MemberRef[], groupId: number): WatchRow[] {
  if (!groupId) return rows
  return rows.filter(r => {
    const c = String(r.code).toLowerCase()
    return memberships.some(m => m.groupId === groupId && String(m.stockCode).toLowerCase() === c)
  })
}

export interface GroupStat {
  n: number
  /** 该组已取到行情的行的涨幅均值（%）；一只都没有行情时为 undefined */
  avg: number | undefined
  /** 累计与计数（仅统计过程用） */
  sum?: number
  cnt?: number
}

/** 每个分组的行数与均涨幅；key 0 是「全部」。 */
export function groupStats(rows: WatchRow[], memberships: MemberRef[]): Record<number, GroupStat> {
  const map: Record<number, GroupStat> = {}
  const touch = (id: number) => (map[id] ??= {n: 0, avg: undefined} as GroupStat)
  const add = (s: GroupStat, p: number | null) => {
    s.n += 1
    if (p != null && Number.isFinite(p)) {
      s.sum = (s.sum ?? 0) + p
      s.cnt = (s.cnt ?? 0) + 1
      s.avg = (s.sum ?? 0) / (s.cnt ?? 1)
    }
  }
  for (const r of rows) {
    add(touch(0), r.pct)
    for (const m of memberships) {
      if (String(m.stockCode).toLowerCase() === String(r.code).toLowerCase()) add(touch(m.groupId), r.pct)
    }
  }
  return map
}

/** 涨/跌/平家数（与复盘版页脚同口径：无行情的行不计）。 */
export function breadth(rows: WatchRow[]): {up: number; down: number; flat: number; avg: number | undefined} {
  let up = 0, down = 0, flat = 0, sum = 0, n = 0
  for (const r of rows) {
    if (r.pct == null || !Number.isFinite(r.pct)) continue
    if (r.pct > 0) up++
    else if (r.pct < 0) down++
    else flat++
    sum += r.pct
    n++
  }
  return {up, down, flat, avg: n ? sum / n : undefined}
}
