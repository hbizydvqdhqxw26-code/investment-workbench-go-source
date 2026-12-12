// 侧栏复盘富渲染的纯函数模型（R-WB-200）：股票代码、涨跌色、kpi 围栏、chart 围栏、宽表转卡片。
// 无 React、无 DOM——node --experimental-strip-types 可直接单测；渲染层在 MarkdownWidgets.tsx。
// 解析一律「认不出就返回空/回退」，流式半截文本不许抛错（卡面 §3.2）。

import {normCode6} from '../lib/format.ts'
import {nameLinkSegmentsOf, type NameLink} from './nameLinkModel.ts'

// —— 股票代码 ——

export interface Ticker {
  /** 展示用：600519.SH（大写后缀，原样） */
  code: string
  /** go-stock 的联动代码：sh600519 */
  link: string
  /** 带名称形式里的名称（可无） */
  name?: string
}

const SH = '(?:60|68)\\d{4}\\.SH'
const SZ = '(?:00|30)\\d{4}\\.SZ'
const BJ = '(?:43|83|87|88|92)\\d{4}\\.BJ'
const TICKER = `(?:${SH}|${SZ}|${BJ})`
/** 带名称时那段名称：中文/英文/`*ST` 这种前缀，2–10 个字 */
const NAME = '[A-Za-z\\u4e00-\\u9fa5*]{2,10}'
/** 名称在前那一格的正则形状（R-WB-210）。表没加载时按它兜底：名称里带字母或 `*` 的不受「中文 ≥3 字」
 *  限制（`ST华泽`、`万科A` 都算），纯中文名称要 3 字以上，这样「关注 600519.SH」这类两字动词短语不算名称。
 *  这条正则分不出「三字公司名」和「三字短语」（`涨停了 600519.SH` 会被当名称）——
 *  表加载后由 stockNameTable 注册的查表判定接管，正则只作为「表不可用」时的回退。 */
const NAME_LEAD = `(?:(?=[A-Za-z\\u4e00-\\u9fa5*]*[A-Za-z*])${NAME}|[\\u4e00-\\u9fa5*]{3,10})`

/** 名称判定：stockNameTable 加载后注册「这段是不是真股票名」；没人注册时（单测/表不可用）走正则。
 *  只在装配处调用，解析函数自己不持有名单（名称只有一个来源，R-WB-204）。 */
let nameKnown: ((text: string) => boolean) | null = null

export function setNameMatcher(fn: ((text: string) => boolean) | null): void {
  nameKnown = fn
}

/** 整段文本恰好是一个 A 股代码，可带名称：'002085.SZ'、'贵州茅台 002085.SZ'、'002085.SZ 万丰奥威'。
 *  R-WB-210：名称在前是现在的写法，代码在前是历史消息的写法，两种都认（旧会话不许退化）。
 *  两边都有名字的不是整段 ticker——那是带上下文的句子/标题，宁可不出胶囊。 */
export function tickerOfText(text: string): Ticker | null {
  const s = String(text ?? '')
  return nameKnown ? tickerByTable(s, nameKnown) : tickerByShape(s)
}

/** 查表判定：名称在前时必须查得到（表里没有就是短语/句子，不出名称）；代码在前照旧只按形状认。 */
function tickerByTable(s: string, known: (text: string) => boolean): Ticker | null {
  const m = new RegExp(`^\\s*(?:(.+?)\\s+)?(${TICKER})(?:\\s+(.+?))?\\s*$`, 'i').exec(s)
  if (!m) return null
  const lead = m[1]?.trim()
  const tail = m[3]?.trim()
  if (lead && tail) return null
  if (lead && !known(lead)) return null
  // 代码在后那半截仍按名字的形状收（2–10 个字、不带空格）——历史写法逐字不变
  if (tail && !new RegExp(`^${NAME}$`, 'i').test(tail)) return null
  const code = m[2].toUpperCase()
  const link = normCode6(code)
  if (!link) return null
  const name = lead ?? tail
  return name ? {code, link, name} : {code, link}
}

