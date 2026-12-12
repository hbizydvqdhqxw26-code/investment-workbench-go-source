// 市场快讯（WB-PORT-NEWS-FE，迁移清单序 13）的纯逻辑：三列快讯的映射/去重/展开键、
// 顶部跑马灯与市场统计的取值口径、外媒列显隐、最窄档下的「新条目入列不跳滚动」锚点换算。
// 不碰 DOM/React；数值判定只走 lib/contract 的 num（C03），Node 的 --experimental-strip-types 可直接跑单测。

import {num} from '../../lib/contract.ts'

/** 三列快讯的来源名：与 Go 侧 source 字段逐字一致（复盘版 market.vue:595-601 传的就是这三个串）。 */
export type Source = '财联社电报' | '新浪财经' | '外媒'

/** 固定列序（同复盘版）。 */
export const SOURCES: readonly Source[] = ['财联社电报', '新浪财经', '外媒']

/** 每列最多留多少条：Go 的 GetTelegraphList 也是 Limit(50)，前端不再另设上限。 */
export const COLUMN_CAP = 50

/** 快讯源的数值串会带 %、千分位逗号或内部空白：先去壳，再交给 lib 的 num 判定（C03）。
 *  这不是 num 的同义实现——多出的只是「源串去壳」；去掉壳后仍然认不出就是未知（null），0 仍是 0。 */
function sourceNum(v: unknown): number | null {
  return typeof v === 'string' ? num(v.replace(/[%,，\s]/g, '')) : num(v)
}

const str = (v: unknown): string => (typeof v === 'string' ? v.trim() : typeof v === 'number' ? String(v) : '')
const strings = (v: unknown): string[] => (Array.isArray(v) ? v.map(str).filter(Boolean) : [])

/** 一条快讯（已从 Go 的 json 键转成视图用的形状）。 */
export interface TelegraphIn {
  /** 稳定键：同一条快讯刷新前后不变，展开状态与滚动锚点都靠它 */
  key: string
  /** 源给的时刻 HH:MM:SS */
  time: string
  /** 数据日期 YYYY-MM-DD；源只给时刻时为 null（不按本机日期补） */
  date: string | null
  title: string
  content: string
  /** 红字快讯（财联社重要消息） */
  isRed: boolean
  subjects: string[]
  stocks: string[]
  url: string | null
}

const DATE_RE = /^\d{4}-\d{2}-\d{2}/

/** Go models.Telegraph → 视图一条。没有可展示内容（标题与正文都空）返回 null，不造空行。 */
export function telegraphFrom(raw: unknown): TelegraphIn | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const title = str(r.title)
  const content = str(r.content)
  if (!title && !content) return null
  const dataTime = str(r.dataTime)
  const date = DATE_RE.test(dataTime) ? dataTime.slice(0, 10) : null
  const time = str(r.time) || (dataTime.length >= 19 ? dataTime.slice(11, 19) : '')
  const id = r.ID ?? r.id
  const key = String(id ?? '') || `${date ?? ''} ${time} ${title.slice(0, 24)} ${content.slice(0, 24)}`
  return {
    key,
    time,
    date,
    title,
    content,
    isRed: r.isRed === true,
    subjects: strings(r.subjects),
    stocks: strings(r.stocks),
    url: str(r.url) || null,
  }
}

/** 一列原始列表 → 视图条目（丢坏行，保持源序：Go 已按 data_time desc 排好）。 */
export function columnFrom(raw: unknown): TelegraphIn[] {
  if (!Array.isArray(raw)) return []
  const out: TelegraphIn[] = []
  for (const item of raw) {
    const t = telegraphFrom(item)
    if (t) out.push(t)
  }
  return out.slice(0, COLUMN_CAP)
}

/** 哪些列要显示：财联社/新浪一直在（复盘版两列是固定的）；外媒只在有内容或这一路失败时出现
 *  （复盘版 `v-if="foreignNewsList.length>0"`）。失败也显示，是为了在列头标出「缺失」而不是悄悄少一列。 */
export function shownSources(
  columns: Partial<Record<Source, readonly unknown[]>>,
  errors: Partial<Record<Source, string | null | undefined>>,
): Source[] {
  return SOURCES.filter(s => (s === '外媒' ? (columns[s]?.length ?? 0) > 0 || !!errors[s] : true))
}

/** 标题与正文相同（老快讯常见）就没有可展开的内容：点标题不该出现「展开后一模一样」。 */
export function canExpand(t: TelegraphIn): boolean {
  return !!t.title && !!t.content && t.content !== t.title
}

/** 展开/收起一条：返回新的集合（不改入参，便于 React 状态更新与单测）。 */
export function toggleExpanded(set: ReadonlySet<string>, key: string): Set<string> {
  const next = new Set(set)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  return next
}

// ---------------- 市场热度 / 成交额 ----------------

/** Go data.MarketEmotion 中本组件用到的字段。 */
export interface StatsIn {
  /** 市场热度 0-100（源给的是字符串度数） */
  heat: number | null
  /** 两市成交额：源已是带单位的字符串（如 1.23 万亿），原样展示 */
  turnover: string | null
  /** 成交额较上一交易日同刻变化，如 +1234.56亿；原样展示 */
  turnoverChange: string | null
  up: number | null
  down: number | null
  limitUp: number | null
  limitDown: number | null
}

