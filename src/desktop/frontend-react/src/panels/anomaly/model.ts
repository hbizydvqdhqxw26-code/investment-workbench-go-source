// 异动监控的纯换算（迁移序 16）：实时条目 / 历史分页 / 类型分组 / 新旧合并 / 断流保留。
// 不碰取数与 React，node --experimental-strip-types 可直接跑。
//
// 两套「0」要分开（复盘版 StockChangesMonitor.vue 的口径）：
//  - Go 的 StockChangeItem 是值类型，按异动类型只填有意义的项（缺口类没有价量），其余留 0；
//    所以 0 在这里读作「这类异动没有这个数」→ null → 显示「—」，不写 0.00；
//  - 历史库虽然也是值类型，但日期/时间/代码/类型一定存在，只有价量可能为 0，同一套规则。
// 另外实时接口失败时 Go 回 null（不是空数组），历史查询失败时 Go 回零值（page=0）——
// 这两种都要说「本次未更新」，不能显示成「0 条」「无记录」。

// —— wire 形状（只声明本模块用到的字段，与 Go data.StockChangeItem / models.StockChangeHistory 对齐）——

export interface StockChangeIn {
  time?: string
  code?: string
  name?: string
  market?: number
  changeType?: number
  typeName?: string
  volume?: number
  price?: number
  changeRate?: number
  amount?: number
  industry?: string
  concept?: string
}

export interface StockChangeHistoryIn {
  id?: number
  changeTime?: string
  changeDate?: string
  stockCode?: string
  stockName?: string
  market?: number
  changeType?: number
  typeName?: string
  volume?: number
  price?: number
  changeRate?: number
  amount?: number
  industry?: string
  concept?: string
}

export interface HistoryPageIn {
  list?: StockChangeHistoryIn[] | null
  total?: number
  page?: number
  pageSize?: number
  totalPages?: number
}

// —— 类型表（与 Go data.changeTypeNames 同一份；bull 是复盘版 bullishTypes/bearishTypes 的分组）——

export interface ChangeType {
  code: number
  label: string
  bull: boolean
}

export const CHANGE_TYPES: readonly ChangeType[] = [
  {code: 8201, label: '火箭发射', bull: true},
  {code: 8202, label: '快速反弹', bull: true},
  {code: 8193, label: '大笔买入', bull: true},
  {code: 4, label: '封涨停板', bull: true},
  {code: 32, label: '打开跌停板', bull: true},
  {code: 64, label: '有大买盘', bull: true},
  {code: 8207, label: '竞价上涨', bull: true},
  {code: 8209, label: '高开5日线', bull: true},
  {code: 8211, label: '向上缺口', bull: true},
  {code: 8213, label: '60日新高', bull: true},
  {code: 8215, label: '60日大幅上涨', bull: true},
  {code: 16, label: '打开涨停板', bull: true},
  {code: 8204, label: '加速下跌', bull: false},
  {code: 8203, label: '高台跳水', bull: false},
  {code: 8194, label: '大笔卖出', bull: false},
  {code: 8, label: '封跌停板', bull: false},
  {code: 128, label: '有大卖盘', bull: false},
  {code: 8208, label: '竞价下跌', bull: false},
  {code: 8210, label: '低开5日线', bull: false},
  {code: 8212, label: '向下缺口', bull: false},
  {code: 8214, label: '60日新低', bull: false},
  {code: 8216, label: '60日大幅下跌', bull: false},
]

export type TypePreset = 'all' | 'bull' | 'bear'

export const TYPE_PRESETS: readonly {id: TypePreset; label: string}[] = [
  {id: 'all', label: '全部'},
  {id: 'bull', label: '看多'},
  {id: 'bear', label: '看空'},
]

export function presetOf(v: unknown): TypePreset {
  return v === 'bull' || v === 'bear' ? v : 'all'
}

const PRESET_TYPES: Record<TypePreset, number[]> = {
  // 复盘版实时页签也是把 22 个类型码逐个传给后端（空数组东财的语义没保证，别赌）
  all: CHANGE_TYPES.map(t => t.code),
  bull: CHANGE_TYPES.filter(t => t.bull).map(t => t.code),
  bear: CHANGE_TYPES.filter(t => !t.bull).map(t => t.code),
}

export function typesOf(preset: TypePreset): number[] {
  return PRESET_TYPES[preset]
}

export function typeLabel(code: number | null): string {
  if (code == null) return '—'
  return CHANGE_TYPES.find(t => t.code === code)?.label ?? String(code)
}

/** 看多 / 看空 / 未知。不在类型表里的类型码不猜方向（null）。 */
export function bullOf(code: number | null): boolean | null {
  if (code == null) return null
  return CHANGE_TYPES.find(t => t.code === code)?.bull ?? null
}

// —— 行 ——