/** 形状判定（无名表时）：正则猜「名称」。 */
function tickerByShape(s: string): Ticker | null {
  const m = new RegExp(`^\\s*(?:(${NAME_LEAD})\\s+)?(${TICKER})(?:\\s+(${NAME}))?\\s*$`, 'i').exec(s)
  if (!m || (m[1] && m[3])) return null
  const code = m[2].toUpperCase()
  const link = normCode6(code)
  if (!link) return null
  const name = m[1] ?? m[3]
  return name ? {code, link, name} : {code, link}
}

/** 代码本身是否标准 A 股格式（不带名称）。 */
export function isTickerCode(text: string): boolean {
  return new RegExp(`^\\s*${TICKER}\\s*$`, 'i').test(String(text ?? ''))
}

// —— 涨跌幅 / 正负金额 ——

export type Tone = 'up' | 'down' | 'flat'

/** 显著涨跌幅 / 正负金额：+9.98%、-4.35%、+3.25亿、-1.80亿、+2.10。0 值算 flat。 */
const CHANGE = '[+-]\\d+(?:\\.\\d+)?(?:%|亿|万|元)|[+-]\\d+\\.\\d{2}(?!\\d)'

export function changeToneOf(text: string): Tone | null {
  const s = String(text ?? '').trim()
  if (!new RegExp(`^(?:${CHANGE})$`).test(s)) return null
  const v = parseFloat(s)
  if (!Number.isFinite(v) || v === 0) return 'flat'
  return v > 0 ? 'up' : 'down'
}

/** 单元格要不要右对齐、等宽数字（纯数值/涨跌/百分比）。 */
export function isNumericText(text: string): boolean {
  const s = String(text ?? '').trim()
  if (!s) return false
  if (s === '—' || s === '--' || s === '-') return true
  return /^[+-]?[\d,]+(?:\.\d+)?(?:%|亿|万|元|倍|手|家|只|板|个)?$/.test(s)
}

// —— 正文切段（芯片 / 着色） ——

export type RichSegment =
  | {kind: 'text'; text: string}
  | {kind: 'ticker'; text: string; ticker: Ticker}
  | {kind: 'change'; text: string; tone: Tone}
  /** 指数 / 板块名（R-WB-284 D5）：只来自精确词表，点击联动当前组或对应面板。 */
  | {kind: 'name'; text: string; link: NameLink}

const SEG_RE = new RegExp(`(${TICKER})|(${CHANGE})`, 'gi')

/** 纯文字段再按指数/板块词表切开（词表为空时原样一段）。词表与匹配规则都在 nameLinkModel。 */
function textSegmentsOf(text: string): RichSegment[] {
  if (!text) return []
  const links = nameLinkSegmentsOf(text)
  if (!links.length) return [{kind: 'text', text}]
  const out: RichSegment[] = []
  let last = 0
  for (const link of links) {
    if (link.start > last) out.push({kind: 'text', text: text.slice(last, link.start)})
    out.push({kind: 'name', text: text.slice(link.start, link.end), link})
    last = link.end
  }
  if (last < text.length) out.push({kind: 'text', text: text.slice(last)})
  return out
}

/** 把一段正文切成「文字 / 股票代码 / 涨跌数 / 指数板块名」四种片段；代码只认带后缀的完整形态，不猜裸 6 位。 */
export function richSegmentsOf(text: string): RichSegment[] {
  const s = String(text ?? '')
  if (!s) return []
  const out: RichSegment[] = []
  let last = 0
  SEG_RE.lastIndex = 0
  for (let m = SEG_RE.exec(s); m; m = SEG_RE.exec(s)) {
    if (m.index > last) out.push(...textSegmentsOf(s.slice(last, m.index)))
    if (m[1]) {
      const code = m[1].toUpperCase()
      const link = normCode6(code)
      if (link) out.push({kind: 'ticker', text: m[1], ticker: {code, link}})
      else out.push(...textSegmentsOf(m[1]))
    } else if (m[2]) {
      const tone = changeToneOf(m[2])
      if (tone) out.push({kind: 'change', text: m[2], tone})
      else out.push(...textSegmentsOf(m[2]))
    }
    last = m.index + m[0].length
  }
  if (last < s.length) out.push(...textSegmentsOf(s.slice(last)))
  return out
}

// —— ```kpi 围栏 ——

export interface KpiItem {
  label: string
  value: string
  note?: string
  tone?: Tone
}

