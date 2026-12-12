// 池子命名筛选（R-WB-205/206，规格 FR-04~07）：前端 mock 与 node 单测用的同口径镜像。
//
// 唯一实现在 Go 的 backend/data/pool_screen.go；真机前端直接调绑定 ScreenPool，
// 本文件只服务两件事：
//  1. 浏览器 mock 后端没有 Go 进程，用同一套规则算；
//  2. node 单测跑 contracts/pool_screen_vectors.json 的人机共用样例，证明 mock 与 Go 逐条一致。
//
// 预设清单与 contracts/pool_presets.json 逐项一致（poolScreen.test.mjs 守）；清单变动先改契约，
// 再同步 Go 注册表与本文件——三处不一致会当场红。

import type {LadderHistory, LadderStep, PoolSnapshot, PoolStock} from './backend'
import {num} from '../lib/format.ts'
import {normalizeAsOf} from '../lib/contract.ts'

export interface ScreenPreset {
  name: string
  batch: number
  source: string
  rule: string
  depends: string[]
}

export interface ScreenField {
  name: string
  kind: 'number' | 'time' | 'text'
  unit: string
}

export interface PoolScreenPresets {
  presets: ScreenPreset[]
  fields: ScreenField[]
  ops: string[]
  theme_split: string[]
  theme_fallback: string
}

export interface ScreenFilterWire {
  field: string
  op: string
  value: unknown
}

export interface ScreenQueryWire {
  preset?: string
  pool?: string
  filters?: ScreenFilterWire[]
  date?: string
}

/** 命中一行：键与 Go data.ScreenRow 的 json 形状一致，前端直接走 rowFrom。 */
export interface ScreenRowWire extends PoolStock {
  why?: Record<string, unknown> | null
}

export interface ScreenInputWire {
  date: string
  layer?: 'live' | 'frozen'
  provider?: string
  fetched_at?: string
}

export interface ScreenResultWire {
  name: string
  /** 数据日期 YYYYMMDD */
  date: string
  /** C01 写法 YYYY-MM-DD */
  as_of: string
  status: 'ok' | 'empty' | 'partial' | 'unavailable'
  rows: ScreenRowWire[]
  total: number
  filters: string
  fetched_at: string
  layer?: ScreenInputWire['layer']
  provider?: string
  inputs?: ScreenInputWire[] | null
  reason?: string
  errors?: Record<string, string> | null
}

/** 筛选清单（Go PoolScreenPresetList 的同一份内容）。 */
export const SCREEN_PRESETS: PoolScreenPresets = {
  presets: [
    {name: '昨日涨停', batch: 1, source: 'yzt', rule: '前一交易日收盘封住涨停：今日快照 yzt[] 的全部行', depends: ['今日快照 yzt[]']},
    {name: '昨日首板', batch: 1, source: 'yzt', rule: '昨日涨停且 prev_board == 1', depends: ['今日快照 yzt[]']},
    {name: '昨日连板', batch: 1, source: 'yzt', rule: '昨日涨停且 prev_board >= 2', depends: ['今日快照 yzt[]']},
    {name: '昨日断板', batch: 1, source: 'yzt', rule: '昨日涨停、今日 price < limit_price（与晋级率同口径：price >= limit_price 才算晋级）', depends: ['今日快照 yzt[]']},
    {name: '今日炸板', batch: 1, source: 'zb', rule: '今日炸板池 zb[] 的全部行', depends: ['今日快照 zb[]']},
    {name: '最近多板', batch: 1, source: 'ladder', rule: '近 5 个交易日任一天出现在连板（boards >= 2）名单；按出现过的最高板与最近日期标注依据', depends: ['GetLadderHistory(5)']},
    {name: '昨日炸板', batch: 2, source: 'history_zb', rule: '前一交易日炸板池明细（本地历史按交易日一份，保留 30 个交易日）', depends: ['池子历史']},
    {name: '昨日烂板', batch: 2, source: 'history_zt', rule: '前一交易日收盘封住、seal_breaks > 0、首封到末封的持续交易时长超过 600 秒（跨午休时段不计）', depends: ['池子历史']},
    {name: '近期炸板', batch: 2, source: 'history', rule: '近 3 个交易日出现在炸板池、且这 3 个交易日都没有出现在涨停池', depends: ['池子历史']},
  ],
  fields: [
    {name: 'price', kind: 'number', unit: '元'},
    {name: 'change_pct', kind: 'number', unit: '百分数（3.5 表示 3.5%）'},
    {name: 'amount', kind: 'number', unit: '元'},
    {name: 'float_mv', kind: 'number', unit: '元'},
    {name: 'turnover', kind: 'number', unit: '百分数（3.5 表示 3.5%）'},
    {name: 'amplitude', kind: 'number', unit: '百分数（3.5 表示 3.5%）'},
    {name: 'suc_rate', kind: 'number', unit: '百分数（3.5 表示 3.5%）'},
    {name: 'seal_fund', kind: 'number', unit: '元'},
    {name: 'limit_price', kind: 'number', unit: '元'},
    {name: 'board_count', kind: 'number', unit: '天'},
    {name: 'prev_board', kind: 'number', unit: '天'},
    {name: 'days', kind: 'number', unit: '天'},
    {name: 'boards', kind: 'number', unit: '天'},
    {name: 'seal_breaks', kind: 'number', unit: '次'},
    {name: 'first_seal', kind: 'time', unit: ''},
    {name: 'last_seal', kind: 'time', unit: ''},
    {name: 'industry', kind: 'text', unit: ''},
    {name: 'reason', kind: 'text', unit: ''},
    {name: 'board_type', kind: 'text', unit: ''},
  ],
  ops: ['>=', '<=', '>', '<', '==', '!=', 'in'],
  theme_split: ['+', '＋', '、', '|', '；', ';'],
  theme_fallback: '',
}

