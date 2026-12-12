// 异动监控的「聚合」画法（⑮ 异常流）：同一行业 5 分钟内 3 只以上不同个股异动合成一张板块卡，
// 财联社板块异动单独成条，凑不成卡的个股保留单条，按时间倒序。纯计算，可直接单测。

export interface AnomalyIn {
  key: string
  time: string
  code: string
  name: string
  typeName: string
  bull: boolean | null
  changeRate: number | null
  industry: string | null
}

export type FlowItem =
  | {kind: 'board'; key: string; time: string; from: string; industry: string; count: number; bull: number; bear: number; leaders: AnomalyIn[]; rows?: AnomalyIn[]}
  | {kind: 'stock'; key: string; time: string; row: AnomalyIn}
  | {kind: 'anchor'; key: string; time: string; name: string; dir: 'up' | 'down'}

/** 「HH:MM[:SS]」或「YYYY-MM-DD HH:MM[:SS]」→ 当天秒数；认不出为 null。 */
export function secondsOf(t: string): number | null {
  const m = /(\d{1,2}):(\d{2})(?::(\d{2}))?\s*$/.exec(String(t ?? '').trim())
  return m ? Number(m[1]) * 3600 + Number(m[2]) * 60 + Number(m[3] ?? 0) : null
}

const hhmm = (t: string) => {
  const m = /(\d{1,2}):(\d{2})/.exec(t)
  return m ? `${m[1].padStart(2, '0')}:${m[2]}` : ''
}

/**
 * 异常流聚合：同一行业 windowMin 分钟内有 minStocks 只以上不同个股异动，合成一张「板块异动卡」
 * （写明领头的几只与多空条数）；凑不够的保留为单条。财联社板块异动单独成条。按时间倒序。
 */
export function aggregateAnomalies(
  rows: readonly AnomalyIn[],
  anchors: readonly {id: string; time: string; name: string; dir: 'up' | 'down'}[],
  windowMin = 5,
  minStocks = 3,
): FlowItem[] {
  const timed = rows
    .map(r => ({r, s: secondsOf(r.time)}))
    .filter((x): x is {r: AnomalyIn; s: number} => x.s != null)
    .sort((a, b) => b.s - a.s)
  const used = new Set<string>()
  const out: (FlowItem & {s: number})[] = []
  for (let i = 0; i < timed.length; i++) {
    const head = timed[i]
    if (used.has(head.r.key)) continue
    const ind = head.r.industry?.trim()
    if (ind) {
      const group = timed.filter(x => !used.has(x.r.key) && x.r.industry?.trim() === ind && x.s <= head.s && head.s - x.s <= windowMin * 60)
      const codes = new Set(group.map(x => x.r.code))
      if (codes.size >= minStocks) {
        group.forEach(x => used.add(x.r.key))
        const seen = new Set<string>()
        const leaders = group
          .map(x => x.r)
          .sort((a, b) => Math.abs(b.changeRate ?? 0) - Math.abs(a.changeRate ?? 0))
          .filter(r => (seen.has(r.code) ? false : (seen.add(r.code), true)))
          .slice(0, 3)
        out.push({
          kind: 'board', key: `b:${ind}:${head.r.key}`, time: hhmm(head.r.time), from: hhmm(group[group.length - 1].r.time),
          industry: ind, count: codes.size,
          bull: group.filter(x => x.r.bull === true).length, bear: group.filter(x => x.r.bull === false).length,
          leaders, rows: group.map(x => x.r), s: head.s,
        })
        continue
      }
    }
    used.add(head.r.key)
    out.push({kind: 'stock', key: `s:${head.r.key}`, time: hhmm(head.r.time), row: head.r, s: head.s})
  }
  for (const a of anchors) {
    const s = secondsOf(a.time)
    if (s == null) continue
    out.push({kind: 'anchor', key: `a:${a.id}`, time: hhmm(a.time), name: a.name, dir: a.dir, s})
  }
  return out.sort((a, b) => b.s - a.s).map(({s: _s, ...item}) => item as FlowItem)
}