export interface AnomalyRow {
  /** 去重键：日期|时间|代码|类型。同一秒钟同类型可能有多条，代码+类型已够分辨 */
  key: string
  /** 实时回包的交易日或历史行日期（YYYY-MM-DD）。 */
  date: string | null
  time: string
  code: string
  name: string
  changeType: number | null
  typeName: string
  bull: boolean | null
  price: number | null
  changeRate: number | null
  /** 股 */
  volume: number | null
  /** 元 */
  amount: number | null
  industry: string | null
  concept: string | null
}

const posOf = (v: unknown): number | null => (typeof v === 'number' && Number.isFinite(v) && v > 0 ? v : null)
const rateOf = (v: unknown): number | null => (typeof v === 'number' && Number.isFinite(v) && v !== 0 ? v : null)
const textOf = (v: unknown): string | null => (typeof v === 'string' && v.trim() ? v : null)
const codeOf = (v: unknown): number | null => (typeof v === 'number' && v > 0 ? v : null)

function rowOf(r: {
  date: string | null
  time: string
  code: string
  name: string
  changeType: number | null
  typeName: string
  price: number | null
  changeRate: number | null
  volume: number | null
  amount: number | null
  industry: string | null
  concept: string | null
}): AnomalyRow {
  return {...r, key: `${r.date ?? ''}|${r.time}|${r.code}|${r.changeType ?? ''}`, bull: bullOf(r.changeType)}
}

export function rowFrom(it: StockChangeIn, date: string | null = null): AnomalyRow {
  const changeType = codeOf(it.changeType)
  return rowOf({
    date,
    time: typeof it.time === 'string' ? it.time : '',
    code: typeof it.code === 'string' ? it.code : '',
    name: typeof it.name === 'string' ? it.name : '',
    changeType,
    typeName: textOf(it.typeName) ?? typeLabel(changeType),
    price: posOf(it.price),
    changeRate: rateOf(it.changeRate),
    volume: posOf(it.volume),
    amount: posOf(it.amount),
    industry: textOf(it.industry),
    concept: textOf(it.concept),
  })
}

export function rowFromHistory(r: StockChangeHistoryIn): AnomalyRow {
  const changeType = codeOf(r.changeType)
  return rowOf({
    date: textOf(r.changeDate),
    time: typeof r.changeTime === 'string' ? r.changeTime : '',
    code: typeof r.stockCode === 'string' ? r.stockCode : '',
    name: typeof r.stockName === 'string' ? r.stockName : '',
    changeType,
    typeName: textOf(r.typeName) ?? typeLabel(changeType),
    price: posOf(r.price),
    changeRate: rateOf(r.changeRate),
    volume: posOf(r.volume),
    amount: posOf(r.amount),
    industry: textOf(r.industry),
    concept: textOf(r.concept),
  })
}

export function rowsFrom(list: StockChangeIn[] | null | undefined, date: string | null = null): AnomalyRow[] {
  return (list ?? []).map(item => rowFrom(item, date))
}

interface RealtimeWire {
  data: StockChangeIn[] | null
  status?: 'ok' | 'empty' | 'partial' | 'stale' | 'unavailable'
  stale?: boolean
  tradeDate?: string
  asOf?: string | null
  fetchedAt?: string | null
}

export function realtimeObservation(res: RealtimeWire | null) {
  if (!res || res.status === 'unavailable') throw new Error('异动暂不可用')
  return {
    data: rowsFrom(res.data, res.tradeDate ?? null),
    asOf: res.asOf ?? null,
    fetchedAt: res.fetchedAt ?? null,
    stale: res.stale === true || res.status === 'stale',
    partial: res.status === 'partial' ? '异动观测不完整' : null,
  }
}

// —— 实时：新条目入列顶，断流保留上一份 ——

/** 实时列表上限（自定）：异动一天几千条，容器只留最近的这些；再老的去历史里查。 */
export const LIVE_CAP = 200

export interface LiveInput {
  data: AnomalyRow[] | null
  quality: 'loading' | 'ok' | 'partial' | 'error'
  error: string | null
}

export interface LiveView {
  rows: AnomalyRow[]
  /** 这一轮新到的条目（按服务端顺序，最新在前）。页面据此提示，不据此改滚动位置 */
  fresh: AnomalyRow[]
  /** 拿到了数据但这一轮失败：沿用上一份 */
  stale: boolean
  note: string | null
}

/** 合并规则：
 *  - 首轮（手上没有）：直接就是这一份；
 *  - 之后：只把**没见过的键**按服务端顺序插到最前，已见过的行保持原位置——
 *    同一轮里价格/量在变也不会让整表重排（复盘版是整表替换，滚动会跳）。
 *  - 这一轮失败：手上那份一条不动，标 stale 并给一句「本次未更新」。 */