const LADDER_DAYS = 5
const RECENT_DAYS = 3
const LUNCH_START = 11 * 3600 + 30 * 60
const LUNCH_END = 13 * 3600

/** 取数深口：mock 用真实池子快照；node 单测用共用样例里的冻结快照。 */
export interface ScreenSource {
  /** 基准交易日 YYYYMMDD（等于 query.date；空 date 时就是今天） */
  today: string
  /** 前一交易日 YYYYMMDD */
  prev: string
  /** 已知最近交易日（升序，含 today；多板用 5 日，近期炸板用 3 日） */
  recent: string[]
  /** date 为空取今日快照；取不到返回 null */
  snapshotFor(date: string): PoolSnapshot | null
  ladder(): LadderHistory | null
  /** 按交易日读本地池子历史；取不到返回 null */
  historyFor(date: string): PoolSnapshot | null
}

function unavailable(name: string, _session: string, reason: string): ScreenResultWire {
  return {
    name,
    date: '',
    as_of: '',
    status: 'unavailable',
    rows: [],
    total: 0,
    filters: '',
    fetched_at: '',
    reason,
  }
}

/** YYYYMMDD / YYYY-MM-DD → C01 的 YYYY-MM-DD；认不出给空串（不造日期）。 */
function toAsOf(session: string): string {
  return normalizeAsOf(session) ?? ''
}

function rowOf(s: PoolStock): ScreenRowWire {
  return {...s}
}

function poolRows(snap: PoolSnapshot, pool: string): PoolStock[] {
  switch (pool) {
    case 'zb': return snap.zb ?? []
    case 'dt': return snap.dt ?? []
    case 'yzt': return snap.yzt ?? []
    default: return snap.zt ?? []
  }
}

function poolErr(snap: PoolSnapshot | null, pool: string): string {
  const key = pool.toUpperCase()
  const msg = snap?.errors?.[key]
  return msg ? `${POOL_NAME[key] ?? key}未取到：${msg}` : ''
}

const POOL_NAME: Record<string, string> = {ZT: '涨停池', ZB: '炸板池', DT: '跌停池', YZT: '昨涨停池'}

