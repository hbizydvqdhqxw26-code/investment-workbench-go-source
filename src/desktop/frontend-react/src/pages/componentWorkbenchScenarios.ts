import {app, blankLinks} from '../core/appState'
import {setWorkbenchBackend} from '../core/backend'
import type {BKConstituentsPacket, BoardRankResult, KLineSourceResult, LhbDailySummary, LongTigerRankData, PoolSnapshot} from '../core/backend'
import {resetSampleFeeds} from '../core/feed'
import {mockBackend, setMockSampleTime} from '../core/mockBackend'
import {canonicalDaily, hash, rng} from '../core/mockDaily'
import {aggregateBars, mockKltOf} from '../core/mockKlt'
import type {KLineBar} from '../core/backend'
import {realSampleKline} from '../panels/klineTemplate/sampleRealQuotes'
import {fetchLiveKline} from '../panels/superchartShowroom/liveMarketApi'
import {minuteArchive, replayMinuteBackend} from './sampleMarketArchive/replay'

// 开发态组件样板台的样例状态驱动器：
//  - 七块业务面板（分时、涨停池、板块成分股 + 期货日线、板块榜单、行情排行、龙虎榜）共用 mockBackend 同一份 2026-11-06 证券快照；
//  - 支持「真实实时行情」模式（仅开发态浏览器直连真实 A 股日/周/月/分钟 K 线与全市场搜股），以及异常场景注入。

export type SampleScenario = 'live' | 'archive' | 'ok' | 'stale' | 'partial' | 'empty' | 'unavailable'

export interface ScenarioSpec {
  id: SampleScenario
  label: string
  summary: string
}

export const SAMPLE_SCENARIOS: readonly ScenarioSpec[] = [
  {
    id: 'live',
    label: '真实实时行情',
    summary: '浏览器开发态直连真实 A 股日/周/月/分钟 K 线（前/后/不复权含换手与成交额）及全市场实时搜股与最新报价。',
  },
  {
    id: 'archive',
    label: '真实分时回放',
    summary: `${minuteArchive.stock.name} · ${minuteArchive.date} · 腾讯收盘归档。板块价格分时缺档时明确提示。`,
  },
  {
    id: 'ok',
    label: '正常（含缺值对照）',
    summary: '行情列表使用 2026-11-06 样例快照，含真实 0 与未知「—」对照。标准 K 线读取截至 2026-11-05 的固定归档。',
  },
  {
    id: 'stale',
    label: '刷新失败·留旧图/旧表',
    summary: '已有 2026-11-06 快照后本轮刷新失败：七块面板顶部统一标「旧数据 · 时点」，K 线/分时与表格零遮挡可读。',
  },
  {
    id: 'partial',
    label: '部分缺失·缺来源',
    summary: '涨停池缺炸板子池，板块榜与涨停池缺来源。成分股缺第 2、3 页，分时仅上午半场，K 线缺成交额、换手率及成交均价。',
  },
  {
    id: 'empty',
    label: '源确认真实空',
    summary: '源正常返回 0 条记录（0 根期货日线、0 个板块、0 行排行、0 条龙虎榜、0 家涨停）：统一中性表达，不标警示色。',
  },
  {
    id: 'unavailable',
    label: '首次未取到',
    summary: '清掉本地缓存后模拟首取失败：七块面板统一走无缓存错误态与容器头自动重试进度，页脚标「未取到」，不画空表或 0。',
  },
]

export const SAMPLE_LAYOUT_ID = 'dev-component-sample'
const SAMPLE_AT = '2026-11-06 15:00:05'
export const SAMPLE_PANEL_IDS = {
  kline: 'sample-kline',
  pool: 'sample-pool',
  minute: 'sample-minute',
  constituents: 'sample-constituents',
  futures: 'sample-futures',
  board: 'sample-board',
  ranking: 'sample-ranking',
  lhb: 'sample-lhb',
  markettemp: 'sample-markettemp',
  breadth: 'sample-breadth',
  sentiment: 'sample-sentiment',
  orderbook: 'sample-orderbook',
  ladder: 'sample-ladder',
  fundflow: 'sample-fundflow',
  flowbars: 'sample-flowbars',
  anomaly: 'sample-anomaly',
} as const

