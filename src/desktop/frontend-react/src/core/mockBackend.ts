import {canonicalDaily, hash, rng} from './mockDaily'
import {aggregateBars, mockKltOf} from './mockKlt'
import {INDICATORS, type MetricPositionWire, type PrevMetricWire, type PrevMetricsWire} from './indicators'
import {SCREEN_PRESETS, screenPool} from './poolScreen'
import {
  deleteMockCustomIndicator,
  evalMockCustomIndicators,
  evalMockScreener,
  getMockDynamicBoardEvents,
  getMockDynamicBoardState,
  getMockScreenerCatalog,
  listMockCustomIndicators,
  mockDynamicBoards,
  runMockDynamicBoardTick,
  saveMockCustomIndicator,
  setMockDynamicBoards,
  studyMockScreener,
  proposeMockScreenDraft,
  validateMockCustomIndicatorDraft,
  validateMockDraft,
} from './mockScreener'
import type {MinuteSparksWire} from './minuteSparksWire'
import type {BoardFlowLinesWire, IntradayPulseRowWire, IntradayPulseWire} from './intradayWire'
import {localTradingPhase} from '../lib/tradingWindow'
import {boardForCode, normalizeCode} from '../lib/contract'
import {MOCK_ACP_AGENTS, createMockWorkflowHost} from './mockWorkflow'
import type {ACPPermissionPromptEvent} from './backend'
import type {AiChatEvent, AiConfigInput, AiConfigTest, AiConfigView, AiPlanEvent, AmountTrend, Backend, BKCode, BKConstituentPacketRow, BKConstituentsPacket, BKConstituentStock, BKFundFlow, BKFundFlowPoint, BoardRankResult, BoardRankRow, BoardTaxonomyNode, BoardTaxonomyResult, BreadthHistory, BreadthHistoryDay, ChatTurn, DailyReviewPage, DailyReviewRecord, FollowedFundPagedResult, FollowedStock, FundHoldingStock, FundHistoryNetValue, FundRankingResult, FundSearchItem, GlobalIndexTrendItem, GlobalIndexTrendResult, GlobalIndexes, Group, GroupStock, IndexQuoteItem, JudgmentCandidateWire, JudgmentEditWire, JudgmentRecordWire, JudgmentResultWire, JudgmentReviewWire, KLineBar, KLineSourceResult, LadderHistory, LadderStep, LhbDailySummary, LhbSeatDetailData, LhbSeatItem, LongTigerRankData, MarketEmotion, MarketOverview, MarketRankRequest, MarketRankResult, MarketRankRow, MarketTrend, MorningStrategyPage, MorningStrategyRecord, NoticeRaw, PlanGateRecord, PlanGateState, PoolCounts, PoolScreenPresets, PoolSnapshot, PoolStock, PromotionRow, ResearchRaw, ReviewGeneratedEvent, ReviewProgressEvent, ScreenResultWire, SectorAnchor, StockBasic, StockChangeHistoryPage, StockChangeHistoryQuery, StockChangeHistoryRow, StockChangesResult, StockChangeItem, StockInfo, TdxMinuteTimeData, TdxMinuteTimeDataBundle, Telegraph, TradingRecordItemWire, TradingRecordPageWire, TradingRecordStatisticsWire, UplimitHotData, UplimitHotResult, UplimitStock, WatchQuote} from './backend'

// 浏览器开发用的 mock：同一代码同一分钟给出同一组数，刷新时价格小幅摆动。
// 特意保留两个边界样例：可转债昨收缺失（涨幅必须显示 —）、指数没有五档。
let sampleTime: {millis: number; stamp: string} | null = null

/** 样板页独占一份浏览器模块实例。固定市场时点以复现排序、资金与成分股数据。 */
export function setMockSampleTime(stamp: string): void {
  sampleTime = {stamp, millis: Date.parse(stamp.replace(' ', 'T') + '+08:00')}
}