/** 一次筛选。返回结构与 Go ScreenResult 相同；排序是确定性口径，前后端逐行一致。 */
export function screenPool(q: ScreenQueryWire, src: ScreenSource): ScreenResultWire {
  const presetName = String(q.preset ?? '').trim()
  const rawDate = String(q.date ?? '').trim()
  let session = src.today
  if (rawDate) {
    const clean = rawDate.replace(/[-/]/g, '')
    if (!/^\d{8}$/.test(clean)) return unavailable(presetName, clean, `日期要写 YYYY-MM-DD 或 YYYYMMDD：${rawDate}`)
    if (clean !== src.today) return unavailable(presetName, clean, `浏览器 mock 只支持当前交易日 ${src.today}：${rawDate}`)
    session = clean
  }
  const preset = SCREEN_PRESETS.presets.find(p => p.name === presetName)
  if (!preset && presetName) {
    return unavailable(presetName, session, `清单里没有这个预设：${presetName}；可选 ${SCREEN_PRESETS.presets.map(p => p.name).join(' / ')}`)
  }
  const filters = Array.isArray(q.filters) ? q.filters : []
  if (!preset && filters.length === 0) {
    return unavailable(presetName, session, `要至少给出 preset 或 filters；预设可选 ${SCREEN_PRESETS.presets.map(p => p.name).join(' / ')}`)
  }
  for (const f of filters) {
    const reason = validateFilter(f)
    if (reason) return unavailable(presetName, session, reason)
  }

  const res: ScreenResultWire = {
    name: presetName, date: session, as_of: toAsOf(session),
    status: 'ok', rows: [], total: 0, filters: '', fetched_at: '',
  }

  if (preset) {
    const out = applyPreset(preset, res, src)
    if (!out) return unavailable(res.name || presetName, session, res.reason ?? '预设没有取到数据')
    Object.assign(res, out)
  } else {
    let pool = String(q.pool ?? '').trim().toLowerCase()
    if (!pool) pool = 'zt'
    if (!['zt', 'zb', 'dt', 'yzt'].includes(pool)) {
      return unavailable(res.name, session, `不支持的池：${q.pool}；可用 zt / zb / dt / yzt`)
    }
    const snap = src.snapshotFor('')
    if (!snap) return unavailable('结构化过滤', session, '今日池子快照没取到')
    const err = poolErr(snap, pool)
    if (err) return unavailable(`结构化过滤`, session, err)
    const rows = poolRows(snap, pool)
    res.name = '结构化过滤'
    res.date = snap.date || res.date
    res.as_of = toAsOf(res.date)
    res.total = rows.length
    res.rows = rows.map(rowOf)
    res.filters = `池=${pool}`
  }

  if (filters.length) {
    const filtered: ScreenRowWire[] = []
    for (const row of res.rows) {
      let hit = true
      const why: Record<string, unknown> = {}
      for (const f of filters) {
        const field = SCREEN_PRESETS.fields.find(x => x.name === f.field)!
        const ok = matchRow(row, field, f)
        if (!ok) { hit = false; break }
        why[f.field] = row[f.field as keyof ScreenRowWire]
      }
      if (hit) filtered.push({...row, why: {...(row.why ?? {}), ...why}})
    }
    res.rows = filtered
    res.filters = res.filters ? `${res.filters}；${filterText(filters)}` : filterText(filters)
  }

  if (res.status === 'ok' && res.rows.length === 0) res.status = 'empty'
  if (res.inputs?.length) {
    const first = res.inputs[0]
    if (res.inputs.every(input => input.layer === first.layer)) res.layer = first.layer
    if (res.inputs.every(input => input.provider === first.provider)) res.provider = first.provider
    if (res.inputs.every(input => input.fetched_at === first.fetched_at)) res.fetched_at = first.fetched_at ?? ''
  }
  return res
}

