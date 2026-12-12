import type {PanelInstance} from '../../core/appState'
import {packetStatus} from '../../core/feed'
import {definePanel, type Snapshot} from '../../core/panels'
import {unitsOf} from '../../core/units'
import {normalizeCode} from '../../lib/format'
import {defaultSort, isSortKey, poolTabOf, POOL_ERROR_KEYS, poolCountsPacket, poolSourceOf, screenRowsToPoolRows, sortRows, unknownPools, viewOf, type PoolRow} from './model'
import {peekPool, poolSnapshotMeta, sourceLine} from './projection'
import {peekPoolScreen, poolScreenDate, poolScreenStatus} from './screenState'
import {ZtPoolView} from './ZtPoolView'

const PROJECTION = 'go-stock GetPoolSnapshot(date="") + ScreenPool(preset)'

/** 交给模型的单位说明（卡面第 5 条：金额元、比率为百分数）。 */
const UNITS = {
  price: '元',
  amount: '元',
  float_mv: '元',
  seal_fund: '元',
  change_pct: '百分数（3.5 表示 3.5%）',
  turnover: '百分数',
  amplitude: '百分数',
  suc_rate: '百分数',
}

/** 一行池子股：键名与 Go wb_pool_snapshot 的 rows 同构（wbPoolRow），屏幕上看得到的字段都在包里。 */
function rowPacket(r: PoolRow) {
  return {
    code: normalizeCode(r.code),
    name: r.name,
    price: r.price,
    change_pct: r.changePct,
    amount: r.amount,
    float_mv: r.floatMv,
    turnover: r.turnover,
    board_count: r.boardCount,
    prev_board: r.prevBoard,
    days: r.days,
    boards: r.boards,
    first_seal: r.firstSeal || null,
    last_seal: r.lastSeal || null,
    seal_fund: r.sealFund,
    seal_breaks: r.sealBreaks,
    limit_price: r.limitPrice,
    industry: r.industry,
    reason: r.reason,
    board_type: r.boardType,
    suc_rate: r.sucRate,
  }
}

/** 涨停池（迁移序 8，R-WB-054）。页签与排序存在容器 params 里（随布局保存）；
 *  「全部/首板/连板」是视图内筛选，不进参数——包里的 rows 始终是整池，模型自己按 board_count 分。 */
