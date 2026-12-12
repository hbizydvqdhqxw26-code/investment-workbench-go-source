import type {PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {unitsOf} from '../../core/units'
import {normalizeCode} from '../../lib/format'
import {
  filterOf, HIST_PAGE_SIZE, historyView, pageText, presetOf, type AnomalyRow, typeLabel, typesOf,
} from './model'
import {peekHistory, peekRealtime, RT_SIZE} from './projection'
import {AnomalyView} from './AnomalyView'

// 异动监控（迁移序 16，R-WB-054/010）。实时与历史是两条取数、两张表，参数（模式/类型组/过滤/页码）随布局保存。

const PROJECTION_RT = 'go-stock GetStockChanges(22 类, 0, 50) · 东财 getAllStockChanges'
const PROJECTION_HIST = 'go-stock GetStockChangeHistory(query) · 本地 stock_change_history（保存到历史后才有）'

/** 单位（包里的键值与 Go wire 一致；模型据此把「—」对上 null）。成交量源给股，包里换成手（C04 基本单位）。 */
const UNITS = {
  time: 'HH:MM:SS（历史行另有 date=YYYY-MM-DD）',
  price: '元',
  change_rate: '百分数（3.5 表示涨 3.5%）',
  volume: '手（源为股，÷100）',
  amount: '元',
}

/** 这两个接口都只回行，不回来源字段（C05：说明为什么没有 provider） */
const NO_PROVIDER = '源未记来源：GetStockChanges / GetStockChangeHistory 只回行，不回来源字段'

function rowPacket(r: AnomalyRow) {
  return {
    date: r.date,
    time: r.time,
    code: normalizeCode(r.code),
    name: r.name,
    change_type: r.changeType,
    type_name: r.typeName,
    bull: r.bull,
    price: r.price,
    change_rate: r.changeRate,
    // 源给的是股：除以 100 换成手，与包里的 units.volume 对齐
    volume: r.volume == null ? null : Math.round(r.volume / 100),
    amount: r.amount,
    industry: r.industry,
    concept: r.concept,
  }
}

export const anomalyPanel = definePanel({
  type: 'anomaly',
  title: '异动监控',
  description: '东财盘口异动 · 实时 10 秒 / 历史多条件分页 · 点行联动',
  keywords: 'yidong jiankong ydjk 异动 监控 火箭发射 大笔买入 封涨停板 高台跳水',
  group: '大盘与资金',
  // 全市场异动，不跟联动组里的某只（R-WB-116）
  headerSymbol: false,
  projection: PROJECTION_RT,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const hist = params.mode === 'hist'
    const preset = presetOf(params.preset)

    if (hist) {
      const filter = filterOf(params)
      const f = peekHistory(filter)
      const view = historyView(f.data, f.quality === 'error' ? (f.error ?? '本次未更新') : null)
      const errors: Record<string, string> = {}
      if (view.state === 'error') errors.query = view.note ?? '本次未更新'
      const notes: string[] = []
      if (view.state === 'empty') notes.push('当前条件下历史库没有条目（无记录，不是 0 条异动）')
      if (view.state === 'error') notes.push('这次没查成；与「无记录」是两回事')
      if (f.quality === 'error' && f.data) notes.push('本轮未更新，沿用上一份')
      notes.push(NO_PROVIDER)
      return {
        type: 'anomaly',
        source: 'live',
        projection: PROJECTION_HIST,
        params: {mode: 'hist', ...filter, pageSize: HIST_PAGE_SIZE},
        asOf: null,
        fetchedAt: f.fetchedAt,
        status: packetStatus(f.quality, !!f.data, view.state === 'empty'),
        errors,
        provider: null,
        units: unitsOf(['price', 'volume', 'amount']),
        note: notes.join('；'),
        data: {
          mode: 'hist',
          units: UNITS,
          filter: {...filter, pageSize: HIST_PAGE_SIZE},
          state: view.state,
          page: view.page,
          total: view.total,
          total_pages: view.pages,
          page_text: pageText(view),
          rows: view.rows.slice(0, HIST_PAGE_SIZE).map(rowPacket),
          errors,
          fetched_at: f.fetchedAt,
          as_of: null,
        },
      }
    }

    const f = peekRealtime(preset)
    const rows = f.data ?? []
    const errors: Record<string, string> = {}
    if (f.quality === 'error') errors.feed = f.error ?? '本次未更新'
    const notes: string[] = []
    notes.push(`类型组：${preset === 'all' ? '全部 22 类' : preset === 'bull' ? `看多 ${typesOf('bull').length} 类` : `看空 ${typesOf('bear').length} 类`}（${typesOf(preset).map(typeLabel).slice(0, 4).join('、')}…）；盘中每 10 秒一轮`)
    if (f.quality === 'error') notes.push('本轮未更新，界面沿用上一份')
    notes.push(`界面按轮次累积到 200 条；包里给最近一页 ${RT_SIZE} 条`)
    notes.push(NO_PROVIDER)
    return {
      type: 'anomaly',
      source: 'live',
      projection: PROJECTION_RT,
      params: {mode: 'rt', preset},
      // 东财异动只给 HH:MM:SS，没有日期也没有行情时点，不按本机时间补
      asOf: null,
      fetchedAt: f.fetchedAt,
      status: packetStatus(f.quality, !!f.data, rows.length === 0),
      errors,
      provider: null,
      units: unitsOf(['price', 'volume', 'amount']),
      note: notes.join('；'),
      data: {
        mode: 'rt',
        units: UNITS,
        preset,
        change_types: typesOf(preset),
        rows: rows.slice(0, RT_SIZE).map(rowPacket),
        row_cap: RT_SIZE,
        errors,
        fetched_at: f.fetchedAt,
        as_of: null,
      },
    }
  },
  commands: [
    'panel.setParams', 'link.setSymbol', 'watchlist.add', 'watchlist.createGroup',
    'stock.openContext', 'board.openContext', 'canvas.removePanel', 'ai.ref.add',
  ],
  blocks: [
    {id: 'bar', minW: 180, minH: 34},
    {id: 'table', minW: 180, rows: {headH: 28, rowH: 24, minRows: 2, maxRows: 50}},
    {id: 'foot', minW: 180, minH: 28},
  ],
  // 自定：低于这个宽高只画一行「共 N 条」，表头 + 两行都放不下时不显示半行
  minPxW: 180,
  minPxH: 120,
  defaultW: 6,
  defaultH: 10,
  View: AnomalyView,
})