export function statsFrom(raw: unknown): StatsIn {
  const r = (raw ?? {}) as Record<string, unknown>
  const dis = (r.up_down_dis ?? {}) as Record<string, unknown>
  return {
    heat: sourceNum(r.market_degree),
    turnover: str(r.shsz_balance) || null,
    turnoverChange: str(r.shsz_balance_change_px) || null,
    // 家数是 Go 的 int：字段在就是真实值（0 也是真实 0），字段缺才是未知
    up: sourceNum(dis.rise_num),
    down: sourceNum(dis.fall_num),
    limitUp: sourceNum(dis.up_num),
    limitDown: sourceNum(dis.down_num),
  }
}

// ---------------- 全球股指跑马灯 ----------------

/** 区域顺序与复盘版 handleGlobalIndexes 取数顺序一致（common → asia → america）。 */
const AREAS: readonly [string, string][] = [
  ['common', '重点关注'],
  ['asia', '亚洲'],
  ['america', '美洲'],
  ['europe', '欧洲'],
  ['other', '其他'],
]

export interface MarqueeIn {
  name: string
  code: string
  /** 最新点位；源给非数字时为 null */
  lastPx: number | null
  /** 涨跌幅（百分数，源原样） */
  changePct: number | null
  /** open / close / 空 */
  state: string | null
  area: string
}

/** GlobalStockIndexes 的返回是 {common:[…], asia:[…], …}，每项 {name, code, zxj, zdf, state}。 */
export function marqueeFrom(raw: unknown): MarqueeIn[] {
  if (!raw || typeof raw !== 'object') return []
  const resp = raw as Record<string, unknown>
  const out: MarqueeIn[] = []
  const seen = new Set<string>()
  for (const [key, area] of AREAS) {
    const list = resp[key]
    if (!Array.isArray(list)) continue
    for (const item of list) {
      if (!item || typeof item !== 'object') continue
      const row = item as Record<string, unknown>
      const code = str(row.code)
      const name = str(row.name) || code
      if (!name) continue
      const id = code || name
      if (seen.has(id)) continue
      seen.add(id)
      out.push({
        name,
        code,
        lastPx: sourceNum(row.zxj),
        changePct: sourceNum(row.zdf),
        state: str(row.state) || null,
        area,
      })
    }
  }
  return out
}

// ---------------- A 股四大指数卡 ----------------

/** 复盘版固定这四张（AnalyzeMartket.vue aShareIndexNames），顺序不动。 */
export const CARD_NAMES = ['上证指数', '深证成指', '创业板指', '科创50'] as const

export interface IndexCardIn {
  name: string
  lastPx: number | null
  /** 涨跌幅（百分数）：Go 的 change 是小数（0.0152 = 1.52%），这里已乘 100 */
  changePct: number | null
  /** 这一路点位与涨幅是否取到；false 时视图写「—」并说明缺失 */
  found: boolean
}

/** GetIndexQuotes 的返回项：{secu_code, secu_name, last_px, change(小数), change_px}。
 *  匹配规则同复盘版：完全同名，或一方是另一方的前缀（「科创50」与「科创50指数」）。 */
export function indexCards(raw: unknown): IndexCardIn[] {
  const list = Array.isArray(raw) ? raw.filter(i => i && typeof i === 'object') as Record<string, unknown>[] : []
  return CARD_NAMES.map(name => {
    const hit = list.find(q => {
      const n = str(q.secu_name)
      return n === name || (!!n && (n.startsWith(name) || name.startsWith(n)))
    })
    const px = sourceNum(hit?.last_px)
    const ch = sourceNum(hit?.change)
    return {
      name,
      lastPx: px,
      // 小数 ×100 会带出 0.42000000000000004 这类尾数；包与界面都只到两位，先收干净
      changePct: ch == null ? null : Math.round(ch * 100 * 1e4) / 1e4,
      found: !!hit && px != null,
    }
  })
}

// ---------------- 新条目入列不跳滚动 ----------------

/**
 * 传前同一条锚点条目在内容坐标里的位置 → 传后它应该保持的 scrollTop。
 *
 * 新条目插在列表顶部时浏览器不动 scrollTop，用户眼前的内容就整体往下窜。「不跳滚动」的做法是：
 * 记住当前视口最上面那条的位置 prevTop，DOM 更新后量到它的新位置 nextTop，把 scrollTop 补上差值。
 * 任一边量不到（第一次渲染、那条被截掉）就不动，返回原值。
 */
export function anchorShift(scrollTop: number, prevTop: number | null, nextTop: number | null): number {
  if (prevTop == null || nextTop == null) return scrollTop
  const next = scrollTop + (nextTop - prevTop)
  return next < 0 ? 0 : next
}

// ---------------- 数据包 ----------------

/** 交给模型的单位说明：屏幕上看到的数与包里一致，单位只在这里写一次。 */
export const UNITS = {
  heat: '市场热度 0-100',
  turnover: '源给的带单位字符串（如 1.23万亿）',
  turnover_change: '源给的带单位字符串（如 +1234.56亿），空串表示源没给',
  index_last_px: '点',
  change_pct: '百分数（0.53 表示 +0.53%）',
  time: '源给的时刻 HH:MM:SS',
} as const