export const SAMPLE_SYMBOLS = [
  {code: 'sz001330', name: '博纳影业', tag: '真实420日线 · 含共振突破/连板/WMA5堆量/大鱼叠柱'},
  {code: 'sz300750', name: '宁德时代', tag: '真实420日线 · 低换手大盘对照（看CYS13）'},
  {code: 'sz000656', name: '金科股份', tag: '真实420日线 · 震荡启动/WMA5退坡对照'},
  {code: 'sh600519', name: '贵州茅台', tag: '真实420日线 · 高价蓝筹对照'},
  {code: 'sh688256', name: '寒武纪', tag: '1,524.00 / +20.00% · 带盘中异动点'},
  {code: 'sz300308', name: '中际旭创', tag: '模拟分时 · 可手动叠加光模块'},
  {code: 'sh113050', name: '南银转债', tag: '可转债缺昨收（涨幅 —）'},
  {code: 'sh000001', name: '上证指数', tag: '指数无均价'},
] as const

export const SAMPLE_SECTORS = [
  {bk: 'BK1042', name: '电池', hint: '含宁德时代/汇川技术/比亚迪，常规涨跌结构'},
  {bk: 'BK1000', name: '半导体', hint: '含寒武纪/中际旭创/中芯国际，常规涨跌结构'},
  {bk: 'BK9001', name: '分化样例板块', hint: '16 只已知涨幅中 11 只下跌 + 2 只涨停（触发分化警示）'},
] as const

const originals = {
  GetPoolSnapshot: mockBackend.GetPoolSnapshot!.bind(mockBackend),
  GetBKConstituentsPacket: mockBackend.GetBKConstituentsPacket!.bind(mockBackend),
  GetMinuteSparks: mockBackend.GetMinuteSparks!.bind(mockBackend),
  GetGlobalIndexTrend: mockBackend.GetGlobalIndexTrend.bind(mockBackend),
  GetTdxMinuteTimeData: mockBackend.GetTdxMinuteTimeData.bind(mockBackend),
  GetBoardRank: mockBackend.GetBoardRank.bind(mockBackend),
  GetSectorAnchors: mockBackend.GetSectorAnchors.bind(mockBackend),
  LongTigerRank: mockBackend.LongTigerRank.bind(mockBackend),
  GetLhbDailySummary: mockBackend.GetLhbDailySummary.bind(mockBackend),
  ReadFuturesDaily: mockBackend.ReadFuturesDaily!.bind(mockBackend),
  GetStockKLineWithFallback: mockBackend.GetStockKLineWithFallback.bind(mockBackend),
  GetMoneyRankSina: mockBackend.GetMoneyRankSina.bind(mockBackend),
  GetStockChanges: mockBackend.GetStockChanges.bind(mockBackend),
}

const SAMPLE_TARGETS: Record<string, number> = {
  sz300750: 295.2,
  sz300308: 453.6,
  sh688256: 1524.0,
  sh600519: 1597.2,
  sh113050: 128.34,
  sh000001: 3968.52,
}

function setWindowFlags(opts: {
  fail?: string[]
  minuteFail?: string[]
  poolErr?: string[]
  rankMode?: string | null
  futuresMode?: string | null
  klineTplMode?: 'stale' | 'partial' | 'empty' | 'unavailable' | null
}) {
  const w = window as unknown as {
    __wbFail?: string[]
    __wbMinuteFail?: string[]
    __wbPoolErr?: string[]
    __wbRankMode?: string | null
    __wbFuturesMode?: string | null
    __wbKlineTplMode?: 'stale' | 'partial' | 'empty' | 'unavailable' | null
  }
  w.__wbFail = opts.fail ?? []
  w.__wbMinuteFail = opts.minuteFail ?? []
  w.__wbPoolErr = opts.poolErr ?? []
  w.__wbRankMode = opts.rankMode ?? null
  w.__wbFuturesMode = opts.futuresMode ?? null
  w.__wbKlineTplMode = opts.klineTplMode ?? null
}