const marketTimeMs = () => sampleTime?.millis ?? Date.now()
const marketClock = () => sampleTime?.stamp.slice(11) ?? new Date().toLocaleTimeString('zh-CN', {hour12: false})
const marketFetchedAt = () => sampleTime?.stamp ?? new Date().toLocaleString('zh-CN', {hour12: false}).replace(/\//g, '-')

interface Seed {
  name: string
  pre: number | null
  base: number
  depth: boolean
  limitRatio?: number
  sealAt?: string
  amount?: number
  floatMv?: number
  turnover?: number
}

// 统一 2026-11-06 演示快照底座：分时、涨停池、板块成分股及分时小图全部共用同一份昨收、现价、涨跌幅与市值，
// 点选任意股票跨面板联动时价格与涨幅逐字吻合，不再出现多套样例打架。
const SEEDS: Record<string, Seed> = {
  // 今日涨停池 10 只（300/688 对应 20%，430 北交对应 30%，主板对应 10%）
  sz300750: {name: '宁德时代', pre: 246.00, base: 295.20, depth: true, limitRatio: 0.2, sealAt: '14:32', amount: 8.6e9, floatMv: 1.28e12, turnover: 3.4},
  sz300308: {name: '中际旭创', pre: 378.00, base: 453.60, depth: true, limitRatio: 0.2, sealAt: '13:11', amount: 6.1e9, floatMv: 5.08e11, turnover: 4.8},
  sh688256: {name: '寒武纪', pre: 1270.00, base: 1524.00, depth: true, limitRatio: 0.2, sealAt: '14:05', amount: 9.4e9, floatMv: 6.36e11, turnover: 2.1},
  sz300059: {name: '东方财富', pre: 24.00, base: 28.80, depth: true, limitRatio: 0.2, sealAt: '11:02', amount: 7.2e9, floatMv: 4.55e11, turnover: 5.6},
  sh601138: {name: '工业富联', pre: 58.70, base: 64.57, depth: true, limitRatio: 0.1, sealAt: '14:20', amount: 5.4e9, floatMv: 1.28e12, turnover: 1.8},
  bj430047: {name: '诺思兰德', pre: 16.00, base: 20.80, depth: true, limitRatio: 0.3, sealAt: '09:52', amount: 3.1e8, floatMv: 6.2e9, turnover: 12.4},
  sh600000: {name: '浦发银行', pre: 10.50, base: 11.55, depth: true, limitRatio: 0.1, sealAt: '09:30', amount: 2.2e9, floatMv: 3.39e11, turnover: 0.9},
  sh600519: {name: '贵州茅台', pre: 1452.00, base: 1597.20, depth: true, limitRatio: 0.1, sealAt: '14:41', amount: 4.8e9, floatMv: 2.01e12, turnover: 0.3},
  sh601318: {name: '中国平安', pre: 56.70, base: 62.37, depth: true, limitRatio: 0.1, sealAt: '11:18', amount: 3.6e9, floatMv: 6.72e11, turnover: 0.7},
  sz300124: {name: '汇川技术', pre: 58.50, base: 70.20, depth: true, limitRatio: 0.2, sealAt: '13:50', amount: 1.9e9, floatMv: 1.89e11, turnover: 2.6},
  // 炸板池 2 只 + 跌停池 1 只
  sz000002: {name: '万科A', pre: 9.80, base: 10.21, depth: true, limitRatio: 0.1, amount: 2.8e9, floatMv: 9.92e10, turnover: 3.3},
  sh601888: {name: '中国中免', pre: 81.60, base: 86.58, depth: true, limitRatio: 0.1, amount: 1.4e9, floatMv: 1.79e11, turnover: 1.1},
  sh600036: {name: '招商银行', pre: 43.20, base: 38.88, depth: true, limitRatio: 0.1, sealAt: '14:52', amount: 2.1e9, floatMv: 9.81e11, turnover: 0.4},
  // 成分股常规涨跌与平盘标的（供半导体、电池与分化样例板块共用）
  sz002371: {name: '北方华创', pre: 350.00, base: 368.20, depth: true, limitRatio: 0.1, amount: 3.8e9, floatMv: 1.96e11, turnover: 2.2},
  sh600584: {name: '长电科技', pre: 40.00, base: 41.36, depth: true, limitRatio: 0.1, amount: 2.9e9, floatMv: 7.42e10, turnover: 4.1},
  sh688012: {name: '中微公司', pre: 192.00, base: 196.80, depth: true, limitRatio: 0.2, amount: 2.4e9, floatMv: 1.22e11, turnover: 2.0},
  sz002156: {name: '通富微电', pre: 28.00, base: 28.42, depth: true, limitRatio: 0.1, amount: 1.8e9, floatMv: 4.31e10, turnover: 4.5},
  sz002049: {name: '紫光国微', pre: 68.50, base: 68.50, depth: true, limitRatio: 0.1, amount: 1.1e9, floatMv: 5.82e10, turnover: 1.9},
  sz300661: {name: '圣邦股份', pre: 86.00, base: 85.31, depth: true, limitRatio: 0.2, amount: 8.5e8, floatMv: 4.01e10, turnover: 2.1},
  sh688981: {name: '中芯国际', pre: 90.00, base: 88.38, depth: true, limitRatio: 0.2, amount: 4.6e9, floatMv: 7.05e11, turnover: 2.4},
  sz002460: {name: '赣锋锂业', pre: 35.00, base: 34.16, depth: true, limitRatio: 0.1, amount: 1.9e9, floatMv: 6.88e10, turnover: 2.8},
  sz300014: {name: '亿纬锂能', pre: 48.00, base: 46.63, depth: true, limitRatio: 0.2, amount: 2.5e9, floatMv: 9.52e10, turnover: 2.6},
  sz002475: {name: '立讯精密', pre: 39.65, base: 38.40, depth: true, limitRatio: 0.1, amount: 3.4e9, floatMv: 2.78e11, turnover: 1.6},
  sz002594: {name: '比亚迪', pre: 296.31, base: 286.00, depth: true, limitRatio: 0.1, amount: 5.9e9, floatMv: 8.32e11, turnover: 1.2},
  sh601012: {name: '隆基绿能', pre: 18.98, base: 18.20, depth: true, limitRatio: 0.1, amount: 2.3e9, floatMv: 1.38e11, turnover: 1.7},
  sz300274: {name: '阳光电源', pre: 97.01, base: 92.50, depth: true, limitRatio: 0.2, amount: 3.7e9, floatMv: 1.92e11, turnover: 2.5},
  sh688041: {name: '海光信息', pre: 131.70, base: 124.00, depth: true, limitRatio: 0.2, amount: 3.9e9, floatMv: 2.88e11, turnover: 3.1},
  sh603501: {name: '韦尔股份', pre: 112.39, base: 105.20, depth: true, limitRatio: 0.1, amount: 2.6e9, floatMv: 1.28e11, turnover: 2.0},
  sz002241: {name: '歌尔股份', pre: 28.57, base: 31.42, depth: true, limitRatio: 0.1, amount: 6.3e9, floatMv: 9.45e10, turnover: 8.66},
  sz000001: {name: '平安银行', pre: 13.31, base: 13.86, depth: true, limitRatio: 0.1, amount: 4.2e9, floatMv: 2.69e11, turnover: 3.44},
  // 特殊品种边界样例：ETF 三位小数、可转债缺昨收、指数无均价/五档
  sh510300: {name: '沪深300ETF', pre: 4.123, base: 4.123, depth: true},
  sh113050: {name: '南银转债', pre: null, base: 128.34, depth: true},
  sh000001: {name: '上证指数', pre: 3951.93, base: 3968.52, depth: false},
}

/** 与 Go `data.QuoteProvider`（f99fb16 之后唯一一份）逐字一致：**区分大小写**——
 *  `hk`/`HK`/`sh`/`sz` 走腾讯，`SH600519`、`SZ000001` 这类大写代码在 Go 里其实归新浪，
 *  mock 若加 `i` 就会让预览里的验收结果与真机不一致。 */
const providerOf = (code: string) => (/^(hk|HK|sh|sz)/.test(code) ? '腾讯' : '新浪')

const N = ['一', '二', '三', '四', '五']

function quote(code: string): StockInfo {
  const s = SEEDS[code]
  if (!s) return {股票代码: code, 股票名称: '', 当前价格: ''}
  const dp = /^(sh|sz)(5|15|16|11|12)/.test(code) ? 3 : 2
  const tick = 10 ** -dp
  const slot = Math.floor(marketTimeMs() / 3000)
  const r = rng(hash(code) ^ slot)
  const p = +(s.base * (1 + (r() - 0.5) * 0.002)).toFixed(dp)
  const ref = s.pre ?? s.base
  const q: StockInfo = {
    日期: '2026-11-06',
    时间: marketClock(),
    股票代码: code,
    股票名称: s.name,
    当前价格: p.toFixed(dp),
    昨日收盘价: s.pre == null ? '' : s.pre.toFixed(dp),
    今日开盘价: (ref * 1.004).toFixed(dp),
    今日最高价: (Math.max(p, ref) * 1.012).toFixed(dp),
    今日最低价: (Math.min(p, ref) * 0.991).toFixed(dp),
    成交的股票数: String(Math.round(4.1e7 * (0.6 + r()))),
    成交金额: String(Math.round(p * 4.1e7 * (0.6 + r()))),
  }
  // 五档申报原始单位随数据商：腾讯已是手，新浪是股（与 Go WatchQuote 的 bidScale 同规则）。
  // 前端按 QuoteProvider 归一到手后再显示/进包，mock 不能一律给股数。
  const depthScale = providerOf(code) === '腾讯' ? 1 : 100
  for (let i = 0; i < 5; i++) {
    q[`卖${N[i]}报价`] = s.depth ? (p + tick * (i + 1)).toFixed(dp) : '0.00'
    q[`买${N[i]}报价`] = s.depth ? (p - tick * i).toFixed(dp) : '0.00'
    q[`卖${N[i]}申报`] = s.depth ? String(Math.round(r() * 800) * depthScale) : '0'
    q[`买${N[i]}申报`] = s.depth ? String(Math.round(r() * 800) * depthScale) : '0'
  }
  return q
}

let follows: string[] = ['sz300750', 'sz300308', 'sh688256', 'sh600519', 'sz300059', 'sh601138', 'sh510300', 'sh113050']

// 分组（浏览器 mock）：与 Go 的 stock_groups / group_stock_info 同一形状（ID/name/sort、stockCode/groupId）。
// 内存态，刷新页面回到这里；只用于预览分组栏、批量加入与右键菜单。
let mockGroups: Group[] = [
  {ID: 1, name: '重点', sort: 1},
  {ID: 2, name: '观察', sort: 2},
]
let mockGroupStocks: GroupStock[] = [
  {stockCode: 'sz300750', groupId: 1},
  {stockCode: 'sh600519', groupId: 1},
  {stockCode: 'sz300059', groupId: 2},
  {stockCode: 'sh601138', groupId: 2},
]
let mockGroupSeq = 2

// —— 日K（浏览器 mock）——
// 同一代码每次生成同一组日K，最后一根落在 2026-11-06；单位与 Go 侧一致（价格字符串、量额字符串）。
// 价格路径本身在 mockDaily 里：与请求根数 n 无关的一条规范日线，日/周/月都从它尾部切片
// （第 2 轮修的正是「按 n 另走一条路径」——同一天日线与周线收盘能差 40%）。
function targetOf(code: string): number {
  const seed = SEEDS[code]
  return seed?.base ?? 10 + (hash(code) % 4000) / 100
}

/** mock 的 K 线入口：按 klt 给周/月（R-WB-062）。三者都取自同一条规范日线——
 *  日线直接切片，周/月由整条规范日线聚合后再截到 n 根，所以同一天的收盘/开高低在哪一周
 *  期下都相同（R-WB-062 第 2 轮判据 1、2）。规范日线 6000 根，够折出 250 根月线。
 *  认不出的 klt（60 / null / 对象）一律按 101，与 periodOf 的兜底一致。 */
function klineFor(code: string, n: number, klt: unknown): KLineBar[] {
  const p = mockKltOf(klt)
  const all = canonicalDaily(code, targetOf(code))
  if (p === '101') return n >= all.length ? all.slice() : all.slice(-n)
  return aggregateBars(all, p).slice(-n)
}

const delay = <T>(v: T, ms = 60): Promise<T> => new Promise(res => setTimeout(() => res(v), ms))

// 只在浏览器 mock 里生效的故障注入：?wb_fail=watch_quotes|greet 让对应那一路失败，
// 用来验收 §9 的失败态（stale/unavailable、错误文案、行不丢）。真机走 Go，不读这个参数。
const FAIL = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_fail') : null
/** 页面里也可写 `window.__wbFail = ['rank']` 临时让某一路失败、删掉即复原——
 *  自动重试验收（R-WB-123）要「失败 → 复原 → 下一次重试成功」两段，URL 参数设了就改不了。 */
const armedFail = (name: string): boolean =>
  FAIL === name || (typeof window !== 'undefined' && ((window as unknown as {__wbFail?: string[]}).__wbFail ?? []).includes(name))
const fail = (name: string, ms = 80): Promise<never> =>
  new Promise((_, rej) => setTimeout(() => rej(new Error(`模拟失败：${name}（?wb_fail=${name}）`)), ms))

// 余量环验收注入（R-WB-052）：?wb_meter=start|normal|high|none|compressing，
// 页面里也可写 window.__wbMeter = {used, limit, compressing} / null 直接切换。
// 数值按真实量级：16k 窗口下常驻约 4.95k、可用输入上限 12k。
type MeterSample = {used: number; limit: number; compressing: boolean}
const METER = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_meter') : null
function meterSample(): MeterSample | null {
  switch (METER) {
    case 'start': return {used: 4952, limit: 12000, compressing: false}
    case 'high': return {used: 11500, limit: 12000, compressing: false}
    case 'none': return null
    case 'compressing': return {used: 5200, limit: 12000, compressing: true}
    default: return {used: 5200, limit: 12000, compressing: false}
  }
}
function currentMeter(): MeterSample | null {
  if (typeof window !== 'undefined' && '__wbMeter' in window) {
    return (window as unknown as {__wbMeter?: MeterSample | null}).__wbMeter ?? null
  }
  return meterSample()
}

// —— AI 接入（浏览器 mock）——
// 只有一条假连接；对话按固定节奏吐字，用来在浏览器里验收引用、流式与失败态的样子。
// 真机（Wails）走 Go 后端，这里的数据不会出现。

let mockSeq = 1
let mockConfigs: AiConfigView[] = [{
  id: 1,
  name: 'Mock 连接（仅浏览器）',
  baseUrl: 'https://api.example.com/v1',
  modelName: 'mock-chat',
  apiKeyMask: 'mock…0000',
  hasKey: true,
  temperature: 0,
  maxTokens: 0,
  timeOut: 300,
  thinking: false,
  contextWindow: 0,
}]

const chatListeners = new Set<(e: AiChatEvent) => void>()
const emitChat = (e: AiChatEvent) => chatListeners.forEach(fn => fn(e))

function mask(key: string): string {
  if (!key) return ''
  return key.length <= 8 ? `已保存（${key.length} 位）` : `${key.slice(0, 4)}…${key.slice(-4)}`
}

function viewOf(input: AiConfigInput, id: number, prev?: AiConfigView): AiConfigView {
  const contextWindow = input.contextWindow !== undefined ? input.contextWindow : prev?.contextWindow ?? 0
  const maxTokens = input.maxTokens && input.maxTokens > 0 ? input.maxTokens : prev?.maxTokens ?? 0
  return {
    id,
    name: input.name,
    baseUrl: input.baseUrl,
    modelName: input.modelName,
    apiKeyMask: mask(input.apiKey ?? ''),
    hasKey: !!input.apiKey,
    temperature: input.temperature ?? 0,
    maxTokens,
    timeOut: input.timeOut ?? 300,
    thinking: !!input.thinking,
    contextWindow,
  }
}

// —— 分时（浏览器 mock）——
// 东财趋势：时间 "YYYY-MM-DD HH:MM"，个股/指数/板块同口径，量按手（与 Go 结构注释一致）。
// 通达信：标准协议不返回昨收/日期，mock 照 Go 现状给 preClose=0、date=取数当日；量给一个数（投影不采信）。
// `?wb_minute_tdx=1` 让非板块的东财趋势返回 null，用来验「个股退通达信」那一路；板块仍只有东财。
const MINUTE_DATE = '2026-11-06'
const MINUTE_TDX = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_minute_tdx') : null
// 仅供模拟对照验收，代码及昨收、收盘均为样例值。
const OPTICAL_MODULE_BOARD = {code: 'BK2100', name: '光模块', pre: 1000, target: 1042.60}

// 指数不是个股：给每个指数自己的昨收/现价，避免复用 minuteSeed 的 8–50 元兜底把
// 「上证 3968、深成指 11.58」这种明显不对的样例带进大盘温度验收。
const INDEX_SEEDS: Record<string, {pre: number; target: number}> = {
  sh000001: {pre: 3951.94, target: 3968.52},
  sz399001: {pre: 13130.12, target: 13204.31},
  sz399006: {pre: 3114.08, target: 3148.72},
  sh000688: {pre: 1038.20, target: 1046.28},
  bj899050: {pre: 1451.30, target: 1432.55},
  sz399106: {pre: 2450.20, target: 2468.41},
  // 四大期指对应现货指数（供期货与跨市场期现对照使用，不改大盘温度 5 指数列表）
  sh000300: {pre: 3934.00, target: 3965.20},
  sh000016: {pre: 2714.00, target: 2725.40},
  sh000905: {pre: 5902.00, target: 5996.40},
  sh000852: {pre: 6010.00, target: 6168.50},
}

function minuteTimes(morningLast: number, afternoonFrom: number, afternoonLast: number): string[] {
  const out: string[] = []
  const push = (t: number) => out.push(`${String(Math.floor(t / 60)).padStart(2, '0')}:${String(t % 60).padStart(2, '0')}`)
  for (let t = 9 * 60 + 30; t <= morningLast; t++) push(t)
  for (let t = afternoonFrom; t <= afternoonLast; t++) push(t)
  return out
}

function minuteSeed(code: string): {pre: number; target: number; name: string} {
  const baseCode = code.endsWith(':prev') ? code.slice(0, -5) : code
  if (baseCode === OPTICAL_MODULE_BOARD.code.toLowerCase()) return OPTICAL_MODULE_BOARD
  const index = INDEX_SEEDS[baseCode]
  if (index) return {...index, name: baseCode}
  const s = SEEDS[code]
  if (s) return {pre: s.pre ?? +(s.base * 0.98).toFixed(2), target: s.base, name: s.name}
  const target = 8 + (hash(code) % 4200) / 100
  return {pre: +(target * 0.985).toFixed(2), target, name: /^bk/i.test(code) ? '板块' : code}
}

interface MinuteRow { t: string; p: number; avg: number; v: number; amount: number }

/** 确定性的分时路径：从昨收走到 target，封板标的在封板时刻后保持平顶且不越涨跌停边界。 */
function minuteSeries(code: string, times: string[], tdx: boolean): MinuteRow[] {
  const baseCode = code.endsWith(':prev') ? code.slice(0, -5) : code
  const seedMeta = SEEDS[baseCode]
  const {pre, target} = minuteSeed(code)
  const r = rng(hash(code) ^ (tdx ? 0x7d3 : 0x51f))
  const n = times.length
  const ratio = seedMeta?.limitRatio ?? 0.2
  const hi = seedMeta?.limitRatio ? +(pre * (1 + ratio)).toFixed(2) : Infinity
  const lo = seedMeta?.limitRatio ? +(pre * (1 - ratio)).toFixed(2) : 0.01
  const sealIdx = seedMeta?.sealAt ? times.findIndex(t => t >= seedMeta.sealAt!) : -1
  let price = seedMeta?.sealAt === '09:30' ? target : pre
  let cumAmount = 0
  let cumVol = 0
  return times.map((t, i) => {
    if (sealIdx >= 0 && i >= sealIdx) {
      price = target
    } else if (i === n - 1) {
      price = target
    } else {
      const endIdx = sealIdx > 0 ? sealIdx : n - 1
      const at = Math.min(1, i / Math.max(1, endIdx))
      const anchor = pre + (target - pre) * at
      const next = price + (anchor - price) * 0.22 + (r() - 0.5) * pre * 0.004
      price = Math.min(hi, Math.max(lo, next))
    }
    const p = +price.toFixed(3)
    // 量：东财按手；通达信给“股”的数（投影一律不用，只证明没有照抄）
    const v = Math.round(200 + r() * 12000)
    cumVol += v
    cumAmount += p * v * 100
    return {t, p, avg: +(cumAmount / (cumVol * 100)).toFixed(3), v, amount: p * v * 100}
  })
}

function secidCode(secid: string): string {
  const bk = /^90\.(BK\d+)$/i.exec(secid)
  if (bk) return 'bk' + bk[1].slice(2)
  const m = /^([01])\.(\d{6})$/.exec(secid)
  if (!m) return secid
  return (m[1] === '1' ? 'sh' : 'sz') + m[2]
}

// —— 大盘温度（浏览器 mock）——
// 五个指数与 Go msIndexDefs 同代码/名称；分时复用 minuteSeries，成交额由沪指 + 深综指逐分钟累加。
const MARKET_NAMES: Record<string, string> = {
  sh000001: '上证指数',
  sz399001: '深证成指',
  sz399006: '创业板指',
  sh000688: '科创50',
  bj899050: '北证50',
}
const MARKET_CODES = Object.keys(MARKET_NAMES)
const MT_ANCHORS = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_mt_anchors') : null
const MT_DROP = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_mt_drop') : null
// 涨跌分布验收开关：wb_breadth=empty|missing|stale；wb_breadth_hist=empty|error|partial
const BREADTH = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_breadth') : null
const BREADTH_HIST = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_breadth_hist') : null

/** 验收要「还在建 → 建好了」两段，URL 参数设了就改不了，所以再认一个页面里的活开关
 *  （同 `window.__wbFail` 的做法）：`window.__wbBreadth` / `window.__wbRankMode` 赋值即生效，
 *  设成 undefined 回到 URL 参数。只用于浏览器 mock，真机走 Go，不读这些。 */
function liveMode(name: '__wbBreadth' | '__wbRankMode', fallback: string | null): string | null {
  const live = typeof window !== 'undefined' ? (window as unknown as Record<string, unknown>)[name] : undefined
  return live === undefined ? fallback : (live as string | null)
}
const breadthMode = (): string | null => liveMode('__wbBreadth', BREADTH)

function marketTimes(): string[] {
  return minuteTimes(11 * 60 + 30, 13 * 60 + 1, 15 * 60)
}

/** 指数分时 mock：围绕「昨收→现价」的线性锚点做小幅均值回归，避免 minuteSeries 的随机游走
 *  在收盘前积累出几百点的离群值，再在 15:00 硬跳回目标价。量仍按分钟给，供 tooltip 的成交额。 */
function marketSeries(code: string, times: string[]): MinuteRow[] {
  const {pre, target} = minuteSeed(code)
  const r = rng(hash(code) ^ 0x77a1)
  const n = times.length
  let price = pre
  let cumAmount = 0
  let cumVol = 0
  return times.map((t, i) => {
    const at = n <= 1 ? 1 : i / (n - 1)
    const anchor = pre + (target - pre) * at
    price = i === n - 1 ? target : price + (anchor - price) * 0.18 + (r() - 0.5) * pre * 0.0012
    const p = +price.toFixed(3)
    const v = Math.round(200 + r() * 12000)
    cumVol += v
    cumAmount += p * v * 100
    return {t, p, avg: +(cumAmount / (cumVol * 100)).toFixed(3), v, amount: p * v * 100}
  })
}

function marketIndex(code: string) {
  const times = marketTimes()
  const rows = marketSeries(code, times)
  const seed = minuteSeed(code)
  const last = rows[rows.length - 1]
  const price = last?.p ?? 0
  return {
    code,
    name: MARKET_NAMES[code] ?? code,
    date: MINUTE_DATE,
    preclose: seed.pre,
    price,
    change_pct: seed.pre > 0 ? (price / seed.pre - 1) * 100 : 0,
    points: rows.map(r => ({time: r.t, price: r.p, amount: r.amount})),
  }
}

function marketAmount(): AmountTrend {
  const times = marketTimes()
  const sh = minuteSeries('sh000001', times, false)
  const sz = minuteSeries('sz399106', times, false)
  // 上一交易日用不同 seed 生成，形状相同但量级不同，足以验双曲线与放量/缩量。
  // 逐分钟量按 1.8 倍放大到两市实际量级；昨日再乘 0.96，样例稳定落在「放量」。
  const prevSh = minuteSeries('sh000001:prev', times, false)
  const prevSz = minuteSeries('sz399106:prev', times, false)
  const SCALE = 1.8
  const PREV = 0.96
  const build = (a: typeof sh, b: typeof sz, factor: number) => {
    let cum = 0
    return a.map((x, i) => {
      cum += (x.amount + b[i].amount) * SCALE * factor
      return {time: x.t, cum}
    })
  }
  const today = build(sh, sz, 1)
  const prev = build(prevSh, prevSz, PREV)
  const sum = (xs: typeof sh, factor = 1) => xs.reduce((s, x) => s + x.amount, 0) * SCALE * factor
  const todayTotal = today[today.length - 1]?.cum ?? 0
  const prevAtNow = prev[prev.length - 1]?.cum ?? 0
  return {
    today,
    prev,
    today_total: todayTotal,
    today_sh: sum(sh),
    today_sz: sum(sz),
    prev_total: prev[prev.length - 1]?.cum ?? 0,
    prev_at_now: prevAtNow,
    diff_pct: prevAtNow > 0 ? (todayTotal / prevAtNow - 1) * 100 : 0,
    today_date: MINUTE_DATE,
    prev_date: '2026-11-05',
    last_time: times[times.length - 1] ?? '',
  }
}

// —— 指标带（R-WB-205/206）：一屏 11 项今昨对比 ——
// 今日值取同一份 mock 来源（四池计数 / 全市场快照 / 分时成交额 / 上证分时），与各面板上的数对得上；
// 前值是固定样例（真机由 Go 按前一交易日池子、本地复盘批次与两日分时给出）。中位数前值按契约
// 始终 unavailable（本地复盘批次不保存该字段），用来看「昨 —」这一态；跌停 0/0 用来看真实 0 不是未知。
function prevMetricsMock(): PrevMetricsWire {
  const counts = mockPoolCounts(ZT_MOCK, ZB_MOCK, DT_MOCK, YZT_MOCK)
  const ov = breadthOverview()
  const amt = marketAmount()
  const sh = marketIndex('sh000001')
  const prevDate = amt.prev_date || '2026-11-05'
  const at = amt.last_time || '15:00'
  const row = (
    id: string, mode: 'prev_close' | 'prev_same_time', value: number, prev: number | null,
    extra: Partial<PrevMetricWire> = {},
  ): PrevMetricWire => {
    const delta = prev == null ? undefined : value - prev
    const deltaPct = prev == null || prev === 0 ? undefined : ((value - prev) / Math.abs(prev)) * 100
    return {
      id, compare_mode: mode, value, prev_value: prev, prev_date: prevDate,
      prev_status: prev == null ? 'unavailable' : 'ok',
      ...(delta === undefined ? {} : {delta, delta_pct: deltaPct}),
      ...extra,
    }
  }
  const pos = (pct: number, samples: number): MetricPositionWire => ({pct, samples, from: '2026-10-15', to: prevDate, basis: 'close'})
  return {
    as_of: `${MINUTE_DATE} 15:00:05`,
    trade_date: MINUTE_DATE,
    prev_date: prevDate,
    phase: 'closed',
    metrics: [
      row('zt_count', 'prev_close', counts.zt, 93, {position: pos(81, 16)}),
      row('zb_count', 'prev_close', counts.zb, 19, {position: pos(44, 16)}),
      row('dt_count', 'prev_close', counts.dt, 0, {position: pos(31, 16)}),
      row('seal_rate', 'prev_close', counts.seal_rate, 83.04, {position: pos(69, 16)}),
      row('max_board', 'prev_close', counts.max_board, 7, {position: pos(75, 16)}),
      row('up_count', 'prev_close', ov.up, 2100, {position: pos(62, 28)}),
      row('flat_count', 'prev_close', ov.flat, 180, {position: pos(40, 28)}),
      row('down_count', 'prev_close', ov.down, 2900, {position: pos(35, 28)}),
      row('median_pct', 'prev_close', ov.median ?? 0.62, 0.18, {position: pos(66, 170)}),
      row('amount_total', 'prev_same_time', amt.today_total, amt.prev_at_now, {prev_as_of: `${prevDate} ${at}`, prev_at: at, position: pos(64, 170)}),
      // 上证涨幅的前一交易日同期在演示数据里使用固定样例（桌面端由后端按两日分时同分钟计算）
      row('sh_index_pct', 'prev_same_time', sh.change_pct, 0.28, {prev_as_of: `${prevDate} ${at}`, prev_at: at, position: pos(54, 250)}),
    ],
    units: Object.fromEntries(INDICATORS.map(i => [i.id, i.unit])),
    errors: {},
  }
}

/** 财联社异动：包含真实会出现的边界（非 cls、12:00 不在格内、回溯到前一交易日、同板块重复），
 *  投影层负责过滤；`?wb_mt_anchors=empty|mismatch` 用来验「没有/日期对不上就不标」。 */
function marketAnchors(): SectorAnchor[] {
  if (MT_ANCHORS === 'empty') return []
  const base: SectorAnchor[] = [
    {symbol_code: 'cls001', symbol_name: '半导体', article_id: 1, c_time: `${MINUTE_DATE} 09:35:00`, float: 'up'},
    {symbol_code: 'cls002', symbol_name: '算力', article_id: 2, c_time: `${MINUTE_DATE} 10:20:00`, float: 'down'},
    {symbol_code: 'cls003', symbol_name: '银行', article_id: 3, c_time: `${MINUTE_DATE} 10:50:00`, float: 'up'},
    {symbol_code: 'cls004', symbol_name: '光伏', article_id: 4, c_time: `${MINUTE_DATE} 13:10:00`, float: 'down'},
    {symbol_code: 'cls005', symbol_name: '军工', article_id: 5, c_time: `${MINUTE_DATE} 14:05:00`, float: 'up'},
    // 同一板块当天第二次异动：过滤保留，标注只标第一次
    {symbol_code: 'cls001', symbol_name: '半导体', article_id: 6, c_time: `${MINUTE_DATE} 11:05:00`, float: 'up'},
    // 非板块条目、午休时间、前一交易日回溯：都不能标
    {symbol_code: 'sh600000', symbol_name: '浦发银行', article_id: 7, c_time: `${MINUTE_DATE} 09:40:00`, float: 'up'},
    {symbol_code: 'cls006', symbol_name: '煤炭', article_id: 8, c_time: `${MINUTE_DATE} 12:00:00`, float: 'up'},
    {symbol_code: 'cls007', symbol_name: '有色', article_id: 9, c_time: '2026-11-05 10:00:00', float: 'down'},
  ]
  if (MT_ANCHORS === 'mismatch') {
    return base.map(a => ({...a, c_time: a.c_time.replace(MINUTE_DATE, '2026-11-05')}))
  }
  return base
}

// —— 涨跌分布（浏览器 mock）——
// 11 档之和等于 sample；历史 9 天来自两种来源，另有当日实时快照追加成第 10 行。
/** 五个大盘指数（Go MarketOverview.indices 同形）：现价取分时最后一点，再按「分钟」加一点点抖动，
 *  这样 mock 里也能看到顶栏 30 秒一轮的刷新（真机是腾讯实时行情）。 */
function overviewIndexQuotes() {
  const minute = Math.floor(marketTimeMs() / 60000)
  return MARKET_CODES.map(code => {
    const m = marketIndex(code)
    const r = rng(hash(code) ^ minute)
    const price = +(m.price * (1 + (r() - 0.5) * 0.0012)).toFixed(2)
    return {
      code,
      name: m.name,
      price,
      change_pct: m.preclose > 0 ? +((price / m.preclose - 1) * 100).toFixed(2) : null,
      change_amt: +(price - m.preclose).toFixed(2),
    }
  })
}

function breadthOverview(): MarketOverview {
  const bins = [
    {key: 'limit_up', label: '涨停', direction: 'up' as const, count: 68},
    {key: 'gt7', label: '>7%', direction: 'up' as const, count: 185},
    {key: '5_7', label: '5%~7%', direction: 'up' as const, count: 310},
    {key: '2_5', label: '2%~5%', direction: 'up' as const, count: 720},
    {key: '0_2', label: '0%~2%', direction: 'up' as const, count: 1397},
    {key: 'flat', label: '0%', direction: 'flat' as const, count: 420},
    {key: '0_n2', label: '0%~-2%', direction: 'down' as const, count: 980},
    {key: 'n2_n5', label: '-2%~-5%', direction: 'down' as const, count: 590},
    {key: 'n5_n7', label: '-5%~-7%', direction: 'down' as const, count: 320},
    {key: 'lt_n7', label: '<-7%', direction: 'down' as const, count: 180},
    {key: 'limit_down', label: '跌停', direction: 'down' as const, count: 12},
  ]
  const base: MarketOverview = {
    up: 2680, down: 2082, flat: 420, suspended: 42, unknown: 8,
    limit_up: 68, limit_down: 12, bins, median: 0.62, sample: 5182,
    // 分市场：四个市场相加等于上面的涨平跌（与 Go fillMarketBreadth 同口径）
    markets: [
      {board: '主板', up: 1700, down: 1500, flat: 260},
      {board: '创业板', up: 620, down: 330, flat: 80},
      {board: '科创板', up: 260, down: 200, flat: 60},
      {board: '北交所', up: 100, down: 52, flat: 20},
    ],
    universe: 5400, quoted: 5274, date: '2026-11-06', as_of: '15:00:00',
    fetched_at: '15:00:03', stale: false,
    indices: overviewIndexQuotes(),
  }
  const mode = breadthMode()
  if (mode === 'empty') {
    // 快照还在建：Go 给的是空包而不是错误（quoted=0、sample=0），前端走「正在建」加载态（R-WB-160）；
    // 指数也还没取到，顶栏这一档必须显示 —（R-WB-161 验收 c）
    return {...base, up: 0, down: 0, flat: 0, sample: 0, quoted: 0, bins: [], limit_up: 0, limit_down: 0, median: null, indices: []}
  }
  if (mode === 'missing') {
    // 旧宿主缺字段：用 unknown 冒充不了数字，让前端走「未知」路径
    const {up: _up, down: _down, flat: _flat, ...rest} = base
    return rest as MarketOverview
  }
  if (mode === 'stale') return {...base, stale: true, error: '模拟：快照未更新'}
  // 证据用：把快照日期挪到本地当天，近十日的实时行才会写「今日」（其余字段不变）
  if (mode === 'today') {
    const d = new Date()
    const p = (x: number) => String(x).padStart(2, '0')
    return {...base, date: d.toLocaleDateString('sv-SE'), as_of: `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`}
  }
  return base
}

const BREADTH_DAYS: BreadthHistoryDay[] = [
  {date: '2026-10-26', up: 2100, down: 2900, flat: 180, sample: 5180, source: '统一数据批次', status: 'ok'},
  {date: '2026-10-27', up: 3100, down: 1950, flat: 130, sample: 5180, source: '统一数据批次', status: 'ok'},
  {date: '2026-10-28', up: 2600, down: 2400, flat: 180, sample: 5180, source: '统一数据批次', status: 'partial'},
  {date: '2026-10-29', up: 1800, down: 3200, flat: 180, sample: 5180, source: '统一数据批次', status: 'ok'},
  {date: '2026-10-30', up: 3400, down: 1600, flat: 180, sample: 5180, source: '统一数据批次', status: 'ok'},
  {date: '2026-11-02', up: 2900, down: 2100, flat: 180, sample: 5180, source: '腾讯全市场', status: 'ok'},
  {date: '2026-11-03', up: 2400, down: 2600, flat: 180, sample: 5180, source: '腾讯全市场', status: 'ok'},
  {date: '2026-11-04', up: 1900, down: 3100, flat: 180, sample: 5180, source: '腾讯全市场', status: 'ok'},
  {date: '2026-11-05', up: 2700, down: 2300, flat: 180, sample: 5180, source: '腾讯全市场', status: 'ok'},
]

function breadthHistory(): BreadthHistory {
  if (BREADTH_HIST === 'empty') return {days: [], error: ''}
  if (BREADTH_HIST === 'error') return {days: [], error: '未找到本地复盘批次'}
  if (BREADTH_HIST === 'partial') return {days: BREADTH_DAYS.slice(0, 3).map(d => ({...d})), error: '模拟：部分批次读不到'}
  return {days: BREADTH_DAYS.map(d => ({...d})), error: ''}
}

// —— 榜单（浏览器 mock）——
// 字段与 Go MarketSnapshotRow 同名：金额=元、百分数=%，代码带交易所前缀。
// 同一代码的数值由代码哈希决定（每次刷新基本不变），每分钟小幅抖动；排序在本地做，
// 未知（字段缺失）不分升降一律排最后——与复盘版「未知始终在最后」同一口径。
// 注入：?wb_rank=empty（真的没有行）/ building（快照还在建，quoted=0）/ stale（刷新失败、沿用上一分钟的快照）
// / hang（永不返回，验桥挂住时上限到点报错）；?wb_fail=rank 走整条失败。
const RANK_MODE = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_rank') : null
const rankMode = (): string | null => liveMode('__wbRankMode', RANK_MODE)
const RANK_UNIVERSE = 5423
const RANK_INDUSTRIES = ['半导体', '银行', '电池', '白酒', '医药生物', '证券', '光伏设备', '军工', '汽车整车', '有色金属']
// 种子之外再补一批常见票，预览里才像一张全市场榜单（只用于浏览器 mock，不接后端别名）。
const RANK_EXTRA: {code: string; name: string}[] = [
  {code: 'sh601398', name: '工商银行'},
  {code: 'sh601857', name: '中国石油'},
  {code: 'sh600030', name: '中信证券'},
  {code: 'sh600031', name: '三一重工'},
  {code: 'sh600276', name: '恒瑞医药'},
  {code: 'sh600900', name: '长江电力'},
  {code: 'sh601012', name: '隆基绿能'},
  {code: 'sh601899', name: '紫金矿业'},
  {code: 'sh603259', name: '药明康德'},
  {code: 'sh688981', name: '中芯国际'},
  {code: 'sz000858', name: '五粮液'},
  {code: 'sz002594', name: '比亚迪'},
  {code: 'sz002475', name: '立讯精密'},
  {code: 'sz000725', name: '京东方A'},
  {code: 'sz300124', name: '汇川技术'},
]

// 榜单里的补充个股也登记进种子表：mock 的 Follow 只认 SEEDS，不登记的话「右键加自选」对这些行
// 一律回「关注失败」，预览里就看不出这条线通没通（真机后端任何有效代码都能加）。
// 价格与榜单行同一套哈希算法，量级一致；mock 只验接线，不强求面板与自选两处逐分相同。
for (const {code, name} of RANK_EXTRA) {
  if (SEEDS[code]) continue
  const a = rng(hash(code))
  const price = +(3 + a() * 180).toFixed(2)
  const pct = (a() * 2 - 1) * 9.8
  SEEDS[code] = {name, pre: +(price / (1 + pct / 100)).toFixed(2), base: price, depth: true}
}

function rankBoardOf(code: string): string {
  return boardForCode(code)
}

const SEED_INDUSTRIES: Record<string, string> = {
  sz300750: '电池', sz002460: '电池', sz300014: '电池', sz002594: '汽车整车',
  sh688256: '半导体', sh688981: '半导体', sz002371: '半导体', sh600584: '半导体', sh688012: '半导体',
  sz002156: '半导体', sz002049: '半导体', sz300661: '半导体', sh688041: '半导体', sh603501: '半导体',
  sz300308: '通信设备', sz300059: '证券', sh600030: '证券', sh601138: '消费电子', sz002475: '消费电子', sz002241: '消费电子',
  bj430047: '医药生物', sh600276: '医药生物', sh603259: '医药生物',
  sh600000: '银行', sh600036: '银行', sh601398: '银行', sz000001: '银行',
  sh600519: '白酒', sz000858: '白酒', sh601318: '保险', sz300124: '自动化设备',
  sh601012: '光伏设备', sz300274: '光伏设备', sh601899: '有色金属',
}

function rankRows(minute: number): MarketRankRow[] {
  const seeds = Object.entries(SEEDS)
    .filter(([code]) => /^(sh6\d{5}|sz0\d{5}|sz3\d{5}|bj\d{6})$/.test(code))
    .map(([code, s]) => ({code, name: s.name}))
  // 同一只票只出一行（种子与补充名单可能重叠，例如 sz300124）
  const seen = new Set<string>()
  return [...seeds, ...RANK_EXTRA]
    .filter(x => (seen.has(x.code) ? false : (seen.add(x.code), true)))
    .map(({code, name}) => {
    const s = SEEDS[code]
    const h = hash(code)
    const a = rng(h)
    const b = rng(h ^ Math.imul(minute, 2654435761))
    const price = s ? s.base : +(3 + a() * 180).toFixed(2)
    const preClose = s ? (s.pre ?? s.base) : +(price / (1 + ((b() * 2 - 1) * 9.8) / 100)).toFixed(2)
    const pct = preClose > 0 ? +(((price / preClose) - 1) * 100).toFixed(2) : 0
    const amount = s?.amount ?? Math.round(8e8 + a() * 8.4e9)
    const floatMv = s?.floatMv ?? Math.round(3.2e10 + a() * 6.5e11)
    const turnover = s?.turnover ?? +(a() * 12 + 0.4).toFixed(2)
    const mainSign = pct === 0 ? (a() > 0.5 ? 1 : -1) : pct > 0 ? 1 : -1
    const mainNet = Math.round(mainSign * amount * (0.04 + a() * 0.11))
    return {
      code,
      name,
      price: +price.toFixed(2),
      pre_close: +preClose.toFixed(2),
      change_pct: pct,
      speed: +((b() * 2 - 1) * 2.4).toFixed(2),
      volume: Math.round(amount / Math.max(1, price * 100)),
      amount,
      turnover,
      volume_ratio: +(0.5 + a() * 3.1).toFixed(2),
      total_mv: Math.round(floatMv * 1.18),
      float_mv: floatMv,
      main_net: mainNet,
      main_net_pct: amount > 0 ? +((mainNet / amount) * 100).toFixed(2) : 0,
      industry: SEED_INDUSTRIES[code] ?? RANK_INDUSTRIES[Math.floor(a() * RANK_INDUSTRIES.length)],
      board: rankBoardOf(code),
      as_of: `${MINUTE_DATE} 15:00:00`,
    }
  })
}

function sortRankRows(rows: MarketRankRow[], field: string, asc: boolean): MarketRankRow[] {
  const value = (r: MarketRankRow): number | null => {
    const v = (r as unknown as Record<string, unknown>)[field]
    return typeof v === 'number' && Number.isFinite(v) ? v : null
  }
  return [...rows].sort((x, y) => {
    const a = value(x)
    const b = value(y)
    if (a == null && b == null) return 0
    if (a == null) return 1
    if (b == null) return -1
    return asc ? a - b : b - a
  })
}

function marketRank(req: MarketRankRequest): MarketRankResult {
  const limit = req.limit > 0 ? req.limit : 100
  const minute = Math.floor(marketTimeMs() / 60000)
  const fetchedAt = marketClock()
  const base = {field: req.field, asc: req.asc, universe: RANK_UNIVERSE, quoted: 5108, matched: 5108, fetched_at: `${MINUTE_DATE} ${fetchedAt}`}
  const mode = rankMode()
  if (mode === 'building') {
    // 冷启动：Go 正在同步建全市场快照，返回空包而不是错误（R-WB-160 验收 a）
    return {rows: [], ...base, quoted: 0, matched: 0, as_of: '', error: ''}
  }
  if (mode === 'empty') {
    // 快照建好了、确实一只都没排上（quoted 有值）；quoted=0 是「还在建快照」，走 loading 那句话
    return {rows: [], ...base, matched: 0, as_of: `${MINUTE_DATE} 15:00:00`, error: ''}
  }
  // 样板的刷新失败沿用同一份固定快照；独立的 ?wb_rank=stale 仍模拟前一分钟。
  const lag = mode === 'stale' && sampleTime == null ? 1 : 0
  const rows = sortRankRows(rankRows(minute - lag), req.field, req.asc).slice(0, limit)
  if (mode === 'stale') {
    const asOf = lag ? '14:59:00' : '15:00:00'
    const error = sampleTime ? '样板：全市场快照刷新失败' : '模拟：本轮全市场快照刷新失败（?wb_rank=stale）'
    return {rows, ...base, as_of: `${MINUTE_DATE} ${asOf}`, stale: true, error}
  }
  return {rows, ...base, as_of: `${MINUTE_DATE} 15:00:00`, error: ''}
}

// —— 板块（浏览器 mock）——
// 行业 / 概念各一组板块（东财 BK 口径：code=BK####，金额=元、百分数=%）。同一板块的数值由 code 哈希决定，
// 每分钟小幅抖动；排序在本地做，未知排最后。板块字典（GetAllBKCodes/GetAllConceptCodes）与排行行用
// 同一份 code↔name，异动页点行才能把财联社的板块名映射回同一个 BK。
// 故意把「有色」留出字典（它只在异动里出现）：预览里能看到灰色、点了提示「东财没有同名板块」那一档。
// 注入：?wb_board=empty（真的没有板块）/ ?wb_fail=board（整条失败）/ ?wb_fail=bk（字典失败）。
const BOARD_MODE = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_board') : null
const BOARD_INDUSTRIES: BKCode[] = [
  '半导体', '银行', '保险', '证券', '白酒', '光伏设备', '电池', '军工', '煤炭', '有色金属',
  '汽车整车', '医药生物', '房地产开发', '工程机械', '通信设备', '计算机设备', '软件服务', '电力',
  '石油行业', '化学制品', '农牧饲渔', '家电行业', '钢铁行业', '航运港口',
].map((name, i) => ({code: 'BK' + (1000 + i * 7), name}))
const BOARD_CONCEPTS: BKCode[] = [
  '算力', '算力租赁', '华为概念', '低空经济', '半导体设备', '光伏概念', '军工概念', '煤炭概念',
  '稀有金属', '数据要素', '机器人', '固态电池', '储能', '氢能源', '光刻机', '国资云',
  '中特估', '高股息', '次新股', 'AI手机',
].map((name, i) => ({code: 'BK' + (2000 + i * 5), name}))
BOARD_CONCEPTS.push({code: OPTICAL_MODULE_BOARD.code, name: OPTICAL_MODULE_BOARD.name})
// 领涨股直接取 SEEDS 真实个股与同日涨幅，且按板块涨跌匹配正向领涨标的，杜绝「板块大涨、领涨股却收绿」的违和数
const BOARD_STRONG_LEADERS = [
  'sh688256', 'sz300308', 'sz300750', 'sz300059', 'sz300124',
  'sh601138', 'sh600519', 'sh601318', 'sz002241', 'sh600000',
]
const BOARD_MILD_LEADERS = [
  'sh601888', 'sz002371', 'sz000002', 'sz000001', 'sh600584', 'sh688012', 'sz002156',
]
const BOARD_PINNED_LEADER: Record<string, string> = {
  半导体: 'sh688256', 电池: 'sz300750', 证券: 'sz300059', 白酒: 'sh600519',
  通信设备: 'sz300308', 银行: 'sh600000', 保险: 'sh601318', 消费电子: 'sz002241',
  算力: 'sh688256', 算力租赁: 'sz300308', 固态电池: 'sz300750', 储能: 'sz300750',
  机器人: 'sz300124', 光刻机: 'sz002371', AI手机: 'sz002241', 光模块: 'sz300308',
}

function boardRowsOf(type: 'industry' | 'concept', minute: number): BoardRankRow[] {
  const dict = type === 'concept' ? BOARD_CONCEPTS : BOARD_INDUSTRIES
  return dict.map(({code, name}) => {
    const h = hash(code!)
    const a = rng(h)
    const b = rng(h ^ Math.imul(minute, 2654435761))
    const randomPct = +((b() * 2 - 1) * 4.6).toFixed(2)
    const opticalModule = code === OPTICAL_MODULE_BOARD.code ? OPTICAL_MODULE_BOARD : null
    const pct = opticalModule ? +((opticalModule.target / opticalModule.pre - 1) * 100).toFixed(2) : randomPct
    const mainNet = Math.round((b() * 2 - 1) * 9.2e9)
    const memberTotal = 28 + Math.round(a() * 54)
    // 上涨占比随板块涨幅平滑倾斜，保留少量权重拉升分化样本
    const upShare = Math.max(0.12, Math.min(0.88, 0.5 + pct * 0.068 + (a() - 0.5) * 0.14))
    const up = Math.round(memberTotal * upShare)
    const down = Math.max(1, memberTotal - up)
    const pool = pct >= 1.5 ? BOARD_STRONG_LEADERS : BOARD_MILD_LEADERS
    const lCode = BOARD_PINNED_LEADER[name ?? ''] ?? pool[Math.floor(a() * pool.length)]
    const ls = SEEDS[lCode]
    const lPre = ls ? (ls.pre ?? ls.base) : 10
    const lPct = ls && lPre > 0 ? +(((ls.base / lPre) - 1) * 100).toFixed(2) : Math.max(pct + 1.2, 1.5)
    return {
      code: code!,
      name: name!,
      price: opticalModule?.target ?? +(900 + a() * 3200).toFixed(2),
      change_pct: pct,
      main_net: mainNet,
      main_pct: +((b() * 2 - 1) * 12).toFixed(2),
      up_count: up,
      down_count: down,
      leader: ls?.name ?? '寒武纪',
      leader_code: lCode,
      leader_pct: lPct,
      super_large_net: Math.round(mainNet * 0.55),
      large_net: Math.round(mainNet * 0.45),
      medium_net: Math.round(-mainNet * 0.3),
      small_net: Math.round(-mainNet * 0.7),
    }
  })
}

function boardRank(type: 'industry' | 'concept', sort: string, asc: boolean, limit: number): BoardRankResult {
  const minute = Math.floor(marketTimeMs() / 60000)
  const rows = boardRowsOf(type, minute)
  const base = {type, sort, asc, limit: limit > 0 ? limit : 100, total: rows.length, provider: '东财 clist', as_of: `${MINUTE_DATE} 15:00:00`, as_of_from_rows: true, error: ''}
  if (BOARD_MODE === 'empty') return {rows: [], ...base, total: 0, as_of: '', as_of_from_rows: false}
  const value = (r: BoardRankRow): number | null => {
    const v = (r as unknown as Record<string, unknown>)[sort === 'main' ? 'main_net' : 'change_pct']
    return typeof v === 'number' && Number.isFinite(v) ? v : null
  }
  const sorted = [...rows].sort((x, y) => {
    const p = value(x)
    const q = value(y)
    if (p == null && q == null) return 0
    if (p == null) return 1
    if (q == null) return -1
    return asc ? p - q : q - p
  }).slice(0, base.limit)
  return {rows: sorted, ...base}
}

// —— 行业板块目录（浏览器 mock，替身 Go 的 data.GetBoardTaxonomy）——
// 真实目录有 496 个节点（WB-BOARD-TAXONOMY-GO）；mock 只镜像三条真实链（传媒/银行），
// 其余行业按一级、父未知、家数未知给出——正好把「有层级」与「未分类/—」两种显示一起验到。
// 注入：?wb_tax=missing（旧 exe 没有这条绑定，界面全「未分类」）/?wb_tax=partial（只给一级，二三级缺失）。
const TAX_MODE = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_tax') : null
const MOCK_TAX_CHAINS: BoardTaxonomyNode[] = [
  // code / name / rank / parent / stock_count 照真实目录（built_at 2026-11-09T04:48:11）
  {code: 'BK0486', name: '传媒', rank: 1, parent: null, stock_count: 128},
  {code: 'BK1221', name: '数字媒体', rank: 2, parent: 'BK0486', stock_count: 15},
  {code: 'BK1296', name: '视频媒体', rank: 3, parent: 'BK1221', stock_count: 1},
  {code: 'BK1283', name: '银行', rank: 1, parent: null, stock_count: 42},
  {code: 'BK0475', name: '银行Ⅱ', rank: 2, parent: 'BK1283', stock_count: 42},
  {code: 'BK1611', name: '国有大型银行Ⅲ', rank: 3, parent: 'BK0475', stock_count: 6},
]
// 传媒/银行两条链的板块在榜单里也要出现（真实 GetBoardRank 同样是 1/2/3 级混在一起）
BOARD_INDUSTRIES.push(
  {code: 'BK0486', name: '传媒'},
  {code: 'BK1221', name: '数字媒体'},
  {code: 'BK1296', name: '视频媒体'},
  {code: 'BK0475', name: '银行Ⅱ'},
  {code: 'BK1611', name: '国有大型银行Ⅲ'},
)

function mockTaxCatalog(): BoardTaxonomyNode[] {
  if (TAX_MODE === 'missing') return []
  const ones = BOARD_INDUSTRIES
    .filter(b => !MOCK_TAX_CHAINS.some(t => t.code === b.code))
    .map(b => ({code: b.code!, name: b.name!, rank: 1, parent: null as string | null, stock_count: null as number | null}))
  if (TAX_MODE === 'partial') return [...ones, ...MOCK_TAX_CHAINS.filter(x => x.rank === 1)]
  return [...ones, ...MOCK_TAX_CHAINS]
}

function mockTaxonomy(code: string): BoardTaxonomyResult {
  const cat = mockTaxCatalog()
  const c = String(code || '').trim().toUpperCase()
  const built = '2026-11-09T04:48:11+08:00'
  if (!cat.length) return {known: false, code: c, error: 'catalog_unavailable', built_at: built}
  if (!c) return {known: true, code: '', children: cat.filter(n => n.rank === 1), built_at: built}
  const node = cat.find(n => n.code === c)
  if (!node) return {known: false, code: c, error: 'not_found', built_at: built}
  return {known: true, code: c, node, children: cat.filter(n => n.parent === c), built_at: built}
}

// —— 计划批准闸（浏览器 mock，替身 Go 的 ai:plan / PlanGateDecide / PlanGateStatus）——
// 只在 ?wb_plan=1 时生效：订阅后发一份三步计划，决定后回 plan_state。默认（不开闸）什么都不发，
// 与真机「闸关着」完全一致；真机验证仍以测试实例 + GO_STOCK_PLAN_GATE=1 为准。
const PLAN_MODE = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_plan') : null
// ?wb_step=1：聊天流里注入 reasoning([STEP]) 与 step 事件，验收实时状态条（R-WB-190 环节 4）
const STEP_MODE = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_step') : null
const PLAN_SESSION = 'mock-plan-session'
const planListeners = new Set<(e: AiPlanEvent) => void>()
let mockPlan: PlanGateRecord | null = null
/** 最近一次 PlanGateDecide 的实参原样（验收脚本读它核对五种决定的载荷） */
let lastDecide: {runID: string; decision: string; steps: string[]; note: string} | null = null

function planRecord(runId: string, state: PlanGateState, approved: string[] = [], note = ''): PlanGateRecord {
  const now = new Date()
  const plan = [
    '取沪深两市当日涨跌与涨停家数（market.getSnapshot）',
    '取行业板块前 10 的涨幅与主力净额（panel.getSnapshot: board）',
    '把两组数按同一时点对齐，写成一段复盘结论',
  ]
  return {
    sessionId: PLAN_SESSION, runId, checkpointId: `cp-${runId}`, plan,
    approvedSteps: approved, planPath: `agent-plans/${PLAN_SESSION}/${runId}.md`,
    state, note,
    createdAt: now.toISOString(), updatedAt: now.toISOString(),
    expiresAt: new Date(now.getTime() + 30 * 60000).toISOString(),
    checkpointKept: state === 'canceled' || state === 'pending',
  }
}

function emitMockPlan(type: 'plan' | 'plan_state', overrides: Partial<PlanGateRecord> = {}): PlanGateRecord | null {
  if (!mockPlan && type === 'plan_state') return null
  // 新的 `plan` 就是一份新计划：换了 runId 时从干净记录开始（状态/批准集不带过来）
  const fresh = type === 'plan' && (!mockPlan || (overrides.runId && overrides.runId !== mockPlan.runId))
  const base = fresh ? planRecord(overrides.runId ?? 'mock-run-1', 'pending') : (mockPlan ?? planRecord('mock-run-1', 'pending'))
  const rec = {...base, ...overrides} as PlanGateRecord
  mockPlan = rec
  const payload: AiPlanEvent = {
    id: rec.runId, type, sessionId: rec.sessionId, runId: rec.runId, state: rec.state,
    plan: rec.plan, approvedSteps: rec.approvedSteps ?? [], planPath: rec.planPath,
    checkpointId: rec.checkpointId, expiresAt: rec.expiresAt,
    // 执行期进度（R-WB-190）：只在给了的时候带，没给就是「这一版后端不报进度」
    ...(rec.currentStep ? {currentStep: rec.currentStep} : {}),
    ...(rec.completedSteps?.length ? {completedSteps: rec.completedSteps} : {}),
    ...(rec.note ? {note: rec.note} : {}),
  }
  for (const cb of planListeners) { try { cb(payload) } catch { /* 界面自己的异常不扩大 */ } }
  return rec
}

// 调试钩子（只在 ?wb_plan=1 时挂）：验收脚本据此造「旧 run 的迟到事件」「过期」等场景
if (PLAN_MODE === '1' && typeof window !== 'undefined') {
  ;(window as unknown as Record<string, unknown>).__wbPlanMock = {
    emit: (type: 'plan' | 'plan_state', overrides: Partial<PlanGateRecord>) => emitMockPlan(type, overrides),
    state: () => mockPlan,
    lastDecide: () => lastDecide,
  }
}

// —— 判断卡（浏览器 mock，替身 Go 的 wb_propose_judgment 事件与四条绑定）——
// ?wb_judge=1：聊天流里发一张候选判断卡；确认冻结/丢弃与按日对照在内存里替换，
// 供浏览器验收卡片交互与复盘对照条。真机走 Go 的 SQLite 冻结账本。
const JUDGE_MODE = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_judge') : null
const mockJudgments = new Map<string, JudgmentCandidateWire>()
let mockRecordSeq = 0

function seedMockJudgment(): JudgmentCandidateWire {
  const c: JudgmentCandidateWire = {
    candidateId: 'C-MOCK-0001',
    target: 'sh600519', targetName: '贵州茅台',
    thesis: '白酒补涨，量能回升', invalidation: '跌破前低或缩量滞涨即错',
    propositionKind: 'stock_close_change_pct_gt',
    proposition: '下一交易日 600519 收盘涨跌幅 > 2%',
    threshold: 2, p: 0.7, asOf: '2026-11-11 20:00:00', settleDate: '2026-11-12',
    evidenceRefs: ['archive-mock'], status: 'candidate',
  }
  mockJudgments.set(c.candidateId, c)
  return c
}

function freezeMockJudgment(candidateId: string): JudgmentRecordWire {
  const c = mockJudgments.get(candidateId)
  if (!c) throw new Error(`候选卡 ${candidateId} 不存在`)
  if (c.status !== 'candidate') throw new Error(`候选卡 ${candidateId} 当前状态是 ${c.status}，不能再次冻结`)
  const rec: JudgmentRecordWire = {
    recordId: `J-MOCK-${String(++mockRecordSeq).padStart(4, '0')}`, version: 1,
    candidateId: c.candidateId, target: c.target, targetName: c.targetName,
    thesis: c.thesis, invalidation: c.invalidation,
    propositionKind: c.propositionKind, proposition: c.proposition, threshold: c.threshold,
    p: c.p, asOf: c.asOf, settleDate: c.settleDate,
    contentSha256: 'mock'.padEnd(64, '0'),
  }
  mockJudgments.set(candidateId, {...c, status: 'frozen', frozenRecordId: rec.recordId})
  return rec
}

/** 冻结前微调：与 Go 一样只改候选态卡片，改完仍是候选；p 越界按 Go 的话术报错。 */
function updateMockJudgment(edit: JudgmentEditWire): JudgmentCandidateWire {
  const c = mockJudgments.get(edit.candidateId)
  if (!c) throw new Error(`候选卡 ${edit.candidateId} 不存在`)
  if (c.status !== 'candidate') throw new Error(`候选卡 ${edit.candidateId} 当前状态是 ${c.status}，不能修改`)
  if (!(edit.p >= 0 && edit.p <= 1)) throw new Error(`p（主观概率）必须在 0.00–1.00 之间，收到 ${edit.p}`)
  const next: JudgmentCandidateWire = {
    ...c,
    target: edit.target || c.target,
    targetName: edit.targetName,
    thesis: edit.thesis,
    invalidation: edit.invalidation,
    propositionKind: edit.propositionKind,
    proposition: edit.proposition,
    threshold: edit.threshold,
    p: edit.p,
    evidenceRefs: edit.evidenceRefs,
  }
  mockJudgments.set(c.candidateId, next)
  return next
}

function mockReview(date: string): JudgmentReviewWire {
  const results: JudgmentResultWire[] = []
  for (const c of mockJudgments.values()) {
    if (c.status !== 'frozen' || c.settleDate !== date) continue
    const brier = Math.pow(c.p - 1, 2)
    results.push({
      record: {
        recordId: c.frozenRecordId ?? '', version: 1, candidateId: c.candidateId,
        target: c.target, targetName: c.targetName, thesis: c.thesis, invalidation: c.invalidation,
        propositionKind: c.propositionKind, proposition: c.proposition, threshold: c.threshold,
        p: c.p, asOf: c.asOf, settleDate: c.settleDate, contentSha256: 'mock'.padEnd(64, '0'),
      },
      settlement: {
        recordId: c.frozenRecordId ?? '', settleDate: date, outcome: 'hit',
        reason: '', brier, dataAsOf: date, dataProvider: '浏览器 mock',
      },
    })
  }
  const hit = results.filter(r => r.settlement.outcome === 'hit').length
  const meanBrier = results.length ? results.reduce((s, r) => s + (r.settlement.brier ?? 0), 0) / results.length : null
  return {date, results, total: results.length, hit, miss: 0, pending: 0, unresolvable: 0, meanBrier}
}


// —— 板块成分股（浏览器 mock）——
// 同一个 BK 同一分钟给出同一组成分股；不同 BK 抽到的名单不同（按 hash(bk+code) 排序取前 N）。
// 代码沿用 SEEDS 里的真实票：mock 的 Follow 只认 SEEDS，不这么抽的话「右键加自选」对这些行一定失败。
// 注入：?wb_board=empty 时给空列表（真的没有成分股）；?wb_fail=constituents 整条失败。
const CONSTITUENT_CAP = 24

const SECTOR_ROSTERS: Record<string, readonly string[]> = {
  BK1033: [
    'sz300750', 'sz300124', 'sz002371', 'sh600584', 'sh688012', 'sz002156',
    'sz002049', 'sz300661', 'sz002460', 'sz300014', 'sz002594', 'sh601012', 'sz300274',
  ],
  // 行业榜「电池」（BK1042）与「半导体」（BK1000）映射到同一份精选成分股名单
  BK1042: [
    'sz300750', 'sz300124', 'sz002371', 'sh600584', 'sh688012', 'sz002156',
    'sz002049', 'sz300661', 'sz002460', 'sz300014', 'sz002594', 'sh601012', 'sz300274',
  ],
  BK0475: [
    'sh688256', 'sz300308', 'sh601138', 'sz002371', 'sh600584', 'sh688012',
    'sz002156', 'sz002049', 'sz300661', 'sh688981', 'sh688041', 'sh603501',
  ],
  BK1000: [
    'sh688256', 'sz300308', 'sh601138', 'sz002371', 'sh600584', 'sh688012',
    'sz002156', 'sz002049', 'sz300661', 'sh688981', 'sh688041', 'sh603501',
  ],
  BK9001: [
    'sh688256', 'sz300750', 'sh688012', 'sz002156', 'sz002049',
    'sz300661', 'sh688981', 'sz002460', 'sz300014', 'sz002475',
    'sz002594', 'sh601012', 'sz300274', 'sh688041', 'sh603501', 'sh600036', 'sz002371',
  ],
}

function constituentRows(bkCode: string, _minute: number): BKConstituentStock[] {
  const upper = bkCode.toUpperCase()
  const curated = SECTOR_ROSTERS[upper]
  const codes = curated
    ? [...curated]
    : Object.keys(SEEDS)
        .filter(code => /^(sh6\d{5}|sz0\d{5}|sz3\d{5}|bj\d{6})$/.test(code))
        .sort((x, y) => hash(bkCode + x) - hash(bkCode + y))
        .slice(0, CONSTITUENT_CAP)

  return codes.flatMap(code => {
    const s = SEEDS[code]
    if (!s) return []
    const a = rng(hash('cons:' + code))
    const price = s.base
    const pre = s.pre
    const pct = pre != null && pre > 0 ? +(((price / pre) - 1) * 100).toFixed(2) : 0
    const change = pre != null ? +(price - pre).toFixed(2) : 0
    const ratio = s.limitRatio ?? 0.1
    const limitPrice = pre != null ? +(pre * (1 + ratio)).toFixed(2) : +(price * 1.1).toFixed(2)
    const deal = s.amount ?? Math.round(1.2e9 + a() * 4.5e9)
    const flowMv = s.floatMv ?? Math.round(4e10 + a() * 4e11)
    const mainSign = pct === 0 ? 0 : pct > 0 ? 1 : -1
    const mainNet = mainSign === 0 ? 0 : Math.round(mainSign * deal * (0.04 + a() * 0.09))
    return [{
      code: code.replace(/^(sh|sz|bj)/, ''),
      name: s.name,
      price,
      changePercent: pct,
      change,
      volume: Math.round(deal / Math.max(1, price * 100)),
      dealAmount: deal,
      turnoverRate: s.turnover ?? +(0.8 + a() * 6).toFixed(2),
      volumeRatio: +(0.6 + a() * 2.4).toFixed(2),
      flowMarketCap: flowMv,
      totalMarketCap: Math.round(flowMv * 1.18),
      peRatio: +(12 + a() * 48).toFixed(1),
      pbRatio: +(1.1 + a() * 4.8).toFixed(2),
      mainNetInflow: mainNet,
      mainNetInflowPct: deal > 0 ? +((mainNet / deal) * 100).toFixed(2) : 0,
      limitPrice,
      limitUp: price >= limitPrice - 0.005,
    }]
  })
}

// —— 成分股分时（浏览器 mock，替身 Go 的 GetMinuteSparks）：与分时 mock 同一条路径 ——
const BOARD_MINUTE_TIMES = () => minuteTimes(11 * 60 + 29, 13 * 60, 14 * 60 + 59)

// —— 盘中固定看板（浏览器 mock，替身 Go 的 GetIntradayPulse / GetBoardFlowLines）——
// 5 分钟格与 Go market.ContinuousBuckets(5) 同口径：09:35…11:30、13:05…15:00，共 48 格。
// 注入：?wb_fail=pulse / ?wb_fail=flowlines 整条失败；?wb_pulse=noprev 时前一交易日没有留存。
const PULSE_MODE = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_pulse') : null

function fiveMinuteClocks(): string[] {
  const out: string[] = []
  const push = (m: number) => out.push(`${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`)
  for (let m = 9 * 60 + 35; m <= 11 * 60 + 30; m += 5) push(m)
  for (let m = 13 * 60 + 5; m <= 15 * 60; m += 5) push(m)
  return out
}

function pulseRows(seed: string, upBase: number, ztEnd: number): IntradayPulseRowWire[] {
  const r = rng(hash(seed))
  const clocks = fiveMinuteClocks()
  let up = upBase
  let median = 0
  let sh = 0
  return clocks.map((t, i) => {
    up = Math.max(400, Math.min(4800, up + Math.round((r() - 0.48) * 260)))
    median = Math.max(-3, Math.min(3, median + (r() - 0.5) * 0.18))
    sh = Math.max(-2.5, Math.min(2.5, sh + (r() - 0.5) * 0.12))
    const k = (i + 1) / clocks.length
    const zt = Math.round(ztEnd * (0.35 + 0.65 * k) + (r() - 0.5) * 4)
    const zb = Math.round(zt * (0.12 + r() * 0.15))
    return {
      time: t, up, down: 5200 - up - 120, flat: 120, median: +median.toFixed(3),
      amount_total: Math.round(1.8e12 * k * (0.9 + r() * 0.2)), sh_index_pct: +sh.toFixed(3),
      zt, zb, dt: Math.round(3 + r() * 6), seal_rate: +((zt / Math.max(1, zt + zb)) * 100).toFixed(2),
      max_board: 3 + Math.floor(k * 3), y_rate: +(30 + r() * 30).toFixed(2),
      // 11 档（涨停 → 跌停），按当时的上涨家数缩放一份固定形状，合计约等于涨 + 平 + 跌
      bins: [0.013, 0.036, 0.06, 0.139, 0.27, 0.081, 0.19, 0.114, 0.062, 0.035, 0.0023].map((f, j) =>
        Math.round(f * 5200 * (j < 5 ? up / 2680 : j > 5 ? (5080 - up) / 2400 : 1))),
    }
  })
}

function intradayPulseMock(): IntradayPulseWire {
  const prevDate = '2026-11-05'
  const prev = PULSE_MODE === 'noprev' ? [] : pulseRows('pulse-prev', 2300, 46)
  return {
    trade_date: MINUTE_DATE, prev_date: prevDate, phase: 'closed',
    today: pulseRows('pulse-today', 2800, 62), prev,
    fetched_at: marketFetchedAt(),
    ...(prev.length ? {} : {prev_note: `本机没有 ${prevDate} 的盘中留存，昨日同期虚线画不出来`}),
  }
}

function boardFlowLinesMock(kind: string, top: number): BoardFlowLinesWire {
  const k = kind === 'concept' ? 'concept' : 'industry'
  const rows = boardRowsOf(k, Math.floor(marketTimeMs() / 60000))
  const times = fiveMinuteClocks()
  const n = Math.max(1, Math.min(15, top || 8))
  const sorted = [...rows].filter(x => typeof x.main_net === 'number').sort((a, b) => (b.main_net as number) - (a.main_net as number))
  const line = (x: BoardRankRow) => {
    const r = rng(hash(x.code + k))
    const end = x.main_net as number
    // 大致线性走到收盘值，叠一点噪声；部分板块中途先冲高再回落（看得到「拐头」）
    const bump = r() < 0.35 ? Math.abs(end) * 0.6 : 0
    const values = times.map((_, i) => {
      const t = (i + 1) / times.length
      const hump = bump * Math.sin(Math.PI * Math.min(1, t * 1.25))
      return Math.round(end * t + hump * Math.sign(end || 1) + (r() - 0.5) * Math.abs(end) * 0.08)
    })
    values[values.length - 1] = end
    return {code: x.code, name: x.name, last: end, values, streak: Math.sign(end) * (1 + (hash(x.code) % 4))}
  }
  return {
    kind: k, date: MINUTE_DATE, times, as_of: `${MINUTE_DATE} 15:00:12`,
    inflow: sorted.filter(x => (x.main_net as number) > 0).slice(0, n).map(line),
    outflow: [...sorted].reverse().filter(x => (x.main_net as number) < 0).slice(0, n).map(line),
    total: rows.length, fetched_at: marketFetchedAt(),
  }
}

function minuteSparksMock(codes: string[]): MinuteSparksWire {
  const items = [...new Set(codes.map(c => String(c).toLowerCase()))].slice(0, 40).map(code => {
    const rows = minuteSeries(code, BOARD_MINUTE_TIMES(), true)
    return {
      code,
      date: MINUTE_DATE,
      pre_close: minuteSeed(code).pre,
      provider: MINUTE_TDX === '1' ? '通达信' : '腾讯',
      points: rows.map(r => ({time: r.t, price: r.p})),
    }
  })
  return {items, errors: null, fetched_at: marketFetchedAt()}
}

/** 成分股数据包（与 Go `bkConstituentsPacket` 同形）：状态由 `?wb_board=` 注入，
 *  两种打折形态各一条——partial 保留已取行并点名失败页，unavailable 的 data 为 null。
 *  `?wb_fail=constituents` 走 reject，验的则是「桥本身失败」，不是包状态。 */
function constituentsPacketOf(bkCode: string): BKConstituentsPacket {
  const bk = String(bkCode || '').trim()
  const fetchedAt = marketFetchedAt()
  const units: Record<string, string> = {
    price: '元', change: '元', amount: '元', volume: '手',
    turnover_rate: '百分数（3.5 表示 3.5%）', volume_ratio: '倍',
    float_mv: '元', total_mv: '元', pe: '倍', pb: '倍',
    main_net: '元', main_net_pct: '百分数（3.5 表示 3.5%）',
  }
  const shell = {
    layer: 'live' as const,
    provider: '东财 push2 clist',
    projection: 'constituents',
    params: {code: bk},
    as_of: `${MINUTE_DATE} 15:00`,
    fetched_at: fetchedAt,
    units,
  }
  const note = (body: string) => `${body}成分股行情源没给行情时间，as_of 留空（as_of 只写行情时点，不拿取数时刻顶替；本次取数见 fetched_at）`
  if (!bk) {
    return {
      ...shell,
      status: 'empty',
      errors: {code: '板块代码为空'},
      note: note('源确认该板块成分股为零（total=0）。'),
      data: {source_total: 0, fetched: 0, failed_pages: [], rows: []},
    }
  }
  if (BOARD_MODE === 'unavailable') {
    return {
      ...shell,
      status: 'unavailable',
      errors: {fetch: '东财 push2 clist 首请求失败（mock）'},
      note: note('成分股抓取失败，未取到任何行：原因见 errors。'),
      data: null,
    }
  }
  const all = constituentRows(bk, Math.floor(marketTimeMs() / 60000))
  const rowOf = (r: BKConstituentStock): BKConstituentPacketRow => ({
    code: r.code, name: r.name, price: r.price, change_pct: r.changePercent,
    change: r.change, volume: r.volume, amount: r.dealAmount, turnover_rate: r.turnoverRate,
    volume_ratio: r.volumeRatio, float_mv: r.flowMarketCap, total_mv: r.totalMarketCap,
    pe: r.peRatio, pb: r.pbRatio, main_net: r.mainNetInflow, main_net_pct: r.mainNetInflowPct,
    limit_price: r.limitPrice, limit_up: r.limitUp,
  })
  if (BOARD_MODE === 'empty') {
    return {
      ...shell,
      status: 'empty',
      errors: {},
      note: note('源确认该板块成分股为零（total=0）。'),
      data: {source_total: 0, fetched: 0, failed_pages: [], rows: []},
    }
  }
  if (BOARD_MODE === 'partial') {
    const kept = all.slice(0, Math.max(1, Math.ceil(all.length / 2)))
    const sourceTotal = all.length + 16
    return {
      ...shell,
      status: 'partial',
      errors: {page2: '东财 push2 clist 第 2 页超时（mock）', page3: '东财 push2 clist 第 3 页超时（mock）'},
      note: note(`部分页失败（失败页 [2 3]），保留已取 ${kept.length} 行、源报 total=${sourceTotal}。`),
      data: {source_total: sourceTotal, fetched: kept.length, failed_pages: [2, 3], rows: kept.map(rowOf)},
    }
  }
  return {
    ...shell,
    status: 'ok',
    errors: {},
    note: note(''),
    data: {source_total: all.length, fetched: all.length, failed_pages: [], rows: all.map(rowOf)},
  }
}

// —— 池子快照 / 连板天梯（浏览器 mock）——
// 与 Go data.GetPoolSnapshot / GetLadderHistory 同形状：四池 + counts/ladder/promotion，errors 按池名或日期。
// 代码用 SEEDS 里的真实票（不带交易所前缀，与东财池子原样一致），右键加自选在浏览器里也能真的写进自选。
// 特意留了几处「取不到」：300124 没有首封时间与炸板次数、601888 没有涨停原因、000002 没有行业——
// 界面必须显示「—」，不能把这些写 0 或空串。
// 注入：?wb_fail=pool|ladder 整条失败；?wb_pool_err=ZB,DT（页面里写 window.__wbPoolErr=['ZB'] 同义）
// 让某几个池没取到；?wb_ladder_err=20261103 让天梯缺那一天。
const POOL_DATE = '20261106'
const POOL_AT = '2026-11-06 15:00:05'

const ZT_MOCK: PoolStock[] = [
  {code: '300750', name: '宁德时代', price: 295.20, change_pct: 20, amount: 8.6e9, float_mv: 1.28e12, turnover: 3.4, amplitude: 18.6, board_type: '换手', board_count: 5, days: 7, boards: 5, first_seal: '09:31:12', last_seal: '14:32:05', seal_fund: 3.21e8, seal_breaks: 0, industry: '电池', reason: '固态电池+储能'},
  {code: '300308', name: '中际旭创', price: 453.60, change_pct: 20, amount: 6.1e9, float_mv: 5.08e11, turnover: 4.8, amplitude: 16.2, board_type: '换手', board_count: 4, days: 5, boards: 4, first_seal: '09:34:40', last_seal: '13:11:02', seal_fund: 2.05e8, seal_breaks: 1, industry: '通信设备', reason: 'CPO+800G'},
  {code: '688256', name: '寒武纪', price: 1524.00, change_pct: 20, amount: 9.4e9, float_mv: 6.36e11, turnover: 2.1, amplitude: 19.4, board_type: '换手', board_count: 4, days: 4, boards: 4, first_seal: '10:02:18', last_seal: '14:05:44', seal_fund: 1.77e8, seal_breaks: 2, industry: '半导体', reason: '国产算力'},
  {code: '300059', name: '东方财富', price: 28.80, change_pct: 20, amount: 7.2e9, float_mv: 4.55e11, turnover: 5.6, amplitude: 17.5, board_type: '换手', board_count: 3, days: 4, boards: 3, first_seal: '09:45:03', last_seal: '11:02:31', seal_fund: 9.8e7, seal_breaks: 1, industry: '证券', reason: '券商+互联网'},
  {code: '601138', name: '工业富联', price: 64.57, change_pct: 10, amount: 5.4e9, float_mv: 1.28e12, turnover: 1.8, amplitude: 9.2, board_type: 'T字', board_count: 3, days: 3, boards: 3, first_seal: '10:31:55', last_seal: '14:20:09', seal_fund: 1.32e8, seal_breaks: 3, industry: '消费电子', reason: 'AI服务器'},
  {code: '430047', name: '诺思兰德', price: 20.80, change_pct: 30, amount: 3.1e8, float_mv: 6.2e9, turnover: 12.4, amplitude: 24.5, board_type: '换手', board_count: 2, first_seal: '09:52:41', last_seal: '09:52:41', seal_fund: 2.4e7, seal_breaks: 0, industry: '生物制品', reason: '创新药'},
  {code: '600000', name: '浦发银行', price: 11.55, change_pct: 10, amount: 2.2e9, float_mv: 3.39e11, turnover: 0.9, amplitude: 0, board_type: '一字', board_count: 2, first_seal: '09:30:00', last_seal: '09:30:00', seal_fund: 4.1e7, seal_breaks: 0, industry: '银行', reason: '银行+化债'},
  {code: '600519', name: '贵州茅台', price: 1597.20, change_pct: 10, amount: 4.8e9, float_mv: 2.01e12, turnover: 0.3, amplitude: 8.8, board_type: '换手', board_count: 1, first_seal: '14:41:20', last_seal: '14:41:20', seal_fund: 6.5e7, seal_breaks: 2, industry: '白酒', reason: '白酒+回购'},
  {code: '601318', name: '中国平安', price: 62.37, change_pct: 10, amount: 3.6e9, float_mv: 6.72e11, turnover: 0.7, amplitude: 7.4, board_type: '换手', board_count: 1, first_seal: '11:18:07', last_seal: '11:18:07', seal_fund: 3.3e7, seal_breaks: 1, industry: '保险', reason: '保险+高股息'},
  // 首封时间、炸板次数、形态与振幅取不到：界面必须显示「—」，与浦发银行真实 0.00% / 0 次严格区分
  {code: '300124', name: '汇川技术', price: 70.20, change_pct: 20, amount: 1.9e9, float_mv: 1.89e11, turnover: 2.6, board_count: 1, industry: '自动化设备', reason: '机器人'},
]

const ZB_MOCK: PoolStock[] = [
  {code: '000002', name: '万科A', price: 10.21, change_pct: 4.18, amount: 2.8e9, float_mv: 9.92e10, turnover: 3.3, amplitude: 7.8, first_seal: '10:12:33', limit_price: 10.78, seal_breaks: 2, industry: '房地产', reason: '地产+化债'},
  // 行业与涨停原因都取不到
  {code: '601888', name: '中国中免', price: 86.58, change_pct: 6.10, amount: 1.4e9, float_mv: 1.79e11, turnover: 1.1, amplitude: 6.9, first_seal: '13:44:08', limit_price: 89.76, seal_breaks: 1},
]

const DT_MOCK: PoolStock[] = [
  {code: '600036', name: '招商银行', price: 38.88, change_pct: -10, amount: 2.1e9, float_mv: 9.81e11, turnover: 0.4, amplitude: 8.5, last_seal: '14:52:10', seal_fund: 5.2e7, days: 2, industry: '银行'},
]

const YZT_MOCK: PoolStock[] = [
  {code: '300750', name: '宁德时代', price: 295.20, change_pct: 20, amount: 8.6e9, float_mv: 1.28e12, turnover: 3.4, amplitude: 18.6, prev_board: 4, limit_price: 295.20, first_seal: '09:31:12', last_seal: '14:32:05', industry: '电池'},
  {code: '300308', name: '中际旭创', price: 453.60, change_pct: 20, amount: 6.1e9, float_mv: 5.08e11, turnover: 4.8, amplitude: 16.2, prev_board: 3, limit_price: 453.60, first_seal: '09:34:40', last_seal: '13:11:02', industry: '通信设备'},
  {code: '000002', name: '万科A', price: 10.21, change_pct: 4.18, amount: 2.8e9, float_mv: 9.92e10, turnover: 3.3, amplitude: 7.8, prev_board: 2, limit_price: 10.78, first_seal: '10:12:33', industry: '房地产'},
  {code: '688981', name: '中芯国际', price: 88.38, change_pct: -1.80, amount: 4.6e9, float_mv: 7.05e11, turnover: 2.4, amplitude: 5.4, prev_board: 1, limit_price: 108.00, industry: '半导体'},
]

/** 与 Go poolCounts 同口径：某池没取到时它的数组为空，这里的 0 由调用方按 errors 判为「没取到」。 */
function mockPoolCounts(zt: PoolStock[], zb: PoolStock[], dt: PoolStock[], yzt: PoolStock[]): PoolCounts {
  const c: PoolCounts = {
    zt: zt.length, zb: zb.length, dt: dt.length, yzt: yzt.length,
    first_board: 0, lian_ban: 0, yzt_promoted: 0, yzt_broken: 0,
    seal_rate: 0, break_rate: 0, max_board: 0, y_rate: 0, y_avg_change: 0, y_red_rate: 0,
  }
  if (c.zt + c.zb > 0) {
    c.seal_rate = (c.zt / (c.zt + c.zb)) * 100
    c.break_rate = (c.zb / (c.zt + c.zb)) * 100
  }
  for (const s of zt) {
    if (s.board_count == null) continue
    if (s.board_count === 1) c.first_board = (c.first_board ?? 0) + 1
    else if (s.board_count >= 2) c.lian_ban++
    if (s.board_count > c.max_board) c.max_board = s.board_count
  }
  if (c.max_board > 0) c.max_names = zt.filter(s => s.board_count === c.max_board).map(s => s.name)
  let total = 0, promoted = 0, red = 0, sum = 0, n = 0
  for (const s of yzt) {
    const isPro = s.promoted != null ? s.promoted : (s.limit_price != null && s.price != null ? s.price >= s.limit_price - 0.005 : null)
    if (isPro === true) c.yzt_promoted = (c.yzt_promoted ?? 0) + 1
    else if (isPro === false) c.yzt_broken = (c.yzt_broken ?? 0) + 1
    if (s.change_pct == null) continue
    total++
    if (isPro === true) promoted++
    if (s.change_pct > 0) red++
    sum += s.change_pct
    n++
  }
  if (total > 0) c.y_rate = (promoted / total) * 100
  if (n > 0) {
    c.y_avg_change = sum / n
    c.y_red_rate = (red / n) * 100
  }
  return c
}

/** 与 Go market.PrimaryThemeToken 同口径（仅 mock 用，真机数据由 Go DerivePoolSnapshot 直出）。 */
function mockPrimaryTheme(reason?: string): string {
  const s = String(reason ?? '').trim()
  if (!s) return ''
  let cut = -1
  for (const sep of ['+', '＋', '、', '|', '；', ';']) {
    const idx = s.indexOf(sep)
    if (idx >= 0 && (cut < 0 || idx < cut)) cut = idx
  }
  return (cut < 0 ? s : s.slice(0, cut)).trim()
}

function mockPoolDerived(
  zt: PoolStock[],
  zb: PoolStock[],
  dt: PoolStock[],
  yzt: PoolStock[],
  ladder: LadderStep[],
  promotion: PromotionRow[],
  counts: PoolCounts,
  errors: Record<string, string>,
): import('./backend').PoolDerivedWire {
  const haveZT = !errors.ZT
  const haveZB = !errors.ZB
  const haveDT = !errors.DT
  const haveYZT = !errors.YZT
  const thsErr = !!errors.THS
  const out: import('./backend').PoolDerivedWire = {}

  if (haveZT) {
    let unopened = 0, reSealed = 0, unknown = 0, known = 0, oneWord = 0
    const oneWordNames: string[] = []
    let b0935 = 0, b1030 = 0, b1300 = 0, bAfter = 0, bUnknown = 0, bKnown = 0
    let sealKing: PoolStock | null = null
    const themeMap = new Map<string, PoolStock[]>()
    let themeMissing = 0
    const indMap = new Map<string, number>()
    let indMissing = 0
    const ladderThemeMap = new Map<string, {maxBoard: number; codes: string[]}>()

    for (const r of zt) {
      if (r.seal_breaks == null) unknown++
      else {
        known++
        if (r.seal_breaks === 0) unopened++
        else reSealed++
      }
      if ((r.board_type ?? '').includes('一字') || (r.amplitude != null && r.amplitude <= 0.01 && (r.seal_breaks == null || r.seal_breaks === 0))) {
        oneWord++
        oneWordNames.push(r.name)
      }
      const hm = String(r.first_seal ?? '').trim().slice(0, 5)
      if (hm.length < 5) bUnknown++
      else {
        bKnown++
        if (hm <= '09:35') b0935++
        else if (hm <= '10:30') b1030++
        else if (hm <= '13:00') b1300++
        else bAfter++
      }
      if (r.seal_fund != null && r.seal_fund > 0 && (!sealKing || r.seal_fund > (sealKing.seal_fund ?? 0))) {
        sealKing = r
      }
      const tok = mockPrimaryTheme(r.reason)
      if (!tok) themeMissing++
      else {
        const arr = themeMap.get(tok) ?? []
        arr.push(r)
        themeMap.set(tok, arr)
        if ((r.board_count ?? 0) >= 2) {
          const lt = ladderThemeMap.get(tok) ?? {maxBoard: 0, codes: []}
          lt.maxBoard = Math.max(lt.maxBoard, r.board_count ?? 0)
          lt.codes.push(r.code.slice(-6))
          ladderThemeMap.set(tok, lt)
        }
      }
      const ind = String(r.industry ?? '').trim()
      if (!ind) indMissing++
      else indMap.set(ind, (indMap.get(ind) ?? 0) + 1)
    }

    if (zt.length > 0 || haveZB) {
      out.seal_structure = {
        unopened, re_sealed: reSealed, broken: haveZB ? zb.length : null,
        unknown, known, one_word_count: oneWord, one_word_names: oneWordNames,
      }
    }
    if (bKnown > 0) {
      out.first_seal_buckets = {
        before_0935: b0935, '0935_1030': b1030, '1030_1300': b1300, after_1300: bAfter,
        unknown: bUnknown, known: bKnown,
      }
    }
    const briefOf = (r: PoolStock) => ({
      code: r.code, name: r.name, boards: r.board_count ?? 0,
      board_type: r.board_type, first_seal: r.first_seal,
      seal_fund: r.seal_fund ?? null,
      seal_fund_wan: r.seal_fund != null ? Math.round((r.seal_fund / 1e4) * 10) / 10 : null,
      reason: r.reason,
    })
    if (sealKing) out.seal_king = briefOf(sealKing)
    if (counts.max_board > 0) {
      out.high_board_stocks = zt.filter(r => r.board_count === counts.max_board).map(briefOf)
    }
    const total = zt.length || 1
    const themes = [...themeMap.entries()].map(([name, list]) => {
      const sorted = [...list].sort((a, b) => (b.board_count ?? 0) - (a.board_count ?? 0) || (a.first_seal || '99:99:99').localeCompare(b.first_seal || '99:99:99'))
      const maxB = sorted.reduce<number | null>((m, r) => (r.board_count != null && (m == null || r.board_count > m) ? r.board_count : m), null)
      const knownAmt = sorted.filter(r => r.amount != null)
      const amt = knownAmt.length ? knownAmt.reduce((s, r) => s + (r.amount as number), 0) : null
      return {
        name, count: sorted.length, share_pct: Math.round((sorted.length * 1000) / total) / 10,
        max_board: maxB, amount: amt, leader_code: sorted[0].code, leader_name: sorted[0].name,
        codes: sorted.map(r => r.code), members: sorted.slice(0, 20).map(briefOf),
      }
    }).sort((a, b) => b.count - a.count || (b.max_board ?? 0) - (a.max_board ?? 0) || a.name.localeCompare(b.name, 'zh'))
    out.themes = themes
    out.theme_missing_count = themeMissing
    out.theme_unavailable = thsErr || (zt.length > 0 && themes.length === 0)
    out.top3_theme_share_pct = themes.length ? Math.round((themes.slice(0, 3).reduce((s, g) => s + g.count, 0) * 1000) / total) / 10 : null

    const industries = [...indMap.entries()]
      .map(([name, count]) => ({name, count, share_pct: Math.round((count * 1000) / total) / 10}))
      .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name, 'zh'))
    out.industries = industries
    out.industry_missing_count = indMissing
    out.top3_industry_share_pct = industries.length ? Math.round((industries.slice(0, 3).reduce((s, g) => s + g.count, 0) * 1000) / total) / 10 : null

    out.ladder_themes = [...ladderThemeMap.entries()]
      .map(([name, info]) => ({name, count: info.codes.length, max_board: info.maxBoard, codes: info.codes}))
      .sort((a, b) => b.max_board - a.max_board || b.count - a.count || a.name.localeCompare(b.name, 'zh'))
      .slice(0, 6)

    const byBoard = new Map(ladder.map(s => [s.boards, s]))
    const promoByTarget = new Map(promotion.map(p => [p.prev_board + 1, p]))
    let maxRung = 1
    for (const s of ladder) if (s.boards > maxRung) maxRung = s.boards
    for (const p of promotion) if (p.prev_board + 1 > maxRung && p.promoted > 0) maxRung = p.prev_board + 1
    if (ladder.length || promotion.length) {
      const rungs: import('./backend').PoolPromotionRungWire[] = []
      for (let b = maxRung; b >= 1; b--) {
        const step = byBoard.get(b)
        const p = promoByTarget.get(b)
        rungs.push({
          boards: b, label: b === 1 ? '首板' : `${b}板`, today_count: step?.count ?? 0,
          prev_base_count: p?.total ?? null,
          promo_rate: b === 1 ? null : (p?.rate ?? null),
          prev_avg_pct: b === 1 ? null : (p?.avg_change ?? null),
          names: step?.names ?? [], codes: step?.codes ?? [],
        })
      }
      out.promotion_rungs = rungs
    }
  }

  if (haveYZT && yzt.length > 0) {
    const dtSet = new Set(haveDT ? dt.map(r => r.code.slice(-6)) : [])
    let limitUp = 0, red = 0, green = 0, limitDown = 0, bigLoss = 0, drop5 = 0, limitOrDrop98 = 0, sumPct = 0, validPct = 0
    let pctComplete = true
    for (const r of yzt) {
      if (r.change_pct == null) { pctComplete = false; continue }
      const pct = r.change_pct
      validPct++
      sumPct += pct
      if (pct <= -5) { drop5++; bigLoss++ }
      if (dtSet.has(r.code.slice(-6)) || pct <= -9.8) limitOrDrop98++
      const isPro = r.promoted != null ? r.promoted : (r.limit_price != null && r.price != null && r.price >= r.limit_price - 0.005)
      const limitPct = r.code.startsWith('30') || r.code.startsWith('68') ? 20 : (r.code.startsWith('4') || r.code.startsWith('8') || r.code.startsWith('92')) ? 30 : 10
      if (isPro) limitUp++
      else if (dtSet.has(r.code.slice(-6)) || pct <= -(limitPct - 0.2)) limitDown++
      else if (pct > 0) red++
      else green++
    }
    const yTotal = limitUp + red + green + limitDown
    if (yTotal > 0) {
      out.yzt_outcome = {
        total: yTotal, limit_up: limitUp, red, green, limit_down: limitDown, big_loss: bigLoss,
        drop5: pctComplete ? drop5 : null,
        limit_or_drop98: pctComplete && haveDT ? limitOrDrop98 : null,
        avg_pct: validPct === counts.yzt ? counts.y_avg_change : sumPct / validPct,
        red_rate: validPct === counts.yzt ? counts.y_red_rate : ((limitUp + red) / yTotal) * 100,
      }
    }
  }
  return out
}