/** 按预设分支取数；返回 null 表示 unavailable（reason 已写进 res）。 */
function applyPreset(p: ScreenPreset, res: ScreenResultWire, src: ScreenSource): ScreenResultWire | null {
  const prev = src.prev
  switch (p.source) {
    case 'yzt': {
      const snap = src.snapshotFor('')
      if (!snap) { res.reason = '今日池子快照没取到'; return null }
      const err = poolErr(snap, 'YZT')
      if (err) { res.reason = err; return null }
      res.date = snap!.date || res.date
      res.as_of = toAsOf(res.date)
      res.total = (snap!.yzt ?? []).length
      const rows: ScreenRowWire[] = []
      for (const s of snap!.yzt ?? []) {
        if (p.name === '昨日首板' && s.prev_board !== 1) continue
        if (p.name === '昨日连板' && !(typeof s.prev_board === 'number' && s.prev_board >= 2)) continue
        if (p.name === '昨日断板') {
          const price = num(s.price), limit = num(s.limit_price)
          if (price == null || limit == null || price >= limit - 0.001) continue
        }
        const why: Record<string, unknown> = {}
        if (s.prev_board != null) why.prev_board = s.prev_board
        if (p.name === '昨日断板') {
          why.price = s.price
          why.limit_price = s.limit_price
          if (s.change_pct != null) why.change_pct = s.change_pct
        }
        const row = rowOf(s)
        if (Object.keys(why).length) row.why = why
        rows.push(row)
      }
      rows.sort((a, b) => cmpDesc(a.prev_board, b.prev_board) || cmpSealFirst(a, b) || a.code.localeCompare(b.code))
      res.rows = rows
      res.filters = `预设「${p.name}」：${p.rule}`
      return res
    }
    case 'zb': {
      const snap = src.snapshotFor('')
      if (!snap) { res.reason = '今日池子快照没取到'; return null }
      const err = poolErr(snap, 'ZB')
      if (err) { res.reason = err; return null }
      res.date = snap!.date || res.date
      res.as_of = toAsOf(res.date)
      res.total = (snap!.zb ?? []).length
      res.rows = (snap!.zb ?? []).map(s => ({...rowOf(s), why: {first_seal: s.first_seal, seal_breaks: s.seal_breaks}}))
      res.rows.sort((a, b) => (a.first_seal ?? '').localeCompare(b.first_seal ?? '') || a.code.localeCompare(b.code))
      res.filters = `预设「${p.name}」：${p.rule}`
      return res
    }
    case 'ladder': {
      const hist = src.ladder()
      if (!hist) { res.reason = '连板天梯没有取到'; return null }
      const requested = src.recent.slice(-LADDER_DAYS)
      const available = (hist.days ?? []).filter(day => requested.includes(day.date ?? ''))
      if (!available.length) { res.reason = `近 ${LADDER_DAYS} 个交易日没有连板天梯数据`; return null }
      const universe = new Set<string>()
      const hits = new Map<string, {name: string; maxBoard: number; dates: string[]}>()
      const missing = requested.filter(date => !available.some(day => day.date === date))
      const errors: Record<string, string> = {}
      for (const date of requested) {
        const reason = hist.errors?.[date]
        if (reason || missing.includes(date)) errors[date] = reason || '缺少该日连板数据'
      }
      if (hist.errors?.trade_dates) errors.trade_dates = hist.errors.trade_dates
      if (requested.length < LADDER_DAYS && !errors.trade_dates) errors.trade_dates = '近期交易日不全'
      if (Object.keys(errors).length) {
        res.status = 'partial'
        res.errors = errors
      }
      res.inputs = available.map(day => ({
        date: day.date ?? '', layer: day.layer, provider: day.provider, fetched_at: day.fetched_at,
      })).sort((a, b) => a.date.localeCompare(b.date))
      res.date = res.inputs[res.inputs.length - 1].date
      res.as_of = toAsOf(res.date)
      for (const day of available) {
        for (const step of day.steps ?? []) {
          for (const code of step.codes ?? []) {
            universe.add(code)
            if ((step.boards ?? 0) < 2) continue
            const h = hits.get(code) ?? {name: nameOf(day.steps ?? [], code), maxBoard: 0, dates: []}
            h.maxBoard = Math.max(h.maxBoard, step.boards ?? 0)
            if (h.dates[h.dates.length - 1] !== day.date) h.dates.push(day.date)
            hits.set(code, h)
          }
        }
      }
      const rows: ScreenRowWire[] = [...hits.entries()].map(([code, h]) => ({
        code, name: h.name, why: {max_boards: h.maxBoard, hit_dates: [...h.dates].sort()},
      }))
      rows.sort((a, b) => cmpDesc(a.why?.max_boards, b.why?.max_boards) || a.code.localeCompare(b.code))
      res.total = universe.size
      res.rows = rows
      res.filters = `预设「${p.name}」：${p.rule}`
      return res
    }
    case 'history_zb':
    case 'history_zt': {
      const snap = src.historyFor(prev)
      if (!snap) { res.reason = `池子历史 ${prev} 取不到`; return null }
      res.date = prev
      res.as_of = toAsOf(prev)
      if (p.source === 'history_zb') {
        const err = poolErr(snap, 'ZB')
        if (err) { res.reason = err; return null }
        res.total = (snap.zb ?? []).length
        res.rows = (snap.zb ?? []).map(s => ({...rowOf(s), why: {date: prev, first_seal: s.first_seal, seal_breaks: s.seal_breaks}}))
        res.rows.sort((a, b) => (a.first_seal ?? '').localeCompare(b.first_seal ?? '') || a.code.localeCompare(b.code))
      } else {
        const err = poolErr(snap, 'ZT')
        if (err) { res.reason = err; return null }
        res.total = (snap.zt ?? []).length
        const rows: ScreenRowWire[] = []
        for (const s of snap.zt ?? []) {
          if (!(typeof s.seal_breaks === 'number' && s.seal_breaks > 0)) continue
          const hold = sealHoldSeconds(s.first_seal, s.last_seal)
          if (hold == null || hold <= 600) continue
          rows.push({...rowOf(s), why: {date: prev, first_seal: s.first_seal, last_seal: s.last_seal, seal_breaks: s.seal_breaks, seal_seconds: hold}})
        }
        rows.sort((a, b) => cmpDesc(a.board_count, b.board_count) || (a.first_seal ?? '').localeCompare(b.first_seal ?? '') || a.code.localeCompare(b.code))
        res.rows = rows
      }
      res.filters = `预设「${p.name}」：${p.rule}`
      return res
    }
    case 'history': {
      const dates = src.recent.slice(-RECENT_DAYS)
      const inputs: ScreenInputWire[] = []
      const zbHits = new Map<string, string[]>()
      const ztCodes = new Set<string>()
      const names = new Map<string, string>()
      let total = 0
      for (const day of dates) {
        const snap = day === src.today ? src.snapshotFor('') : src.historyFor(day)
        const problem = !snap ? '池子历史未取到' : poolErr(snap, 'ZT') || poolErr(snap, 'ZB')
        if (!snap || problem) { res.reason = day + '：' + problem; return null }
        inputs.push({date: day, layer: snap.layer, provider: snap.provider, fetched_at: snap.fetched_at})
        total += (snap.zt ?? []).length
        for (const s of snap.zt ?? []) ztCodes.add(s.code)
        for (const s of snap.zb ?? []) {
          names.set(s.code, s.name)
          zbHits.set(s.code, [...(zbHits.get(s.code) ?? []), day])
        }
      }
      if (!inputs.length) { res.reason = '池子历史未取到'; return null }
      res.inputs = inputs
      res.date = inputs[inputs.length - 1].date
      res.as_of = toAsOf(res.date)
      const rows: ScreenRowWire[] = []
      for (const [code, days] of zbHits) {
        if (ztCodes.has(code)) continue
        rows.push({code, name: names.get(code) ?? '', why: {hit_dates: [...days]}})
      }
      rows.sort((a, b) => lastHit(b.why?.hit_dates).localeCompare(lastHit(a.why?.hit_dates)) || a.code.localeCompare(b.code))
      res.total = total
      res.rows = rows
      res.filters = `预设「${p.name}」：${p.rule}`
      return res
    }
  }
  res.reason = `预设没有实现：${p.name}`
  return null
}