/** 分化阈值样例（BK9001）：直接复用 mockBackend 同一套个股价格与涨幅，仅把末行设为涨幅未知以对照「未知不计入平盘」。 */
async function divergedSectorPacket(): Promise<BKConstituentsPacket> {
  const base = await originals.GetBKConstituentsPacket('BK9001')
  const rawRows = base.data?.rows ?? []
  const rows = rawRows.map((r, idx) =>
    idx === rawRows.length - 1 ? {...r, change_pct: null, change: null} : r,
  )
  return {
    ...base,
    provider: '东财 push2 clist',
    note: '样板分化阈值样例：共用同日个股报价，16 只已知涨幅中 11 只下跌（69%），2 只涨停撑涨幅，1 只涨幅缺失。',
    data: {source_total: rows.length, fetched: rows.length, failed_pages: [], rows},
  }
}

/** 样板台分钟线生成器：基于该股末段真实日线拆出标准 A 股交易时段（09:30–11:30 / 13:00–15:00）分钟 K，方便验收多周期切换。 */
function buildMockMinuteBars(daily: KLineBar[], code: string, stepMin: number, limit: number): KLineBar[] {
  const clocks: string[] = []
  const pushSession = (startMin: number, endMin: number) => {
    for (let m = startMin + stepMin; m <= endMin; m += stepMin) {
      const hh = String(Math.floor(m / 60)).padStart(2, '0')
      const mm = String(m % 60).padStart(2, '0')
      clocks.push(`${hh}:${mm}`)
    }
  }
  pushSession(9 * 60 + 30, 11 * 60 + 30)
  pushSession(13 * 60, 15 * 60)

  const barsPerDay = clocks.length
  const daysNeeded = Math.min(daily.length, Math.max(2, Math.ceil(limit / barsPerDay) + 1))
  const slice = daily.slice(-daysNeeded)
  const dp = /^(sh|sz)(5|15|16|11|12)/.test(code.toLowerCase()) ? 3 : 2
  const r = rng(hash(`${code}:m${stepMin}`))
  const out: KLineBar[] = []
  let prevClose = Number(slice[0]?.open ?? 10)

  for (const d of slice) {
    const oDay = Number(d.open)
    const cDay = Number(d.close)
    const hDay = Number(d.high)
    const lDay = Number(d.low)
    const volDay = Number(d.volume) || 100000
    const turnDay = Number(d.turnoverRate) || 2
    let cur = oDay
    for (let i = 0; i < barsPerDay; i++) {
      const remain = barsPerDay - i
      const targetStep = (cDay - cur) / remain
      const jitter = (r() - 0.5) * Math.max(0.002 * oDay, (hDay - lDay) * 0.25)
      const open = cur
      const close = i === barsPerDay - 1 ? cDay : Math.min(hDay, Math.max(lDay, cur + targetStep + jitter))
      const high = Math.min(hDay, Math.max(open, close) * (1 + r() * 0.003))
      const low = Math.max(lDay, Math.min(open, close) * (1 - r() * 0.003))
      const vWeight = i === 0 || i === barsPerDay - 1 ? 1.8 : 0.7 + r() * 0.7
      const vol = Math.max(10, Math.round((volDay / barsPerDay) * vWeight))
      const pct = prevClose > 0 ? ((close / prevClose - 1) * 100).toFixed(2) : ''
      const amp = prevClose > 0 ? (((high - low) / prevClose) * 100).toFixed(2) : ''
      out.push({
        day: `${d.day} ${clocks[i]}`,
        open: open.toFixed(dp),
        high: high.toFixed(dp),
        low: low.toFixed(dp),
        close: close.toFixed(dp),
        volume: String(vol),
        amount: String(Math.round(vol * close * 100)),
        changePercent: pct,
        changeValue: (close - prevClose).toFixed(dp),
        amplitude: amp,
        turnoverRate: ((turnDay / barsPerDay) * vWeight).toFixed(2),
      })
      prevClose = close
      cur = close
    }
  }
  return out.slice(-limit)
}

/** 样板台演示缩放，仅供有档案标的的后复权和缺档案标的的复权演示。 */
function applyMockAdjust(bars: KLineBar[], adjust: string): KLineBar[] {
  if (adjust === 'qfq' || !bars.length) return bars
  const factor = adjust === 'hfq' ? 1.48 : 1.0
  const dp = /\.\d{3}$/.test(bars[0].open) ? 3 : 2
  return bars.map((b, i) => {
    // 不复权在倒数第 90 根处模拟一次 10 派 3 除息的小幅价差，便于肉眼验证切换生效
    const s = adjust === 'none' ? (i < bars.length - 90 ? 1.03 : 1.0) : factor
    return {
      ...b,
      open: (Number(b.open) * s).toFixed(dp),
      high: (Number(b.high) * s).toFixed(dp),
      low: (Number(b.low) * s).toFixed(dp),
      close: (Number(b.close) * s).toFixed(dp),
      avgPrice: undefined,
    }
  })
}