/** 与 Go poolLadder 同口径：按连板数升序，缺级不补。 */
function mockPoolLadder(zt: PoolStock[]): LadderStep[] {
  const m = new Map<number, PoolStock[]>()
  for (const s of zt) {
    if (s.board_count == null) continue
    const arr = m.get(s.board_count) ?? []
    arr.push(s)
    m.set(s.board_count, arr)
  }
  return [...m.keys()].sort((a, b) => a - b).map(b => {
    const rows = m.get(b)!
    return {boards: b, count: rows.length, names: rows.map(r => r.name), codes: rows.map(r => r.code)}
  })
}

/** 与 Go poolPromotion 同口径：只统计拿得到今日涨幅的行。 */
function mockPoolPromotion(yzt: PoolStock[]): PromotionRow[] {
  const m = new Map<number, {total: number; promoted: number; red: number; sum: number; n: number}>()
  for (const s of yzt) {
    if (s.prev_board == null || s.change_pct == null) continue
    const a = m.get(s.prev_board) ?? {total: 0, promoted: 0, red: 0, sum: 0, n: 0}
    a.total++
    if (s.limit_price != null && s.price != null && s.price >= s.limit_price - 0.001) a.promoted++
    if (s.change_pct > 0) a.red++
    a.sum += s.change_pct
    a.n++
    m.set(s.prev_board, a)
  }
  return [...m.keys()].sort((a, b) => a - b).map(b => {
    const a = m.get(b)!
    return {
      prev_board: b, total: a.total, promoted: a.promoted,
      rate: a.total ? (a.promoted / a.total) * 100 : 0,
      avg_change: a.n ? a.sum / a.n : 0,
      red_rate: a.n ? (a.red / a.n) * 100 : 0,
    }
  })
}