export function liveRows(prev: AnomalyRow[], input: LiveInput, cap = LIVE_CAP): LiveView {
  const data = input.data
  if (!data) {
    return {
      rows: prev,
      fresh: [],
      stale: input.quality === 'error',
      note: input.quality === 'error' ? (input.error ?? '本次未更新') : null,
    }
  }
  const stale = input.quality === 'error'
  const note = stale ? `本次未更新，沿用最近观测：${input.error ?? '取数失败'}` : null
  const day = data[0]?.date
  if (!prev.length || (day && prev[0]?.date !== day) || (!data.length && input.quality === 'ok')) {
    return {rows: data.slice(0, cap), fresh: [], stale, note}
  }
  const seen = new Set(prev.map(r => r.key))
  const fresh = data.filter(r => !seen.has(r.key))
  const rows = fresh.length ? [...fresh, ...prev].slice(0, cap) : prev
  return {rows, fresh, stale, note}
}

// —— 历史：多条件 + 分页 ——

/** 每页条数（自定）：一屏 2 行起，20 条正好一页装满常见的 700px 高容器。 */
export const HIST_PAGE_SIZE = 20

export interface HistoryFilter {
  /** 股票关键词：纯数字按代码、其余按名称（复盘版同一规则） */
  keyword: string
  /** 空串 = 全部类型 */
  type: string
  /** YYYY-MM-DD，空串 = 不限 */
  start: string
  end: string
  page: number
}

export function filterOf(params: Record<string, unknown> | undefined): HistoryFilter {
  const p = params ?? {}
  const str = (v: unknown) => (typeof v === 'string' ? v.trim() : '')
  const page = Math.floor(Number(p.page))
  return {
    keyword: str(p.keyword),
    type: str(p.type),
    start: str(p.start),
    end: str(p.end),
    page: Number.isFinite(page) && page >= 1 ? page : 1,
  }
}

/** 与 Go models.StockChangeHistoryQuery 同义：页码从 1 起，空键就不过滤。 */
export function historyQuery(f: HistoryFilter): {
  stockCode?: string
  stockName?: string
  changeTypes?: number[]
  startDate?: string
  endDate?: string
  page: number
  pageSize: number
} {
  const q: ReturnType<typeof historyQuery> = {page: Math.max(1, Math.floor(f.page) || 1), pageSize: HIST_PAGE_SIZE}
  if (f.keyword) {
    if (/^\d+$/.test(f.keyword)) q.stockCode = f.keyword
    else q.stockName = f.keyword
  }
  // 类型：'' 全部 / 'bull'/'bear' 整组 / 具体类型码
  if (f.type === 'bull' || f.type === 'bear') {
    q.changeTypes = typesOf(f.type)
  } else {
    const type = Number(f.type)
    if (f.type && Number.isFinite(type) && type > 0) q.changeTypes = [type]
  }
  if (f.start) q.startDate = f.start
  if (f.end) q.endDate = f.end
  return q
}

export type HistoryState = 'ok' | 'empty' | 'error'

export interface HistoryView {
  state: HistoryState
  rows: AnomalyRow[]
  total: number
  page: number
  pages: number
  /** 一句给界面/模型看的说明（失败原因、无记录、页码越界被夹回） */
  note: string | null
}

/** 历史回包 → 视图。**page=0 是 Go 出错时的零值**，不是「第 0 页」：
 *  它和 total=0 的真空页必须分开显示（卡面第 3 条 / 验收 d）。 */
export function historyView(p: HistoryPageIn | null, error: string | null = null): HistoryView {
  if (!p) return {state: 'error', rows: [], total: 0, page: 1, pages: 0, note: error ?? '本次未更新'}
  const page = Math.max(0, Math.floor(p.page ?? 0))
  const pages = Math.max(0, Math.floor(p.totalPages ?? 0))
  if (page < 1) return {state: 'error', rows: [], total: 0, page: 1, pages: 0, note: error ?? '历史查询失败（本次未更新，不是没有记录）'}
  const rows = (p.list ?? []).map(rowFromHistory)
  const total = Math.max(0, Math.floor(p.total ?? 0))
  if (!rows.length) return {state: 'empty', rows: [], total, page, pages, note: '无记录'}
  return {state: 'ok', rows, total, page, pages, note: null}
}

/** 页脚一句：n 条 · 第 x/y 页 */
export function pageText(v: HistoryView): string {
  if (v.state === 'error') return '未取到'
  if (v.state === 'empty') return '无记录'
  return `${v.total} 条 · 第 ${v.page}/${v.pages || 1} 页`
}

// —— 显示 ——


/** 时间：日期可用时和时分秒一同显示。 */
export function timeText(r: AnomalyRow): string {
  return r.date ? `${r.date.slice(5)} ${r.time}` : r.time || '—'
}

/** 类型的方向色：未知类型用 faint，不猜红绿。 */
export function bullClass(bull: boolean | null): string {
  return bull === true ? 'text-up' : bull === false ? 'text-down' : 'text-faint'  // 非方向色：上涨/下跌家数（计数，不是单只涨跌）
}

// —— 刷新节奏提示 ——

export function rtPollMs(phase: string): number {
  return phase === 'closed' ? 0 : 10000
}

export function rtFootHint(phase: string): string {
  if (phase === 'pre_open') return '集合竞价 10 秒刷新'
  if (phase === 'continuous') return '盘中 10 秒刷新'
  return '已收盘 · 显示最近观测'
}