function restoreBaseOriginals() {
  setWorkbenchBackend(null)
  setWindowFlags({})
  setMockSampleTime(SAMPLE_AT)
  mockBackend.GetPoolSnapshot = originals.GetPoolSnapshot
  mockBackend.GetMinuteSparks = originals.GetMinuteSparks
  mockBackend.GetGlobalIndexTrend = originals.GetGlobalIndexTrend
  mockBackend.GetTdxMinuteTimeData = originals.GetTdxMinuteTimeData
  mockBackend.GetBoardRank = originals.GetBoardRank
  mockBackend.GetSectorAnchors = originals.GetSectorAnchors
  mockBackend.LongTigerRank = originals.LongTigerRank
  mockBackend.GetLhbDailySummary = originals.GetLhbDailySummary
  mockBackend.ReadFuturesDaily = originals.ReadFuturesDaily
  // 固定档案覆盖博纳、宁德、金科、茅台，日线附带指标预热历史。
  // 周月由同一日线聚合。分钟、演示复权和缺档案标的均明确标注来源。
  mockBackend.GetStockKLineWithFallback = async (code, name, klt, limit, adjust): Promise<KLineSourceResult | null> => {
    const n = Math.max(1, Math.min(limit || 250, 1000))
    const kltStr = String(klt ?? '101').trim()
    const isMin = ['1', '5', '15', '30', '60'].includes(kltStr)
    const reqAdj = adjust === 'hfq' || adjust === 'none' ? adjust : 'qfq'
    const real = realSampleKline(code, isMin || reqAdj === 'none' ? 'none' : 'qfq')
    const target = SAMPLE_TARGETS[code.toLowerCase()] ?? (10 + (hash(code) % 4000) / 100)
    if (isMin) {
      // 归档已是手，规范模拟日线是股。合成分钟线统一传手。
      const baseDaily = real ?? canonicalDaily(code, target).slice(-30).map(bar => ({
        ...bar,
        volume: String(Number(bar.volume) / 100),
      }))
      return {
        source: 'sample-minute-simulated',
        adjustment: 'none',
        data: buildMockMinuteBars(baseDaily, code, Number(kltStr), Math.min(n, 240)),
      }
    }
    const p = mockKltOf(kltStr)
    if (real) {
      const adjSeries = reqAdj === 'hfq' ? applyMockAdjust(real, reqAdj) : real
      const series = p === '101' ? adjSeries.slice(-n) : aggregateBars(adjSeries, p).slice(-n)
      return {
        source: reqAdj === 'hfq' ? 'sample-adjust-simulated' : 'sample-aligned',
        adjustment: reqAdj as KLineSourceResult['adjustment'],
        data: series,
      }
    }
    if (n <= 250 && reqAdj === 'qfq') {
      const base = await originals.GetStockKLineWithFallback(code, name, klt, n, adjust)
      return base ? {...base, source: 'mock', adjustment: 'qfq'} : base
    }
    const all = applyMockAdjust(canonicalDaily(code, target), reqAdj)
    const series = p === '101' ? all.slice(-n) : aggregateBars(all, p).slice(-n)
    return {source: 'mock', adjustment: reqAdj as KLineSourceResult['adjustment'], data: series}
  }
  mockBackend.GetBKConstituentsPacket = async bkCode => {
    if (String(bkCode).toUpperCase() === 'BK9001') {
      return divergedSectorPacket()
    }
    return originals.GetBKConstituentsPacket(bkCode)
  }
  mockBackend.GetMoneyRankSina = async sort => {
    const rows = await originals.GetMoneyRankSina(sort)
    const enriched = rows.map(raw => {
      const sym = String(raw.symbol ?? '')
      const net = Number(raw.netamount ?? 0)
      const amt = Math.max(1, Number(raw.amount ?? 1))
      if (!sym || !Number.isFinite(net) || net === 0) return raw
      const bucket = hash(`wb-battle:${sym}`) % 5
      // 约 40% 模拟「主力吸筹/散户卖出（筹码集中）」，20% 模拟「主力派发/散户接盘」
      if (net > 0 && (bucket === 0 || bucket === 1)) {
        const r0 = Math.round(net * 1.38)
        const r3 = net - r0
        return {...raw, r0_net: r0, r0_ratio: +(r0 / amt).toFixed(6), r3_net: r3}
      }
      if (bucket === 2) {
        const r0 = -Math.round(Math.max(Math.abs(net), amt * 0.03) * 1.25)
        const r3 = net - r0
        return {...raw, r0_net: r0, r0_ratio: +(r0 / amt).toFixed(6), r3_net: r3}
      }
      return raw
    })
    if (sort === 'r0_net' || sort === 'r3_net') {
      enriched.sort((a, b) => Number(b[sort] ?? 0) - Number(a[sort] ?? 0))
    }
    return enriched
  }
  mockBackend.GetStockChanges = async (changeTypes, pageIndex, pageSize) => {
    const base = await originals.GetStockChanges(changeTypes, pageIndex, pageSize)
    if (!base) return null
    // 样板台补充 2 组真实形态的 5 分钟同行业多股共振（多头半导体 4 只 + 空头化学制品 3 只），代码与 ANOMALY_ITEMS 同口径 6 位去重
    const clusterSeeds = [
      {time: '14:51:42', code: '688256', name: '寒武纪', market: 1, changeType: 8201, typeName: '火箭发射', volume: 9600, price: 1524.0, changeRate: 20.0, amount: 14600000, industry: '半导体', concept: '国产算力'},
      {time: '14:51:28', code: '688981', name: '中芯国际', market: 1, changeType: 8193, typeName: '大笔买入', volume: 42000, price: 96.4, changeRate: 6.85, amount: 40480000, industry: '半导体', concept: '国产算力'},
      {time: '14:51:15', code: '603501', name: '韦尔股份', market: 1, changeType: 64, typeName: '有大买盘', volume: 18500, price: 105.2, changeRate: 4.62, amount: 19460000, industry: '半导体', concept: 'CIS芯片'},
      {time: '14:51:05', code: '600584', name: '长电科技', market: 1, changeType: 8202, typeName: '快速反弹', volume: 31000, price: 41.8, changeRate: 3.4, amount: 12950000, industry: '半导体', concept: '先进封装'},
      {time: '14:49:44', code: '300727', name: '润禾材料', market: 0, changeType: 8216, typeName: '60日大幅下跌', volume: 22000, price: 29.4, changeRate: -7.55, amount: 6468000, industry: '化学制品', concept: '有机硅'},
      {time: '14:49:29', code: '301538', name: '骏鼎达', market: 0, changeType: 8216, typeName: '60日大幅下跌', volume: 11200, price: 78.6, changeRate: -7.06, amount: 8803000, industry: '化学制品', concept: '高分子材料'},
      {time: '14:49:12', code: '002549', name: '凯美特气', market: 0, changeType: 8203, typeName: '高台跳水', volume: 48000, price: 6.92, changeRate: -7.0, amount: 3321000, industry: '化学制品', concept: '电子特气'},
    ]
    const pick = new Set(changeTypes ?? [])
    const matched = pick.size ? clusterSeeds.filter(it => pick.has(it.changeType)) : clusterSeeds
    const existing = base.data ?? []
    const seen = new Set(existing.map(it => `${it.time}|${it.code}|${it.changeType}`))
    const merged = [...existing, ...matched.filter(it => !seen.has(`${it.time}|${it.code}|${it.changeType}`))]
      .sort((a, b) => String(b.time ?? '').localeCompare(String(a.time ?? '')))
    const limit = Math.max(1, Math.floor(pageSize) || 50)
    return {...base, totalCount: merged.length, data: merged.slice(0, limit)}
  }
}

