import {policyQuery} from '../../core/policyArchive'
import {policySnapshot} from './policyProjection'
import type {PanelInstance} from '../../core/appState'
import {definePanel, type PacketStatus, type Snapshot} from '../../core/panels'
import {packetStatus} from '../../core/feed'
import {SOURCES, UNITS} from './model'
import {peekEmotion, peekGlobal, peekQuotes, peekTelegraph} from './projection'
import {NewsView} from './NewsView'

const PROJECTION =
  'go-stock GlobalStockIndexes · GetMarketEmotion · GetIndexQuotes · ReFleshTelegraphList(财联社电报/新浪财经/外媒)'

/** 一列快讯交给模型的样子：屏幕上能看到的字段都在，展开正文也带上（模型读的是全文）。
 *  键名与 Go models.Telegraph 同义，时间和日期分开写：源只给时刻时不补本机日期。 */
function columnPacket(source: string) {
  const f = peekTelegraph(source as (typeof SOURCES)[number])
  if (f.data == null) return null
  return f.data.map(t => ({
    time: t.time,
    date: t.date,
    title: t.title,
    content: t.content || null,
    is_red: t.isRed,
    subjects: t.subjects,
    stocks: t.stocks,
    url: t.url,
  }))
}

/** 交给模型的 data（卡面第 2 条）：as_of / fetched_at 在包外层，这里只放四路数据与单位。
 *  取不到的列写 null 并在 errors[来源] 里说明；空数组表示这一来源真的没有快讯，两者不互换。 */
function newsPacket() {
  const columns: Record<string, unknown> = {}
  for (const s of SOURCES) {
    columns[s] = columnPacket(s)
  }
  const g = peekGlobal().data
  const e = peekEmotion().data
  const q = peekQuotes().data
  if (g == null && e == null && q == null && Object.values(columns).every(c => c == null)) return null
  return {
    units: UNITS,
    indices: g?.map(i => ({
      name: i.name,
      code: i.code,
      area: i.area,
      last_px: i.lastPx,
      change_pct: i.changePct,
      state: i.state,
    })) ?? null,
    stats: e
      ? {
          heat: e.heat,
          turnover: e.turnover,
          turnover_change: e.turnoverChange,
          up: e.up,
          down: e.down,
          limit_up: e.limitUp,
          limit_down: e.limitDown,
        }
      : null,
    share_indices: q?.map(c => ({name: c.name, last_px: c.lastPx, change_pct: c.changePct, found: c.found})) ?? null,
    columns,
  }
}

export const newsPanel = definePanel({
  type: 'news',
  title: '市场快讯',
  description: '全球股指跑马灯 · 市场热度/成交额 · 四大指数 · 三列快讯 · 政策归档（日期、来源、关键词、分页）',
  keywords: 'kuaixun zixun news 市场快讯 资讯 政策 归档 电报 财联社 新浪 外媒',
  group: '资讯',
  // 全市场资讯：不跟组内标的（同涨跌分布/榜单，R-WB-116 由组件自己声明）
  headerSymbol: false,
  projection: PROJECTION,
  snapshot(_panel?: PanelInstance): Snapshot {
    if (_panel?.params?.newsMode === 'policy') return policySnapshot(policyQuery(_panel.params))
    const fs = [
      peekGlobal(), peekEmotion(), peekQuotes(),
      ...SOURCES.map(s => peekTelegraph(s)),
    ]
    const errors: Record<string, string> = {}
    if (fs[0].error) errors['全球指数'] = fs[0].error
    if (fs[1].error) errors['市场情绪'] = fs[1].error
    if (fs[2].error) errors['四大指数'] = fs[2].error
    SOURCES.forEach((s, i) => {
      const err = fs[3 + i].error
      if (err) errors[s] = err
    })

    const data = newsPacket()
    const hasData = data != null
    const qs = fs.map(f => f.quality)
    const available = fs.filter(f => f.data !== null)
    // 空：四路都成功，但三列快讯、全球指数、四大指数、市场热度全都真的没有条目
    // （热度对象在但每项都没给，与「源没给热度」同义；0 是真实值，不算没给）
    const statsEmpty = data?.stats == null || Object.values(data.stats).every(v => v == null)
    const empty = data != null
      && Object.values(data.columns).every(c => Array.isArray(c) && c.length === 0)
      && data.indices?.length === 0
      && data.share_indices?.every(c => !c.found)
      && statsEmpty
    let status: PacketStatus
    if (qs.every(q => q === 'ok')) status = packetStatus('ok', hasData, empty)
    else if (hasData && available.every(f => f.quality === 'error')) status = 'stale'
    else if (hasData) status = 'partial'
    else status = 'unavailable'

    const notes: string[] = []
    for (const [k, v] of Object.entries(errors)) notes.push(`${k}未更新：${v}`)
    const missing = fs.find(f => f.quality === 'loading' && !f.data)
    if (missing && hasData) notes.push('还有一路正在取数')
    SOURCES.forEach((source, i) => {
      const column = fs[3 + i]
      if (column.quality === 'error' && column.data !== null) notes.push(source + '显示上次快讯')
    })
    // C05：四路接口都只回数据、不回来源字段；三列快讯各自的来源就在 data.columns 的键名上（财联社电报 / 新浪财经 / 外媒）
    notes.push('源未记来源：四路接口只回数据，不回来源（三列快讯的来源见 data.columns 的键名）')

    const fetchedAt = fs.map(f => f.fetchedAt).filter(Boolean).sort().pop() ?? null
    return {
      type: 'news',
      source: 'live',
      projection: PROJECTION,
      params: {},
      // 四路源都不给行情时点（只有快讯自带时刻），as_of 恒为 null；fetched_at 是取数时刻
      asOf: null,
      fetchedAt,
      status,
      errors,
      provider: null,
      note: notes.join('；'),
      data,
    }
  },
  commands: ['panel.setParams', 'canvas.removePanel', 'ai.ref.add'],
  // 内容块清单（规范 v2.1 §7.2）：跑马灯 / 统计与指数卡 / 三列快讯；窄容器由容器查询把三列并成一列，
  // 不用横向滚动条兜（R-WB-126 口径）。
  blocks: [
    {id: 'marquee', minW: 200, minH: 26},
    {id: 'stats', minW: 240, minH: 40},
    {id: 'columns', minW: 160, minH: 120},
  ],
  minPxW: 200,
  minPxH: 160,
  defaultW: 8,
  defaultH: 12,
  View: NewsView,
})