function nameOf(steps: LadderStep[], code: string): string {
  for (const step of steps) {
    const i = (step.codes ?? []).indexOf(code)
    if (i >= 0) return (step.names ?? [])[i] ?? ''
  }
  return ''
}

function cmpDesc(x: unknown, y: unknown): number {
  const a = num(x), b = num(y)
  if (a == null && b == null) return 0
  if (a == null) return 1
  if (b == null) return -1
  return b - a
}

function cmpSealFirst(a: ScreenRowWire, b: ScreenRowWire): number {
  return (a.first_seal ?? '99:99:99').localeCompare(b.first_seal ?? '99:99:99')
}

function lastHit(v: unknown): string {
  const arr = Array.isArray(v) ? v : []
  return String(arr[arr.length - 1] ?? '')
}

/** 首封到末封的持续交易秒数，午休 11:30–13:00 不计；认不出返回 null。 */
export function sealHoldSeconds(first: string | null | undefined, last: string | null | undefined): number | null {
  const a = clockSeconds(first), b = clockSeconds(last)
  if (a == null || b == null || b < a) return null
  const overlap = Math.min(b, LUNCH_END) - Math.max(a, LUNCH_START)
  return b - a - Math.max(0, overlap)
}

function clockSeconds(v: string | null | undefined): number | null {
  const parts = String(v ?? '').trim().split(':')
  if (parts.length < 2) return null
  const h = Number(parts[0]), m = Number(parts[1]), s = parts.length >= 3 ? Number(parts[2]) : 0
  if (![h, m, s].every(Number.isInteger) || h < 0 || h > 23 || m < 0 || m > 59 || s < 0 || s > 59) return null
  return h * 3600 + m * 60 + s
}