export interface KpiParse {
  items: KpiItem[]
  /** 数据来源：JSON 还是逐行简写（回执与调试用） */
  fromJson: boolean
}

function toneOfToken(v: string): Tone | undefined {
  const s = String(v ?? '').trim().toLowerCase()
  if (s === 'up' || s === 'down' || s === 'flat') return s
  return undefined
}

/** 行式简写：`标签: 数值 | 附注 | up`。「标签」后第一个冒号（全角/半角）是分界，数值里再出现冒号不算。 */
function parseKpiLines(src: string): KpiItem[] {
  const items: KpiItem[] = []
  for (const rawLine of src.split('\n')) {
    const line = rawLine.trim()
    if (!line) continue
    const m = /^([^:：]{1,20})[:：]\s*(.*)$/.exec(line)
    if (!m) {
      // 流式半截行（还没写到冒号）：只给标签，值留空——下一帧会补全
      items.push({label: line.replace(/\|.*$/, '').trim(), value: ''})
      continue
    }
    const label = m[1].trim()
    const parts = m[2].split('|').map(p => p.trim())
    const value = parts[0] ?? ''
    const note = parts[1] || undefined
    const explicit = parts[2] ? toneOfToken(parts[2]) : undefined
    const tone = explicit ?? changeToneOf(value) ?? undefined
    if (!label) continue
    const item: KpiItem = {label, value}
    if (tone) item.tone = tone
    if (note) item.note = note
    items.push(item)
  }
  return items
}

/** 解析 ```kpi / ```metric 围栏：JSON 数组或 {items:[...]} 优先，失败退回逐行简写；空/半截不抛错。 */
export function parseKpiBlock(src: string): KpiParse {
  const text = String(src ?? '').trim()
  if (!text) return {items: [], fromJson: false}
  if (text.startsWith('[') || text.startsWith('{')) {
    try {
      const data = JSON.parse(text) as unknown
      const arr = Array.isArray(data)
        ? data
        : (data && typeof data === 'object' && Array.isArray((data as {items?: unknown}).items) ? (data as {items: unknown[]}).items : null)
      if (arr) {
        const items: KpiItem[] = []
        for (const it of arr) {
          if (!it || typeof it !== 'object') continue
          const o = it as Record<string, unknown>
          const label = String(o.label ?? o.name ?? '').trim()
          const value = String(o.value ?? '').trim()
          if (!label && !value) continue
          const note = o.note == null ? undefined : String(o.note)
          const tone = toneOfToken(String(o.tone ?? o.trend ?? '')) ?? changeToneOf(value) ?? undefined
          const item: KpiItem = {label, value}
          if (tone) item.tone = tone
          if (note) item.note = note
          items.push(item)
        }
        return {items, fromJson: true}
      }
    } catch {
      // JSON 半截/非法：退回行式
    }
  }
  return {items: parseKpiLines(text), fromJson: false}
}

// —— ```echarts / ```chart 围栏 ——

export interface ChartParse {
  ok: boolean
  /** 直接交给 echarts.init().setOption() 的 option；渲染层再注入主题色 */
  option?: Record<string, unknown>
  error?: string
}

type ChartShorthand = {
  type?: string
  title?: string
  categories?: unknown[]
  series?: unknown
}

function seriesOf(v: unknown, type: string): unknown[] {
  if (Array.isArray(v)) {
    if (v.every(x => typeof x === 'number' || x === null)) return [{type, data: v}]
    return v.map((one, i) => {
      if (one && typeof one === 'object' && !Array.isArray(one)) return {type, ...(one as Record<string, unknown>)}
      return {type, name: `系列${i + 1}`, data: one}
    })
  }
  return []
}

