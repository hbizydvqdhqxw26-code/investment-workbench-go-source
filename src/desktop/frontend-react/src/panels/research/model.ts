import type {ResearchRaw} from '../../core/backend'
import {num} from '../../lib/contract.ts'
import {parseAsOf} from '../../lib/format.ts'

/** 一条研报（本地面板的行形状）。键名与 Go `wb_research_reports` 的行同义。 */
export interface ResearchRow {
  id: string | null
  title: string
  /** YYYY-MM-DD（源给到秒，取前 10 位，与 Go `wbShortDate` 同口径） */
  date: string
  name: string
  org: string | null
  /** 本期评级原文（东财 emRatingName） */
  rating: string | null
  /** 上次评级原文；源没给为 null */
  ratingPrev: string | null
  /** 评级变动：源给的数（1 上调 / 0 不变 / -1 下调），源没给为 null */
  ratingChange: number | null
  epsThis: number | null
  peThis: number | null
  epsNext: number | null
  peNext: number | null
  /** 目标价上下沿（元）；源没给为 null（不编 0） */
  targetHigh: number | null
  targetLow: number | null
  researcher: string | null
}

function str(v: unknown): string {
  if (typeof v === 'string') return v.trim()
  if (typeof v === 'number') return String(v)
  return ''
}

/** 研报日期只要日期段：源给到秒，按 C01 解析出 date 部分，时刻不进这一列；认不出的原串保留，不编日期。 */
function reportDate(v: unknown): string {
  const raw = str(v)
  return parseAsOf(raw).date ?? raw
}

/** 源行 → 行；没有标题的行丢掉（与 Go 的 `wbReportRow` 一致，标题是这条研报的唯一身份）。 */
export function rowsFrom(raw: readonly ResearchRaw[]): ResearchRow[] {
  const out: ResearchRow[] = []
  for (const r of raw) {
    const title = str(r.title)
    if (!title) continue
    out.push({
      id: str(r.infoCode) || null,
      title,
      date: reportDate(r.publishDate),
      name: str(r.stockName),
      org: str(r.orgSName) || null,
      rating: str(r.emRatingName) || null,
      ratingPrev: str(r.lastEmRatingName) || null,
      ratingChange: num(r.ratingChange),
      epsThis: num(r.predictThisYearEps),
      peThis: num(r.predictThisYearPe),
      epsNext: num(r.predictNextYearEps),
      peNext: num(r.predictNextYearPe),
      targetHigh: num(r.indvAimPriceT),
      targetLow: num(r.indvAimPriceL),
      researcher: str(r.researcher) || null,
    })
  }
  return out
}

/** 目标价的单位（元）；EPS/PE 来自机构预测口径，词表里没有对应单位，写进 note 说明而不是自造单位。 */
export const UNITS: Record<string, string> = {target_high: '元', target_low: '元'}

/** 一次取回上限：与 Go `wb_research_reports` 的 10/30 同量级，面板取 20（自定）。 */
export const RESEARCH_LIMIT = 20