/** 初始化样板台专属布局与七块真实面板实例（不启动 localStorage 自动存档，不污染用户桌面布局）。 */
export function initSampleWorkbenchState() {
  restoreBaseOriginals()
  resetSampleFeeds()
  const links = blankLinks()
  links['1'] = {
    symbol: {code: 'sz300750', name: '宁德时代', type: 'stock'},
    sector: {bk: 'BK1042', name: '电池'},
  }
  app.set(s => ({
    ...s,
    activeLayout: SAMPLE_LAYOUT_ID,
    layouts: [
      {
        id: SAMPLE_LAYOUT_ID,
        title: '组件样板台',
        items: [
          {i: SAMPLE_PANEL_IDS.kline, x: 0, y: 0, w: 8, h: 18},
          {i: SAMPLE_PANEL_IDS.pool, x: 0, y: 0, w: 4, h: 16},
          {i: SAMPLE_PANEL_IDS.minute, x: 4, y: 0, w: 4, h: 16},
          {i: SAMPLE_PANEL_IDS.constituents, x: 8, y: 0, w: 4, h: 16},
          {i: SAMPLE_PANEL_IDS.futures, x: 0, y: 16, w: 6, h: 14},
          {i: SAMPLE_PANEL_IDS.board, x: 6, y: 16, w: 6, h: 14},
          {i: SAMPLE_PANEL_IDS.ranking, x: 0, y: 30, w: 6, h: 14},
          {i: SAMPLE_PANEL_IDS.lhb, x: 6, y: 30, w: 6, h: 14},
          {i: SAMPLE_PANEL_IDS.markettemp, x: 0, y: 44, w: 4, h: 16},
          {i: SAMPLE_PANEL_IDS.breadth, x: 4, y: 44, w: 4, h: 16},
          {i: SAMPLE_PANEL_IDS.sentiment, x: 8, y: 44, w: 4, h: 16},
          {i: SAMPLE_PANEL_IDS.orderbook, x: 0, y: 60, w: 4, h: 16},
          {i: SAMPLE_PANEL_IDS.ladder, x: 4, y: 60, w: 8, h: 16},
          {i: SAMPLE_PANEL_IDS.fundflow, x: 0, y: 76, w: 8, h: 16},
          {i: SAMPLE_PANEL_IDS.flowbars, x: 8, y: 76, w: 4, h: 16},
          {i: SAMPLE_PANEL_IDS.anomaly, x: 0, y: 92, w: 8, h: 16},
        ],
        links,
      },
    ],
    panels: {
      [SAMPLE_PANEL_IDS.kline]: {
        id: SAMPLE_PANEL_IDS.kline,
        type: 'klineTemplate',
        link: '1',
        params: {klt: '101', adjust: 'qfq', preset: 'classic'},
      },
      [SAMPLE_PANEL_IDS.pool]: {
        id: SAMPLE_PANEL_IDS.pool,
        type: 'ztPool',
        link: '1',
        params: {pool: 'zt', view: 'list'},
      },
      [SAMPLE_PANEL_IDS.minute]: {
        id: SAMPLE_PANEL_IDS.minute,
        type: 'minute',
        link: '1',
        params: {},
      },
      [SAMPLE_PANEL_IDS.constituents]: {
        id: SAMPLE_PANEL_IDS.constituents,
        type: 'constituents',
        link: '1',
        params: {view: 'overlay', sortKey: 'changePercent'},
      },
      [SAMPLE_PANEL_IDS.futures]: {
        id: SAMPLE_PANEL_IDS.futures,
        type: 'futures',
        link: '1',
        params: {symbol: 'IF0'},
      },
      [SAMPLE_PANEL_IDS.board]: {
        id: SAMPLE_PANEL_IDS.board,
        type: 'board',
        link: '1',
        params: {tab: 'rank', board: 'industry'},
      },
      [SAMPLE_PANEL_IDS.ranking]: {
        id: SAMPLE_PANEL_IDS.ranking,
        type: 'ranking',
        link: '1',
        params: {field: 'change_pct', asc: false},
      },
      [SAMPLE_PANEL_IDS.lhb]: {
        id: SAMPLE_PANEL_IDS.lhb,
        type: 'lhb',
        link: '1',
        params: {date: '2026-11-06', sort: 'net'},
      },
      [SAMPLE_PANEL_IDS.markettemp]: {
        id: SAMPLE_PANEL_IDS.markettemp,
        type: 'markettemp',
        link: '1',
        params: {index: 'sh000001'},
      },
      [SAMPLE_PANEL_IDS.breadth]: {
        id: SAMPLE_PANEL_IDS.breadth,
        type: 'breadth',
        link: 'none',
        params: {},
      },
      [SAMPLE_PANEL_IDS.sentiment]: {
        id: SAMPLE_PANEL_IDS.sentiment,
        type: 'sentiment',
        link: 'none',
        params: {},
      },
      [SAMPLE_PANEL_IDS.orderbook]: {
        id: SAMPLE_PANEL_IDS.orderbook,
        type: 'orderbook',
        link: '1',
        params: {},
      },
      [SAMPLE_PANEL_IDS.ladder]: {
        id: SAMPLE_PANEL_IDS.ladder,
        type: 'ladder',
        link: '1',
        params: {},
      },
      [SAMPLE_PANEL_IDS.fundflow]: {
        id: SAMPLE_PANEL_IDS.fundflow,
        type: 'fundflow',
        link: '1',
        params: {tab: 'industry'},
      },
      [SAMPLE_PANEL_IDS.flowbars]: {
        id: SAMPLE_PANEL_IDS.flowbars,
        type: 'flowbars',
        link: '1',
        params: {kind: 'industry'},
      },
      [SAMPLE_PANEL_IDS.anomaly]: {
        id: SAMPLE_PANEL_IDS.anomaly,
        type: 'anomaly',
        link: '1',
        params: {mode: 'rt', preset: 'all'},
      },
    },
  }))
}