/** 解析 ```echarts / ```chart 围栏：标准 ECharts option 或简写 {type,title,categories,series}；非法返回 ok:false。 */
export function parseChartBlock(src: string): ChartParse {
  const text = String(src ?? '').trim()
  if (!text) return {ok: false, error: '空图表块'}
  let data: unknown
  try {
    data = JSON.parse(text)
  } catch (e) {
    return {ok: false, error: `JSON 未完成或非法：${String((e as Error)?.message ?? e)}`}
  }
  if (!data || typeof data !== 'object' || Array.isArray(data)) return {ok: false, error: '图表数据必须是 JSON 对象'}
  const o = data as Record<string, unknown>
  // 标准 option：有 series 且带 xAxis/yAxis/legend 等任一项，原样交给 echarts
  if (o.series != null && (o.xAxis != null || o.yAxis != null)) {
    return {ok: true, option: o}
  }
  const sh = data as ChartShorthand
  const type = String(sh.type ?? 'bar').toLowerCase()
  const categories = Array.isArray(sh.categories) ? sh.categories : []
  const title = sh.title == null ? '' : String(sh.title)
  if (type === 'pie') {
    const values = Array.isArray(sh.series) ? sh.series : []
    const pieData = categories.map((c, i) => ({name: String(c), value: values[i] ?? null}))
    if (!pieData.length) return {ok: false, error: '饼图缺少 categories'}
    return {
      ok: true,
      option: {
        ...(title ? {title: {text: title, left: 0, textStyle: {fontSize: 11}}} : {}),
        grid: {left: 2, right: 4, top: title ? 20 : 4, bottom: 2, containLabel: true},
        series: [{type: 'pie', radius: ['36%', '66%'], center: ['50%', '56%'], data: pieData, label: {fontSize: 9}}],
      },
    }
  }
  const series = seriesOf(sh.series, type === 'line' ? 'line' : 'bar')
  if (!series.length && !categories.length) return {ok: false, error: '缺少 series / categories'}
  return {
    ok: true,
    option: {
      ...(title ? {title: {text: title, left: 0, textStyle: {fontSize: 11}}} : {}),
      grid: {left: 2, right: 4, top: title ? 20 : 4, bottom: 2, containLabel: true},
      tooltip: {trigger: 'axis'},
      xAxis: {type: 'category', data: categories.map(String), axisTick: {show: false}, axisLabel: {fontSize: 9}},
      yAxis: {type: 'value', splitNumber: 2, axisLabel: {fontSize: 9}},
      series,
    },
  }
}

// —— 宽表 ⇄ 卡片 ——

export const WIDE_TABLE_COLS = 5

/** ≥5 列的复盘对比表在 384 窄栏里放不下：提供卡片视图切换。 */
export function isWideTable(cols: number): boolean {
  return cols >= WIDE_TABLE_COLS
}

export interface CardHead {
  /** 第一列的代码（是 A 股代码时渲染胶囊）；不是代码就原样文字 */
  code?: string
  link?: string
  text: string
  name: string
  change?: {text: string; tone: Tone}
}

export interface CardField {
  key: string
  value: string
  tone?: Tone
}

export interface CardRow {
  head: CardHead
  fields: CardField[]
}

/** 把一行表格单元格转成卡片：首行 = 代码胶囊 + 名称 + 涨幅（第一个显著的涨跌列），次行 = 其余字段。 */
export function cardOfRow(header: string[], row: string[]): CardRow {
  const cells = row.map(c => String(c ?? '').trim())
  const first = cells[0] ?? ''
  const tick = tickerOfText(first)
  let changeIdx = -1
  for (let i = 1; i < cells.length; i++) {
    if (changeToneOf(cells[i])) {
      changeIdx = i
      break
    }
  }
  const head: CardHead = {
    ...(tick ? {code: tick.code, link: tick.link} : {}),
    text: first,
    // 名称优先取首格里解析到的（R-WB-210：新写法「贵州茅台 603533.SH」把名称并入首格），
    // 没有就退回第 1 列（历史写法「603533.SH | 掌阅科技」）
    name: tick?.name || cells[1] || '',
  }
  if (changeIdx >= 0) {
    head.change = {text: cells[changeIdx], tone: changeToneOf(cells[changeIdx]) as Tone}
  }
  const fields: CardField[] = []
  for (let i = 2; i < cells.length; i++) {
    if (i === changeIdx) continue
    const value = cells[i]
    if (!value) continue
    const tone = changeToneOf(value) ?? undefined
    const key = String(header[i] ?? '').trim() || `列${i + 1}`
    fields.push(tone ? {key, value, tone} : {key, value})
  }
  // 第 0/1 列在卡片里是标题行；若只有两列（没有第三列），保持原样不炸
  return {head, fields}
}