/** 注入的「某几个池没取到」：URL `?wb_pool_err=ZB,DT` 或页面里 `window.__wbPoolErr`。 */
function poolErrInjection(): Record<string, string> {
  const raw = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_pool_err') : null
  const win = typeof window !== 'undefined' ? ((window as unknown as {__wbPoolErr?: string[]}).__wbPoolErr ?? []) : []
  const keys = [...(raw ? raw.split(',') : []), ...win].map(s => String(s).trim().toUpperCase()).filter(Boolean)
  const out: Record<string, string> = {}
  for (const k of keys) out[k] = `模拟失败：${k} 池本次没取到`
  return out
}

function poolSnapshotMock(): PoolSnapshot {
  const errors = poolErrInjection()
  if (errors.THS) {
    errors.THS = 'data.10jqka.com.cn/dataapi/limit_up/limit_up_pool: context deadline exceeded'
  }
  const zt = errors.ZT
    ? []
    : errors.THS
      ? ZT_MOCK.map(({reason: _r, board_type: _bt, ...rest}) => rest)
      : ZT_MOCK
  const zb = errors.ZB ? [] : ZB_MOCK
  const dt = errors.DT ? [] : DT_MOCK
  const ztSet = new Set(zt.map(s => s.code.slice(-6)))
  const yzt = errors.YZT
    ? []
    : YZT_MOCK.map(s => ({
        ...s,
        promoted: !errors.ZT && ztSet.has(s.code.slice(-6))
          ? true
          : (s.limit_price != null && s.price != null ? s.price >= s.limit_price - 0.005 : null),
      }))
  // Go：ZT 失败就不算 counts/ladder/promotion（拿空数组算出来的 0 会误导）
  const counts = errors.ZT
    ? {zt: 0, zb: 0, dt: 0, yzt: 0, lian_ban: 0, seal_rate: 0, break_rate: 0, max_board: 0, y_rate: 0, y_avg_change: 0, y_red_rate: 0}
    : mockPoolCounts(zt, zb, dt, yzt)
  const ladder = errors.ZT ? [] : mockPoolLadder(zt)
  const promotion = errors.ZT || errors.YZT ? [] : mockPoolPromotion(yzt)
  const derived = mockPoolDerived(zt, zb, dt, yzt, ladder, promotion, counts, errors)
  return {
    layer: 'live',
    provider: errors.THS ? 'eastmoney-push2ex' : 'eastmoney-push2ex+ths-limit_up_pool',
    status: Object.keys(errors).length ? 'partial' : 'ok',
    date: POOL_DATE,
    fetched_at: POOL_AT,
    counts,
    ladder,
    promotion,
    derived,
    zt, zb, dt, yzt,
    ...(Object.keys(errors).length ? {errors} : {}),
  }
}

/** 近 N 个交易日（固定序列，最新在前）；每天按 hash(日期) 生成稳定的梯队。 */
const LADDER_DATES = ['20261106', '20261105', '20261104', '20261103', '20261102', '20261030', '20261029', '20261028', '20261027', '20261026']

function ladderHistoryMock(days: number): LadderHistory {
  const n = Math.min(10, Math.max(1, Math.floor(days) || 10))
  const raw = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_ladder_err') : null
  const win = typeof window !== 'undefined' ? ((window as unknown as {__wbLadderErr?: string[]}).__wbLadderErr ?? []) : []
  const bad = new Set([...(raw ? raw.split(',') : []), ...win].map(s => String(s).trim()))
  const out: LadderHistory = {days: [], fetched_at: POOL_AT, errors: {}}
  for (let dayIdx = 0; dayIdx < Math.min(n, LADDER_DATES.length); dayIdx++) {
    const date = LADDER_DATES[dayIdx]
    if (bad.has(date)) {
      out.errors![date] = `模拟失败：${date} 的涨停池没取到`
      continue
    }
    const stepped = ZT_MOCK.flatMap(s => {
      const b = (s.board_count ?? 0) - dayIdx
      return b >= 1 ? [{...s, board_count: b}] : []
    })
    const steps: LadderStep[] = dayIdx === 0
      ? mockPoolLadder(ZT_MOCK)
      : stepped.length
        ? mockPoolLadder(stepped)
        : [{boards: 2, count: 1, names: ['中际旭创'], codes: ['300308']}]
    const maxBoard = steps.reduce((m, s) => (s.count > 0 && s.boards > m ? s.boards : m), 0)
    const lianBan = steps.reduce((s, x) => (x.boards >= 2 ? s + x.count : s), 0)
    out.days.push({
      date,
      layer: dayIdx === 0 ? 'live' : 'frozen',
      provider: 'eastmoney-push2ex',
      fetched_at: dayIdx === 0 ? POOL_AT : `${date.slice(0, 4)}-${date.slice(4, 6)}-${date.slice(6, 8)} 15:05:00`,
      total: steps.reduce((s, x) => s + x.count, 0),
      max_board: maxBoard,
      lian_ban: lianBan,
      steps,
    })
  }
  if (out.days.length > 0) {
    const chrono = [...out.days].reverse()
    const latest = out.days[0]
    const prev = out.days[1] ?? null
    const latestMax = latest.max_board ?? 0
    const prevMax = prev?.max_board ?? null
    const delta = prevMax != null ? latestMax - prevMax : null
    out.summary = {
      latest_date: latest.date,
      latest_max_board: latestMax,
      prev_max_board: prevMax,
      height_delta: delta,
      period_max_board: Math.max(...chrono.map(d => d.max_board ?? 0)),
      latest_total: latest.total,
      prev_total: prev?.total ?? null,
      phase_label: delta == null ? '' : delta > 0 ? '高度拓展' : delta < 0 ? '高度压缩' : '高位震荡',
      height_series: chrono.map(d => d.max_board ?? 0),
      zt_series: chrono.map(d => d.total),
      lian_ban_series: chrono.map(d => d.lian_ban ?? 0),
    }
  }
  if (out.days.length === 0 && Object.keys(out.errors!).length === 0) out.errors = {ZT: `近 ${n} 个交易日没有涨停数据`}
  if (out.errors && Object.keys(out.errors).length === 0) delete out.errors
  return out
}

// ---------------------- 异动监控 / 涨停梯队（WB-PORT-ANOMALY-FE，迁移序 16） ----------------------
// 异动实时：BASE 是当日已发生的固定条目；再按 10 秒一格向上追加「刚刚」的异动（保留最近 8 格）。
//   每轮刷新顶部多 1 条、尾部掉 1 条——验「新条目入列顶不跳滚动」时滚动位置与可见首行不该动。
// 异动历史：内存里 3 个交易日 × 14 条；「保存到历史」把当前实时条目按 日期+时间+代码+类型 去重后追加。
// 注入：?wb_fail=anomaly 实时整条失败；?wb_fail=anomaly_hist 历史查询失败（Go 出错回零值 page=0，
//   与「真的没有记录」是两回事）；?wb_anomaly_hist=empty → page=1、total=0 的空页。
// 涨停梯队：与 ZT_MOCK / ZB_MOCK 同一批票（涨停 10 只、炸板 2 只），四视图的家数因此能和涨停池对上；
//   特意把汇川技术从 plate_stocks 里拿掉：ban_info 记 1 板 3 只、明细只有 2 只，界面必须写「另有 1 只无板块明细」。
//   日期早于样本日（2026-11-06）时回空 data，即真机的「该日没有数据」，不拿样本冒充。

const ANOMALY_TYPE_NAMES: Record<number, string> = {
  8201: '火箭发射', 8202: '快速反弹', 8193: '大笔买入', 4: '封涨停板', 32: '打开跌停板', 64: '有大买盘',
  8207: '竞价上涨', 8209: '高开5日线', 8211: '向上缺口', 8213: '60日新高', 8215: '60日大幅上涨', 16: '打开涨停板',
  8204: '加速下跌', 8203: '高台跳水', 8194: '大笔卖出', 8: '封跌停板', 128: '有大卖盘', 8208: '竞价下跌',
  8210: '低开5日线', 8212: '向下缺口', 8214: '60日新低', 8216: '60日大幅下跌',
}

/** [时间, 代码, 名称, 类型码, 价, 涨幅%, 量(股), 额(元), 行业, 概念] */
type AnomalySeed = [string, string, string, number, number, number, number, number, string, string]

const ANOMALY_BASE: AnomalySeed[] = [
  ['09:31:12', '300750', '宁德时代', 8201, 295.4, 10, 128000, 3.6e8, '电池', '固态电池+储能'],
  ['09:34:40', '300308', '中际旭创', 8193, 453.9, 10, 86000, 2.4e8, '通信设备', 'CPO+800G'],
  ['09:45:03', '300059', '东方财富', 8202, 28.9, 10, 310000, 7.2e7, '证券', '券商+互联网'],
  ['10:02:18', '688256', '寒武纪', 8201, 1524.9, 20, 42000, 5.1e8, '半导体', '国产算力'],
  ['10:12:33', '000002', '万科A', 8213, 10.31, 4.12, 260000, 2.7e8, '房地产', '地产+化债'],
  ['10:31:55', '601138', '工业富联', 64, 64.6, 10, 190000, 1.2e8, '消费电子', 'AI服务器'],
  ['11:18:07', '601318', '中国平安', 16, 62.4, 10, 95000, 5.9e7, '保险', '保险+高股息'],
  ['13:05:12', '600000', '浦发银行', 4, 11.4, 10, 210000, 2.4e7, '银行', '银行+化债'],
  ['13:22:41', '601888', '中国中免', 8203, 86.6, 6.05, 76000, 6.6e7, '旅游零售', '免税'],
  ['13:44:08', '300124', '汇川技术', 8194, 70.2, 10, 52000, 3.6e7, '自动化设备', '机器人'],
  // 缺口类异动东财不给价量：这几格必须是「—」，不能写 0
  ['14:05:44', '688256', '寒武纪', 8211, 0, 0, 0, 0, '半导体', '国产算力'],
  ['14:20:09', '600519', '贵州茅台', 16, 1597.7, 10, 24000, 3.8e7, '白酒', '白酒+回购'],
  ['14:41:20', '430047', '诺思兰德', 8204, 20.9, -3.2, 18000, 3.7e6, '生物制品', '创新药'],
  ['14:52:10', '600036', '招商银行', 8, 38.9, -10, 210000, 8.2e7, '银行', '银行'],
]

/** 北交所 4/8 开头算 2，其余 6 开头算 1、0/3 开头算 0（东财的 market 字段） */
const marketOf = (code: string): number => (/^[48]/.test(code) ? 2 : /^6/.test(code) ? 1 : 0)

function anomalyRow([time, code, name, changeType, price, changeRate, volume, amount, industry, concept]: AnomalySeed): StockChangeItem {
  return {time, code, name, market: marketOf(code), changeType, typeName: ANOMALY_TYPE_NAMES[changeType] ?? String(changeType), volume, price, changeRate, amount, industry, concept}
}

const ANOMALY_ITEMS: StockChangeItem[] = ANOMALY_BASE.map(anomalyRow)

/** 10 秒一格：每格换一只、换一种异动；保留 8 格，所以文件刷新前后条数不涨、只在顶部换人。 */
const ANOMALY_LIVE: AnomalySeed[] = [
  ['00:00:00', '300059', '东方财富', 8193, 28.95, 10, 52000, 1.5e7, '证券', '券商+互联网'],
  ['00:00:00', '300750', '宁德时代', 8201, 295.6, 10, 31000, 9.2e6, '电池', '固态电池+储能'],
  ['00:00:00', '688256', '寒武纪', 64, 1525.2, 20, 8600, 1.3e7, '半导体', '国产算力'],
  ['00:00:00', '601138', '工业富联', 8202, 64.62, 10, 41000, 2.6e7, '消费电子', 'AI服务器'],
  ['00:00:00', '300308', '中际旭创', 8193, 453.95, 10, 22000, 1.0e7, '通信设备', 'CPO+800G'],
]

const pad2 = (n: number) => String(n).padStart(2, '0')

/** mock 的「盘中时钟」：从样本日最后一笔（14:52:10）往后走，每次取数推进 10 秒。
 *  这样同一份列表里时间单调、新条目永远在最前——真机同一天也是这个样子；
 *  拿浏览器时钟会把凌晨的条目排到样本日上面，看起来像数据错乱。 */
let anomalyClock = 14 * 3600 + 52 * 60 + 10
const clockText = (sec: number) => `${pad2(Math.floor(sec / 3600))}:${pad2(Math.floor((sec % 3600) / 60))}:${pad2(sec % 60)}`
const ANOMALY_LIVE_KEEP = 20
const anomalyLiveRows: StockChangeItem[] = []

/** 推进一拍（10 秒），把这一拍的异动插到最前；首屏积够 8 条，列表不至于只有一行。 */
function pushAnomalyLive(): void {
  const steps = anomalyLiveRows.length ? 1 : 8
  for (let i = 0; i < steps; i++) {
    anomalyClock += 10
    const t = ANOMALY_LIVE[Math.floor(anomalyClock / 10) % ANOMALY_LIVE.length]
    anomalyLiveRows.unshift(anomalyRow([clockText(anomalyClock), t[1], t[2], t[3], t[4], t[5], t[6], t[7], t[8], t[9]]))
  }
  if (anomalyLiveRows.length > ANOMALY_LIVE_KEEP) anomalyLiveRows.length = ANOMALY_LIVE_KEEP
}

function anomalyRealtime(changeTypes: number[], advance = true): StockChangeItem[] {
  if (advance) pushAnomalyLive()
  else if (!anomalyLiveRows.length) pushAnomalyLive()
  // 东财回包是「最新在前」：mock 也按时间倒序给，别让样本日条目逆序排在下面
  const all = [...anomalyLiveRows, ...ANOMALY_ITEMS].sort((a, b) => b.time.localeCompare(a.time))
  const pick = new Set(changeTypes)
  return pick.size ? all.filter(r => pick.has(r.changeType)) : all
}

const HISTORY_DATES = ['2026-11-06', '2026-11-05', '2026-11-04']

/** 历史库（内存）：3 个交易日，同一条异动按 日期+时间+代码+类型 去重。 */
let anomalyHistory: StockChangeHistoryRow[] = (() => {
  const rows: StockChangeHistoryRow[] = []
  let id = 1
  for (const date of HISTORY_DATES) {
    for (const item of ANOMALY_ITEMS) {
      rows.push({
        id: id++, changeDate: date, changeTime: item.time, stockCode: item.code, stockName: item.name,
        market: item.market, changeType: item.changeType, typeName: item.typeName,
        volume: item.volume, price: item.price, changeRate: item.changeRate, amount: item.amount,
        industry: item.industry, concept: item.concept,
      })
    }
  }
  return rows
})()

