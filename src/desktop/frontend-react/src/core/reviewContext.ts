export interface ReviewContext {
  kind: 'daily' | 'strategy'
  date: string
  evidenceDate: string
  asOf: string | null
  digest: string
  packets: Record<string, unknown>
  notes: string[]
}

/** 只接受当前报告的冻结输入，不把别日输入或损坏的历史记录投影到页面。 */
export function parseReviewContext(raw: unknown, kind: string, date: string): ReviewContext | null {
  try {
    const v = typeof raw === 'string' ? JSON.parse(raw) : raw
    if (!v || v.kind !== kind || v.date !== date || !v.packets || typeof v.packets !== 'object' || typeof v.digest !== 'string') return null
    return {...v, notes: Array.isArray(v.notes) ? v.notes.filter((n: unknown) => typeof n === 'string') : []}
  } catch { return null }
}