const staleFixtureKeys = /^(?:klineTpl|minute|pool|constituents|cons-sparks|futures_daily|board-anchors|board|rank|lhb-rank|lhb-summary|markettrend|cls-anchors|breadth-overview|breadth-history|orderbook|ladder|fundflow|intraday:flowlines|anomaly:)/

export function applySampleScenario(scenario: SampleScenario): void {
  restoreBaseOriginals()

  if (scenario === 'live') {
    setWorkbenchBackend({
      ...mockBackend,
      kind: 'wails',
      GetStockKLineWithFallback: async (code, _name, klt, limit, adjust) => {
        const kltStr = String(klt ?? '101').trim()
        const reqAdj = adjust === 'hfq' || adjust === 'none' ? adjust : 'qfq'
        return fetchLiveKline(code, kltStr, reqAdj, Math.max(60, Math.min(limit || 420, 640)))
      },
    })
    resetSampleFeeds()
    return
  }

  if (scenario === 'archive') {
    setWorkbenchBackend(replayMinuteBackend(mockBackend))
    resetSampleFeeds()
    return
  }

  if (scenario === 'ok') {
    resetSampleFeeds()
    return
  }

  if (scenario === 'stale') {
    // 正常样本就是旧快照，首次打开或换标的也能直接拿到带时点的失败回包。
    setWindowFlags({rankMode: 'stale'})
    resetSampleFeeds(key => staleFixtureKeys.test(key))
    return
  }

  if (scenario === 'partial') {
    setWindowFlags({poolErr: ['ZB'], klineTplMode: 'partial'})
    mockBackend.GetPoolSnapshot = async d => {
      const snap = await originals.GetPoolSnapshot(d)
      return {...snap, layer: undefined, provider: undefined, fetched_at: ''}
    }
    mockBackend.GetBoardRank = async (boardType, sortBy, asc, limit) => {
      const base = await originals.GetBoardRank(boardType, sortBy, asc, limit)
      const kept = (base.rows ?? []).slice(0, 10)
      return {
        ...base,
        rows: kept,
        provider: undefined,
        error: '板块分页第 2 页超时（样板注入），当前仅展示前 10 个板块',
      } as BoardRankResult
    }
    mockBackend.ReadFuturesDaily = async code => {
      const raw = JSON.parse(await originals.ReadFuturesDaily(code)) as {code: string; bars: unknown[]}
      return JSON.stringify({code: raw.code, provider: '', bars: raw.bars})
    }
    const baseConstituents = mockBackend.GetBKConstituentsPacket!
    mockBackend.GetBKConstituentsPacket = async bkCode => {
      const base = await baseConstituents(bkCode)
      const all = base.data?.rows ?? []
      const kept = all.slice(0, Math.max(4, Math.ceil(all.length / 2))).map((r, i) =>
        i === 2 ? {...r, change_pct: null, pe: null} : r,
      )
      const sourceTotal = all.length + 12
      return {
        ...base,
        status: 'partial',
        errors: {page2: '第 2 页超时（样板注入）', page3: '第 3 页超时（样板注入）'},
        note: `部分分页未取到（失败页 2, 3），当前展示已取 ${kept.length} / ${sourceTotal} 只。`,
        data: {
          source_total: sourceTotal,
          fetched: kept.length,
          failed_pages: [2, 3],
          rows: kept,
        },
      }
    }
    mockBackend.GetMinuteSparks = async codes => {
      const base = await originals.GetMinuteSparks(codes)
      const items = base.items ?? []
      if (codes.length === 1) {
        return {...base, items: items.map(item => ({
          ...item,
          provider: '通达信',
          points: item.points?.filter(point => point.time <= '11:30') ?? [],
        }))}
      }
      const dropped = new Set(items.slice(1, 4).map(it => it.code))
      const errors: Record<string, string> = {}
      for (const code of dropped) errors[code] = '分时超时（样板注入）'
      return {...base, items: items.filter(it => !dropped.has(it.code)), errors}
    }
    resetSampleFeeds()
    return
  }

  if (scenario === 'empty') {
    setWindowFlags({rankMode: 'empty', futuresMode: 'empty', klineTplMode: 'empty'})
    const emptyPool: PoolSnapshot = {
      date: '20261106',
      fetched_at: '2026-11-06 09:26:00',
      layer: 'live',
      provider: 'eastmoney-push2ex',
      zt: [],
      zb: [],
      dt: [],
      yzt: [],
      counts: {
        zt: 0, zb: 0, dt: 0, yzt: 0,
        lian_ban: 0, seal_rate: 0, break_rate: 0, max_board: 0,
        y_rate: 0, y_avg_change: 0, y_red_rate: 0,
      },
      ladder: [],
      promotion: [],
      errors: {},
    }
    mockBackend.GetPoolSnapshot = async () => emptyPool
    mockBackend.GetBoardRank = async (boardType, sortBy, asc, limit) => ({
      type: boardType,
      sort: sortBy,
      asc,
      limit,
      total: 0,
      rows: [],
      provider: '东财 clist',
      as_of: '2026-11-06 09:26:00',
      as_of_from_rows: true,
      error: '',
    })
    mockBackend.GetSectorAnchors = async () => []
    mockBackend.LongTigerRank = async () => [] as LongTigerRankData[]
    mockBackend.GetLhbDailySummary = async d => ({
      date: d || '2026-11-06',
      stockCount: 0,
      hotMoneyActivities: [],
      institutionActions: [],
    } as LhbDailySummary)
    mockBackend.GetMinuteSparks = async codes => {
      const base = await originals.GetMinuteSparks(codes)
      return {...base, items: base.items?.map(item => ({...item, points: []})) ?? [], fetched_at: '2026-11-06 09:26:00'}
    }
    mockBackend.GetGlobalIndexTrend = async secid => {
      const base = await originals.GetGlobalIndexTrend(secid)
      return base ? {...base, items: []} : {code: secid, name: secid, preClose: 100, date: '2026-11-06', items: []}
    }
    mockBackend.GetTdxMinuteTimeData = async () => null
    mockBackend.GetBKConstituentsPacket = async bkCode => {
      const base = await originals.GetBKConstituentsPacket(bkCode)
      return {
        ...base,
        status: 'empty',
        errors: {},
        note: '源已正常响应，确认该板块当前成分股数为 0。',
        data: {source_total: 0, fetched: 0, failed_pages: [], rows: []},
      }
    }
    resetSampleFeeds()
    return
  }

  // scenario === 'unavailable'：清掉缓存后首取失败
  setWindowFlags({
    fail: ['futures', 'rank', 'board', 'lhb_rank', 'lhb_summary'],
    minuteFail: ['all'],
    klineTplMode: 'unavailable',
  })
  mockBackend.GetPoolSnapshot = () => Promise.reject(new Error('四池接口均未响应（样板首取失败注入）'))
  mockBackend.GetSectorAnchors = () => Promise.reject(new Error('财联社盘面异动未响应（样板首取失败注入）'))
  mockBackend.GetBKConstituentsPacket = async bkCode => ({
    layer: 'live',
    provider: '东财 push2 clist',
    projection: 'constituents',
    params: {code: bkCode},
    as_of: null,
    fetched_at: null,
    status: 'unavailable',
    errors: {fetch: '东财 clist 首请求连接失败（样板注入）'},
    note: '从未取到成分股数据包，data 保持 null。',
    units: {},
    data: null,
  })
  resetSampleFeeds()
}
