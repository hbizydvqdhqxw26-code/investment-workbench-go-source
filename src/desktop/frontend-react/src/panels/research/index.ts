import {app, panelSymbol, type PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {peekReports} from './projection'
import {RESEARCH_LIMIT, UNITS} from './model'
import {ResearchView} from './ResearchView'

const PROJECTION = 'go-stock StockResearchReport(code)（东财 reportapi 近 7 个上海自然日；与 stock_research_reports 共用后端读取）'

/** 源行不回来源/质量字段（同公告那条，C05） */
const NO_PROVIDER = '源未记来源：StockResearchReport 只回研报行，不回来源字段'

/** 研报（三端盘点 ①-2）：跟随同组标的。 */
export const researchPanel = definePanel({
  type: 'research',
  title: '研报',
  description: '个股近 7 日机构研报（机构 / 评级与变动 / 目标价 / EPS 预测）',
  keywords: 'yanbao research 研报 机构 评级 目标价 eps',
  group: '资讯',
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const s = app.get()
    const sym = panel ? panelSymbol(panel, s) : null
    const base = {type: 'research', source: 'live' as const, projection: PROJECTION}
    if (!sym) {
      return {...base, params: {}, asOf: null, fetchedAt: null, status: 'unavailable', errors: {}, provider: null, note: '没有可解析的标的', data: null}
    }
    const f = peekReports(sym.code)
    const rows = f.data ?? []
    const data = f.data == null ? null : {
      code: sym.code,
      name: sym.name ?? rows[0]?.name ?? null,
      units: UNITS,
      count: rows.length,
      limit: RESEARCH_LIMIT,
      rows: rows.map(r => ({
        id: r.id,
        title: r.title,
        date: r.date || null,
        name: r.name || null,
        org: r.org,
        rating: r.rating,
        rating_prev: r.ratingPrev,
        rating_change: r.ratingChange,
        // 保留既有页面快照的字符串表示；缺失值用空串，工具包的缺失值另以 null 表示。
        eps_this_year: r.epsThis == null ? '' : String(r.epsThis),
        pe_this_year: r.peThis == null ? '' : String(r.peThis),
        eps_next_year: r.epsNext == null ? '' : String(r.epsNext),
        pe_next_year: r.peNext == null ? '' : String(r.peNext),
        target_high: r.targetHigh == null ? '' : String(r.targetHigh),
        target_low: r.targetLow == null ? '' : String(r.targetLow),
        researcher: r.researcher,
      })),
    }
    const notes: string[] = []
    if (f.error) notes.push(`研报未更新：${f.error}`)
    if (f.quality === 'loading' && f.data == null) notes.push('这一路还在取数')
    if (f.quality === 'ok' && rows.length === 0) notes.push(`${sym.name ?? sym.code} 近 7 日没有研报（源返回空）`)
    notes.push('评级、EPS/PE、目标价都是机构原文（页面快照出包为字符串）；空串表示该研报没给这一项')
    notes.push(NO_PROVIDER)
    return {
      ...base,
      params: {code: sym.code},
      asOf: f.asOf,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, data != null, f.data != null && rows.length === 0),
      errors: f.error ? {研报: f.error} : {},
      provider: null,
      units: UNITS,
      note: notes.join('；'),
      data,
    }
  },
  commands: ['panel.setSymbol', 'panel.setLink', 'canvas.removePanel', 'ai.ref.add'],
  blocks: [
    {id: 'table', minW: 240, rows: {headH: 26, rowH: 24, minRows: 3, maxRows: 30}},
    {id: 'foot', minW: 160, minH: 24},
  ],
  minPxW: 260,
  minPxH: 160,
  defaultW: 8,
  defaultH: 10,
  View: ResearchView,
})