export const ztPoolPanel = definePanel({
  type: 'ztPool',
  title: '涨停池',
  description: '当日涨停 / 炸板明细 · 首板连板筛选 · 点行联动',
  keywords: 'ztc zhangtingchi zhangting 涨停池 炸板池 首板 连板',
  group: '板块与连板',
  // 池子是全市场名单，不跟联动组里的某只标的（R-WB-116）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(panel?: PanelInstance): Snapshot {
    const params = panel?.params ?? {}
    const tab = poolTabOf(params.pool)
    const view = viewOf(params.view)
    const preset = String(params.screen ?? '').trim()
    const picked = isSortKey(params.sort) ? params.sort : null
    const dflt = defaultSort(tab)
    const sort = picked ?? dflt.key
    const asc = picked ? !!params.asc : dflt.asc

    const packetUnits = unitsOf(['price', 'amount', 'turnover', 'amplitude'])
    const packetParams = {pool: tab, view, sort, asc, screen: preset}
    if (preset) {
      const entry = panel ? peekPoolScreen(panel.id, preset) : null
      const result = entry?.result ?? null
      const status = poolScreenStatus(entry)
      const errors = {...result?.errors, ...entry?.errors}
      if (entry?.error) errors.screen = entry.error
      const source = poolSourceOf(result)
      const notes: string[] = []
      if (!source.layer) notes.push('包头 source 沿用协议默认值，实际类型见各输入')
      if (status === 'partial') notes.push(result?.reason || '部分筛选输入缺失，结果仅覆盖可用日期')
      if (status === 'stale') notes.push('本次未更新，显示上次同预设的筛选结果')
      if (entry?.error) notes.push(entry.error)
      if (entry?.loading || !entry) notes.push('正在筛选')
      if (result?.filters) notes.push(result.filters)
      const screenRows = result ? screenRowsToPoolRows(result.rows) : []
      const rows = result ? (picked ? sortRows(screenRows, sort, asc) : screenRows).slice(0, 40).map(rowPacket) : null
      const date = poolScreenDate(result)
      return {
        type: 'ztPool',
        source: source.layer ?? 'live',
        provider: source.provider,
        projection: 'go-stock ScreenPool(preset)',
        params: packetParams,
        status,
        asOf: date,
        fetchedAt: source.fetchedAt,
        errors,
        units: packetUnits,
        note: notes.join('；'),
        data: result ? {
          units: UNITS,
          date: result.date || null,
          as_of: date,
          fetched_at: source.fetchedAt,
          layer: source.layer,
          inputs: result.inputs?.map(input => {
            const meta = poolSourceOf(input)
            return {date: input.date, layer: meta.layer, provider: meta.provider, fetched_at: meta.fetchedAt}
          }) ?? null,
          rows,
          rows_capped_at: 40,
          screen: {preset, name: result.name, status, date: result.date || null, as_of: date,
            total: result.total, filters: result.filters, reason: entry?.error ?? null, rows, rows_capped_at: 40},
        } : null,
      }
    }

    const f = peekPool()
    const d = f.data
    const {notes, ...meta} = poolSnapshotMeta(f)
    const rows = d && !d.errors[POOL_ERROR_KEYS[tab]] ? d[tab].slice(0, 40).map(rowPacket) : null
    const empty = rows?.length === 0
    return {
      type: 'ztPool',
      ...meta,
      projection: PROJECTION,
      params: packetParams,
      status: packetStatus(f.quality, !!d, empty),
      units: packetUnits,
      note: notes.join('；'),
      data: d
        ? {
            units: UNITS,
            pool: tab,
            view,
            date: d.date,
            as_of: meta.asOf,
            fetched_at: meta.fetchedAt,
            layer: d.layer,
            requested_date: d.requestedDate,
            source_line: sourceLine(d),
            counts: poolCountsPacket(d),
            // 哪几项是「没取到」而不是 0：模型按这个列表把人看出的「—」对上
            unknown_counts: unknownPools(d),
            ladder: d.errors.ZT ? null : d.ladder.map(s => ({boards: s.boards, count: s.count, names: s.names, codes: s.codes.map(normalizeCode)})),
            promotion: d.errors.YZT ? null : d.promotion.map(p => ({
              prev_board: p.prevBoard, total: p.total, promoted: p.promoted,
              rate: p.rate, avg_change: p.avgChange, red_rate: p.redRate,
            })),
            rows,
            rows_capped_at: 40,
            screen: null,
            errors: d.errors,
          }
        : null,
    }
  },
  commands: [
    'panel.setParams', 'pool.screen', 'link.setSymbol', 'watchlist.add', 'watchlist.createGroup',
    'canvas.removePanel', 'ai.ref.add',
  ],
  // 内容块清单（规范 v2.1 §7.2）：工具条 / 表体 / 页脚；宽不够按整列收起（见 model.ts 的 POOL_COLUMNS）
  blocks: [
    {id: 'tabs', minW: 200, minH: 34},
    {id: 'table', minW: 200, rows: {headH: 28, rowH: 24, minRows: 2, maxRows: 40}},
    {id: 'foot', minW: 200, minH: 24},
  ],
  // 自定：宽度低于 200 就放不下「名称 + 涨幅 + 首封」三列，退成摘要；高度同 ZtPoolView 的 MIN_TABLE_H
  minPxW: 200,
  minPxH: 134,
  defaultW: 6,
  defaultH: 10,
  View: ZtPoolView,
})
