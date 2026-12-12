import type {NoticeRaw} from '../../core/backend'
import {parseAsOf} from '../../lib/format.ts'

/** 一条公告（本地面板的行形状）。键名与 Go `wb_notices` 的行同义：code / name / title / date / type / id。 */
export interface NoticeRow {
  code: string
  name: string
  title: string
  /** YYYY-MM-DD：源给到秒，取前 10 位（与 Go `wbShortDate` 同一口径） */
  date: string
  /** 公告类型（东财 columns[0].column_name）；源没给为 null */
  type: string | null
  /** 东财 art_code；没有为 null */
  id: string | null
}

function str(v: unknown): string {
  if (typeof v === 'string') return v.trim()
  if (typeof v === 'number') return String(v)
  return ''
}

/** 公告日期只要日期段：源给到秒，按 C01 解析出 date 部分，时刻不进这一列；认不出的原串保留，不编日期。 */
function noticeDate(v: unknown): string {
  const raw = str(v)
  return parseAsOf(raw).date ?? raw
}

/** 源行 → 行。码/名取 codes[0]（东财一条公告可能挂多只，与 Go `wbNoticeRow` 同一取法）；
 *  没有标题的行丢掉（点不开也认不出，不当成一条公告）。 */
export function rowsFrom(raw: readonly NoticeRaw[]): NoticeRow[] {
  const out: NoticeRow[] = []
  for (const r of raw) {
    const title = str(r.title)
    if (!title) continue
    const c = r.codes?.[0]
    out.push({
      code: str(c?.stock_code),
      name: str(c?.short_name),
      title,
      date: noticeDate(r.notice_date),
      type: str(r.columns?.[0]?.column_name) || null,
      id: str(r.art_code) || null,
    })
  }
  return out
}

/** 公告没有数值字段，单位表为空对象（不编一个用不上的单位）。 */
export const UNITS: Record<string, string> = {}

/** 一次取回的条数上限：与 Go `wb_notices` 的默认 20 / 上限 50 同量级，面板取 30（自定）。 */
export const NOTICE_LIMIT = 30
