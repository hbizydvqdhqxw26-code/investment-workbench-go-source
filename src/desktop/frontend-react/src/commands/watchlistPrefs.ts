// 自选偏好的纯逻辑（WB-AGENT-COMMAND-CEILING-FE，R-WB-144/145 命令面补缺）：
// 排序切换、列宽补丁、表头校验。不碰 store、不碰 localStorage，命令与单测共用；
// commands/watchlist.ts 只负责接线，界面与模型调用因此走同一套规则。

export interface SortPref {
  sortKey: string
  sortDir: 1 | -1
}

/** 点表头与模型调命令同一套：同一列再点反向，换列从升序起；空 key＝回到自选原始顺序。
 *  dir 显式给了就按它来（模型要「按涨幅降序」时不必先读当前状态）。 */
export function nextSort(cur: SortPref, key: string, dir?: 1 | -1): SortPref {
  if (!key) return {sortKey: '', sortDir: 1}
  if (dir) return {sortKey: key, sortDir: dir}
  if (cur.sortKey === key) return {sortKey: key, sortDir: cur.sortDir === 1 ? -1 : 1}
  return {sortKey: key, sortDir: 1}
}

/** 列宽上下限：与界面拖动的夹取范围同一份（WatchlistView 拖动阈值取的是这两个数）。 */
export const WIDTH_MIN = 40
export const WIDTH_MAX = 420

export interface WidthPatch {
  prev: Record<string, number>
  next: Record<string, number>
  /** 不认识的列（没有写进去，交给命令报错） */
  unknown: string[]
  changed: boolean
}

function sameWidths(a: Record<string, number>, b: Record<string, number>): boolean {
  const ka = Object.keys(a)
  if (ka.length !== Object.keys(b).length) return false
  return ka.every(k => b[k] === a[k])
}

/** 列宽补丁：数值夹到 40–420 并取整；null 删掉该列，回到它的默认宽。
 *  不认识的列不写、单独报出（命令据此报错，界面据此不该发）。已有的其它列原样保留。 */
export function applyWidths(
  cur: Record<string, number>,
  patch: Record<string, number | null>,
  known: Iterable<string>,
): WidthPatch {
  const ok = new Set(known)
  const next = {...cur}
  const unknown: string[] = []
  for (const [k, v] of Object.entries(patch)) {
    if (!ok.has(k)) { unknown.push(k); continue }
    if (v == null || !Number.isFinite(v)) delete next[k]
    else next[k] = Math.round(Math.min(WIDTH_MAX, Math.max(WIDTH_MIN, v)))
  }
  return {prev: {...cur}, next, unknown, changed: !sameWidths(cur, next)}
}

export interface ColumnCheck {
  ok: string[]
  /** 不认识的列 key（命令据此报错，不静默丢） */
  unknown: string[]
}

/** 校验表头列：去空白、去重、保留给定顺序；不认识的列单独报出（命令报错而不是悄悄丢）。 */
export function checkColumns(columns: string[], known: Iterable<string>): ColumnCheck {
  const okSet = new Set(known)
  const out: string[] = []
  const seen = new Set<string>()
  const unknown: string[] = []
  for (const raw of columns) {
    const k = raw.trim()
    if (!k) continue
    if (!okSet.has(k)) { unknown.push(k); continue }
    if (seen.has(k)) continue
    seen.add(k)
    out.push(k)
  }
  return {ok: out, unknown}
}