/** 与 Go GetHistoryList 同口径：LIKE 代码/名称、类型 IN、日期闭区间、按 日期+时间 倒序、page 从 1 起。 */
function anomalyHistoryPage(q: StockChangeHistoryQuery): StockChangeHistoryPage {
  const pageSize = Math.max(1, Math.floor(q.pageSize) || 20)
  const page = Math.max(1, Math.floor(q.page) || 1)
  const types = new Set([...(q.changeTypes ?? []), ...(q.changeType ? [q.changeType] : [])])
  const rows = anomalyHistory
    .filter(r => (!q.stockCode || r.stockCode.includes(q.stockCode))
      && (!q.stockName || r.stockName.includes(q.stockName))
      && (!types.size || types.has(r.changeType))
      && (!q.startDate || r.changeDate >= q.startDate)
      && (!q.endDate || r.changeDate <= q.endDate)
      && (!q.startTime || r.changeTime >= q.startTime)
      && (!q.endTime || r.changeTime <= q.endTime))
    .slice()
    .sort((a, b) => (b.changeDate + b.changeTime).localeCompare(a.changeDate + a.changeTime))
  const total = rows.length
  const totalPages = Math.ceil(total / pageSize)
  return {list: rows.slice((page - 1) * pageSize, page * pageSize), total, page, pageSize, totalPages}
}

// —— 涨停梯队（东财涨停热度的第三方镜像）——
/** 涨停梯队样本的交易日：与池子快照同一天（11-06 10 家涨停、2 家炸板），四视图家数因此能和涨停池对上。 */
const POOL_DATE_YMD = `${POOL_DATE.slice(0, 4)}-${POOL_DATE.slice(4, 6)}-${POOL_DATE.slice(6, 8)}`

const UP_PLATES: {name: string; code: string; score: number}[] = [
  {name: '算力', code: 'BK9001', score: 632},
  {name: '固态电池', code: 'BK9002', score: 588},
  {name: '券商', code: 'BK9003', score: 512},
  {name: '高股息', code: 'BK9004', score: 455},
  {name: '创新药', code: 'BK9005', score: 390},
  {name: '地产链', code: 'BK9006', score: 320},
  {name: '免税', code: 'BK9007', score: 250},
]

/** 涨停池里那 10 只 + 炸板池 2 只；keep_times = 连板数，与 ZT_MOCK 的 board_count 一致。 */
const UP_STOCKS: {code: string; name: string; keep: number; type: string; desc?: string; time: string; fdMax: number; fdClose: number; amount: number; cap: number; plates: string[]; hot?: number; plate?: string; zb?: boolean}[] = [
  {code: '300750', name: '宁德时代', keep: 5, type: '一', desc: '7天5板', time: '09:31:12', fdMax: 3.8, fdClose: 2.4, amount: 86, cap: 12800, plates: ['固态电池', '储能'], hot: 8.6, plate: 'BK9002'},
  {code: '300308', name: '中际旭创', keep: 4, type: 'T', desc: '5天4板', time: '09:34:40', fdMax: 2.1, fdClose: 1.2, amount: 61, cap: 5400, plates: ['算力', 'CPO'], hot: 7.8, plate: 'BK9001'},
  {code: '688256', name: '寒武纪', keep: 4, type: '自', desc: '4天4板', time: '10:02:18', fdMax: 1.7, fdClose: 0.9, amount: 94, cap: 6300, plates: ['算力', '国产芯片'], hot: 9.2, plate: 'BK9001'},
  {code: '300059', name: '东方财富', keep: 3, type: '自', desc: '4天3板', time: '09:45:03', fdMax: 0.8, fdClose: 0.6, amount: 72, cap: 4300, plates: ['券商', '互联网金融'], hot: 7.1, plate: 'BK9003'},
  {code: '601138', name: '工业富联', keep: 3, type: '烂1', desc: '3天3板', time: '10:31:55', fdMax: 1.3, fdClose: 0.4, amount: 54, cap: 11000, plates: ['算力', 'AI服务器'], hot: 5.4, plate: 'BK9001'},
  {code: '430047', name: '诺思兰德', keep: 2, type: '一', desc: '2连板', time: '09:52:41', fdMax: 0.6, fdClose: 0.5, amount: 3, cap: 62, plates: ['创新药'], hot: 4.7, plate: 'BK9005'},
  {code: '600000', name: '浦发银行', keep: 2, type: '自', desc: '2连板', time: '13:05:12', fdMax: 0.4, fdClose: 0.3, amount: 22, cap: 3300, plates: ['高股息', '化债'], hot: 3.2, plate: 'BK9004'},
  {code: '600519', name: '贵州茅台', keep: 1, type: '自', time: '14:41:20', fdMax: 0.3, fdClose: 0.2, amount: 48, cap: 20000, plates: ['高股息', '白酒'], hot: 2.1, plate: 'BK9004'},
  {code: '601318', name: '中国平安', keep: 1, type: '自', time: '11:18:07', fdMax: 0.2, fdClose: 0.1, amount: 36, cap: 6700, plates: ['高股息', '保险'], hot: 1.8, plate: 'BK9004'},
  // 只在 stocks / ban_info 里，没有板块明细（plate_stocks 不含它）：涨停高度必须写「另有 1 只无板块明细」
  {code: '300124', name: '汇川技术', keep: 1, type: '自', time: '', fdMax: 0, fdClose: 0, amount: 19, cap: 1600, plates: ['机器人'], hot: 3.9},
]

const UP_ZB: {code: string; name: string; keep: number; type: string; time: string; fdMax: number; amount: number; cap: number; plates: string[]; plate: string}[] = [
  {code: '000002', name: '万科A', keep: 1, type: '炸', time: '10:12:33', fdMax: 1.4, amount: 28, cap: 1000, plates: ['地产链', '化债'], plate: 'BK9006'},
  {code: '601888', name: '中国中免', keep: 2, type: '炸', time: '13:44:08', fdMax: 0.9, amount: 14, cap: 1700, plates: ['免税'], plate: 'BK9007'},
]

const upStockOf = (s: (typeof UP_STOCKS)[number]): UplimitStock => ({
  stock_code: s.code, stock_name: s.name, up_limit_keep_times: s.keep, up_limit_type: s.type,
  ...(s.desc ? {up_limit_desc: s.desc} : {}), ...(s.time ? {up_limit_time: s.time} : {}),
  fd_max: s.fdMax, fd_close: s.fdClose, amount: s.amount, market_c: s.cap,
})

function uplimitHotMock(date: string, limit = 20): UplimitHotResult {
  if (armedFail('uplimit')) return {code: 50000, message: '模拟失败：uplimit（?wb_fail=uplimit）'}
  const empty = typeof location !== 'undefined' && new URLSearchParams(location.search).get('wb_uplimit') === 'empty'
  // 早于样本交易日的历史日期没有数据（真机非交易日就是这样），不拿样本冒充
  if (empty || (date && date < POOL_DATE_YMD)) return {code: 20000, message: 'ok', data: {stocks: '', plate: [], ban_info: {}, plate_stocks: {}, plate_stocks_zb: {}, stock_info: {}, stocks_hot: {}, max_count: 0, today: false}}
  const plateStocks: Record<string, UplimitStock[]> = {}
  for (const s of UP_STOCKS) {
    if (!s.plate) continue
    ;(plateStocks[s.plate] ??= []).push(upStockOf(s))
  }
  const plateStocksZb: Record<string, UplimitStock[]> = {}
  for (const s of UP_ZB) {
    ;(plateStocksZb[s.plate] ??= []).push({
      stock_code: s.code, stock_name: s.name, up_limit_keep_times: s.keep, up_limit_type: s.type,
      up_limit_time: s.time, fd_max: s.fdMax, amount: s.amount, market_c: s.cap,
    })
  }
  const banInfo: Record<string, {count: number}> = {}
  for (const s of UP_STOCKS) banInfo[String(s.keep)] = {count: (banInfo[String(s.keep)]?.count ?? 0) + 1}
  const stockInfo: Record<string, {plates: string[]}> = {}
  for (const s of UP_STOCKS) stockInfo[s.code] = {plates: s.plates}
  const stocksHot: Record<string, number> = {}
  for (const s of UP_STOCKS) if (s.hot != null) stocksHot[s.code] = s.hot
  const data: UplimitHotData = {
    today: true,
    max_count: Math.max(...UP_STOCKS.map(s => s.keep)),
    stocks: UP_STOCKS.map(s => s.code).join(','),
    ban_info: banInfo,
    plate: UP_PLATES.slice(0, Math.max(1, Math.floor(limit) || 20)).map(p => [p.name, p.code, p.score]),
    plate_info: Object.fromEntries(UP_PLATES.map(p => [p.code, {name: p.name}])),
    plate_stocks: plateStocks,
    plate_stocks_zb: plateStocksZb,
    stock_info: stockInfo,
    stocks_hot: stocksHot,
    stocks_hot_n: 7,
  }
  return {code: 20000, message: 'ok', data}
}

// ---------------------- 市场快讯（WB-PORT-NEWS-FE） ----------------------
// 时间与标题全部写死：刷新前后同一条快讯的键不变，截图对账不用挑时刻。
// 注入：?wb_fail=news_cls|news_sina|news_foreign|news_global|news_emotion|news_quotes 让对应一路失败；
// ?wb_news=empty（三列都为空）/ foreign-empty（外媒为空，只剩两列）/ new（每取一次顶部多一条，验不跳滚动）。

const NEWS_AT = '2026-11-06'

function newsItems(source: string): Telegraph[] {
  const base = (id: number, time: string, title: string, content: string, extra: Partial<Telegraph> = {}): Telegraph => ({
    ID: id, time, dataTime: `${NEWS_AT} ${time}`, title, content, source, ...extra,
  })
  if (source === '财联社电报') {
    return [
      base(9001, '14:32:10', '两市成交额突破 1.8 万亿', '沪深两市今日成交额合计 1.86 万亿元，较上一交易日放量 1520 亿元。', {
        isRed: true, subjects: ['市场'], stocks: [],
      }),
      base(9002, '14:05:47', '半导体板块午后拉升', '半导体板块午后快速拉升，设备与材料方向领涨，多只个股涨停。', {
        subjects: ['半导体'], stocks: ['sh688256', 'sz300308'],
      }),
      base(9003, '13:41:02', '央行公开市场净投放 1200 亿元', '央行今日开展 2000 亿元 7 天期逆回购操作，当日有 800 亿元到期。', {
        isRed: true, subjects: ['货币政策'],
      }),
      // 只有正文没有标题的老快讯：不出现可展开的箭头
      base(9004, '11:30:00', '', '上午收盘：沪指涨 0.62%，创业板指涨 1.05%，两市半日成交 9800 亿元。'),
      base(9005, '10:12:33', '北向资金净买入 38 亿元', '截至 10:12，北向资金净买入 38.2 亿元，其中沪股通净买入 21.5 亿元。', {
        subjects: ['资金'], url: 'https://example.com/cls/9005',
      }),
      base(9006, '09:31:05', '开盘：三大指数集体高开', '沪指高开 0.21%，深成指高开 0.35%，创业板指高开 0.48%。'),
    ]
  }
  if (source === '新浪财经') {
    return [
      base(9101, '14:20:00', '机构：四季度景气度有望回升', '多家机构在最新策略报告中表示，四季度盈利预期改善，关注顺周期与高端制造。'),
      base(9102, '13:10:00', '沪深两市成交额连续三日破万亿', '市场交投活跃度提升，融资余额同步走高。'),
      base(9103, '11:05:00', '汽车零部件板块走高', '汽车零部件板块盘中走高，智能驾驶方向表现活跃。', {stocks: ['sz300124']}),
      base(9104, '10:00:00', '', '早盘提示：关注 10 点公布的工业增加值数据。'),
    ]
  }
  return [
    base(9201, '13:35:00', 'Fed officials signal patience on rate cuts', 'Two regional Fed presidents said they want more inflation data before easing.', {
      subjects: ['海外'],
    }),
    base(9202, '10:48:00', 'Oil edges higher on supply concerns', 'Brent crude rose 0.8% as supply disruptions persisted.'),
    base(9203, '09:15:00', 'Asian markets mixed at the open', 'Nikkei opened lower while Hang Seng traded slightly higher.'),
  ]
}

/** 顶部跑马灯：区域键与腾讯原样一致，zxj/zdf 和真机一样是字符串。 */
function globalIndexesMock(): GlobalIndexes {
  return {
    common: [
      {name: '恒生指数', code: 'hkHSI', zxj: '26123.45', zdf: '+0.86', state: 'open'},
      {name: '恒生科技指数', code: 'hkHSTECH', zxj: '5890.12', zdf: '+1.42', state: 'open'},
    ],
    asia: [
      {name: '日经225', code: 'jpN225', zxj: '39876.50', zdf: '-0.32', state: 'close'},
      {name: '韩国KOSPI', code: 'krKS11', zxj: '2501.24', zdf: '+0.11', state: 'close'},
      {name: '富时新加坡海峡时报', code: 'sgSTI', zxj: '3512.88', zdf: '+0.24', state: 'close'},
    ],
    america: [
      {name: '道琼斯', code: 'usDJI', zxj: '42114.40', zdf: '+0.41', state: 'close'},
      {name: '纳斯达克', code: 'usIXIC', zxj: '18234.90', zdf: '+1.24', state: 'close'},
      {name: '标普500', code: 'usINX', zxj: '5728.80', zdf: '+0.62', state: 'close'},
    ],
    europe: [
      {name: '英国富时100', code: 'ukFTSE', zxj: '8280.10', zdf: '-0.18', state: 'close'},
      {name: '德国DAX', code: 'deDAX', zxj: '19243.60', zdf: '+0.55', state: 'close'},
    ],
  }
}

function marketEmotionMock(): MarketEmotion {
  return {
    market_degree: '56',
    shsz_balance: '1.86万亿',
    shsz_balance_change_px: '+1520.30亿',
    up_ratio: '78.2%',
    up_ratio_num: '68',
    performance: '0.62',
    up_open_ratio: '21.5',
    profit_ratio: '63.2',
    up_down_dis: {suspend_num: 11, up_num: 68, down_num: 9, rise_num: 3102, fall_num: 1890, flat_num: 210},
  }
}

function indexQuotesMock(): IndexQuoteItem[] {
  return [
    {secu_code: '000001.SH', secu_name: '上证指数', last_px: 3968.52, change: 0.0062, change_px: 24.47},
    {secu_code: '399001.SZ', secu_name: '深证成指', last_px: 12634.10, change: 0.0088, change_px: 110.22},
    {secu_code: '399006.SZ', secu_name: '创业板指', last_px: 2688.30, change: 0.0105, change_px: 27.93},
    {secu_code: '000688.SH', secu_name: '科创50', last_px: 1024.66, change: -0.0032, change_px: -3.29},
  ]
}

/** 「每取一次顶部多一条」的注入（验收 a：新条目入列、不跳滚动）。
 *  新条目累积在手里，每次整份返回「新条目（最新在前）+ 原列表」——和真机一样是权威列表，
 *  不会出现旧条目被挤到末尾的假象。 */
let newsTick = 0
let newsExtra: Telegraph[] = []

function mockTelegraph(source: string): Promise<Telegraph[] | null> {
  const failName = source === '财联社电报' ? 'news_cls' : source === '新浪财经' ? 'news_sina' : 'news_foreign'
  if (armedFail(failName)) return fail(failName)
  const mode = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_news') : null
  if (mode === 'empty') return delay([], 30)
  if (mode === 'foreign-empty' && source === '外媒') return delay([], 30)
  const list = newsItems(source)
  if (mode === 'new' && source === '财联社电报') {
    newsTick += 1
    newsExtra = [{
      ID: 9500 + newsTick, time: `14:5${newsTick % 10}:00`, dataTime: `${NEWS_AT} 14:5${newsTick % 10}:00`,
      title: `模拟新快讯 #${newsTick}`, content: `第 ${newsTick} 条新到的快讯，用于验收列表顶部插入。`, source,
    }, ...newsExtra]
    return delay([...newsExtra, ...list], 30)
  }
  return delay(list, 30)
}

// —— 龙虎榜 / 游资动向（迁移序 14）的 mock 数据 ——
// 注入：?wb_fail=lhb_rank|lhb_summary|lhb_seats 让对应一路失败；?wb_lhb=empty 让榜单/汇总回空
// （真的没有榜单，不是错误），可验「该日无榜单」与「失败」两种显示。
const LHB_AT = '2026-11-06'
const LHB_EMPTY = typeof location !== 'undefined' && new URLSearchParams(location.search).get('wb_lhb') === 'empty'

function lhbRowsMock(date: string): LongTigerRankData[] {
  const day = date || LHB_AT
  // [secucode, 名称, 上榜原因, 收盘价, 涨跌幅%, 净买额(元), 买入额, 卖出额, 成交额, 换手率%, 流通市值(元)]
  // 与 SEEDS 2026-11-06 快照严格一致（宁德时代 295.20 / +20.00% / 1.28万亿、寒武纪 1524.00 / +20.00%、贵州茅台 1597.20 / +10.00%、中芯国际 88.38 / -1.80%）
  const seed: Array<[string, string, string, number, number, number, number, number, number, number, number]> = [
    ['002241.SZ', '歌尔股份', '日涨幅偏离值达到7%的前5只证券', 31.42, 9.98, 123456789, 345678901, 222222112, 2100000000, 8.66, 94500000000],
    ['300750.SZ', '宁德时代', '有价格涨跌幅限制的日收盘价格涨幅达到15%的前5只证券', 295.20, 20.00, 321000000, 542000000, 221000000, 8600000000, 3.40, 1280000000000],
    ['688256.SH', '寒武纪', '有价格涨跌幅限制的日收盘价格涨幅达到15%的前5只证券', 1524.00, 20.00, 286000000, 498000000, 212000000, 9400000000, 2.10, 636000000000],
    ['000001.SZ', '平安银行', '连续三个交易日内，涨幅偏离值累计达到20%的证券', 13.86, 4.13, 77000000, 99000000, 22000000, 1400000000, 3.44, 269000000000],
    ['688981.SH', '中芯国际', '日振幅值达到15%的前5只证券', 88.38, -1.80, -64000000, 146000000, 210000000, 4600000000, 2.40, 705000000000],
    ['600519.SH', '贵州茅台', '日涨幅偏离值达到7%的前5只证券', 1597.20, 10.00, 165000000, 298000000, 133000000, 4800000000, 0.30, 2010000000000],
  ]
  return seed.map(([secucode, name, reason, close, chg, net, buy, sell, deal, turnover, cap]) => ({
    ACCUM_AMOUNT: deal * 3,
    BILLBOARD_BUY_AMT: buy,
    BILLBOARD_DEAL_AMT: deal,
    BILLBOARD_NET_AMT: net,
    BILLBOARD_SELL_AMT: sell,
    CHANGE_RATE: chg,
    CLOSE_PRICE: close,
    DEAL_AMOUNT_RATIO: +(deal / (deal * 3) * 100).toFixed(2),
    DEAL_NET_RATIO: +(net / deal * 100).toFixed(2),
    EXPLAIN: reason,
    EXPLANATION: reason,
    FREE_MARKET_CAP: cap,
    SECUCODE: secucode,
    SECURITY_CODE: secucode.slice(0, 6),
    SECURITY_NAME_ABBR: name,
    SECURITY_TYPE_CODE: '058001001',
    TRADE_DATE: day,
    TURNOVERRATE: turnover,
  }))
}

/** 买五/卖五席位：五各一，含一个机构席位、一个命中游资名录的席位（其余普通营业部）。
 *  有一条买卖额/占比都是 0 的席位，用来验「取不到写 —、不写 0」。 */
function lhbSeatsMock(stockCode: string, date: string): LhbSeatDetailData {
  const row = lhbRowsMock(date).find(r => r.SECURITY_CODE === stockCode.replace(/^(sh|sz|bj)/i, '').slice(0, 6))
  const seat = (name: string, type: string, buy: number, sell: number, ratio: number, extra: Partial<LhbSeatItem> = {}): LhbSeatItem => ({
    operateDeptName: name,
    buy,
    sell,
    net: buy - sell,
    buyRatio: buy > 0 ? ratio : 0,
    sellRatio: sell > 0 ? ratio : 0,
    seatType: type,
    hotMoneyName: '',
    tier: '',
    style: '',
    riskLevel: '',
    ...extra,
  })
  return {
    stockCode,
    tradeDate: date || LHB_AT,
    explanation: row?.EXPLANATION ?? '日涨幅偏离值达到7%的前5只证券',
    changeRate: row?.CHANGE_RATE ?? 9.98,
    closePrice: row?.CLOSE_PRICE ?? 31.42,
    accumAmount: row?.BILLBOARD_DEAL_AMT ?? 2100000000,
    buySeats: [
      // 占比按 Go 的口径给小数（0.0421 = 4.21%），页面乘 100 显示
      seat('机构专用', '机构', 88400000, 0, 0.0421),
      seat('华鑫证券上海分公司', '游资', 61200000, 0, 0.0291, {hotMoneyName: '游资甲', tier: '元老级百亿', style: '打板接力', riskLevel: '高'}),
      seat('中信证券上海溧阳路证券营业部', '游资', 45500000, 0, 0.0217),
      seat('东方财富证券拉萨东环路第二证券营业部', '散户', 28300000, 0, 0.0135),
      seat('招商证券深圳深南东路证券营业部', '营业部', 0, 0, 0),
    ],
    sellSeats: [
      seat('机构专用', '机构', 0, 51000000, 0.0243),
      seat('国泰君安证券宁波彩虹北路证券营业部', '游资', 0, 38700000, 0.0184, {hotMoneyName: '游资乙', tier: '新晋', style: '低吸', riskLevel: '中'}),
      seat('华泰证券深圳益田路荣超商务中心证券营业部', '游资', 0, 26400000, 0.0126),
      seat('方正证券杭州文晖路证券营业部', '营业部', 0, 15100000, 0.0072),
      seat('广发证券广州天河北路证券营业部', '量化', 0, 12800000, 0.0061),
    ],
  }
}

function lhbSummaryMock(date: string): LhbDailySummary {
  return {
    date: date || LHB_AT,
    stockCount: 6,
    hotMoneyActivities: [
      {
        hotMoneyName: '游资甲',
        tier: '元老级百亿',
        style: '打板接力',
        riskLevel: '高',
        totalBuy: 432000000,
        totalSell: 30000000,
        stocks: [
          {stockCode: '300750', stockName: '宁德时代', changeRate: 20.00, closePrice: 295.20, buy: 222000000, sell: 30000000, net: 192000000},
          {stockCode: '002241', stockName: '歌尔股份', changeRate: 9.98, closePrice: 31.42, buy: 210000000, sell: 0, net: 210000000},
        ],
      },
      {
        hotMoneyName: '游资乙',
        tier: '新晋',
        style: '低吸',
        riskLevel: '中',
        totalBuy: 184000000,
        totalSell: 42000000,
        stocks: [
          {stockCode: '688256', stockName: '寒武纪', changeRate: 20.00, closePrice: 1524.00, buy: 126000000, sell: 0, net: 126000000},
          {stockCode: '688981', stockName: '中芯国际', changeRate: -1.80, closePrice: 88.38, buy: 58000000, sell: 42000000, net: 16000000},
        ],
      },
    ],
    institutionActions: [
      {stockCode: '300750', stockName: '宁德时代', changeRate: 20.00, buyCount: 3, sellCount: 1, buy: 268000000, sell: 84000000, net: 184000000},
      {stockCode: '600519', stockName: '贵州茅台', changeRate: 10.00, buyCount: 2, sellCount: 1, buy: 176000000, sell: 52000000, net: 124000000},
      {stockCode: '002241', stockName: '歌尔股份', changeRate: 9.98, buyCount: 2, sellCount: 1, buy: 118000000, sell: 41000000, net: 77000000},
      {stockCode: '000001', stockName: '平安银行', changeRate: 4.13, buyCount: 2, sellCount: 0, buy: 64000000, sell: 0, net: 64000000},
    ],
  }
}

// —— 期货日 K 与合约目录（浏览器 mock）——
const FUTURES_TARGETS: Record<string, number> = {
  IF0: 3972.4, IH0: 2728.6, IC0: 5984.0, IM0: 6152.8,
  AU0: 628.45, CU0: 76840, RB0: 3418, M0: 2986, SC0: 538.4, TA0: 5012, LC0: 82450,
  IF2612: 3985.2, LC2612: 82900,
}

function futuresDailyMock(code: string): string {
  const c = String(code || 'IF0').trim().toUpperCase()
  const winMode = typeof window !== 'undefined'
    ? (window as unknown as {__wbFuturesMode?: string}).__wbFuturesMode ?? null
    : null
  if (winMode === 'empty') {
    return JSON.stringify({code: c, provider: '新浪期货', bars: []})
  }
  const target = FUTURES_TARGETS[c] ?? 3500
  const bars = canonicalDaily('fut:' + c, target, 220).slice(-140).map(b => ({
    date: b.day,
    open: Number(b.open),
    high: Number(b.high),
    low: Number(b.low),
    close: Number(b.close),
  }))
  return JSON.stringify({code: c, provider: '新浪期货', bars})
}

function futuresCoverageMock(): string {
  return JSON.stringify({
    layer: 'archive',
    provider: '本地期货归档',
    projection: 'futures_coverage',
    params: {},
    as_of: '2026-11-06',
    fetched_at: '2026-11-06 15:05:00',
    status: 'ok',
    errors: {},
    note: '',
    units: {},
    data: {
      current_state: {
        status: 'ok',
        contracts: [
          {
            contract: 'IF2612',
            variety: 'IF',
            start_date: '2026-05-18',
            end_date: '2026-11-06',
            futures_rows: 118,
            query_example: {contract: 'IF2612', start_date: '2026-10-01', end_date: '2026-11-06'},
          },
          {
            contract: 'LC2612',
            variety: 'LC',
            start_date: '2026-05-18',
            end_date: '2026-11-06',
            futures_rows: 118,
            query_example: {contract: 'LC2612', start_date: '2026-10-01', end_date: '2026-11-06'},
          },
        ],
      },
      gaps: [],
    },
  })
}

// —— 资金流向（迁移序 15）与基金（迁移序 20）的 mock 数据 ——
// 注入：?wb_fail=fundflow|fund 让对应一路整体失败；?wb_fund=empty 让各表回空数组（真的没有行，不是错误）。
// 行业名直接取板块字典（BOARD_INDUSTRIES），预览里「行业行 → 板块成分股」的联动才映射得上。

const FF_EMPTY = typeof location !== 'undefined' && new URLSearchParams(location.search).get('wb_fund') === 'empty'

const FF_SLOT = () => Math.floor(Date.now() / 60000)

/** 行业资金排名（新浪 ssl_bkzj_bk 的字段名：金额元、比率小数、turnover 0.01%）。
 *  净额取成交额的一个比例（±10% 以内），预览里的净流入率才像真数据。 */
function industryFlowMock(sort: string): Record<string, unknown>[] {
  if (FF_EMPTY) return []
  const slot = FF_SLOT()
  const stocks = Object.entries(SEEDS).filter(([c]) => !/^(sh000|sz399|sh11|sz12)/.test(c))
  const rows = BOARD_INDUSTRIES.map(b => {
    const r = rng(hash('ff-ind' + b.code) ^ slot)
    const change = +((r() - 0.46) * 0.06).toFixed(6)
    const amount = Math.round(2e9 + r() * 8e9)
    const net = Math.round(amount * (r() - 0.5) * 0.2)
    const inA = Math.round((amount + net) / 2)
    const leader = stocks[Math.floor(r() * stocks.length)] ?? ['sh600519', SEEDS.sh600519]
    return {
      name: b.name,
      avg_changeratio: change,
      inamount: inA,
      outamount: inA - net,
      netamount: net,
      ratioamount: +(net / amount).toFixed(6),
      ts_name: leader[1].name,
      ts_changeratio: +((r() - 0.4) * 0.1).toFixed(6),
      ts_trade: +leader[1].base.toFixed(2),
      ts_ratioamount: +((r() - 0.4) * 0.2).toFixed(6),
    }
  })
  const key = sort === 'netamount' ? 'netamount' : 'avg_changeratio'
  return rows.sort((a, b) => Number(b[key]) - Number(a[key]))
}

