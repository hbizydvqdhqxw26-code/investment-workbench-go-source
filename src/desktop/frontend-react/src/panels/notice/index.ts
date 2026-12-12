import {app, panelSymbol, type PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {codeWithMarket} from '../../lib/contract.ts'
import {peekNotices} from './projection'
import {NOTICE_LIMIT, UNITS} from './model'
import {NoticeView} from './NoticeView'

const PROJECTION = 'go-stock StockNotice(code)（东财 np-anotice-stock；与 stock_notices 共用后端读取；页面取首页，工具可分页）'

/** 源行只回公告自身字段，不回来源/质量字段（C05：说明为什么 provider 为 null）。 */
const NO_PROVIDER = '源未记来源：StockNotice 只回公告行，不回来源字段'

/** 公告（三端盘点 ①-1）：跟随同组标的。 */
export const noticePanel = definePanel({
  type: 'notice',
  title: '公告',
  description: '个股最近公告（日期 / 类型 / 标题），跟随同组标的',
  keywords: 'gonggao notice 公告 披露 临时公告',
  group: '资讯',
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const s = app.get()
    const sym = panel ? panelSymbol(panel, s) : null
    const base = {type: 'notice', source: 'live' as const, projection: PROJECTION}
    if (!sym) {
      return {...base, params: {}, asOf: null, fetchedAt: null, status: 'unavailable', errors: {}, provider: null, note: '没有可解析的标的', data: null}
    }
    const f = peekNotices(sym.code)
    const rows = f.data ?? []
    const data = f.data == null ? null : {
      code: sym.code,
      name: sym.name ?? rows[0]?.name ?? null,
      units: UNITS,
      count: rows.length,
      limit: NOTICE_LIMIT,
      rows: rows.map(r => ({code: r.code ? codeWithMarket(r.code) : null, name: r.name || null, title: r.title, date: r.date || null, type: r.type, id: r.id})),
    }
    const notes: string[] = []
    if (f.error) notes.push(`公告未更新：${f.error}`)
    if (f.quality === 'loading' && f.data == null) notes.push('这一路还在取数')
    if (f.quality === 'ok' && rows.length === 0) notes.push(`${sym.name ?? sym.code} 近期没有公告（源返回空）`)
    notes.push(NO_PROVIDER)
    return {
      ...base,
      params: {code: sym.code},
      // 公告源只给到「日 + 时刻」，日期部分是权威的：as_of 写最新一条的日期
      asOf: f.asOf,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, data != null, f.data != null && rows.length === 0),
      errors: f.error ? {公告: f.error} : {},
      provider: null,
      note: notes.join('；'),
      data,
    }
  },
  commands: ['panel.setSymbol', 'panel.setLink', 'canvas.removePanel', 'ai.ref.add'],
  blocks: [
    {id: 'list', minW: 160, rows: {headH: 8, rowH: 26, minRows: 3, maxRows: 40}},
    {id: 'foot', minW: 160, minH: 24},
  ],
  minPxW: 200,
  minPxH: 140,
  defaultW: 6,
  defaultH: 8,
  View: NoticeView,
})