// —— 显式过滤（与 Go applyScreenFilters 同口径）——

function validateFilter(f: ScreenFilterWire): string {
  const field = SCREEN_PRESETS.fields.find(x => x.name === f.field)
  if (!field) return `不能按这个字段过滤：${f.field}；可用字段 ${SCREEN_PRESETS.fields.map(x => x.name).join(' / ')}`
  if (!SCREEN_PRESETS.ops.includes(f.op)) return `不支持的运算符：${f.op}；可用 ${SCREEN_PRESETS.ops.join(' ')}`
  if (field.kind === 'number') {
    if (f.op === 'in') {
      if (!Array.isArray(f.value) || !f.value.every(v => num(v) != null)) return `in 的取值要是数字数组：${field.name}`
      return ''
    }
    if (num(f.value) == null) return `${field.name} 的取值要是数字：${String(f.value)}`
    return ''
  }
  if (field.kind === 'time') {
    if (typeof f.value !== 'string') return `${field.name} 的取值要是 HH:MM:SS 文本`
    if (f.op === 'in') return '时刻字段不支持运算符：in'
    return ''
  }
  if (!['==', '!=', 'in'].includes(f.op)) return `文本字段只支持 == / != / in：${f.op}`
  if (f.op === 'in') return Array.isArray(f.value) ? '' : `in 的取值要是文本数组：${field.name}`
  return typeof f.value === 'string' ? '' : `${field.name} 的取值要是文本`
}

function matchRow(row: ScreenRowWire, field: ScreenField, f: ScreenFilterWire): boolean {
  const got = row[field.name as keyof ScreenRowWire]
  if (got == null || got === '') return false
  if (field.kind === 'number') {
    const g = num(got)
    if (g == null) return false
    if (f.op === 'in') return (f.value as unknown[]).some(v => num(v) === g)
    const w = num(f.value)!
    switch (f.op) {
      case '>=': return g >= w
      case '<=': return g <= w
      case '>': return g > w
      case '<': return g < w
      case '==': return g === w
      case '!=': return g !== w
    }
    return false
  }
  if (field.kind === 'time') {
    const g = String(got), w = String(f.value)
    switch (f.op) {
      case '==': return g === w
      case '!=': return g !== w
      case '>': return g > w
      case '<': return g < w
      case '>=': return g >= w
      case '<=': return g <= w
    }
    return false
  }
  const g = String(got)
  if (f.op === 'in') return (f.value as unknown[]).some(v => String(v) === g)
  if (f.op === '==') return g === String(f.value)
  if (f.op === '!=') return g !== String(f.value)
  return false
}

function filterText(filters: ScreenFilterWire[]): string {
  const parts = filters.map(f => `${f.field} ${f.op} ${Array.isArray(f.value) ? `[${f.value.map(v => String(v)).join(', ')}]` : String(f.value)}`)
  return `条件：${parts.join(' 且 ')}`
}

/** 命中依据一行文本：键按字母序，数组用顿号。表格的「依据」格与 mock 的 why 都用它。 */
export function whyText(why: Record<string, unknown> | null | undefined): string {
  if (!why || !Object.keys(why).length) return ''
  return Object.keys(why).sort().map(k => `${k}=${whyValue(why[k])}`).join('；')
}

function whyValue(v: unknown): string {
  if (Array.isArray(v)) return v.map(String).join('、')
  return String(v ?? '')
}