/** 个股资金排名（新浪 ssl_bkzj 的字段名）。 */
function moneyFlowMock(sort: string): Record<string, unknown>[] {
  if (FF_EMPTY) return []
  const slot = FF_SLOT()
  const rows = Object.entries(SEEDS)
    // 指数与可转债不在「个股资金流向」里（Go 端这一路只回 A 股）
    .filter(([code]) => !/^(sh000|sz399|sh11|sz12)/.test(code))
    .map(([code, s]) => {
      const r = rng(hash('ff-stk' + code) ^ slot)
      const amount = Math.round(5e8 + r() * 3e9)
      const net = Math.round(amount * (r() - 0.5) * 0.24)
      const inA = Math.round((amount + net) / 2)
      const r0 = Math.round(net * (0.4 + r() * 0.4))
      const r3 = net - r0
      const r0In = Math.round(inA * (0.3 + r() * 0.4))
      const r3In = Math.round(inA * (0.2 + r() * 0.4))
      return {
        symbol: code,
        name: s.name,
        trade: +(s.base * (1 + (r() - 0.5) * 0.01)).toFixed(2),
        changeratio: +((r() - 0.45) * 0.08).toFixed(6),
        turnover: Math.round(r() * 800),
        amount,
        inamount: inA,
        outamount: inA - net,
        netamount: net,
        ratioamount: +(net / amount).toFixed(6),
        r0_in: r0In,
        r0_out: r0In - r0,
        r0_net: r0,
        r0_ratio: +(r0 / amount).toFixed(6),
        r3_in: r3In,
        r3_out: r3In - r3,
        r3_net: r3,
        r3_ratio: +(r3 / amount).toFixed(6),
      }
    })
  const allowed = ['ratioamount', 'r0_net', 'r3_net']
  const key = allowed.includes(sort) ? sort : 'netamount'
  return (rows as Record<string, unknown>[]).sort((a, b) => Number(b[key]) - Number(a[key]))
}

/** 板块/概念在某日的最新快照（Go 只回当天最后一次；为与分时序列对得上，取序列的最后一点）。 */
function flowTopMock(kind: 'sector' | 'concept', date: string): Record<string, unknown>[] {
  if (FF_EMPTY) return []
  const list = kind === 'concept' ? BOARD_CONCEPTS : BOARD_INDUSTRIES
  return list
    .map(b => {
      const code = String(b.code ?? '')
      const series = flowSeriesMock(date, code)
      const lastRec = series[series.length - 1]
      const last = lastRec ? Number(lastRec.netInflow) : 0
      return {
        code,
        name: String(b.name ?? code),
        netInflow: last,
        snapTime: `${date} 15:00:00`,
        createdAt: `${date} 15:00:00`,
      }
    })
    .sort((a, b) => b.netInflow - a.netInflow)
}

/** 板块/概念当日分时快照序列（9:30–11:30、13:00–15:00，每 3 分钟一条累计净流入）。 */
function flowSeriesMock(date: string, code: string): Record<string, unknown>[] {
  if (FF_EMPTY) return []
  const r = rng(hash('ff-ser' + code + date))
  let v = 0
  const out: Record<string, unknown>[] = []
  for (let m = 9 * 60 + 30; m <= 15 * 60; m += 3) {
    if (m > 11 * 60 + 30 && m < 13 * 60) continue
    v += Math.round((r() - 0.48) * 2e8)
    const hh = String(Math.floor(m / 60)).padStart(2, '0')
    const mm = String(m % 60).padStart(2, '0')
    out.push({code, snapTime: `${date} ${hh}:${mm}:00`, netInflow: v})
  }
  return out
}

// —— 基金（迁移序 20）——

interface MockFund {
  code: string
  name: string
  type: string
  typeCode: string
  company: string
  manager: string
  base: number
}

const MOCK_FUNDS: MockFund[] = [
  {code: '110022', name: '易方达消费行业', type: '股票型', typeCode: 'gp', company: '易方达基金', manager: '萧楠', base: 3.42},
  {code: '161725', name: '招商中证白酒', type: '指数型', typeCode: 'zs', company: '招商基金', manager: '侯昊', base: 0.91},
  {code: '510300', name: '沪深300ETF', type: 'ETF', typeCode: 'etf', company: '华泰柏瑞', manager: '柳军', base: 4.12},
  {code: '159915', name: '创业板ETF', type: 'ETF', typeCode: 'etf', company: '易方达基金', manager: '成曦', base: 2.05},
  {code: '512880', name: '证券ETF', type: 'ETF', typeCode: 'etf', company: '国泰基金', manager: '艾小军', base: 0.86},
  {code: '000001', name: '华夏成长混合', type: '混合型', typeCode: 'hh', company: '华夏基金', manager: '张三', base: 1.23},
  {code: '003096', name: '中欧医疗健康', type: '混合型', typeCode: 'hh', company: '中欧基金', manager: '葛兰', base: 2.31},
  {code: '519674', name: '银河创新成长', type: '混合型', typeCode: 'hh', company: '银河基金', manager: '郑巍山', base: 5.67},
  {code: '007339', name: '易方达蓝筹精选', type: '混合型', typeCode: 'hh', company: '易方达基金', manager: '张坤', base: 1.98},
  {code: '000961', name: '天弘沪深300', type: '指数型', typeCode: 'zs', company: '天弘基金', manager: '张子法', base: 1.57},
]

/** 场内号段（与 Go 的 IsOnExchangeFund 同一份口径）。 */
const onExchangeFund = (code: string) => ['15', '16', '50', '51', '52', '53', '56', '58'].includes(code.slice(0, 2))

let mockFundFollows: string[] = ['110022', '510300', '159915']

const fundDay = (back = 1) => new Date(Date.now() - back * 86400000).toISOString().slice(0, 10)
const fundStamp = () => new Date().toLocaleString('zh-CN', {hour12: false}).replace(/\//g, '-')

/** 每只基金每分钟摆动一次的净值/估值（分钟做种子：60 秒刷新后数会变，取数时刻也会变）。 */
function fundQuote(f: MockFund) {
  const slot = FF_SLOT()
  const r = rng(hash('fund' + f.code) ^ slot)
  const prev = +(f.base * (1 + (r() - 0.5) * 0.02)).toFixed(4)
  const nav = +(prev * (1 + (r() - 0.5) * 0.01)).toFixed(4)
  const rate = +((r() - 0.5) * 4).toFixed(2)
  return {prev, nav, rate, est: +(prev * (1 + rate / 100)).toFixed(4)}
}

function followedFundMock(f: MockFund) {
  const q = fundQuote(f)
  const actual = +((q.nav / q.prev - 1) * 100).toFixed(2)
  // 边界样例：159915 的净值/估值取不到（Go 里是 null）——卡上必须显示「—」，不能写 0
  const missing = f.code === '159915'
  return {
    code: f.code,
    name: f.name,
    netUnitValue: missing ? null : q.nav,
    netUnitValueDate: missing ? '' : fundDay(),
    netEstimatedUnit: missing ? null : q.est,
    netEstimatedUnitTime: missing ? '' : fundStamp(),
    netAccumulated: missing ? null : +(q.nav * 2.1).toFixed(4),
    netEstimatedRate: missing ? null : q.rate,
    netUnitValuePrev: missing ? null : q.prev,
    netActualRate: missing ? null : actual,
    fundBasic: {
      code: f.code,
      name: f.name,
      fullName: f.name,
      type: f.type,
      company: f.company,
      manager: f.manager,
      scale: (4 + (hash(f.code) % 200)).toFixed(2),
      netUnitValue: missing ? null : q.nav,
      netUnitValueDate: missing ? '' : fundDay(),
      netEstimatedUnit: missing ? null : q.est,
      netEstimatedUnitTime: missing ? '' : fundStamp(),
      netAccumulated: missing ? null : +(q.nav * 2.1).toFixed(4),
      netGrowth1: +((hash(f.code) % 900) / 100 - 4).toFixed(2),
      netGrowth3: +((hash(f.code + '3') % 1500) / 100 - 7).toFixed(2),
      netGrowth6: +((hash(f.code + '6') % 2200) / 100 - 10).toFixed(2),
      netGrowth12: +((hash(f.code + '12') % 3000) / 100 - 14).toFixed(2),
      netGrowth36: +((hash(f.code + '36') % 6000) / 100 - 28).toFixed(2),
      netGrowth60: +((hash(f.code + '60') % 9000) / 100 - 40).toFixed(2),
      netGrowthYTD: +((hash(f.code + 'ytd') % 4000) / 100 - 18).toFixed(2),
      netGrowthAll: +((hash(f.code + 'all') % 12000) / 100 - 30).toFixed(2),
    },
  }
}

/** 排行：每只种子按 A/C 份额展开 3 条；排序字段与 Go 的 key 一致。 */
function fundRankingMock(market: string, fundType: string, sortField: string, sortOrder: string, pageIndex: number, pageSize: number) {
  const empty = {items: [], totalCount: 0, pageIndex, pageSize, totalPages: 1}
  if (FF_EMPTY) return empty
  const onEx = market === 'fb'
  const classes = ['', 'A', 'C']
  const items = MOCK_FUNDS
    .filter(f => onExchangeFund(f.code) === onEx)
    .filter(f => fundType === '' || fundType === 'all' || fundType === 'ct' || f.typeCode === fundType)
    .flatMap(f => classes.map((cls, ci) => {
      const code = String(Number(f.code) + ci * 7).padStart(6, '0')
      const r = rng(hash('rank' + code))
      const g = (k: number) => +((r() - 0.42) * k).toFixed(2)
      const q = fundQuote(f)
      return {
        code,
        name: f.name + cls,
        pinyin: '',
        netValueDate: fundDay(),
        netUnitValue: q.nav,
        netAccumulated: +(q.nav * 2.1).toFixed(4),
        dailyGrowth: g(6),
        weekGrowth: g(10),
        monthGrowth: g(16),
        threeMonthGrowth: g(30),
        sixMonthGrowth: g(50),
        yearGrowth: g(90),
        twoYearGrowth: g(140),
        threeYearGrowth: g(200),
        ytdGrowth: g(80),
        sinceInception: g(260),
        establishDate: '2015-06-12',
        purchasable: ci !== 2,
        scale: +(1 + (hash(code) % 3000) / 10).toFixed(2),
        fundTypeDetail: f.type,
      }
    }))
  const keyOf: Record<string, string> = {
    rzdf: 'dailyGrowth', '1yzf': 'weekGrowth', '1mzf': 'monthGrowth', '3mzf': 'threeMonthGrowth',
    '6mzf': 'sixMonthGrowth', '1nzf': 'yearGrowth', '2nzf': 'twoYearGrowth', '3nzf': 'threeYearGrowth',
    jnzf: 'ytdGrowth', clzf: 'sinceInception', gm: 'scale', dwjz: 'netUnitValue', ljjz: 'netAccumulated',
  }
  const key = keyOf[sortField] ?? 'ytdGrowth'
  const dir = sortOrder === 'asc' ? 1 : -1
  items.sort((a, b) => dir * ((Number((a as unknown as Record<string, number>)[key]) || 0) - (Number((b as unknown as Record<string, number>)[key]) || 0)))
  const totalCount = items.length
  const totalPages = Math.max(1, Math.ceil(totalCount / pageSize))
  const page = Math.min(Math.max(1, pageIndex), totalPages)
  return {
    items: items.slice((page - 1) * pageSize, page * pageSize),
    totalCount,
    pageIndex: page,
    pageSize,
    totalPages,
  }
}

/** 十大持仓：取 10 只种子股，占比从 9% 递减。 */
function fundHoldingsMock(code: string) {
  const r = rng(hash('hold' + code))
  const stocks = Object.entries(SEEDS).filter(([c]) => !/^(sh000|sz399)/.test(c)).slice(0, 10)
  return stocks.map(([c, s], i) => ({
    rank: i + 1,
    stockCode: c.replace(/^(sh|sz|bj)/, ''),
    stockName: s.name,
    ratio: +(9 - i * 0.7).toFixed(2),
    shares: '—',
    marketCap: '',
    quarter: '2026Q3',
    price: +(s.base * (1 + (r() - 0.5) * 0.02)).toFixed(2),
    changeRate: +((r() - 0.5) * 6).toFixed(2),
    market: c.startsWith('sh') ? 'SH' : 'SZ',
  }))
}

/** 近 N 条历史净值（降序，与 Go 的东财 lsjz 同序）。 */
function fundHistoryMock(code: string, pageSize: number) {
  const r = rng(hash('hist' + code))
  const base = MOCK_FUNDS.find(f => code.startsWith(f.code.slice(0, 5)))?.base ?? 1.5
  const out = []
  let nav = base
  for (let i = 0; i < pageSize; i++) {
    const growth = +((r() - 0.5) * 4).toFixed(2)
    const prev = nav
    nav = +(prev / (1 + growth / 100)).toFixed(4)
    const d = new Date(Date.now() - (i + 1) * 86400000)
    out.push({
      date: d.toISOString().slice(0, 10),
      netValue: nav,
      accumValue: +(nav * 2.1).toFixed(4),
      dailyGrowth: growth,
      buyStatus: '开放申购',
      sellStatus: '开放赎回',
    })
  }
  return out
}

/** 净值 K 线（101 日 / 102 周 / 103 月）：场内给真实开高低收，场外开高低收全等于净值（与 Go 同口径）。 */
function fundKlineMock(code: string, klt: string, limit: number) {
  const stepDays = klt === '103' ? 30 : klt === '102' ? 7 : 1
  const r = rng(hash('kline' + code + klt))
  const base = MOCK_FUNDS.find(f => code.startsWith(f.code.slice(0, 5)))?.base ?? 1.5
  const onEx = onExchangeFund(code)
  const bars = []
  let close = base * (1 - limit * 0.0008)
  for (let i = limit - 1; i >= 0; i--) {
    const d = new Date(Date.now() - i * stepDays * 86400000).toISOString().slice(0, 10)
    const prev = close
    close = +(prev * (1 + (r() - 0.5) * 0.03)).toFixed(4)
    const spread = onEx ? Math.abs(close - prev) + close * 0.004 : 0
    bars.push({
      day: d,
      open: String(onEx ? prev : close),
      close: String(close),
      high: String(onEx ? +(Math.max(close, prev) + spread * 0.6).toFixed(4) : close),
      low: String(onEx ? +(Math.min(close, prev) - spread * 0.6).toFixed(4) : close),
      volume: onEx ? String(Math.round(r() * 5e6)) : '0',
    })
  }
  return {data: bars, source: 'mock'}
}

// —— 每日复盘 / 盘前策略（迁移序 17）——
// 注入：?wb_review=empty 让历史为空（真的没有记录）；?wb_fail=review_get|review_list|review_del|review_gen
// 让按日取 / 历史 / 删除 / 生成失败（生成的失败走 *Generated 事件 + 落库 failed，与 Go 同一条路）。
const REVIEW_EMPTY = typeof location !== 'undefined' && new URLSearchParams(location.search).get('wb_review') === 'empty'

type ReviewKindMock = 'daily' | 'strategy'

const mockDailyReviews = new Map<string, DailyReviewRecord>()
const mockStrategies = new Map<string, MorningStrategyRecord>()
let mockReviewSeq = 10

const reviewProgressSubs = new Set<(e: ReviewProgressEvent) => void>()
const reviewDoneSubs = new Set<(e: ReviewGeneratedEvent) => void>()
const strategyProgressSubs = new Set<(e: ReviewProgressEvent) => void>()
const strategyDoneSubs = new Set<(e: ReviewGeneratedEvent) => void>()

/** 与 Go 内置提示词的五个二级标题同形，带表格/列表/引用：预览里一眼能看出 Markdown 渲染是否正确。 */
function reviewContentMock(kind: ReviewKindMock, date: string): string {
  if (kind === 'strategy') {
    return `## 一、昨日复盘回看
沪指收 3968.52（+0.42%），涨停 65 家 / 跌停 4 家（涨停 65）。昨日主线半导体放量走强。

## 二、今日计划
| 情形 | 动作 | 仓位 |
|---|---|---|
| 半导体高开不回落 | 持有龙头，不追高 | 六成 |
| 低开跌破昨日低点 | 先减一半 | 三成 |

## 三、关注标的
- 歌尔股份（sz002241）：昨日龙虎榜净买 1.23 亿
- 中芯国际（sh688981）：机构专用席位净买

## 四、风险提示
1. 高位股炸板率上升，接力要快
2. 数据以 ${date} 昨日收盘为准，盘中以实时价为准
`
  }
  return `## 一、市场概况与情绪定位
沪指收 3968.52（+0.42%），两市上涨 3200 家 / 下跌 1800 家，涨停 65 家 / 跌停 4 家（上涨 3200，涨停 65）。
> 收盘快照 ${date}；本模拟正文只用于预览排版。

## 二、主线与板块
| 板块 | 涨幅 | 净流入 |
|---|---|---|
| 半导体 | +3.21% | 38.6 亿 |
| 算力 | +2.74% | 25.1 亿 |

## 三、我的交易复盘
- 今日无交易（空仓观望，执行纪律评分 8/10）
- 计划内的低吸未触发，没有追高

## 四、龙虎榜与资金
游资甲买入歌尔股份 2.10 亿；机构专用席位净买入中芯国际。

## 五、明日展望
1. 半导体能否二次放量
2. 情绪退潮就先降仓位
`
}

function reviewSummaryMock(kind: ReviewKindMock, date: string): string {
  return kind === 'daily'
    ? `沪指收 3968.52（+0.42%），涨停 65 家，主线半导体；今日无交易（${date}）。`
    : `昨日半导体放量，今日关注高开不回落；低开跌破昨日低点先减半（${date}）。`
}

function putReview(kind: ReviewKindMock, date: string, patch: {
  status: string; content?: string; summary?: string; errorMessage?: string
  generatedAt?: string | null; durationMs?: number; triggerType?: string
}): DailyReviewRecord | MorningStrategyRecord {
  const common = {
    id: ++mockReviewSeq,
    status: patch.status,
    summary: patch.summary ?? '',
    content: patch.content ?? '',
    aiConfigId: 1,
    sysPromptId: 0,
    triggerType: patch.triggerType ?? 'manual',
    errorMessage: patch.errorMessage ?? '',
    generatedAt: patch.generatedAt ?? null,
    durationMs: patch.durationMs ?? 0,
  }
  if (kind === 'daily') {
    const prev = mockDailyReviews.get(date)
    const rec: DailyReviewRecord = {...common, id: prev?.id ?? common.id, reviewDate: date}
    mockDailyReviews.set(date, rec)
    return rec
  }
  const prev = mockStrategies.get(date)
  const rec: MorningStrategyRecord = {...common, id: prev?.id ?? common.id, strategyDate: date}
  mockStrategies.set(date, rec)
  return rec
}

/** 预置历史：两条成功 + 一条失败（失败日用来验 errorMessage，不当空白成功态）。 */
function seedReviewMocks() {
  if (REVIEW_EMPTY || mockDailyReviews.size || mockStrategies.size) return
  // 库里那两条真实历史记录（只读核对 go-stock-react/data/data/stock.db：id=2 / 2026-11-06、id=1 / 2026-11-05）：
  //   status=success、error_message 空、ai_config_id=0，summary 与 content 都只有这一句报错（42 字），
  //   正文里没有一句报告。数据不改写，页面上要显示成「生成失败（无内容）」（WB-DAILY-REVIEW-EMPTY-SUCCESS-FE）。
  const REAL_ERR = '❌ Agent 初始化失败：未找到 ID 为 0 的 AI 配置，请检查 AI 配置'
  mockDailyReviews.set('2026-11-06', {
    id: 2, reviewDate: '2026-11-06', status: 'success',
    summary: REAL_ERR, content: REAL_ERR,
    aiConfigId: 0, sysPromptId: 0, triggerType: 'cron', errorMessage: '',
    generatedAt: '2026-11-06T18:00:01+08:00', durationMs: 1283,
  })
  mockDailyReviews.set('2026-11-05', {
    id: 1, reviewDate: '2026-11-05', status: 'success',
    summary: REAL_ERR, content: REAL_ERR,
    aiConfigId: 0, sysPromptId: 0, triggerType: 'cron', errorMessage: '',
    generatedAt: '2026-11-05T18:00:01+08:00', durationMs: 1046,
  })
  mockDailyReviews.set('2026-11-04', {
    id: 3, reviewDate: '2026-11-04', status: 'failed',
    summary: '', content: '', aiConfigId: 1, sysPromptId: 0, triggerType: 'manual',
    errorMessage: 'AI 返回内容为空', generatedAt: null, durationMs: 41230,
  })
  // 同类的另一种坏形状（旧 app 副本 go-stock/data/stock.db 的 id=5）：正文是另一句报错 + Go 的收尾。
  mockDailyReviews.set('2026-11-03', {
    id: 5, reviewDate: '2026-11-03', status: 'success',
    summary: '❌ React Agent 调用失败：[NodeRunError] error, status code: 401, status: 401 Unauthorized, message: Invalid Authentication',
    content: '❌ React Agent 调用失败：[NodeRunError] error, status code: 401, status: 401 Unauthorized, message: Invalid Authentication\n------------------------\nnode path: [chat]',
    aiConfigId: 1, sysPromptId: 0, triggerType: 'cron', errorMessage: '',
    generatedAt: '2026-11-03T18:00:01+08:00', durationMs: 1888,
  })
  // 卡面假设的第三种样子：正文干脆是空串（库里没有这条，单测与 mock 都留着）。
  mockDailyReviews.set('2026-11-02', {
    id: 6, reviewDate: '2026-11-02', status: 'success',
    summary: '❌ Agent 初始化失败', content: '', aiConfigId: 1, sysPromptId: 0, triggerType: 'manual',
    errorMessage: '', generatedAt: null, durationMs: 1203,
  })
  // 一条正常记录：证明别的状态与健康正文照旧显示「已生成」（不跟坏记录一起被误判）。
  mockDailyReviews.set('2026-10-31', {
    id: 7, reviewDate: '2026-10-31', status: 'success',
    summary: reviewSummaryMock('daily', '2026-10-31'), content: reviewContentMock('daily', '2026-10-31'),
    aiConfigId: 1, sysPromptId: 0, triggerType: 'manual', errorMessage: '',
    generatedAt: '2026-10-31T15:32:11+08:00', durationMs: 82400,
  })
  // 一条生成中断记录（R-WB-255）：失败但库里留有半成品，页面显示断点前的内容与「从断点续写」。
  const CUT_BODY = '<!--daily-report-->\n## 一、市场概况与情绪定位\n沪指收 3968.52（+0.42%），两市上涨 3200 家 / 下跌 1800 家，涨停 65 家。\n\n## 二、主线与板块\n半导体 +3.21%，净流入 38.6 亿；算力 +2.74%，净流入 25.1 亿。\n\n## 三、我的交易复盘\n今日无交易（空仓观望，执行纪律评分 8/10）。'
  const CUT_CHARS = [...CUT_BODY].length
  mockDailyReviews.set('2026-11-07', {
    id: 8, reviewDate: '2026-11-07', status: 'failed',
    summary: '', content: '', draft: CUT_BODY, draftChars: CUT_CHARS, lastProgressAt: '2026-11-07T15:41:20+08:00',
    aiConfigId: 1, sysPromptId: 0, triggerType: 'manual',
    errorMessage: `生成中断：距最后一次进度（2026-11-07 15:41:20）已超过 10 分钟；已保留 ${CUT_CHARS} 字草稿，可从断点续写`,
    generatedAt: null, durationMs: 0,
  })
  mockStrategies.set('2026-11-06', {
    id: 4, strategyDate: '2026-11-06', status: 'success',
    summary: reviewSummaryMock('strategy', '2026-11-06'), content: reviewContentMock('strategy', '2026-11-06'),
    aiConfigId: 1, sysPromptId: 0, triggerType: 'cron', errorMessage: '',
    generatedAt: '2026-11-06T08:44:19+08:00', durationMs: 47900,
  })
  // 盘前策略的中断记录：与每日复盘同一套显示。
  const CUT_STRATEGY = '<!--daily-report-->\n## 一、隔夜与外围\n纳指 -0.8%，费城半导体 -1.9%。\n\n## 二、昨日复盘要点回顾\n半导体放量后分歧加大，涨停 65 家、炸板 18 家。'
  const CUT_STRATEGY_CHARS = [...CUT_STRATEGY].length
  mockStrategies.set('2026-11-05', {
    id: 9, strategyDate: '2026-11-05', status: 'failed',
    summary: '', content: '', draft: CUT_STRATEGY, draftChars: CUT_STRATEGY_CHARS, lastProgressAt: '2026-11-05T08:31:05+08:00',
    aiConfigId: 1, sysPromptId: 0, triggerType: 'cron',
    errorMessage: `生成中断：距最后一次进度（2026-11-05 08:31:05）已超过 10 分钟；已保留 ${CUT_STRATEGY_CHARS} 字草稿，可从断点续写`,
    generatedAt: null, durationMs: 0,
  })
}

/** 流式分片：按两行一片切，拼回去与原文逐字一致（验收 c 的「导出与接口一致」就靠这一点）。 */
function splitChunks(text: string): string[] {
  const lines = text.split('\n')
  const out: string[] = []
  for (let i = 0; i < lines.length; i += 2) {
    const chunk = lines.slice(i, i + 2).join('\n') + (i + 2 < lines.length ? '\n' : '')
    if (chunk) out.push(chunk)
  }
  return out
}

/** 预览验收用：把模拟生成事件按顺序记到页面上（只在浏览器 mock 里；Go 正常运行不看它）。
 *  回执里贴的事件序列就取自 `window.__wbReviewEvents`。 */
function noteReviewEvent(kind: 'progress' | 'generated', ev: unknown) {
  if (typeof window === 'undefined') return
  const w = window as unknown as {__wbReviewEvents?: unknown[]}
  ;(w.__wbReviewEvents ??= []).push({kind, ev})
}

function emitReviewProgress(kind: ReviewKindMock, ev: ReviewProgressEvent) {
  noteReviewEvent('progress', ev)
  ;(kind === 'daily' ? reviewProgressSubs : strategyProgressSubs).forEach(cb => cb(ev))
}

function emitReviewDone(kind: ReviewKindMock, ev: ReviewGeneratedEvent) {
  noteReviewEvent('generated', ev)
  ;(kind === 'daily' ? reviewDoneSubs : strategyDoneSubs).forEach(cb => cb(ev))
}

/** 模拟 Go 的后台生成：先落 generating，再按 ≈300ms 推增量，最后落 success/failed 并推 *Generated。 */
function mockGenerateReview(kind: ReviewKindMock, date: string) {
  const d = date || new Date().toISOString().slice(0, 10)
  const failGen = armedFail('review_gen')
  putReview(kind, d, {status: 'generating', content: '', summary: '', errorMessage: '', generatedAt: null, durationMs: 0})
  const text = reviewContentMock(kind, d)
  const chunks = splitChunks(text)
  const started = Date.now()
  chunks.forEach((chunk, i) => {
    setTimeout(() => emitReviewProgress(kind, {date: d, chunk}), 200 * (i + 1))
  })
  setTimeout(() => {
    if (failGen) {
      const rec = putReview(kind, d, {
        status: 'failed', content: '', summary: '', errorMessage: 'AI 配置无效：模拟失败（?wb_fail=review_gen）',
        generatedAt: null, durationMs: Date.now() - started,
      })
      emitReviewDone(kind, {date: d, status: rec.status, summary: rec.summary, triggerType: rec.triggerType, errorMessage: rec.errorMessage})
      return
    }
    const rec = putReview(kind, d, {
      status: 'success', content: text, summary: reviewSummaryMock(kind, d),
      errorMessage: '', generatedAt: new Date().toISOString(), durationMs: Date.now() - started,
    })
    emitReviewDone(kind, {date: d, status: rec.status, summary: rec.summary, triggerType: rec.triggerType, errorMessage: rec.errorMessage})
  }, 200 * (chunks.length + 1))
}

function reviewPageMock(kind: ReviewKindMock, page: number, pageSize: number): DailyReviewPage | MorningStrategyPage {
  seedReviewMocks()
  const all: Array<DailyReviewRecord | MorningStrategyRecord> = kind === 'daily'
    ? [...mockDailyReviews.values()]
    : [...mockStrategies.values()]
  const sortKey = (r: DailyReviewRecord | MorningStrategyRecord) => ('reviewDate' in r ? r.reviewDate : r.strategyDate)
  all.sort((a, b) => (sortKey(a) < sortKey(b) ? 1 : sortKey(a) > sortKey(b) ? -1 : 0))
  const p = Math.max(1, page)
  const size = Math.max(1, pageSize)
  const total = all.length
  const totalPages = Math.max(1, Math.ceil(total / size))
  const slice = all.slice((p - 1) * size, p * size)
  // Go 的列表接口不返回正文与草稿全文（GetDailyReviewList 把 Content/Draft 置空，只留 draftChars），mock 同样不带
  const list = slice.map(r => ({...r, content: '', draft: ''})) as DailyReviewRecord[]
  return {list, total, page: p, pageSize: size, totalPages}
}

// —— 公告 / 研报 / 交易记录（WB-NOTICE-RESEARCH-TRADE-PANELS-FE-20261111-01）——
// 注入：?wb_fail=notice|research|trades|trades_stats 让对应一路失败；?wb_notice=empty / ?wb_research=empty /
// ?wb_trades=empty 让对应数据真的为空（空数组＝源确认没有，不是失败）。
const NOTICE_EMPTY = typeof location !== 'undefined' && new URLSearchParams(location.search).get('wb_notice') === 'empty'
const RESEARCH_EMPTY = typeof location !== 'undefined' && new URLSearchParams(location.search).get('wb_research') === 'empty'
const TRADES_EMPTY = typeof location !== 'undefined' && new URLSearchParams(location.search).get('wb_trades') === 'empty'

const nameOfCode = (code: string): string =>
  SEEDS[code]?.name ?? SEEDS[`sh${code}`]?.name ?? SEEDS[`sz${code}`]?.name ?? code

/** 东财公告行的形状（wbNoticeRow 解析的那几个键），日期用「YYYY-MM-DD HH:MM:SS」原样给。 */
function noticeRowsMock(stockCode: string): NoticeRaw[] {
  const codes = stockCode.split(',').map(c => c.trim()).filter(Boolean)
  const out: NoticeRaw[] = []
  for (const raw of codes) {
    const bare = raw.replace(/^(sh|sz|bj)/i, '')
    const name = nameOfCode(raw)
    out.push(
      {
        art_code: `AN2026111001${bare}`,
        title: `${name}：关于2026年第三季度报告的补充公告`,
        notice_date: '2026-11-10 18:02:00',
        columns: [{column_name: '临时公告'}],
        codes: [{stock_code: bare, short_name: name}],
      },
      {
        art_code: `AN2026110902${bare}`,
        title: `${name}：关于回购股份进展的公告`,
        notice_date: '2026-11-09 16:35:00',
        columns: [{column_name: '临时公告'}],
        codes: [{stock_code: bare, short_name: name}],
      },
      {
        art_code: `AN2026110703${bare}`,
        title: `${name}：投资者关系活动记录表`,
        notice_date: '2026-11-07 09:12:00',
        columns: [{column_name: '调研纪要'}],
        codes: [{stock_code: bare, short_name: name}],
      },
    )
  }
  return out
}

/** 东财研报行的形状（wbReportRow 解析的那几个键）；中间一条目标价为空，验「源没给就不编」。 */
function researchRowsMock(stockCode: string): ResearchRaw[] {
  const bare = stockCode.replace(/^(sh|sz|bj)/i, '')
  const name = nameOfCode(stockCode)
  return [
    {
      infoCode: `RE2026111001${bare}`,
      title: `${name}：三季度毛利率改善，产能利用率回升`,
      stockName: name,
      publishDate: '2026-11-10 08:30:00',
      orgSName: '中信证券',
      emRatingName: '买入',
      lastEmRatingName: '买入',
      ratingChange: 0,
      predictThisYearEps: '4.62',
      predictThisYearPe: '21.8',
      predictNextYearEps: '5.48',
      predictNextYearPe: '18.4',
      indvAimPriceT: '128.00',
      indvAimPriceL: '112.00',
      researcher: '张明',
    },
    {
      infoCode: `RE2026110802${bare}`,
      title: `${name}：渠道调研：库存正常，价格体系稳定`,
      stockName: name,
      publishDate: '2026-11-08 14:10:00',
      orgSName: '华泰证券',
      emRatingName: '增持',
      lastEmRatingName: '增持',
      ratingChange: 0,
      predictThisYearEps: '4.41',
      predictThisYearPe: '22.6',
      predictNextYearEps: '5.10',
      predictNextYearPe: '19.6',
      indvAimPriceT: '',
      indvAimPriceL: '',
      researcher: '李瑶',
    },
    {
      infoCode: `RE2026110503${bare}`,
      title: `${name}：首次覆盖：龙头份额稳固`,
      stockName: name,
      publishDate: '2026-11-05 09:00:00',
      orgSName: '国泰海通',
      emRatingName: '买入',
      lastEmRatingName: '中性',
      ratingChange: 1,
      predictThisYearEps: '4.30',
      predictThisYearPe: '23.4',
      predictNextYearEps: '4.95',
      predictNextYearPe: '20.3',
      indvAimPriceT: '135.00',
      indvAimPriceL: '135.00',
      researcher: '王凯',
    },
  ]
}

/** 交易记录行：键名按 Go 的线上形状（基础字段无 json tag＝Go 字段名，行内价格/盈亏是驼峰）。 */
const TRADES_ROWS: TradingRecordItemWire[] = [
  {ID: 5, StockCode: '600519', StockName: '贵州茅台', Direction: '买入', Price: 1450.0, Volume: 100, Amount: 145000, TradingTime: '2026-11-06T10:12:00+08:00', Reason: '回踩 MA5 缩量', Mindset: '按计划执行', StopLossPrice: 1400, TakeProfitPrice: 1560, Fee: 43.5, closePrice: 1452.3, profitAmount: 0, profitPercent: 0, closePriceKind: 'quote', closePriceDate: '2026-11-10', closePriceSource: 'realtime', profitKnown: true},
  {ID: 4, StockCode: '600519', StockName: '贵州茅台', Direction: '卖出', Price: 1498.6, Volume: 50, Amount: 74930, TradingTime: '2026-11-04T14:05:00+08:00', Reason: '冲高减一半', Mindset: '不追', StopLossPrice: 0, TakeProfitPrice: 0, Fee: 22.5, closePrice: 1452.3, profitAmount: 2380.0, profitPercent: 3.28, closePriceKind: 'quote', closePriceDate: '2026-11-10', closePriceSource: 'realtime', profitKnown: true},
  {ID: 3, StockCode: '300059', StockName: '东方财富', Direction: '买入', Price: 25.8, Volume: 2000, Amount: 51600, TradingTime: '2026-10-31T09:55:00+08:00', Reason: '券商情绪回暖', Mindset: '试仓', StopLossPrice: 24.5, TakeProfitPrice: 29.0, Fee: 15.5, closePrice: 26.84, profitAmount: 2080.0, profitPercent: 4.03, closePriceKind: 'quote', closePriceDate: '2026-11-10', closePriceSource: 'realtime', profitKnown: true},
  {ID: 2, StockCode: '300308', StockName: '中际旭创', Direction: '买入', Price: 402.0, Volume: 100, Amount: 40200, TradingTime: '2026-10-28T13:20:00+08:00', Reason: '算力主线放量', Mindset: '跟势不追高', StopLossPrice: 378, TakeProfitPrice: 450, Fee: 12.1, closePrice: 412.66, profitAmount: 1066.0, profitPercent: 2.65, closePriceKind: 'quote', closePriceDate: '2026-11-10', closePriceSource: 'realtime', profitKnown: true},
  {ID: 1, StockCode: '601138', StockName: '工业富联', Direction: '卖出', Price: 57.2, Volume: 500, Amount: 28600, TradingTime: '2026-10-24T10:40:00+08:00', Reason: '跌破平台先出', Mindset: '止损不犹豫', StopLossPrice: 0, TakeProfitPrice: 0, Fee: 8.6, closePrice: 58.72, profitAmount: -740.0, profitPercent: -2.59, closePriceKind: 'quote', closePriceDate: '2026-11-10', closePriceSource: 'realtime', profitKnown: true},
]

const TRADES_STATS: TradingRecordStatisticsWire = {
  totalBuyAmount: 266400,
  totalSellAmount: 103530,
  totalProfit: 4786,
  profitRate: 1.8,
  holdingsAmount: 195250,
  currentValue: 201420,
  stockCount: 3,
  realizedProfit: 1640,
  unrealizedProfit: 3146,
  totalFee: 90.2,
  costOfSoldShares: 58430,
  valuation: {state: 'ok', unpricedCodes: [], unpricedCount: 0, currentValueKnown: true, totalProfitKnown: true, profitRateKnown: true},
  todayBuyAmount: 0,
  todaySellAmount: 0,
  todayRealizedProfit: 0,
  todayFloatingProfit: 1240,
  todayProfit: 1240,
  todayProfitRate: 0.62,
}

const TRADES_EMPTY_STATS: TradingRecordStatisticsWire = {
  ...TRADES_STATS,
  totalBuyAmount: 0, totalSellAmount: 0, totalProfit: 0, profitRate: 0, holdingsAmount: 0, currentValue: 0,
  stockCount: 0, realizedProfit: 0, unrealizedProfit: 0, totalFee: 0, costOfSoldShares: 0,
  todayBuyAmount: 0, todaySellAmount: 0, todayRealizedProfit: 0, todayFloatingProfit: 0, todayProfit: 0, todayProfitRate: 0,
}

/** 离线工作流宿主（语义对齐 Go backend/workflow）；组件开发台与浏览器预览共用这一份。 */
export const mockWorkflowHost = createMockWorkflowHost()
const acpPermissionListeners = new Set<(req: ACPPermissionPromptEvent) => void>()
const acpPendingPermissions = new Map<string, string>()
const acpPermissionDecisions: {requestId: string; choice: string; optionId: string}[] = []
let acpPermissionSeq = 0

/** 组件开发台 / 离线预览：模拟一次 Agent 发来的权限请求（真实宿主由 Go 发 acp:permission）。 */
export function emitMockACPPermission(uiId = 'mock-acp', title = '写入 workspace/scripts/ladder_stats.py'): ACPPermissionPromptEvent {
  const req: ACPPermissionPromptEvent = {
    requestId: `mock-perm-${++acpPermissionSeq}`,
    uiId,
    title,
    options: [
      {id: 'allow-once', name: '允许本次', kind: 'allow_once'},
      {id: 'allow-always', name: '总是允许', kind: 'allow_always'},
      {id: 'reject-once', name: '拒绝', kind: 'reject_once'},
    ],
  }
  acpPendingPermissions.set(req.requestId, uiId)
  acpPermissionListeners.forEach(fn => fn(req))
  return req
}

/** 离线回传记录（只读副本），供开发台核对弹窗到底回传了什么。 */
export function mockACPPermissionDecisions() {
  return acpPermissionDecisions.map(d => ({...d}))
}

export const mockBackend: Backend = {
  kind: 'mock',
  ...mockWorkflowHost,
  ListACPAgents: () => delay(MOCK_ACP_AGENTS.map(a => ({...a, Argv: [...a.Argv]})), 20),
  ProbeACPAgents: () => delay(MOCK_ACP_AGENTS.map(a => ({
    id: a.ID,
    name: a.Name,
    registry_id: a.RegistryID,
    argv: [...a.Argv],
    stage: a.Stage,
    available: a.ID !== 'claude',
    executable_path: a.ID !== 'claude' ? (a.Argv[0] ?? '') : '',
    reason: a.ID === 'claude' ? 'ACP Agent executable not found' : '',
  })), 20),
  ACPChatStream(turnId, sessionId, _agentId, _launch, prompt) {
    if (!sessionId.trim() || !prompt.trim()) {
      emitChat({id: turnId, type: 'error', error: 'ACP 会话 ID 或提示词为空'})
      return Promise.resolve()
    }
    emitMockACPPermission(sessionId)
    setTimeout(() => emitChat({id: turnId, type: 'reasoning', text: '先检查行情快照并整理工具调用。'}), 20)
    setTimeout(() => emitChat({id: turnId, type: 'tool', callId: 'mock-tc-1', name: 'pool_snapshot', status: 'running', args: '{"day":"2026-11-27"}'}), 40)
    setTimeout(() => emitChat({id: turnId, type: 'tool', callId: 'mock-tc-1', name: 'pool_snapshot', status: 'ok', args: '{"day":"2026-11-27"}', result: '{"zt":63,"zb":17}'}), 80)
    setTimeout(() => emitChat({id: turnId, type: 'acp_event', acpKind: 'plan', text: '计划：[{"content":"汇总涨停池","status":"completed"}]', payload: {sessionUpdate: 'plan', entries: [{content: '汇总涨停池', status: 'completed'}]}}), 100)
    setTimeout(() => emitChat({id: turnId, type: 'context', used: 2400, limit: 128000, compressing: false, acpKind: 'context', text: '上下文用量：2400 / 128000', payload: {sessionUpdate: 'usage_update', used: 2400, size: 128000}}), 120)
    setTimeout(() => emitChat({id: turnId, type: 'delta', text: '（离线 ACP 演示）已收到并完成工具查询。'}), 140)
    setTimeout(() => emitChat({id: turnId, type: 'done'}), 180)
    return Promise.resolve()
  },
  CancelACPChat: () => delay(undefined, 10),
  CloseACPSession: () => delay(undefined, 10),
  OnACPPermission(cb) {
    acpPermissionListeners.add(cb)
    return () => { acpPermissionListeners.delete(cb) }
  },
  RespondACPPermission(requestId, choice, optionId) {
    if (!acpPendingPermissions.delete(requestId)) return delay(false, 5)
    acpPermissionDecisions.push({requestId, choice, optionId})
    return delay(true, 5)
  },
  Greet: code => (FAIL === 'greet' ? fail('Greet') : delay(quote(code))),
  GetFollowList: groupId => {
    const codes = groupId
      ? follows.filter(c => mockGroupStocks.some(m => m.groupId === groupId && m.stockCode === c))
      : follows
    return delay(codes.map<FollowedStock>((c, i) => ({
      StockCode: c,
      Name: SEEDS[c]?.name ?? c,
      Sort: i,
      // 自选价格/时间：与 Go 的 followed_stock.Price/Time 同义，用来验「自选收益/自选时间」列
      ...(SEEDS[c]?.base ? {Price: +(SEEDS[c].base * 0.97).toFixed(2)} : {}),
      Time: '2026-10-30T09:31:00+08:00',
    })))
  },
  // 单只代码的数据商：与批量行情同一规则，盘口页脚也读它而不是写死
  QuoteProvider: code => delay(providerOf(code)),
  // 批量行情：从同一份 quote() 派生，价格<=0 的行按 Go 侧规则丢弃（停牌/取不到不进结果）
  GetWatchQuotes(codes) {
    if (FAIL === 'watch_quotes') return fail('GetWatchQuotes')
    const out: WatchQuote[] = []
    for (const c of codes) {
      const q = quote(c)
      const p = Number(q['当前价格'])
      const pre = Number(q['昨日收盘价'])
      if (!(p > 0) || !(pre > 0)) continue
      // 五档申报合计（手）：mock 的申报已按数据商放大（腾讯=手、新浪=股），这里按同一比例折回手，
      // 与 Go 的 WatchQuote.bidVolume/askVolume 口径一致（委比/委差列要用）。
      const scale = providerOf(c) === '腾讯' ? 1 : 100
      const sumSide = (side: string) => {
        let n = 0
        for (let i = 0; i < 5; i++) n += Number(q[`${side}${N[i]}申报`]) || 0
        return Math.round(n / scale)
      }
      out.push({
        code: c, name: String(q['股票名称'] || ''), price: p, preClose: pre,
        open: Number(q['今日开盘价']) || pre, high: Number(q['今日最高价']) || p, low: Number(q['今日最低价']) || p,
        volume: Number(q['成交的股票数']) || 0, amount: Number(q['成交金额']) || 0, volumeRatio: 1.02,
        changePercent: (p / pre - 1) * 100, changeAmount: p - pre,
        bidVolume: sumSide('买'), askVolume: sumSide('卖'), date: String(q['日期'] || ''), time: String(q['时间'] || ''),
        // 与 Go 的 data.QuoteProvider 同一分流：沪深港走腾讯，其余走新浪
        provider: providerOf(c),
      })
    }
    return delay(out)
  },
  // 浏览器 mock 的阶段与活动窗都走 lib/tradingWindow.ts 的本地兜底，不另写一份钟点
  IsTradingTime() {
    return delay(localTradingPhase() !== 'closed', 5)
  },
  TradingPhase() {
    return delay(localTradingPhase(), 5)
  },
  GetStockKLineWithFallback(code, _name, klt, limit, _adjust): Promise<KLineSourceResult | null> {
    if (FAIL === 'kline') return fail('GetStockKLineWithFallback')
    const n = Math.max(1, Math.min(limit || 250, 250))
    // `?wb_kline_source=sina` 让 mock 冒充新浪回退链（它不认复权参数）：用来验收「不复权」口径的写法
    const forced = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_kline_source') : null
    return delay({source: forced || 'mock', data: klineFor(code, n, klt)}, 90)
  },
  GetStockEastMoneyKLine(secid, _name, klt, limit): Promise<KLineBar[] | null> {
    if (FAIL === 'kline') return fail('GetStockEastMoneyKLine')
    const n = Math.max(1, Math.min(limit || 250, 250))
    const key = 'bk' + (hash(secid) % 9000 + 1000)
    return delay(klineFor(key, n, klt), 90)
  },
  GetGlobalIndexTrend(stockCode): Promise<GlobalIndexTrendResult | null> {
    const sector = /^90\.BK/i.test(stockCode)
    // 只在浏览器 mock 里注入：非板块退通达信；板块没有通达信一路
    if (MINUTE_TDX === '1' && !sector) return delay(null, 20)
    const code = secidCode(stockCode)
    const rows = minuteSeries(code, minuteTimes(11 * 60 + 30, 13 * 60 + 1, 15 * 60), false)
    const {pre, name} = minuteSeed(code)
    const items: GlobalIndexTrendItem[] = rows.map(r => ({
      time: `${MINUTE_DATE} ${r.t}`,
      price: r.p,
      avgPrice: r.avg,
      volume: r.v,
      amount: r.amount,
    }))
    return delay({code, name, preClose: pre, date: MINUTE_DATE, items}, 60)
  },
  GetTdxMinuteTimeData(stockCode): Promise<TdxMinuteTimeDataBundle | null> {
    // 板块只有东财一路；这里即使被调到也返回空
    if (/^bk/i.test(stockCode)) return delay(null, 20)
    const rows = minuteSeries(stockCode, minuteTimes(11 * 60 + 29, 13 * 60, 14 * 60 + 59), true)
    const prices = rows.map(r => r.p)
    const items: TdxMinuteTimeData[] = rows.map(r => ({time: r.t, price: r.p, avg: r.avg, vol: r.v * 100}))
    return delay({
      stockCode,
      // Go 侧用取数当日填充；投影不采信这个日期
      date: '2026-11-08',
      // 标准协议不返回昨收，Go 侧当前为 0
      preClose: 0,
      open: prices[0] ?? 0,
      high: Math.max(...prices),
      low: Math.min(...prices),
      close: prices[prices.length - 1] ?? 0,
      vol: items.reduce((s, i) => s + i.vol, 0),
      // Go 侧未赋值
      amount: 0,
      items,
    }, 60)
  },
  GetMarketTrend(): Promise<MarketTrend> {
    if (FAIL === 'market_trend') return fail('GetMarketTrend')
    const winDrop = typeof window !== 'undefined'
      ? (window as unknown as {__wbMtDrop?: string[]}).__wbMtDrop ?? []
      : []
    const drop = [...(MT_DROP ? MT_DROP.split(',') : []), ...winDrop].map(s => s.trim()).filter(Boolean)
    const indices = MARKET_CODES.filter(c => !drop.includes(c)).map(marketIndex)
    const error = drop.length ? `模拟缺 ${drop.join('、')}` : ''
    return delay({indices, amount: marketAmount(), as_of: '15:00:00', ...(error ? {error} : {})}, 60)
  },
  GetSectorAnchors(_date): Promise<SectorAnchor[]> {
    if (FAIL === 'anchors') return fail('GetSectorAnchors')
    return delay(marketAnchors(), 40)
  },
  GetTelegraphList(source): Promise<Telegraph[] | null> {
    return mockTelegraph(source)
  },
  ReFleshTelegraphList(source): Promise<Telegraph[] | null> {
    return mockTelegraph(source)
  },
  GetMarketEmotion(): Promise<MarketEmotion | null> {
    if (armedFail('news_emotion')) return fail('news_emotion')
    return delay(marketEmotionMock(), 30)
  },
  GetIndexQuotes(): Promise<IndexQuoteItem[] | null> {
    if (armedFail('news_quotes')) return fail('news_quotes')
    return delay(indexQuotesMock(), 30)
  },
  GlobalStockIndexes(): Promise<GlobalIndexes | null> {
    if (armedFail('news_global')) return fail('news_global')
    return delay(globalIndexesMock(), 30)
  },
  GetMarketOverview(): Promise<MarketOverview> {
    if (armedFail('breadth')) return fail('GetMarketOverview')
    return delay(breadthOverview(), 50)
  },
  GetBreadthHistory(_days): Promise<BreadthHistory> {
    if (FAIL === 'breadth_hist') return fail('GetBreadthHistory')
    return delay(breadthHistory(), 40)
  },
  GetPrevMetrics(_asOf): Promise<PrevMetricsWire> {
    if (FAIL === 'prev_metrics') return fail('GetPrevMetrics')
    return delay(prevMetricsMock(), 40)
  },
  GetMarketTempMetrics(): Promise<PrevMetricsWire> {
    if (FAIL === 'prev_metrics') return fail('GetMarketTempMetrics')
    const packet = prevMetricsMock()
    return delay({...packet, metrics: packet.metrics.filter(m => m.id === 'amount_total' || m.id === 'sh_index_pct')}, 40)
  },
  GetSentimentMetrics(): Promise<PrevMetricsWire> {
    if (FAIL === 'prev_metrics') return fail('GetSentimentMetrics')
    const packet = prevMetricsMock()
    const ids = new Set(['zt_count', 'zb_count', 'dt_count', 'seal_rate', 'max_board'])
    return delay({...packet, metrics: packet.metrics.filter(m => ids.has(m.id))}, 40)
  },
  GetBreadthMetrics(): Promise<PrevMetricsWire> {
    if (FAIL === 'prev_metrics') return fail('GetBreadthMetrics')
    const packet = prevMetricsMock()
    const ids = new Set(['up_count', 'flat_count', 'down_count', 'median_pct'])
    return delay({...packet, metrics: packet.metrics.filter(m => ids.has(m.id))}, 40)
  },
  GetPoolSnapshot(_date): Promise<PoolSnapshot> {
    if (armedFail('pool')) return fail('GetPoolSnapshot')
    return delay(poolSnapshotMock(), 60)
  },
  GetLadderHistory(days): Promise<LadderHistory> {
    if (armedFail('ladder')) return fail('GetLadderHistory')
    return delay(ladderHistoryMock(days), 60)
  },
  GetPoolScreenPresets(): Promise<PoolScreenPresets> {
    return delay(SCREEN_PRESETS, 10)
  },
  ScreenPool(q): Promise<ScreenResultWire> {
    if (armedFail('screen')) return fail('ScreenPool')
    // 浏览器 mock 没有本地池子历史落盘：第二批预设如实回 unavailable（带原因），不拿样本冒充昨天的池子。
    return delay(screenPool(q, {
      today: POOL_DATE,
      prev: '20261105',
      recent: ['20261102', '20261103', '20261104', '20261105', '20261106'],
      snapshotFor: date => (date === '' || date === POOL_DATE ? poolSnapshotMock() : null),
      ladder: () => ladderHistoryMock(5),
      historyFor: () => null,
    }), 40)
  },
  GetStockChanges(changeTypes, pageIndex, pageSize): Promise<StockChangesResult | null> {
    // 真 Go 在请求失败时回 null（不是空数组），这里同样回 null，让界面走「本次未更新」
    if (armedFail('anomaly')) return delay(null, 60)
    const all = anomalyRealtime(changeTypes ?? [])
    const size = Math.max(1, Math.floor(pageSize) || 50)
    const idx = Math.max(0, Math.floor(pageIndex) || 0)
    return delay({totalCount: all.length, data: all.slice(idx * size, idx * size + size)}, 40)
  },
  GetStockChangeHistory(query): Promise<StockChangeHistoryPage> {
    const win = typeof location !== 'undefined' ? new URLSearchParams(location.search).get('wb_anomaly_hist') : null
    // Go 查询出错时回零值（page=0）：界面据此写「本次未更新」，与「真的没有记录」分开
    if (armedFail('anomaly_hist')) return delay({list: null, total: 0, page: 0, pageSize: 0, totalPages: 0}, 60)
    if (win === 'empty') return delay({list: [], total: 0, page: 1, pageSize: Math.max(1, Math.floor(query.pageSize) || 20), totalPages: 0}, 40)
    return delay(anomalyHistoryPage(query), 40)
  },
  GetUplimitHot(date, limit): Promise<UplimitHotResult | null> {
    if (armedFail('uplimit')) return fail('GetUplimitHot')
    return delay(uplimitHotMock(String(date ?? ''), limit), 60)
  },
  GetMarketRank(req): Promise<MarketRankResult> {
    if (armedFail('rank')) return fail('GetMarketRank')
    // ?wb_rank=hang：永不返回，验「桥挂住时上限到点仍要报错」（R-WB-160 d；配合 ?wb_feed_timeout=300）
    if (rankMode() === 'hang') return new Promise(() => {})
    return delay(marketRank(req), 50)
  },
  GetBoardRank(boardType, sortBy, asc, limit): Promise<BoardRankResult> {
    if (armedFail('board')) return fail('GetBoardRank')
    return delay(boardRank(boardType === 'concept' ? 'concept' : 'industry', sortBy === 'main' ? 'main' : 'change', asc, limit), 50)
  },
  GetBoardTaxonomy(code): Promise<BoardTaxonomyResult> {
    if (armedFail('board')) return fail('GetBoardTaxonomy')
    return delay(mockTaxonomy(code), 10)
  },
  GetAllBKCodes(): Promise<BKCode[]> {
    if (FAIL === 'bk') return fail('GetAllBKCodes')
    return delay(BOARD_INDUSTRIES.map(x => ({...x})))
  },
  GetAllConceptCodes(): Promise<BKCode[]> {
    if (FAIL === 'bk') return fail('GetAllConceptCodes')
    return delay(BOARD_CONCEPTS.map(x => ({...x})))
  },
  GetIntradayPulse(): Promise<IntradayPulseWire> {
    if (armedFail('pulse')) return fail('GetIntradayPulse')
    return delay(intradayPulseMock(), 60)
  },
  GetBoardFlowLines(kind, top): Promise<BoardFlowLinesWire> {
    if (armedFail('flowlines')) return fail('GetBoardFlowLines')
    return delay(boardFlowLinesMock(kind, top), 80)
  },
  GetMinuteSparks(codes): Promise<MinuteSparksWire> {
    if (armedFail('sparks')) return fail('GetMinuteSparks')
    return delay(minuteSparksMock(codes), 150)
  },
  GetBKConstituentsPacket(bkCode): Promise<BKConstituentsPacket> {
    if (FAIL === 'constituents') return fail('GetBKConstituentsPacket')
    // 空板块 Go 侧首请求就回 empty（total=0），mock 同口径，不当失败
    return delay(constituentsPacketOf(bkCode), 50)
  },
  Follow(code) {
    if (follows.includes(code)) return delay('已经关注了')
    if (!SEEDS[code]) return delay('关注失败')
    follows = [...follows, code]
    return delay('关注成功')
  },
  UnFollow(code) {
    follows = follows.filter(c => c !== code)
    return delay('取消关注成功')
  },
  GetStockList(key) {
    const k = key.trim().toLowerCase()
    const out: StockBasic[] = []
    for (const [code, s] of Object.entries(SEEDS)) {
      if (k && !s.name.toLowerCase().includes(k) && !code.includes(k) && !code.slice(2).includes(k)) continue
      out.push({ts_code: `${code.slice(2)}.${code.slice(0, 2).toUpperCase()}`, symbol: code.slice(2), name: s.name})
    }
    return delay(out)
  },
  GetGroupList: () => delay(mockGroups.map(g => ({...g}))),
  GetAllGroupStocks: () => delay(mockGroupStocks.map(m => ({...m, groupInfo: mockGroups.find(g => g.ID === m.groupId)}))),
  AddGroup(group) {
    mockGroupSeq += 1
    mockGroups = [...mockGroups, {ID: mockGroupSeq, name: group.name, sort: group.sort}]
    return delay('添加成功')
  },
  AddStockGroup(groupId, stockCode) {
    if (!mockGroups.some(g => g.ID === groupId)) return delay('添加失败')
    if (!mockGroupStocks.some(m => m.groupId === groupId && m.stockCode === stockCode)) {
      mockGroupStocks = [...mockGroupStocks, {stockCode, groupId}]
    }
    return delay('添加成功')
  },
  RemoveStockGroup(code, _name, groupId) {
    mockGroupStocks = mockGroupStocks.filter(m => !(m.groupId === groupId && m.stockCode === code))
    return delay('移除成功')
  },
  RemoveGroup(groupId) {
    mockGroups = mockGroups.filter(g => g.ID !== groupId)
    mockGroupStocks = mockGroupStocks.filter(m => m.groupId !== groupId)
    return delay('移除成功')
  },
  GetAiConfigsMasked: () => delay(mockConfigs.map(c => ({...c}))),
  SaveAiConfig(input) {
    const exist = input.id ? mockConfigs.find(c => c.id === input.id) : undefined
    const id = exist?.id ?? ++mockSeq + 1
    const view = viewOf(input, id, exist)
    // 编辑时 Key 留空＝沿用原值
    if (exist && !input.apiKey) {
      view.apiKeyMask = exist.apiKeyMask
      view.hasKey = exist.hasKey
    }
    mockConfigs = exist ? mockConfigs.map(c => (c.id === id ? view : c)) : [...mockConfigs, view]
    return delay(view)
  },
  DeleteAiConfig(id) {
    mockConfigs = mockConfigs.filter(c => c.id !== id)
    return delay(undefined)
  },
  TestAiConfig(input): Promise<AiConfigTest> {
    if (!input.baseUrl.trim()) return delay({ok: false, models: [], error: '接口地址为空'}, 200)
    return delay({ok: true, models: ['mock-chat', 'mock-chat-mini'], error: ''}, 350)
  },
  ChatStream(id, _configId, system, history) {
    // 回放/验收用：把这一轮实际发出的 system 与历史留一份，浏览器里可直接核对发的是什么。
    if (typeof window !== 'undefined') {
      (window as unknown as {__wbLastChat?: {system: string; history: ChatTurn[]}}).__wbLastChat = {system, history}
    }
    const asked = [...history].reverse().find(t => t.role === 'user')?.content ?? ''
    const reply = '浏览器预览 · 模拟回复。收到「' + asked.slice(0, 40) + '」。'
    let text = ''
    const pieces = reply.match(/.{1,8}/gs) ?? []
    emitChat({id, type: 'start', model: 'mock-chat', config: 'Mock 连接（仅浏览器）'})
    const meter = currentMeter()
    if (meter) emitChat({id, type: 'context', ...meter})
    // ?wb_judge=1：先发一张候选判断卡（替身 wb_propose_judgment 的界面事件），供卡片交互验收。
    // 与 Go 的工具调用时机一致：在本轮流式结束前同步发；chatClient 只收 currentId 期间的事件。
    if (JUDGE_MODE === '1') {
      const c = mockJudgments.size ? [...mockJudgments.values()][0] : seedMockJudgment()
      emitChat({
        id, type: 'judgment_candidate', candidateId: c.candidateId,
        target: c.target, targetName: c.targetName, thesis: c.thesis, invalidation: c.invalidation,
        propositionKind: c.propositionKind, proposition: c.proposition, threshold: c.threshold,
        p: c.p, asOf: c.asOf, settleDate: c.settleDate,
        evidenceRefs: c.evidenceRefs, status: c.status,
      })
    }
    // ?wb_fail=chat_model：造一次「模型名不支持」的 400（R-WB-194 验收 400 人话化与一键修正）
    if (FAIL === 'chat_model') {
      setTimeout(() => emitChat({
        id, type: 'error',
        error: 'HTTP 400: {"error":{"message":"The supported API model names are mock-chat, mock-chat-mini, but you passed ds","type":"invalid_request_error","code":"invalid_request_error"}}',
      }), 250)
      return Promise.resolve()
    }
    // ?wb_fail=chat_long：造一段「超长 URL + 无空格长 JSON」的回复，
    // 验收消息区不出横向滚动条、代码块自己内部滚（R-WB-194 现象 5）
    if (FAIL === 'chat_long') {
      const longUrl = 'https://example.com/report/' + 'a'.repeat(160) + '?q=' + '9'.repeat(60)
      const longJson = JSON.stringify({rows: Array.from({length: 4}, (_, i) => ({code: `sz30075${i}`, name: '样本', note: 'x'.repeat(60)}))})
      const body = `浏览器 mock：长串验收。\n\n链接：${longUrl}\n\n\`\`\`json\n${longJson}\n\`\`\`\n`
      const chunks = body.match(/.{1,8}/gs) ?? []
      chunks.forEach((p, i) => {
        setTimeout(() => {
          emitChat({id, type: 'delta', text: p})
          if (i === chunks.length - 1) setTimeout(() => emitChat({id, type: 'done'}), 80)
        }, 8 * (i + 1))
      })
      return Promise.resolve()
    }
    // ?wb_fail=chat_render：造一段复盘富渲染样例，验收侧栏的代码胶囊、涨跌色、
    // ```kpi / ```echarts 围栏与宽表卡片切换（R-WB-200）；分片慢放，能观察流式半截围栏
    if (FAIL === 'chat_render') {
      const body = [
        '# 复盘结论', '',
        '## 情绪面', '',
        '### 连板高度', '',
        '#### 细分结构', '',
        '关注 600519.SH 贵州茅台 与 002085.SZ 今日 +2.31%，主力净流入 -3.25亿。',
        '首板候选 `688981.SH`（科创板），北交所看 `832000.BJ`。', '',
        '```kpi',
        '涨停: 68 | 较昨 +12 | up',
        '跌停: 3 | 较昨 -1 | down',
        '封板率: 72.5%',
        '最高连板: 6',
        '```', '',
        '```echarts',
        '{"type":"bar","title":"近5日涨停","categories":["11-04","11-05","11-06","11-07","11-10"],"series":[41,53,47,62,68]}',
        '```', '',
        '| 代码 | 名称 | 涨幅 | 成交额 | 换手 | 主力 |',
        '|---|---|---|---|---|---|',
        '| 600519.SH | 贵州茅台 | +1.25% | 32.5亿 | 0.42% | +1.8亿 |',
        '| 002085.SZ | 万丰奥威 | -2.10% | 18.2亿 | 3.15% | -0.9亿 |',
        '| 300750.SZ | 宁德时代 | +9.98% | 55.1亿 | 1.28% | +4.2亿 |', '',
        '| 板块 | 涨停 | 封板率 |',
        '|---|---|---|',
        '| 半导体 | 8 | 75% |',
      ].join('\n')
      const chunks = body.match(/.{1,6}/gs) ?? []
      chunks.forEach((p, i) => {
        setTimeout(() => {
          emitChat({id, type: 'delta', text: p})
          if (i === chunks.length - 1) setTimeout(() => emitChat({id, type: 'done'}), 400)
        }, 12 * (i + 1))
      })
      return Promise.resolve()
    }
    // ?wb_step=1：造一轮带 [STEP] 的推理与 step 事件，验收流式气泡顶部的实时状态条（R-WB-190）
    if (STEP_MODE === '1') {
      emitChat({id, type: 'reasoning', text: '先看一眼当前画布。\n[STEP] 执行第 1 步：取大盘温度\n'})
      emitChat({id, type: 'step', delta: '委派子任务到 research-readonly 子代理…'})
    }
    // 假的自取记录：让「自取」那一行在浏览器里也有东西看
    emitChat({id, type: 'tool', name: 'wb_market_overview', status: 'ok', asOf: '09:25:00'})
    emitChat({id, type: 'tool', name: 'wb_pool_snapshot', status: 'ok', asOf: '2026-11-06'})
    pieces.forEach((p, i) => {
      setTimeout(() => {
        text += p
        emitChat({id, type: 'delta', text: p})
        if (i === pieces.length - 1) setTimeout(() => emitChat({id, type: 'done'}), 120)
      }, (STEP_MODE === '1' ? 300 : 30) * (i + 1))
    })
    return Promise.resolve()
  },
  OnAiChat(cb) {
    chatListeners.add(cb)
    return () => { chatListeners.delete(cb) }
  },
  // 计划批准闸（?wb_plan=1 才发事件；默认没有事件，等于闸关着）
  OnAiPlan(cb) {
    planListeners.add(cb)
    if (PLAN_MODE === '1' && !mockPlan) {
      setTimeout(() => { if (!mockPlan) emitMockPlan('plan', planRecord('mock-run-1', 'pending')) }, 800)
    }
    return () => { planListeners.delete(cb) }
  },
  PlanGateDecide(runID, decision, steps, note) {
    lastDecide = {runID, decision, steps: [...(steps ?? [])], note: note ?? ''}
    if (!mockPlan || mockPlan.runId !== runID) return Promise.reject(new Error(`没有挂起的 run ${runID}`))
    let next: Partial<PlanGateRecord>
    switch (decision) {
      case 'execute_all': next = {state: 'approved', approvedSteps: mockPlan.plan, note: note || ''}; break
      case 'approve_steps': next = {state: 'approved', approvedSteps: steps, note: note || ''}; break
      case 'edit': next = {state: 'approved', approvedSteps: steps, note: note || ''}; break
      case 'reject': next = {state: 'rejected', approvedSteps: [], note: note || '已拒绝：计划未执行', checkpointKept: false}; break
      case 'stop': next = {state: 'canceled', approvedSteps: [], note: note || '已停止', checkpointKept: true}; break
      default: return Promise.reject(new Error(`不认识的决定：${decision}`))
    }
    const rec = emitMockPlan('plan_state', next) as PlanGateRecord
    return delay(rec, 120)
  },
  PlanGateStatus(sessionID) {
    // Go 是 (record, bool)：这里照样给 [record, bool]，前端 parseStatusResult 两种形状都认
    const hit = mockPlan && (!sessionID || mockPlan.sessionId === sessionID)
    return delay<[PlanGateRecord | null, boolean]>([hit ? mockPlan : null, !!hit], 60)
  },
  // 判断卡（STAGE4）：浏览器预览里替换 Go 的冻结账本与结算读数，交互形状与真机一致。
  FreezeJudgmentCard(candidateId) {
    try {
      return delay(freezeMockJudgment(candidateId), 120)
    } catch (e) {
      return Promise.reject(e instanceof Error ? e : new Error(String(e)))
    }
  },
  DiscardJudgmentCard(candidateId) {
    const c = mockJudgments.get(candidateId)
    if (!c) return Promise.reject(new Error(`候选卡 ${candidateId} 不存在`))
    if (c.status !== 'candidate') return Promise.reject(new Error(`候选卡 ${candidateId} 当前状态是 ${c.status}`))
    mockJudgments.set(candidateId, {...c, status: 'discarded'})
    return delay(undefined, 80)
  },
  ListJudgmentCards(sessionId, status) {
    const rows = [...mockJudgments.values()].filter(c => (!status || c.status === status) && (!sessionId || c.sessionId === sessionId))
    return delay<JudgmentCandidateWire[]>(rows, 60)
  },
  GetJudgmentReview(date) {
    return delay<JudgmentReviewWire>(mockReview(date), 120)
  },
  UpdateJudgmentCard(edit) {
    try {
      return delay<JudgmentCandidateWire>(updateMockJudgment(edit), 80)
    } catch (e) {
      return Promise.reject(e instanceof Error ? e : new Error(String(e)))
    }
  },
  // 预览里没有 Go 的轮次事件；回放用 window.__wbTurnEnd() 走同一条收尾路径
  OnWorkbenchTurn() { return () => {} },
  // —— 资金流向（迁移序 15）——
  GetIndustryMoneyRankSina(_fenlei, sort): Promise<Record<string, unknown>[]> {
    if (armedFail('fundflow')) return fail('GetIndustryMoneyRankSina')
    return delay(industryFlowMock(sort), 50)
  },
  GetMoneyRankSina(sort): Promise<Record<string, unknown>[]> {
    if (armedFail('fundflow')) return fail('GetMoneyRankSina')
    return delay(moneyFlowMock(sort), 50)
  },
  GetBKFundFlowTopListByDate(date, topN): Promise<BKFundFlow[]> {
    if (armedFail('fundflow')) return fail('GetBKFundFlowTopListByDate')
    return delay(flowTopMock('sector', date).slice(0, topN) as unknown as BKFundFlow[], 40)
  },
  GetBKFundFlowListByDate(code, date): Promise<BKFundFlowPoint[]> {
    if (armedFail('fundflow')) return fail('GetBKFundFlowListByDate')
    return delay(flowSeriesMock(date, code) as unknown as BKFundFlowPoint[], 40)
  },
  GetConceptFundFlowTopListByDate(date, topN): Promise<BKFundFlow[]> {
    if (armedFail('fundflow')) return fail('GetConceptFundFlowTopListByDate')
    return delay(flowTopMock('concept', date).slice(0, topN) as unknown as BKFundFlow[], 40)
  },
  GetConceptFundFlowListByDate(code, date): Promise<BKFundFlowPoint[]> {
    if (armedFail('fundflow')) return fail('GetConceptFundFlowListByDate')
    return delay(flowSeriesMock(date, code) as unknown as BKFundFlowPoint[], 40)
  },
  // —— 基金（迁移序 20）——
  GetFollowedFundPaged(pageIndex, pageSize, keyword) {
    if (armedFail('fund')) return fail('GetFollowedFundPaged')
    const kw = keyword.trim()
    const list = MOCK_FUNDS
      .filter(f => mockFundFollows.includes(f.code))
      .filter(f => !kw || f.code.includes(kw) || f.name.includes(kw))
    const total = list.length
    const pages = Math.max(1, Math.ceil(total / pageSize))
    const page = Math.min(Math.max(1, pageIndex), pages)
    return delay({
      items: FF_EMPTY ? [] : list.slice((page - 1) * pageSize, page * pageSize).map(followedFundMock),
      totalCount: FF_EMPTY ? 0 : total,
      pageIndex: page,
      pageSize,
      totalPages: FF_EMPTY ? 1 : pages,
    } as FollowedFundPagedResult, 60)
  },
  GetFundRanking(marketType, fundType, sortField, sortOrder, pageIndex, pageSize) {
    if (armedFail('fund')) return fail('GetFundRanking')
    return delay(fundRankingMock(marketType, fundType, sortField, sortOrder, pageIndex, pageSize) as FundRankingResult, 50)
  },
  FollowFund(fundCode) {
    if (armedFail('fund')) return fail('FollowFund')
    const f = MOCK_FUNDS.find(x => x.code === fundCode)
    if (!f) return delay('基金信息不存在或获取失败')
    if (!mockFundFollows.includes(fundCode)) mockFundFollows = [...mockFundFollows, fundCode]
    return delay('关注成功')
  },
  UnFollowFund(fundCode) {
    if (armedFail('fund')) return fail('UnFollowFund')
    if (!mockFundFollows.includes(fundCode)) return delay('基金信息不存在')
    mockFundFollows = mockFundFollows.filter(c => c !== fundCode)
    return delay('取消关注成功')
  },
  GetFundTop10Holdings(fundCode) {
    if (armedFail('fund')) return fail('GetFundTop10Holdings')
    return delay(FF_EMPTY ? [] : fundHoldingsMock(fundCode) as FundHoldingStock[], 60)
  },
  GetFundHistoryNetValue(fundCode, pageSize) {
    if (armedFail('fund')) return fail('GetFundHistoryNetValue')
    return delay(FF_EMPTY ? [] : fundHistoryMock(fundCode, pageSize) as FundHistoryNetValue[], 60)
  },
  GetFundKLine(fundCode, klt, limit) {
    if (armedFail('fund')) return fail('GetFundKLine')
    if (FF_EMPTY) return delay({data: [], source: 'mock'} as KLineSourceResult)
    return delay(fundKlineMock(fundCode, klt, limit) as KLineSourceResult, 60)
  },
  SearchFundCodes(keyword) {
    if (armedFail('fund')) return fail('SearchFundCodes')
    const kw = keyword.trim()
    if (!kw) return delay([])
    return delay(
      MOCK_FUNDS.filter(f => f.code.includes(kw) || f.name.includes(kw))
        .map(f => ({code: f.code, name: f.name, type: f.type})) as FundSearchItem[],
      40,
    )
  },
  LongTigerRank(date) {
    if (armedFail('lhb_rank')) return fail('lhb_rank')
    if (LHB_EMPTY) return delay([] as LongTigerRankData[], 30)
    return delay(lhbRowsMock(date), 30)
  },
  GetLhbSeatDetail(stockCode, date) {
    if (armedFail('lhb_seats')) return fail('lhb_seats')
    return delay(lhbSeatsMock(stockCode, date), 30)
  },
  GetLhbDailySummary(date) {
    if (armedFail('lhb_summary')) return fail('lhb_summary')
    if (LHB_EMPTY) {
      return delay({date: date || LHB_AT, stockCount: 0, hotMoneyActivities: [], institutionActions: []} as LhbDailySummary, 30)
    }
    return delay(lhbSummaryMock(date), 30)
  },
  ReadFuturesCoverage() {
    if (armedFail('futures_coverage')) return fail('futures_coverage')
    return delay(futuresCoverageMock(), 30)
  },
  ReadFuturesDaily(code) {
    if (armedFail('futures')) return fail('futures')
    return delay(futuresDailyMock(code), 40)
  },
  // —— 公告 / 研报 / 交易记录（三端盘点 ①-1..①-3）——
  StockNotice(code) {
    if (armedFail('notice')) return fail('notice')
    if (NOTICE_EMPTY) return delay([] as NoticeRaw[], 30)
    return delay(noticeRowsMock(code), 30)
  },
  StockResearchReport(code) {
    if (armedFail('research')) return fail('research')
    if (RESEARCH_EMPTY) return delay([] as ResearchRaw[], 30)
    return delay(researchRowsMock(code), 30)
  },
  GetTradingRecordList(query) {
    if (armedFail('trades')) return fail('trades')
    const kw = (query.keyword ?? '').trim()
    const dir = (query.direction ?? '').trim()
    const all = TRADES_EMPTY ? [] : TRADES_ROWS
      .filter(r => !kw || (r.StockCode ?? '').includes(kw) || (r.StockName ?? '').includes(kw))
      .filter(r => !dir || r.Direction === dir)
    const pageSize = Math.max(1, query.pageSize ?? 20)
    const page = Math.max(1, query.page ?? 1)
    const slice = all.slice((page - 1) * pageSize, page * pageSize)
    return delay({
      list: slice, total: all.length, page, pageSize,
      totalPages: Math.max(1, Math.ceil(all.length / pageSize)),
    } as TradingRecordPageWire, 30)
  },
  GetTradingRecordStatistics() {
    if (armedFail('trades_stats')) return fail('trades_stats')
    return delay(TRADES_EMPTY ? TRADES_EMPTY_STATS : TRADES_STATS, 30)
  },
  // —— 每日复盘 / 盘前策略（迁移序 17）——
  GenerateDailyReviewNow(date) {
    seedReviewMocks()
    mockGenerateReview('daily', date)
    return delay('复盘报告生成中，完成后将自动展示')
  },
  GenerateMorningStrategyNow(date) {
    seedReviewMocks()
    mockGenerateReview('strategy', date)
    return delay('盘前策略生成中，完成后将自动展示')
  },
  GetDailyReviewByDate(date) {
    if (armedFail('review_get')) return fail('review_get')
    seedReviewMocks()
    return delay(mockDailyReviews.get(date) ?? null, 40)
  },
  GetDailyReviewList(page, pageSize) {
    if (armedFail('review_list')) return fail('review_list')
    return delay(reviewPageMock('daily', page, pageSize) as DailyReviewPage, 40)
  },
  DeleteDailyReview(id) {
    if (armedFail('review_del')) return delay('删除失败：模拟失败（?wb_fail=review_del）')
    seedReviewMocks()
    for (const [d, r] of mockDailyReviews) {
      if (r.id === id) {
        mockDailyReviews.delete(d)
        return delay('删除成功')
      }
    }
    return delay('删除失败：没有这条记录')
  },
  GetMorningStrategyByDate(date) {
    if (armedFail('review_get')) return fail('review_get')
    seedReviewMocks()
    return delay(mockStrategies.get(date) ?? null, 40)
  },
  GetMorningStrategyList(page, pageSize) {
    if (armedFail('review_list')) return fail('review_list')
    return delay(reviewPageMock('strategy', page, pageSize) as MorningStrategyPage, 40)
  },
  DeleteMorningStrategy(id) {
    if (armedFail('review_del')) return delay('删除失败：模拟失败（?wb_fail=review_del）')
    seedReviewMocks()
    for (const [d, r] of mockStrategies) {
      if (r.id === id) {
        mockStrategies.delete(d)
        return delay('删除成功')
      }
    }
    return delay('删除失败：没有这条记录')
  },
  OnDailyReviewProgress(cb) {
    reviewProgressSubs.add(cb)
    return () => { reviewProgressSubs.delete(cb) }
  },
  OnDailyReviewGenerated(cb) {
    reviewDoneSubs.add(cb)
    return () => { reviewDoneSubs.delete(cb) }
  },
  OnMorningStrategyProgress(cb) {
    strategyProgressSubs.add(cb)
    return () => { strategyProgressSubs.delete(cb) }
  },
  OnMorningStrategyGenerated(cb) {
    strategyDoneSubs.add(cb)
    return () => { strategyDoneSubs.delete(cb) }
  },
  GetMarketProviderKeys() {
    return delay([
      {provider: 'fuyao', displayName: '扶摇', envVar: 'FUYAO_API_KEY', configured: false, source: 'none', masked: '', hasLocal: false, hasEnv: false},
      {provider: 'tickflow', displayName: 'TickFlow', envVar: 'TICKFLOW_API_KEY', configured: false, source: 'none', masked: '', hasLocal: false, hasEnv: false},
    ], 30)
  },
  SaveMarketProviderKey(provider, apiKey) {
    const trimmed = apiKey.trim()
    const masked = trimmed.length > 8 ? `${trimmed.slice(0, 4)}••••${trimmed.slice(-4)}` : '••••'
    const displayName = provider === 'fuyao' ? '扶摇' : 'TickFlow'
    const envVar = provider === 'fuyao' ? 'FUYAO_API_KEY' : 'TICKFLOW_API_KEY'
    return delay({
      ok: trimmed.length > 0,
      message: trimmed ? `${displayName} API Key 已在浏览器样例模式模拟保存` : '请先粘贴 API Key',
      status: {provider, displayName, envVar, configured: trimmed.length > 0, source: trimmed ? 'local' : 'none', masked, hasLocal: trimmed.length > 0, hasEnv: false},
    }, 60)
  },
  ClearMarketProviderKey(provider) {
    const displayName = provider === 'fuyao' ? '扶摇' : 'TickFlow'
    const envVar = provider === 'fuyao' ? 'FUYAO_API_KEY' : 'TICKFLOW_API_KEY'
    return delay({
      ok: true,
      message: `已清除 ${displayName} 样例 Key`,
      status: {provider, displayName, envVar, configured: false, source: 'none', masked: '', hasLocal: false, hasEnv: false},
    }, 40)
  },
  BatchAddToWatchlistGroup(req) {
    let targetGroupId = req.groupId ?? 0
    let targetGroupName = ''
    let createdGroup = false
    const createName = (req.createGroupName ?? '').trim()
    if (createName) {
      const existing = mockGroups.find(g => g.name === createName)
      if (existing) {
        targetGroupId = existing.ID
        targetGroupName = existing.name
      } else {
        mockGroupSeq += 1
        const g = {ID: mockGroupSeq, name: createName, sort: mockGroups.length + 1}
        mockGroups = [...mockGroups, g]
        targetGroupId = g.ID
        targetGroupName = g.name
        createdGroup = true
      }
    } else if (targetGroupId > 0) {
      targetGroupName = mockGroups.find(g => g.ID === targetGroupId)?.name ?? ''
    }
    const items = [
      ...(req.items ?? []),
      ...(req.codes ?? []).map(code => ({code})),
    ]
    const seen = new Set<string>()
    const newlyFollowed: string[] = []
    const addedToGroupOnly: string[] = []
    const alreadyInGroup: string[] = []
    for (const it of items) {
      const raw = String(it.code ?? '').trim().toLowerCase()
      const code = normalizeCode(raw) ?? raw
      if (!code || seen.has(code)) continue
      seen.add(code)
      const wasFollowed = follows.includes(code)
      if (!wasFollowed) {
        follows = [...follows, code]
        newlyFollowed.push(code)
      }
      if (targetGroupId > 0) {
        const wasIn = mockGroupStocks.some(m => m.groupId === targetGroupId && m.stockCode === code)
        if (wasIn) {
          alreadyInGroup.push(code)
        } else {
          mockGroupStocks = [...mockGroupStocks, {groupId: targetGroupId, stockCode: code}]
          if (wasFollowed) addedToGroupOnly.push(code)
        }
      } else if (wasFollowed) {
        alreadyInGroup.push(code)
      }
    }
    const added = newlyFollowed.length + addedToGroupOnly.length
    const target = targetGroupName ? `分组「${targetGroupName}」` : '自选'
    return delay({
      ok: true,
      groupId: targetGroupId,
      groupName: targetGroupName,
      createdGroup,
      newlyFollowed,
      addedToGroupOnly,
      alreadyInGroup,
      failed: [],
      totalInput: items.length,
      message: added > 0
        ? `已加入${target} ${added} 只${alreadyInGroup.length ? `，${alreadyInGroup.length} 只已在组内（跳过）` : ''}`
        : alreadyInGroup.length ? `${alreadyInGroup.length} 只已在组内（跳过）` : '无变更',
    }, 40)
  },
  BatchUndoWatchlistAdd(req) {
    if (req.groupId > 0) {
      const rm = new Set([...(req.newlyFollowed ?? []), ...(req.addedToGroupOnly ?? [])])
      mockGroupStocks = mockGroupStocks.filter(m => !(m.groupId === req.groupId && rm.has(m.stockCode)))
      if (req.createdGroup && !mockGroupStocks.some(m => m.groupId === req.groupId)) {
        mockGroups = mockGroups.filter(g => g.ID !== req.groupId)
      }
    }
    if (req.newlyFollowed?.length) {
      const rmF = new Set(req.newlyFollowed)
      follows = follows.filter(c => !rmF.has(c))
    }
    return delay('撤销成功', 30)
  },
  GetScreenerCatalog() {
    return delay(getMockScreenerCatalog(), 25)
  },
  ValidateScreenSpecDraft(spec) {
    return delay(validateMockDraft(spec), 25)
  },
  ProposeScreenDraft(aiConfigID, query, currentSpec) {
    return delay(proposeMockScreenDraft(aiConfigID, query, currentSpec), 120)
  },
  ListDynamicBoards() {
    return delay(mockDynamicBoards.map(b => ({...b, rules: (b.rules ?? []).map(r => ({...r}))})), 25)
  },
  SaveDynamicBoard(spec) {
    const id = spec.id?.trim() || `dyn_${Date.now()}`
    const idx = mockDynamicBoards.findIndex(b => b.id === id)
    if (idx >= 0 && mockDynamicBoards[idx].builtIn) {
      return Promise.reject(new Error('内置动态板块不可原地覆盖，请使用另存为新建自定义板块'))
    }
    const saved = {
      ...spec,
      id,
      builtIn: false,
      updatedAt: new Date().toISOString(),
    }
    if (idx >= 0) {
      const next = [...mockDynamicBoards]
      next[idx] = saved
      setMockDynamicBoards(next)
    } else {
      setMockDynamicBoards([saved, ...mockDynamicBoards])
    }
    return delay(saved, 25)
  },
  DeleteDynamicBoard(id) {
    const hit = mockDynamicBoards.find(b => b.id === id)
    if (hit?.builtIn) {
      return Promise.reject(new Error('内置动态板块不可删除'))
    }
    setMockDynamicBoards(mockDynamicBoards.filter(b => b.id !== id))
    return delay(undefined, 25)
  },
  RunStockScreener(spec) {
    return delay(evalMockScreener(spec), 40)
  },
  StudyStockScreener(req) {
    return delay(studyMockScreener(req), 80)
  },
  ListCustomIndicators() {
    return delay(listMockCustomIndicators(), 20)
  },
  SaveCustomIndicator(spec) {
    return delay(saveMockCustomIndicator(spec), 25)
  },
  DeleteCustomIndicator(id) {
    deleteMockCustomIndicator(id)
    return delay(undefined, 20)
  },
  ValidateCustomIndicatorDraft(rawFormula, spec) {
    return delay(validateMockCustomIndicatorDraft(rawFormula, spec), 20)
  },
  EvalCustomIndicators(req) {
    return delay(evalMockCustomIndicators(req), 20)
  },
  EvaluateDynamicBoardSummaries() {
    return delay(runMockDynamicBoardTick().summaries ?? [], 40)
  },
  GetDynamicBoardState(boardID) {
    return delay(getMockDynamicBoardState(boardID), 25)
  },
  ListDynamicBoardEvents(boardID, limit) {
    return delay(getMockDynamicBoardEvents(boardID, limit), 25)
  },
  RunDynamicBoardTick() {
    return delay(runMockDynamicBoardTick(), 40)
  },
}
