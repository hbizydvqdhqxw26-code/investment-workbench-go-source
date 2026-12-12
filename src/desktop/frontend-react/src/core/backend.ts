import * as WailsAppBindings from '../../wailsjs/go/main/App'
import type {data as WailsData, screener as WailsScreener} from '../../wailsjs/go/models'
import type {SourceIndicatorRow} from './sourceIndicatorTypes'
import type {PolicyQuery} from './policyArchive'
import type {FuturesHistoryQuery} from './archiveHistory'
import type {ReviewContext} from './reviewContext'
import {mockBackend} from './mockBackend'
import {
  ACP_EVENT_PERMISSION,
  WORKFLOW_EVENT_RUN,
  WORKFLOW_EVENT_TIMELINE,
  type ACPAgentDeclarationWire,
  type ACPAgentProbeWire,
  type ACPLaunchSpecWire,
  type TimelineEventWire,
  type TimelineNoteWire,
  type WorkflowRunBranchRequestWire,
  type WorkflowRunRequestWire,
  type WorkflowRunWire,
  type WorkflowSolidifyRequestWire,
  type WorkflowSolidifyResultWire,
  type WorkflowWire,
} from './workflowWire'

export interface MCPUIExecRequest {
  callId: string
  commandId: string
  params?: Record<string, unknown>
}

export interface DesktopMCPStatusWire {
  running: boolean
  command?: string
  args?: string[]
  allowed_commands: string[]
  error?: string
}

export interface ACPPermissionPromptEvent {
  requestId: string
  uiId: string
  title?: string
  args?: string
  toolCallId?: string
  options: {id: string; name: string; kind: string}[]
}
import type {PrevMetricsWire} from './indicators'
import type {BoardContextWire} from './boardContextWire'
import type {MinuteSparksWire} from './minuteSparksWire'
import type {BoardFlowLinesWire, IntradayPulseWire} from './intradayWire'
import type {PacketStatus} from './panels'
import type {PoolScreenPresets, ScreenQueryWire, ScreenResultWire} from './poolScreen'
export type {PoolScreenPresets, ScreenQueryWire, ScreenResultWire} from './poolScreen'
import type {
  BatchWatchlistRequestWire,
  BatchWatchlistResultWire,
  BatchWatchlistUndoRequestWire,
  CustomIndicatorDraftResultWire,
  CustomIndicatorSpecWire,
  DynamicBoardEventWire,
  DynamicBoardStateWire,
  DynamicBoardSummaryWire,
  DynamicBoardTickReportWire,
  DynamicBoardUpdateEventWire,
  EvalCustomIndicatorResultWire,
  EvalCustomIndicatorsRequestWire,
  ScreenDraftProposalWire,
  ScreenSpecDraftValidationWire,
  ScreenSpecWire,
  ScreenerCatalogWire,
  ScreenerResultWire,
  ScreenerStudyRequestWire,
  StudyResultWire,
} from './screenerWire'
export type {
  BatchWatchlistItemWire,
  BatchWatchlistRequestWire,
  BatchWatchlistResultWire,
  BatchWatchlistUndoRequestWire,
  BlockParamDefWire,
  CompiledBlockPreviewWire,
  CondColorRuleWire,
  CustomIndicatorDraftResultWire,
  CustomIndicatorOutputWire,
  CustomIndicatorSeriesResultWire,
  CustomIndicatorSpecWire,
  CustomIndicatorValidationWire,
  CustomIndicatorVarWire,
  DynamicBoardEventWire,
  DynamicBoardMemberWire,
  DynamicBoardStateWire,
  DynamicBoardSummaryWire,
  DynamicBoardTickBoardReportWire,
  DynamicBoardTickReportWire,
  DynamicBoardUpdateEventWire,
  EvalCustomIndicatorResultWire,
  EvalCustomIndicatorsRequestWire,
  FieldBucketWire,
  HitEvidenceWire,
  IndicatorGlossaryEntryWire,
  KeyBarRefWire,
  LegendNoteWire,
  PatternBlockWire,
  RuleFunnelStatWire,
  ScreenExclusionsWire,
  ScreenFieldDefWire,
  ScreenOp,
  ScreenRuleGroupWire,
  ScreenRuleWire,
  ScreenScopeKind,
  ScreenScopeWire,
  ScreenDraftProposalWire,
  ScreenSpecDraftValidationWire,
  ScreenSpecWire,
  ScreenerAggregateWire,
  ScreenerCatalogWire,
  ScreenerGroupAggregateWire,
  ScreenerHistogramBinWire,
  ScreenerHistogramWire,
  ScreenerResultWire,
  ScreenerRowWire,
  ScreenerStudyRequestWire,
  StudyGroupStatWire,
  StudyHitWire,
  StudyHorizonStatWire,
  StudyResultWire,
  TermGlossaryWire,
} from './screenerWire'

// 后端适配：Wails 运行时直接调 window.go.main.App；
// 普通浏览器里没有 window.go，改用确定性的 mock 数据，方便离线开发与验收。

/** go-stock data.StockInfo 中盘口与概览用到的字段（中文键，值多为字符串）。 */
export interface StockInfo {
  日期?: string
  时间?: string
  股票代码?: string
  股票名称?: string
  当前价格?: string
  昨日收盘价?: string
  今日开盘价?: string
  今日最高价?: string
  今日最低价?: string
  成交的股票数?: string
  成交金额?: string
  [key: string]: unknown
}

/** go-stock data.FollowedStock 中自选用到的字段。 */
export interface FollowedStock {
  StockCode: string
  Name: string
  /** 自选价格（加入自选时的现价，不是实时价） */
  Price?: number
  ChangePercent?: number
  Sort?: number
  /** 加入自选时间（Go time.Time，wire 上是 RFC3339 字符串） */
  Time?: string
  [key: string]: unknown
}

/** go-stock data.Group：wails 序列化后是 ID/name/sort（ID 来自 gorm.Model）。 */
export interface Group {
  ID: number
  name: string
  sort?: number
}

/** go-stock data.GroupStock：分组-股票归属。 */
export interface GroupStock {
  stockCode: string
  groupId: number
  groupInfo?: Group
}

/** go-stock data.StockBasic：GetStockList 的返回项（按名称/代码模糊查）。 */
export interface StockBasic {
  ts_code: string
  symbol?: string
  name: string
  [key: string]: unknown
}

/** App.GetWatchQuotes 的返回项（Go 侧 WatchQuote）。批量取行情，与 wb_watchlist 同源。 */
export interface WatchQuote {
  code: string
  name: string
  price: number
  preClose: number
  open: number
  high: number
  low: number
  volume: number
  amount: number
  volumeRatio: number
  /** 涨跌幅，已经乘过 100（3.21 = +3.21%）；缺价/停牌为 null */
  changePercent?: number | null
  changeAmount?: number | null
  openPct?: number | null
  amplitude?: number | null
  bidVolume: number
  askVolume: number
  /** 行情日期（Go 侧 H1 起给 YYYY-MM-DD）；旧宿主没有就是 undefined，不当空串用 */
  date?: string
  time: string
  /** 这一行实际取数的数据商（腾讯/新浪），后端分流给出；视图与模型直接用，不按代码前缀猜 */
  provider?: string
}

/** go-stock data.KLineData：日K 一行（值都是字符串，缺失写空串）。 */
export interface KLineBar {
  day: string
  open: string
  close: string
  high: string
  low: string
  volume: string
  amount: string
  changePercent: string
  changeValue: string
  amplitude: string
  turnoverRate: string
  /** 指标可用的原价与昨收，以及与本柱 OHLC 同复权口径的成交均价。 */
  rawOpen?: string
  rawHigh?: string
  rawLow?: string
  rawClose?: string
  preClose?: string
  avgPrice?: string
  avgPriceEstimated?: boolean
  volumeUnit?: 'shares' | 'hands'
  volumeAdjusted?: boolean
  volumeRatio?: string
  ma?: Record<string, string>
}

export interface KLineIssue {
  code: string
  severity: 'info' | 'warn' | 'error'
  detail: string
}

/** GetStockKLineWithFallback 的返回：数据 + 实际命中的源（eastmoney/mac/sina/tencent/tdx）。 */
export interface KLineSourceResult {
  data?: KLineBar[] | null
  name?: string
  source: string
  adjustment?: 'qfq' | 'hfq' | 'none' | 'unknown'
  status?: 'ok' | 'empty' | 'partial' | 'stale' | 'unavailable'
  issues?: KLineIssue[]
  note?: string
  cached?: boolean
  stale?: boolean
  fetchedAt?: string
  provisional?: boolean
  historyExhausted?: boolean
  originalQfq?: boolean
  /** 供应商的实际前复权已用配对原价校验。与其他来源的历史对照无关。 */
  providerQfq?: boolean
  /** 通过核验的连续交易日区间起点。以前的原式价格信号留空。 */
  providerQfqSince?: string
  /** 最后一个经配对原价校验的交易日，之后的暂定柱不使用该口径生成信号。 */
  providerQfqThrough?: string
  /** Go 单一真源计算的 4 组原式指标（与 data 逐根对齐）。 */
  sourceIndicators?: SourceIndicatorRow[]
}

export interface DailyKlineUpdate {
  code: string
  adjust: 'none' | 'qfq' | 'hfq' | ''
  klt?: '101' | '102' | '103'
}

export interface MarketProviderKeyStatus {
  provider: 'fuyao' | 'tickflow' | string
  displayName: string
  envVar: string
  configured: boolean
  source: 'local' | 'env' | 'none'
  masked: string
  hasLocal: boolean
  hasEnv: boolean
}

export interface MarketProviderKeySaveResult {
  ok: boolean
  reason?: string
  message: string
  status: MarketProviderKeyStatus
}

/** GetGlobalIndexTrend 的分时点（东财 trends2，字段 f51–f58）。
 *  Volume 的 Go 结构注释明确为「成交量(手)」；个股/指数/板块走同一入口。 */
export interface GlobalIndexTrendItem {
  /** "YYYY-MM-DD HH:MM"（前端只取 HH:MM） */
  time: string
  price: number
  avgPrice: number
  /** 手 */
  volume: number
  amount: number
}

export interface GlobalIndexTrendResult {
  code: string
  name: string
  preClose: number
  date: string
  items: GlobalIndexTrendItem[]
}

/** GetTdxMinuteTimeData 的分时点（通达信标准协议）。Vol 在 Go 类型里没有单位注释，
 *  标准协议也不返回昨收/交易日（见 tdx_kline_api.go 的 GetStockMinuteTimeData）。 */
export interface TdxMinuteTimeData {
  /** A 股 "HH:MM"（09:30–11:29 + 13:00–14:59）；港美股 "HH:MM:SS" */
  time: string
  price: number
  avg: number
  vol: number
}

export interface TdxMinuteTimeDataBundle {
  stockCode: string
  /** 标准协议留空，扩展协议有源端日期才返回 */
  date: string
  /** 标准协议不返回，Go 侧当前为 0 */
  preClose: number
  open: number
  high: number
  low: number
  close: number
  vol: number
  amount: number
  items: TdxMinuteTimeData[]
}

/** Go data.TrendPoint：指数分时的一个点；Amount 是该分钟成交额（元）。 */
export interface MarketTrendPoint {
  /** HH:MM */
  time: string
  /** 指数点位 */
  price: number
  /** 该分钟成交额（元）；源没有时为空 */
  amount?: number
}

/** Go data.IndexTrend：一个指数的当日分时。 */
export interface MarketTrendIndex {
  provider?: string
  code: string
  name: string
  /** 数据所属交易日 */
  date: string
  preclose: number
  price: number
  change_pct: number
  points: MarketTrendPoint[]
}

/** Go data.AmountPoint：截至某分钟的两市累计成交额（元）。 */
export interface AmountTrendPoint {
  /** HH:MM */
  time: string
  /** 累计成交额（元） */
  cum: number
}

/** Go data.AmountTrend：两市成交额今日与上一交易日的累计。Go 的零值字段没有「缺失」标记，
 *  消费方按「同时有今日累计、昨日同期且昨日同期 > 0」才判定放量/缩量（见 markettemp/model）。 */
export interface AmountTrend {
  provider?: string
  today: AmountTrendPoint[]
  prev: AmountTrendPoint[]
  /** 今日累计（元） */
  today_total: number
  /** 今日沪市累计（元） */
  today_sh: number
  /** 今日深市累计（元） */
  today_sz: number
  /** 上一交易日全天累计（元） */
  prev_total: number
  /** 上一交易日同一分钟累计（元） */
  prev_at_now: number
  /** 今日 vs 昨日同期，百分数 */
  diff_pct: number
  today_date: string
  prev_date: string
  /** 今日最后一个分钟；收盘后为 15:00 */
  last_time: string
  /** 当日分钟覆盖不全的原因。仅缺前一交易日时没有此项。 */
  today_incomplete?: string
}

/** Go market.MarketTrend：大盘温度走势一屏（五个指数 + 两市成交额）。 */
export interface MarketTrend {
  fetched_at?: string
  provider?: string
  indices: MarketTrendIndex[]
  amount: AmountTrend
  /** 取数时刻 HH:MM:SS（Go 只给时刻；交易日从指数/成交额里取） */
  as_of: string
  error?: string
  stale?: boolean
  /** 本轮可重试失败；空串表示只有覆盖缺项，沿用正常轮询。 */
  retry_error?: string
}

/** Go data.BreadthBin：涨跌分布的 11 档之一。 */
export interface BreadthBin {
  key: string
  label: string
  direction: 'up' | 'down' | 'flat'
  count: number
}

/** Go data.MarketOverview：全市场快照派生的涨跌家数/涨跌停/11 档/中位数。
 *  `quoted` 与 `sample` 用来区分「快照还没建好」与真实的 0。 */
export interface MarketOverview {
  provider?: string
  up: number
  down: number
  flat: number
  suspended?: number
  unknown?: number
  limit_up: number
  limit_down: number
  bins: BreadthBin[]
  median?: number | null
  sample: number
  /** 分市场涨平跌（主板 / 创业板 / 科创板 / 北交所）；旧 exe 没有这个字段 */
  markets?: {board: string; up: number; down: number; flat: number}[]
  universe?: number
  quoted?: number
  date?: string
  as_of?: string
  fetched_at?: string
  stale?: boolean
  error?: string
  index_error?: string
  [key: string]: unknown
}

/** Go data.BreadthHistoryDay：本地复盘批次里的一个历史交易日。 */
export interface BreadthHistoryDay {
  date: string
  up: number
  down: number
  flat: number
  sample: number
  bin_counts?: number[]
  /** 腾讯全市场 / 统一数据批次 / 采集池 */
  source: string
  /** ok / partial */
  status: string
  as_of?: string
  fetched_at?: string
  universe?: number
  quoted?: number
  note?: string
  phase?: 'close' | 'intraday' | 'mixed'
}

/** Go data.BreadthHistory：历史广度；Error 非空但 Days 有值时照常画历史并提示。 */
export interface BreadthHistory {
  days: BreadthHistoryDay[]
  error?: string
}

/** go-stock models.Telegraph：一条快讯（财联社电报 / 新浪财经 / 外媒共用一张表）。
 *  `dataTime` 是完整时间（有就用来分日），`time` 是源给的时刻；`isRed` 为重要消息（红字）。
 *  `subjects` / `stocks` 是标签名（Go 侧批量补齐），取不到为空数组。 */
export interface Telegraph {
  /** gorm.Model 的主键；旧宿主里可能没有 */
  ID?: number
  time: string
  dataTime?: string
  title: string
  content: string
  subjects?: string[]
  stocks?: string[]
  isRed?: boolean
  url?: string
  source?: string
  [key: string]: unknown
}

/** go-stock data.MarketEmotion：财联社市场情绪。数值字段都是**字符串**（源就是字符串），
 *  取不到是空串——调用方按未知处理，不拿 0 顶。up_down_dis 的家数是 int。 */
export interface MarketEmotion {
  /** 市场热度 0-100 */
  market_degree?: string
  /** 两市成交额，已是带单位的字符串（如 1.23万亿） */
  shsz_balance?: string
  /** 成交额较上一交易日同刻变化（如 +1234.56亿） */
  shsz_balance_change_px?: string
  up_ratio?: string
  up_ratio_num?: string
  performance?: string
  up_open_ratio?: string
  profit_ratio?: string
  up_down_dis?: {
    suspend_num?: number
    /** 涨停家数 */
    up_num?: number
    /** 跌停家数 */
    down_num?: number
    rise_num?: number
    fall_num?: number
    flat_num?: number
  }
  [key: string]: unknown
}

/** go-stock data.IndexQuoteItem：财联社首页的 A 股指数行情。
 *  **change 是小数**（0.0152 = +1.52%），与 WatchQuote.changePercent 的百分数口径不同。 */
export interface IndexQuoteItem {
  provider?: string
  as_of?: string
  fetched_at?: string
  secu_code: string
  secu_name: string
  last_px: number
  change: number
  change_px: number
}

/** GlobalStockIndexes 的返回：{common|asia|america|europe|other: [{name, code, zxj, zdf, state, …}]}，
 *  区域键不保证都有，元素是腾讯原样下发的 map（zxj/zdf 是字符串）。 */
export type GlobalIndexes = Record<string, unknown>

/** go-stock models.LongTigerRankData：东财龙虎榜的一行，字段名就是东财的大写键。
 *  单位：各 AMOUNT / FREE_MARKET_CAP = 元；CHANGE_RATE / TURNOVERRATE / DEAL_*_RATIO = 百分数。
 *  Go 侧全是 float64（没有 null 通道），接口在 HTTP 失败时返回空数组——见 projection 里的边界说明。 */
export interface LongTigerRankData {
  ACCUM_AMOUNT: number
  BILLBOARD_BUY_AMT: number
  BILLBOARD_DEAL_AMT: number
  BILLBOARD_NET_AMT: number
  BILLBOARD_SELL_AMT: number
  CHANGE_RATE: number
  CLOSE_PRICE: number
  DEAL_AMOUNT_RATIO: number
  DEAL_NET_RATIO: number
  EXPLAIN: string
  EXPLANATION: string
  FREE_MARKET_CAP: number
  /** 东财 secucode，如 002241.SZ */
  SECUCODE: string
  SECURITY_CODE: string
  SECURITY_NAME_ABBR: string
  SECURITY_TYPE_CODE: string
  /** YYYY-MM-DD */
  TRADE_DATE: string
  TURNOVERRATE: number
}

/** go-stock models.LhbSeatItem：一个买卖席位（营业部 / 机构 / 游资席位）。金额单位元，
 *  BuyRatio / SellRatio 是小数（0.123 = 12.3%，页面换算成百分数）。 */
export interface LhbSeatItem {
  operateDeptName: string
  buy: number
  sell: number
  net: number
  buyRatio: number
  sellRatio: number
  /** 机构 / 北向资金 / 游资 / 散户 / 量化 / 营业部 */
  seatType: string
  /** 命中的游资昵称/席位标签（普通营业部为空串） */
  hotMoneyName: string
  /** 游资梯队，如「元老级百亿」 */
  tier: string
  style: string
  riskLevel: string
}

/** go-stock models.LhbSeatDetailData：某只股票某交易日的买五/卖五席位。
 *  Go 在「该股当日没上榜」与「拉取失败」两种情况下都给空列表，没有错误通道。 */
export interface LhbSeatDetailData {
  stockCode: string
  tradeDate: string
  explanation: string
  changeRate: number
  closePrice: number
  accumAmount: number
  buySeats: LhbSeatItem[]
  sellSeats: LhbSeatItem[]
}

/** go-stock models.LhbHotMoneyStockAction：某游资在一只股票上的买卖。金额元，ChangeRate 是百分数。 */
export interface LhbHotMoneyStockAction {
  stockCode: string
  stockName: string
  changeRate: number
  closePrice: number
  buy: number
  sell: number
  net: number
}

/** go-stock models.LhbHotMoneyActivity：一个游资当日全部动向。 */
export interface LhbHotMoneyActivity {
  hotMoneyName: string
  tier: string
  style: string
  riskLevel: string
  totalBuy: number
  totalSell: number
  stocks: LhbHotMoneyStockAction[]
}

/** go-stock models.LhbInstitutionStockAction：机构席位在一只股票上的聚合。金额元，ChangeRate 百分数。 */
export interface LhbInstitutionStockAction {
  stockCode: string
  stockName: string
  changeRate: number
  buyCount: number
  sellCount: number
  buy: number
  sell: number
  net: number
}

/** go-stock models.LhbDailySummary：当日龙虎榜按游资/机构聚合的动向。 */
export interface LhbDailySummary {
  date: string
  /** 当日上榜个股数 */
  stockCount: number
  hotMoneyActivities: LhbHotMoneyActivity[]
  institutionActions: LhbInstitutionStockAction[]
}

/** go-stock data.PoolStock：东财 push2ex 池子里的一只股票（涨停池 / 炸板池 / 跌停池 / 昨涨停池共用）。
 *  Go 侧除 code/name 外全是 `*T`，取不到就不下发（omitempty）——这里一律 `number | null` 的宽松写法，
 *  投影里保持 null，**不许补 0**。单位：amount / float_mv / seal_fund = 元，turnover / suc_rate / amplitude = 百分数。 */
export interface PoolStock {
  /** 6 位代码（不带交易所前缀，东财池子原样） */
  code: string
  name: string
  price?: number | null
  change_pct?: number | null
  amount?: number | null
  float_mv?: number | null
  turnover?: number | null
  /** 当日连板数（涨停池 lbc）；炸板池不填 */
  board_count?: number | null
  /** 昨日连板数（昨涨停池 ylbc） */
  prev_board?: number | null
  /** 几天几板：几天 */
  days?: number | null
  /** 几天几板：几板 */
  boards?: number | null
  /** 首封时间 HH:MM:SS；没有就是空串 */
  first_seal?: string
  last_seal?: string
  /** 封单金额（元） */
  seal_fund?: number | null
  /** 炸板次数；0 是「没开过板」，null 是取不到 */
  seal_breaks?: number | null
  /** 昨涨停池：今日涨停价 */
  limit_price?: number | null
  /** 昨涨停池：后端确认的今日是否晋级（优先当日涨停池成员 + 分板块涨停价容差） */
  promoted?: boolean | null
  amplitude?: number | null
  /** 东财行业（hybk） */
  industry?: string
  /** 同花顺涨停原因；取不到为空串（展示「—」，不写空串冒充） */
  reason?: string
  board_type?: string
  /** 同花顺封板成功率（%） */
  suc_rate?: number | null
  again?: boolean | null
}

/** go-stock data.LadderStep：连板天梯的一级（1 板=首板）。缺哪级就没有哪级，不补 0。 */
export interface LadderStep {
  boards: number
  count: number
  /** 与 codes 一一对齐 */
  names?: string[]
  codes?: string[]
}

/** go-stock data.PromotionRow：昨日 N 连板股今天的晋级情况。rate / avg_change / red_rate 都是百分数。 */
export interface PromotionRow {
  prev_board: number
  total: number
  promoted: number
  rate: number
  avg_change: number
  red_rate: number
}

/** go-stock data.PoolCounts：情绪面板顶部几个数。某池没取到时对应项保持 0，调用方按 errors 判未知。 */
export interface PoolCounts {
  zt: number
  zb: number
  dt: number
  yzt: number
  /** 首板家数（=1 板） */
  first_board?: number
  /** 连板家数（≥2 板） */
  lian_ban: number
  /** 昨涨停今日晋级家数 */
  yzt_promoted?: number
  /** 昨涨停今日断板家数 */
  yzt_broken?: number
  /** 封板率 = 涨停/(涨停+炸板)，% */
  seal_rate: number
  break_rate: number
  max_board: number
  max_names?: string[]
  y_rate: number
  y_avg_change: number
  y_red_rate: number
}

export interface PoolSealStructureWire {
  unopened: number
  re_sealed: number
  broken?: number | null
  unknown: number
  known: number
  one_word_count: number
  one_word_names?: string[]
}

export interface PoolFirstSealBucketsWire {
  before_0935: number
  '0935_1030': number
  '1030_1300': number
  after_1300: number
  unknown: number
  known: number
}

export interface PoolYztOutcomeWire {
  total: number
  limit_up: number
  red: number
  green: number
  limit_down: number
  big_loss: number
  drop5?: number | null
  limit_or_drop98?: number | null
  avg_pct?: number | null
  red_rate?: number | null
}

export interface PoolStockBriefWire {
  code: string
  name: string
  boards: number
  board_type?: string
  first_seal?: string
  seal_fund?: number | null
  seal_fund_wan?: number | null
  reason?: string
}

export interface PoolThemeGroupWire {
  name: string
  count: number
  share_pct: number
  max_board?: number | null
  amount?: number | null
  leader_code: string
  leader_name: string
  codes?: string[]
  members?: PoolStockBriefWire[]
}

export interface PoolIndustryGroupWire {
  name: string
  count: number
  share_pct: number
}

export interface PoolPromotionRungWire {
  boards: number
  label: string
  today_count: number
  prev_base_count?: number | null
  promo_rate?: number | null
  prev_avg_pct?: number | null
  names?: string[]
  codes?: string[]
}

export interface PoolLadderThemeWire {
  name: string
  count: number
  max_board: number
  codes?: string[]
}

/** go-stock market.PoolDerived：四池快照的后端单一衍生读数（桌面端、MCP 与 CLI 共用，前端零重算）。 */
export interface PoolDerivedWire {
  seal_structure?: PoolSealStructureWire | null
  first_seal_buckets?: PoolFirstSealBucketsWire | null
  yzt_outcome?: PoolYztOutcomeWire | null
  themes?: PoolThemeGroupWire[] | null
  top3_theme_share_pct?: number | null
  theme_missing_count?: number
  theme_unavailable?: boolean
  industries?: PoolIndustryGroupWire[] | null
  top3_industry_share_pct?: number | null
  industry_missing_count?: number
  seal_king?: PoolStockBriefWire | null
  high_board_stocks?: PoolStockBriefWire[] | null
  promotion_rungs?: PoolPromotionRungWire[] | null
  ladder_themes?: PoolLadderThemeWire[] | null
}

/** go-stock data.PoolSnapshot：一份池子快照（东财四池 + 同花顺涨停原因）。
 *  errors 按池名（ZT / ZB / DT / YZT）记「没取到」，与「真的 0 家」是两回事。 */
export interface PoolSnapshot {
  /** 来源确认的数据交易日 YYYYMMDD。 */
  date: string
  /** 来源采集时点，冻结数据沿用归档原值。 */
  fetched_at: string
  layer?: 'live' | 'frozen'
  provider?: string
  requested_date?: string
  note?: string
  counts: PoolCounts
  ladder: LadderStep[]
  promotion: PromotionRow[]
  derived?: PoolDerivedWire | null
  zt: PoolStock[]
  zb: PoolStock[]
  dt: PoolStock[]
  yzt: PoolStock[]
  errors?: Record<string, string> | null
  /** 解析器五态（resolve）：ok | empty | partial | stale | unavailable */
  status?: 'ok' | 'empty' | 'partial' | 'stale' | 'unavailable'
  /** 结构化问题：code 稳定可判断，detail 给人看 */
  issues?: { code: string; severity: 'info' | 'warn' | 'error'; detail?: string }[] | null
  /** 口径说明 */
  basis?: string
}

/** go-stock data.LadderDay：某一个交易日的连板梯队。 */
export interface LadderDay {
  layer?: 'live' | 'frozen'
  provider?: string
  fetched_at?: string
  /** YYYYMMDD */
  date: string
  /** 当日涨停家数 */
  total: number
  max_board?: number
  lian_ban?: number
  /** 1 板…最高板，缺级不补 */
  steps: LadderStep[]
}

export interface LadderSummaryWire {
  latest_date?: string
  latest_max_board?: number | null
  prev_max_board?: number | null
  height_delta?: number | null
  period_max_board: number
  latest_total?: number | null
  prev_total?: number | null
  phase_label?: '高度拓展' | '高位震荡' | '高度压缩' | ''
  height_series?: number[]
  zt_series?: number[]
  lian_ban_series?: number[]
}

/** go-stock capability.LadderHistory：近 N 个交易日的连板天梯，最新在前（面板里最新在左）。
 *  errors 键是取不到的那天（YYYYMMDD）或 trade_dates（交易日历失败）——缺哪天就少哪天，不补 0。 */
export interface LadderHistory {
  days: LadderDay[]
  summary?: LadderSummaryWire | null
  layer?: 'live' | 'frozen'
  provider?: string
  note?: string
  fetched_at: string
  errors?: Record<string, string> | null
}

/** go-stock data.MarketSnapshotRow：全市场快照的一行（榜单行）。指针字段取不到时不下发（omitempty）。
 *  单位：amount / main_net / float_mv / total_mv = 元，volume = 手，change_pct / main_net_pct / turnover / speed = 百分数。 */
export interface MarketRankRow {
  /** 带交易所前缀：sh600519 / sz000001 / bj920007 */
  code: string
  name: string
  price?: number | null
  pre_close?: number | null
  change_pct?: number | null
  /** 5 分钟涨速 % */
  speed?: number | null
  volume?: number | null
  amount?: number | null
  turnover?: number | null
  volume_ratio?: number | null
  total_mv?: number | null
  float_mv?: number | null
  main_net?: number | null
  main_net_pct?: number | null
  industry?: string
  /** 主板/创业板/科创板/北交所 */
  board?: string
  is_st?: boolean
  /** 该行行情时点 */
  as_of?: string
}

/** go-stock data.MarketRankRequest：榜单请求。boards 为空表示全部。 */
export interface MarketRankRequest {
  field: string
  asc: boolean
  limit: number
  boards?: string[]
  exclude_st?: boolean
}

/** go-stock data.MarketRankResult：已按 field 排序并截断到 limit。
 *  quoted / universe 用来区分「快照还没建好」与真实的 0 行；stale = 本轮刷新失败、沿用上一轮。 */
export interface MarketRankResult {
  provider?: string
  rows?: MarketRankRow[] | null
  field: string
  asc: boolean
  /** 代码表数量 */
  universe: number
  /** 本轮取到行情的数量 */
  quoted: number
  /** 过滤后参与排序的数量 */
  matched: number
  /** 行情时点（f124 最新） */
  as_of: string
  fetched_at: string
  stale?: boolean
  error?: string
}

/** go-stock data.BoardRankRow：一个行业/概念板块的实时快照（东财 clist，m:90 t:2/t:3）。
 *  单位：price = 板块指数点位，main_net / super_large_net / large_net / medium_net / small_net = 元，
 *  change_pct / main_pct / leader_pct = 百分数。指针字段取不到时不下发。 */
export interface BoardRankRow {
  /** 东财板块代码：BK0475 / BK1036 */
  code: string
  name: string
  price?: number | null
  change_pct?: number | null
  /** 主力净额（元） */
  main_net?: number | null
  /** 主力净占比 % */
  main_pct?: number | null
  up_count?: number | null
  down_count?: number | null
  leader?: string
  leader_code?: string
  leader_pct?: number | null
  super_large_net?: number | null
  large_net?: number | null
  medium_net?: number | null
  small_net?: number | null
}

/** go-stock market.BoardRankResult：按 sort（change / main）排序，asc=false 表示降序。
 *  total 是接口声明的板块总数，rows 只是本页（clist 单页上限 100）。 */
export interface BoardRankResult {
  fetched_at?: string
  /** industry / concept */
  type: string
  /** change / main */
  sort: string
  asc: boolean
  limit: number
  total: number
  rows?: BoardRankRow[] | null
  /** 行情时点（东财 f124） */
  as_of: string
  /** as_of 是否来自行内行情时间；false 时它只是取数时刻，不得当行情时点写进包 */
  as_of_from_rows: boolean
  provider?: string
  status?: PacketStatus
  issues?: {code: string; severity: 'info' | 'warn' | 'error'; detail?: string}[] | null
  tried?: {provider: string; outcome: string; detail?: string; ms: number}[] | null
  error?: string
}

/** 板块字典项：Go 侧是 []map[string]string，只有 code / name 两个键。 */
export interface BKCode {
  code?: string
  name?: string
}

/** go-stock data.BoardTaxonomyNode：行业板块目录里的一个节点（WB-BOARD-TAXONOMY-GO 的产物）。
 *  rank = 1/2/3；parent / stock_count 用 null 表示「不知道」——不是 0，也不是空串。 */
export interface BoardTaxonomyNode {
  code: string
  name: string
  rank: number
  parent?: string | null
  /** 成分股家数 */
  stock_count?: number | null
}

/** go-stock data.BoardTaxonomyResult：code 为空给全部一级；命中给「节点 + 直接子级」；
 *  未命中 known=false, error=not_found；目录没构建好 error=catalog_unavailable（与「没有这个板块」分开）。 */
export interface BoardTaxonomyResult {
  known: boolean
  code: string
  node?: BoardTaxonomyNode | null
  children?: BoardTaxonomyNode[] | null
  error?: string
  /** 目录构建时点（与行情的 as_of 是两个时点，不混用） */
  built_at?: string
}

/** go-stock models.BKConstituentStock：板块/概念成分股的一行实时行情（东财 clist，BK 代码通用）。
 *  单位：price = 元，dealAmount / flowMarketCap / totalMarketCap / mainNetInflow = 元，
 *  changePercent / turnoverRate / mainNetInflowPct = 百分数，volume = 手。
 *  **Go 侧全是 float64，东财返回 "-"（停牌等）会被转成 0**——包里因此区分不出「未知」与「真实 0」，
 *  这是后端契约的现状，前端不把 0 改成 null 冒充未知。 */
export interface BKConstituentStock {
  /** 6 位纯数字代码（东财 f12），前端补 sh/sz/bj 前缀后使用 */
  code: string
  name: string
  price: number
  changePercent: number
  change: number
  volume: number
  dealAmount: number
  turnoverRate: number
  volumeRatio: number
  flowMarketCap: number
  totalMarketCap: number
  /** 动态市盈率（东财 f9） */
  peRatio: number
  /** 涨停价与是否涨停：后端按 ST/板块/日期用涨跌停价判（R-WB-357），前端不再用涨幅阈值反推 */
  limitPrice: number
  limitUp: boolean
  /** 市净率（东财 f23） */
  pbRatio: number
  mainNetInflow: number
  mainNetInflowPct: number
}

/** 成分股数据包里的状态（Go `bkConstituentsPacket` 按翻页抓取本身给，不由行数推断）。 */
export type BKConstituentsStatus = 'ok' | 'empty' | 'partial' | 'unavailable'

/** go-stock `wbConstituentRow` 的一行：键名与 Go 包一致（snake_case，C06）。 */
export interface BKConstituentPacketRow {
  code: string
  name: string
  price: number | null
  change_pct: number | null
  change: number | null
  volume: number | null
  amount: number | null
  turnover_rate: number | null
  volume_ratio: number | null
  float_mv: number | null
  total_mv: number | null
  /** 动态市盈率（东财 f9） */
  pe: number | null
  /** 市净率（东财 f23） */
  pb: number | null
  main_net: number | null
  main_net_pct: number | null
  /** 涨停价（元）；昨收未知时为 null。口径见后端 market.LimitPriceFor（R-WB-357） */
  limit_price: number | null
  /** 后端按涨跌停价判定的涨停（ST 5%/10%、北交所取整已处理） */
  limit_up: boolean | null
}

/** 成分股数据包的 data：源总数 / 已取 / 失败页 + 行（C10 分页字段）。unavailable 时为 null。 */
export interface BKConstituentsData {
  source_total: number
  fetched: number
  failed_pages: number[] | null
  rows: BKConstituentPacketRow[] | null
}

/** go-stock App.GetBKConstituentsPacket：C06 外壳 + 分页字段；状态来自抓取本身。 */
export interface BKConstituentsPacket {
  layer: 'live' | 'frozen'
  /** 数据来源（C05），如「东财 push2 clist」 */
  provider: string | null
  projection: string
  params: Record<string, unknown>
  /** 源给出的行情时间；缺失时留空，不拿取数时刻顶替 */
  as_of: string | null
  fetched_at: string | null
  status: BKConstituentsStatus
  errors: Record<string, string> | null
  note: string | null
  /** 键是行里的字段名（C04） */
  units: Record<string, string>
  data: BKConstituentsData | null
}

/** Go board.SectorAnchor：财联社盘面异动时间线。 */
export interface SectorAnchor {
  /** 板块代码 */
  symbol_code: string
  /** 板块名称 */
  symbol_name: string
  article_id: number
  /** 异动时间，通常为 "YYYY-MM-DD HH:MM:SS" */
  c_time: string
  /** up=涨，down=跌 */
  float: string
}

/** data.AiConfigView：Key 只有掩码，明文不出 Go 后端。 */
export interface AiConfigView {
  id: number
  name: string
  baseUrl: string
  modelName: string
  apiKeyMask: string
  hasKey: boolean
  temperature: number
  maxTokens: number
  timeOut: number
  thinking: boolean
  /** 库里存的上下文窗口；0＝自动。旧宿主没有这个字段，缺失时不要当成 0 去改写。 */
  contextWindow?: number
}

/** data.AiConfigInput：id 为 0 表示新建；apiKey 留空表示沿用已存的 Key。 */
export interface AiConfigInput {
  id?: number
  name: string
  baseUrl: string
  apiKey?: string
  modelName: string
  temperature?: number
  maxTokens?: number
  timeOut?: number
  thinking?: boolean
  /** 上下文窗口：0＝自动，>0＝按该值写；不传＝保留库里的值（Go 用指针区分）。 */
  contextWindow?: number

}

/** FetchAiModelInfo 的返回：探测到的模型上限，source 为 api / builtin / 空（没查到）。 */
export interface AiModelInfo {
  modelName: string
  maxTokens: number
  contextWindow: number
  source: string
}

export interface AiConfigTest {
  ok: boolean
  models: string[]
  error: string
}

/** models.AiAssistantMessage：会话里的一条消息（Go 把整个数组序列化进 `ai_assistant_sessions.messages`）。
 *  前端用到 role / content / reasoning / time，以及两个自由 JSON：`toolCalls` 存本轮工具明细，
 *  `timeline` 存本轮耗时与引用（格式见 `ai/sessionModel.ts` 的 `TIMELINE_V`）。
 *  其余键（images / steps / jsonMarkdown / toolResults）本应用不写、读回时原样保留不解释。 */
export interface AiSessionMessage {
  role: string
  content: string
  reasoning?: string
  images?: string[]
  time?: string
  modelName?: string
  toolCalls?: unknown
  toolResults?: unknown
  timeline?: unknown
  steps?: string[]
  jsonMarkdown?: string
}

/** models.AiAssistantSessionResp：按 id 取回一个会话；库翻不到时 Go 回空数组 + 空 sessionId，不报错。 */
export interface AiSessionResp {
  messages: AiSessionMessage[] | null
  sessionId: string
}

/** models.AiAssistantSessionMeta：会话列表的一行（在库侧已算好标题与更新时间）。 */
export interface AiSessionMeta {
  sessionId: string
  title: string
  /** "2006-01-02 15:04:05" */
  updatedAt: string
  pinned: boolean
}

/** 通用对话事件（Go 的 ai:chat），id 用来丢弃已被替换的旧请求。 */
export type AiChatEvent =
  | {id: string; type: 'start'; model?: string; config?: string}
  | {id: string; type: 'history'; messages: ModelMessage[]}
  | {id: string; type: 'delta' | 'reasoning'; text: string}
  /** 单步流式断流后的自动重试回滚（tombstone）：撤回失败尝试已吐出的本步尾部文本与推理，保留已完成工具步。 */
  | {id: string; type: 'retry_reset'; attempt?: number; error?: string; text?: string; reasoning?: string}
  /** 工具调用（R-WB-245 起带执行身份）：callId 相同的一串事件（running/ok/denied…）合并成一行；
   *  parent 非空表示子代理的调用，归到对应 agentCallId 的块里，不进主代理平铺行。 */
  | {id: string; type: 'tool'; name: string; status: string; asOf?: string; ms?: number; error?: string;
     callId?: string; args?: string; result?: string; resultRef?: string; agent?: string; agentCallId?: string; parent?: string; stepId?: string; acpKind?: string; payload?: unknown}
  /** 子代理事件（R-WB-245）：阶段/增量/回执/用量。agentCallId 是子代理块的键（同名并行子代理也分开），
   *  parent 是上级调用；字段名以 Go 的 EmitExecutionEvent 为准。 */
  | {id: string; type: 'agent_step'; phase?: string; status?: string; delta?: string;
     agent?: string; agentCallId?: string; parent?: string}
  | {id: string; type: 'agent_delta'; role?: string; text?: string; reasoning?: string;
     agent?: string; agentCallId?: string; parent?: string}
  | {id: string; type: 'agent_result'; text?: string; agent?: string; agentCallId?: string; parent?: string}
  | {id: string; type: 'agent_usage'; usage?: unknown; agent?: string; agentCallId?: string; parent?: string}
  /** 上下文用量（R-WB-052）：used 含常驻，limit＝窗口−输出；ACP 额外附带 acpKind/text/payload。 */
  | {id: string; type: 'context'; used: number; limit: number; compressing: boolean; text?: string; acpKind?: string; payload?: unknown}
  /** ACP 原始更新事件：没有专门组件的更新类型原样带回类型名、摘要与原始 JSON，一类不丢。 */
  | {id: string; type: 'acp_event'; acpKind: string; text?: string; payload?: unknown}
  /** 当前正在做什么（R-WB-190 环节 4）：计划推进或委派子代理时的一行状态，给流式气泡外显。
   *  字段名以 Go 为准：delta（也认 text，旧后端两种都出现过），空串表示这一轮没有新状态。 */
  | {id: string; type: 'step'; delta?: string; text?: string; acpKind?: string; payload?: unknown}
  /** 结构化阶段标记（R-WB-264）：Go 写执行日志同发；seq/title/summary 与日志事件逐字相同，
   *  seq 由 Go 按日志顺序给，前端不自己数。 */
  | {id: string; type: 'mark_step'; seq: number; title: string; summary?: string}
  /** 判断候选卡（STAGE4）：模型调用 wb_propose_judgment 时随 ai:chat 同发；字段与工具回执里的
   *  judgment 同构。候选一律未入账，用户在卡片上点确认才冻结（走 FreezeJudgmentCard 绑定）。 */
  | {id: string; type: 'judgment_candidate'; candidateId: string; target: string; targetName?: string;
     thesis: string; invalidation: string; propositionKind: string; proposition: string;
     threshold: number; p: number; asOf: string; settleDate: string; evidenceRefs?: string[]; status: string}
  | {id: string; type: 'error'; error: string}
  | {id: string; type: 'done' | 'cancelled'}

/** 判断候选卡（Go data.JudgmentCandidateView）。 */
export interface JudgmentCandidateWire {
  candidateId: string
  sessionId?: string
  target: string
  targetName?: string
  thesis: string
  invalidation: string
  propositionKind: string
  proposition: string
  threshold: number
  p: number
  asOf: string
  settleDate: string
  evidenceRefs?: string[]
  /** candidate | frozen | discarded */
  status: string
  frozenRecordId?: string
}

/** 冻结前微调候选卡的入参（Go data.JudgmentEdit）：只带可改字段；
 *  会话、生成时点与结算日沿用原卡，冻结时按改后的字段算内容哈希。 */
export interface JudgmentEditWire {
  candidateId: string
  target: string
  targetName?: string
  thesis: string
  invalidation: string
  propositionKind: string
  proposition: string
  threshold: number
  p: number
  evidenceRefs?: string[]
}

/** 冻结判断记录（Go models.JudgmentRecord）。 */
export interface JudgmentRecordWire {
  recordId: string
  supersedesId?: string
  version: number
  candidateId: string
  sessionId?: string
  target: string
  targetName?: string
  thesis: string
  invalidation: string
  propositionKind: string
  proposition: string
  threshold: number
  p: number
  asOf: string
  settleDate: string
  evidenceRefs?: string
  contentSha256: string
}

/** 一条结算结果（Go models.JudgmentSettlement）。outcome: hit | miss | pending | unresolvable；
 *  brier 只在 hit/miss 有值。 */
export interface JudgmentSettlementWire {
  recordId: string
  settleDate: string
  outcome: string
  observed?: string
  reason?: string
  brier: number | null
  dataAsOf?: string
  dataProvider?: string
  evaluatedAt?: string
}

/** 一张冻结卡的「记录 + 结算」对照行（Go data.JudgmentResult）。 */
export interface JudgmentResultWire {
  record: JudgmentRecordWire
  settlement: JudgmentSettlementWire
}

/** 某结算日的判断对照包（Go data.JudgmentReviewView）。 */
export interface JudgmentReviewWire {
  date: string
  results: JudgmentResultWire[]
  total: number
  hit: number
  miss: number
  pending: number
  unresolvable: number
  meanBrier: number | null
}

export interface AgentCapabilities {
  configPath: string
  skillsDir: string
  baseInstruction: string
  skills: {name: string; description: string}[]
  instructions: {path: string; exists: boolean}[]
  mcpServers: {name: string; transport: string}[]
  /** 进程内 MCP 的行情工具（模型每轮都能调，不读 ai-agent.json）；旧宿主没有这一项 */
  builtinTools?: {name: string; description: string}[]
  enableShell: boolean
  error?: string
}
export interface AgentMCPInspection {
  tools: {name: string; description: string}[]
  checkedAt: string
}

export type ChatToolResult = {name: string; args: string; result: string; resultRef: string}
// Eino 的原生消息：前端只保存/转送，不重组工具调用或丢弃框架扩展字段。
export type ModelMessage = {role: 'assistant' | 'tool'; [key: string]: unknown}
export type ChatTurn = {role: 'user' | 'assistant'; content: string; toolResults?: ChatToolResult[]; messages?: ModelMessage[]}

/** 计划批准闸的状态（Go agent.PlanGateState）。
 *  executing / completed 是执行期进度（R-WB-190 环节 5）：批准之后每步推进都会更新。 */
export type PlanGateState = 'pending' | 'approved' | 'executing' | 'completed' | 'rejected' | 'canceled' | 'expired'

/** 计划事件的两种 type（Go agent.PlanGatePayload）：plan = 刚出计划等批准；plan_state = 状态变了。 */
export type AiPlanEventType = 'plan' | 'plan_state'

/** 计划批准闸事件（Go 的 ai:plan）。id = runId，前端按它丢弃旧事件、不串卡。
 *  步骤原文在 plan[] 里逐字保留；approvedSteps 是实际批准执行的步骤（空 = 还没决定）。 */
export interface AiPlanEvent {
  id: string
  type: AiPlanEventType
  sessionId?: string
  runId?: string
  state?: PlanGateState
  plan?: string[]
  approvedSteps?: string[]
  /** 执行期进度（R-WB-190）：当前第几步（1-based）与已完成的步骤序号 */
  currentStep?: number
  completedSteps?: number[]
  planPath?: string
  checkpointId?: string
  expiresAt?: string
  /** plan_state 才有：拒绝/停止/过期的说明 */
  note?: string
}

/** Go agent.PlanGateRecord：PlanGateDecide 的返回（PlanGateStatus 也返回这个 + bool）。 */
export interface PlanGateRecord {
  sessionId: string
  runId: string
  checkpointId: string
  plan: string[]
  approvedSteps?: string[]
  planPath: string
  state: PlanGateState
  /** 执行期进度（R-WB-190）：当前第几步（1-based）与已完成的步骤序号 */
  currentStep?: number
  completedSteps?: number[]
  note?: string
  createdAt?: string
  updatedAt?: string
  expiresAt?: string
  /** 停止/拒绝后 checkpoint 是否还留着（保留到过期） */
  checkpointKept?: boolean
}

/** 助手一轮工具循环的起止（事件 wb:turn，WB-038）：轮到点前端收尾，别让 AI 开的编辑事务一直开着。
 *  payload 键：`turn_id`（这一轮的唯一 id，对账用）、`phase`（'start' | 'end'）、`source`（谁发起的，目前只有 'ai'）。 */
export interface WorkbenchTurnEvent {
  turn_id: string
  phase: 'start' | 'end'
  source?: string
}

/** App.StockNotice 的返回项：东财 np-anotice-stock 的原始 JSON 行（键名就是东财的）。
 *  字段按 Go `wbNoticeRow`（app_ai_tools_data.go，解析口径与 `wb_notices` 同一份）取；源改了键名时
 *  解析出来是空，不猜。 */
export interface NoticeRaw {
  title?: string
  notice_date?: string
  art_code?: string
  columns?: {column_name?: string}[]
  codes?: {stock_code?: string; short_name?: string}[]
  [key: string]: unknown
}

/** App.StockResearchReport 的返回项：东财研报 reportapi 的原始 JSON 行，字段口径同 Go `wbReportRow`。 */
export interface ResearchRaw {
  title?: string
  stockName?: string
  publishDate?: string
  orgSName?: string
  emRatingName?: string
  lastEmRatingName?: string
  ratingChange?: unknown
  predictThisYearEps?: string
  predictThisYearPe?: string
  predictNextYearEps?: string
  predictNextYearPe?: string
  indvAimPriceT?: string
  indvAimPriceL?: string
  researcher?: string
  infoCode?: string
  [key: string]: unknown
}

/** data.TradingRecordListQuery：键名与 Go 的 json tag 一致（page/pageSize/keyword/direction/startDate/endDate）。 */
export interface TradingRecordQuery {
  page?: number
  pageSize?: number
  keyword?: string
  direction?: string
  startDate?: string
  endDate?: string
}

/** data.TradingRecordItem 的线上形状。基础字段（TradingRecord）没有 json tag，按 Go 字段名序列化；
 *  行内价格/盈亏那几个有 tag，按驼峰来。两种都收，缺的留 undefined（不当 0）。 */
export interface TradingRecordItemWire {
  ID?: number
  StockCode?: string
  stockCode?: string
  StockName?: string
  stockName?: string
  Direction?: string
  direction?: string
  Price?: number
  price?: number
  Volume?: number
  volume?: number
  Amount?: number
  amount?: number
  /** RFC3339（Go time.Time） */
  TradingTime?: string
  tradingTime?: string
  Reason?: string
  reason?: string
  Mindset?: string
  mindset?: string
  StopLossPrice?: number
  stopLossPrice?: number
  TakeProfitPrice?: number
  takeProfitPrice?: number
  Fee?: number
  fee?: number
  closePrice?: number
  profitAmount?: number
  profitPercent?: number
  closePriceKind?: string
  closePriceDate?: string
  closePriceSource?: string
  profitKnown?: boolean
  [key: string]: unknown
}

export interface TradingRecordPageWire {
  list: TradingRecordItemWire[] | null
  total: number
  page: number
  pageSize: number
  totalPages: number
}

/** data.TradingRecordStatistics：统计口径见 Go 注释（含 C11 已实现/未实现拆分与估值覆盖）。 */
export interface TradingRecordStatisticsWire {
  totalBuyAmount: number
  totalSellAmount: number
  totalProfit: number
  profitRate: number
  holdingsAmount: number
  currentValue: number
  stockCount: number
  realizedProfit: number
  unrealizedProfit: number
  totalFee: number
  costOfSoldShares: number
  valuation: {
    state: string
    unpricedCodes?: string[]
    unpricedCount?: number
    currentValueKnown?: boolean
    totalProfitKnown?: boolean
    profitRateKnown?: boolean
    errors?: Record<string, string>
  }
  todayBuyAmount: number
  todaySellAmount: number
  todayRealizedProfit: number
  todayFloatingProfit: number
  todayProfit: number
  todayProfitRate: number
  [key: string]: unknown
}

/** 桌面宿主提供的会话和本地文件授权。旧宿主和浏览器预览没有这些绑定。 */
interface ChatBindings {
  CancelChat?(id: string): Promise<void>
  RewindChatSession?(sessionId: string, keepTurns: number): Promise<void>
}

// —— 资金流向（迁移序 15）——
// 新浪 MoneyFlow 的行：金额是元、比率是小数（0.0123 = 1.23%）、turnover 是 0.01%；
// Go 侧取数失败时回空数组，与「这一档真的没有行」在传输上一样，调用方要自己写明。
export type FundFlowSinaRow = Record<string, unknown>

/** 板块/概念资金流向快照（本地库；每个交易日盘中按分钟落一条）。净流入单位元。 */
export interface BKFundFlow {
  id?: number
  code: string
  name: string
  netInflow: number
  snapTime: string
  createdAt?: string
}

/** 板块/概念当日的分时快照点（按 snapTime 升序）。 */
export interface BKFundFlowPoint {
  code: string
  snapTime: string
  netInflow: number
}

// —— 基金（迁移序 20）——
// 净值/涨跌/规模在 Go 里多是指针，取不到是 null（不当 0）；FundHistoryNetValue 是值类型，
// 缺值会到成 0，视图按「净值 0 不存在」显示「—」。

export interface FundBasic {
  code: string
  name: string
  fullName: string
  type: string
  establishment?: string
  scale?: string
  company: string
  manager: string
  rating?: string
  trackingTarget?: string
  netUnitValue?: number | null
  netUnitValueDate?: string
  netEstimatedUnit?: number | null
  netEstimatedUnitTime?: string
  netAccumulated?: number | null
  netGrowth1?: number | null
  netGrowth3?: number | null
  netGrowth6?: number | null
  netGrowth12?: number | null
  netGrowth36?: number | null
  netGrowth60?: number | null
  netGrowthYTD?: number | null
  netGrowthAll?: number | null
}

/** 基金关注表（Go 的 followed_fund，与复盘版同一张）；Fund.Basic 是 fund_basic 预载。 */
export interface FollowedFund {
  code: string
  name: string
  netUnitValue?: number | null
  netUnitValueDate?: string
  netEstimatedUnit?: number | null
  netEstimatedUnitTime?: string
  netAccumulated?: number | null
  netEstimatedRate?: number | null
  netUnitValuePrev?: number | null
  netActualRate?: number | null
  fundBasic?: FundBasic | null
}

export interface FollowedFundPagedResult {
  items: FollowedFund[]
  totalCount: number
  pageIndex: number
  pageSize: number
  totalPages: number
}

export interface FundRankingItem {
  code: string
  name: string
  pinyin?: string
  netValueDate?: string
  netUnitValue?: number | null
  netAccumulated?: number | null
  dailyGrowth?: number | null
  weekGrowth?: number | null
  monthGrowth?: number | null
  threeMonthGrowth?: number | null
  sixMonthGrowth?: number | null
  yearGrowth?: number | null
  twoYearGrowth?: number | null
  threeYearGrowth?: number | null
  ytdGrowth?: number | null
  sinceInception?: number | null
  establishDate?: string
  purchasable?: boolean
  scale?: number | null
  purchaseRate?: number | null
  discountRate?: number | null
  fundTypeDetail?: string
}

export interface FundRankingResult {
  items: FundRankingItem[]
  totalCount: number
  pageIndex: number
  pageSize: number
  totalPages: number
}

export interface FundHistoryNetValue {
  date: string
  netValue: number
  accumValue: number
  dailyGrowth: number
  buyStatus?: string
  sellStatus?: string
}

export interface FundHoldingStock {
  rank: number
  stockCode: string
  stockName: string
  ratio: number
  shares?: string
  marketCap?: string
  quarter?: string
  price?: number | null
  changeRate?: number | null
  market?: string
}

export interface FundSearchItem {
  code: string
  name: string
  type: string
}

// —— 异动监控 / 涨停梯队（迁移序 16）——
// 两条数据源完全不同：异动是东财 getAllStockChanges + 本地历史库；涨停梯队是东财涨停热度的
// 第三方镜像（api.zizizaizai.com，Go 侧 60 秒缓存），四视图（涨停高度/板块热度/个股热度/炸板股）
// 全从这一份取，不再另开池子取数线。

/** go-stock data.StockChangeItem（东财 getAllStockChanges）：一条盘口异动。
 *  price/changeRate/volume/amount 是值类型，Go 侧按异动类型只填有意义的项，其余留 0——
 *  所以 0 在这里读作「这类异动没有这个数」，不当成真实 0（复盘版同一口径）。 */
export interface StockChangeItem {
  time: string
  code: string
  name: string
  market: number
  changeType: number
  typeName: string
  volume: number
  price: number
  changeRate: number
  amount: number
  industry: string
  concept: string
}

/** App.GetStockChanges 的返回；Go 在请求失败时返回 null（不是空数组）。 */
export interface StockChangesResult {
  totalCount: number
  data: StockChangeItem[] | null
}

/** go-stock models.StockChangeHistory 的一行（本地库 stock_change_history）。 */
export interface StockChangeHistoryRow {
  id: number
  changeTime: string
  changeDate: string
  stockCode: string
  stockName: string
  market: number
  changeType: number
  typeName: string
  volume: number
  price: number
  changeRate: number
  amount: number
  industry: string
  concept: string
  createdAt?: string
}

/** go-stock models.StockChangeHistoryQuery：page 从 1 起；空键就是不过滤。 */
export interface StockChangeHistoryQuery {
  stockCode?: string
  stockName?: string
  changeType?: number
  changeTypes?: number[]
  startDate?: string
  endDate?: string
  startTime?: string
  endTime?: string
  minVolume?: number
  minAmount?: number
  page: number
  pageSize: number
}

/** App.GetStockChangeHistory 的返回。**Go 查询出错时回零值**（page=0、pageSize=0、total=0），
 *  所以 page ≥ 1 且 total=0 才是「真的没有记录」，page=0 是「这次没查成」。 */
export interface StockChangeHistoryPage {
  list: StockChangeHistoryRow[] | null
  total: number
  page: number
  pageSize: number
  totalPages: number
}

/** 东财涨停梯队里的一只股（plate_stocks / plate_stocks_zb 的元素）。
 *  金额单位是**亿**、fd_max/fd_close 是**百分数**（Go 原样透传第三方回包，没有换算）。 */
export interface UplimitStock {
  stock_code?: string
  stock_name?: string
  up_limit_keep_times?: number
  up_limit_type?: string
  up_limit_desc?: string
  up_limit_time?: string
  fd_max?: number | string
  fd_close?: number | string
  amount?: number | string
  market_c?: number | string
}

export interface UplimitHotData {
  /** 是不是当日实时数据（历史日期为 false/缺省） */
  today?: boolean
  max_count?: number
  /** 当日全部涨停代码，逗号分隔——家数以此为准（ban_info 也是全量） */
  stocks?: string
  /** {"6": {count: 2}, ...} 每级家数（全量） */
  ban_info?: Record<string, {count?: number}>
  /** [[板块名, 板块代码, 热度分], ...]，最多 limit 个 */
  plate?: unknown[][]
  plate_info?: Record<string, {name?: string; [key: string]: unknown}>
  /** {板块代码: [涨停股...]}：只覆盖 plate 里的板块 */
  plate_stocks?: Record<string, UplimitStock[]>
  /** {板块代码: [炸板股...]}：同上 */
  plate_stocks_zb?: Record<string, UplimitStock[]>
  /** {代码: {plates: [板块名...]}} */
  stock_info?: Record<string, {plates?: unknown[]; [key: string]: unknown}>
  /** {代码: 热度分} */
  stocks_hot?: Record<string, number>
  /** 热度分 ≥ 这个数算「超级热门」 */
  stocks_hot_n?: number
  [key: string]: unknown
}

/** App.GetUplimitHot 的原始回包：{code, message, data}；code 20000 才算取到。 */
export interface UplimitHotResult {
  code?: number
  message?: string
  data?: UplimitHotData
  [key: string]: unknown
}

/** models.DailyReview（每日复盘，一天一条；重新生成覆盖）。与 Go 的 JSON 键同名（camelCase）。 */
export interface DailyReviewRecord {
  id: number
  createdAt?: string
  updatedAt?: string
  /** 报告日期 YYYY-MM-DD */
  reviewDate: string
  inputContext?: string
  draftInputContext?: string
  /** pending/generating/success/failed */
  status: string
  /** 摘要（列表展示用；成功时由 Go 从正文抽前 200 字） */
  summary: string
  /** Markdown 正文；列表接口不返回（Go 置空） */
  content: string
  /** 中断前累积的半成品（R-WB-255）：按日取回全文；列表接口 Go 置空，只给 draftChars */
  draft?: string
  /** 草稿字数：Go 按日与列表都算好下发，列表行据此显示「有草稿」 */
  draftChars?: number
  /** 最后一次有内容的时刻（Go *time.Time）：判中断看它，不看开始时间 */
  lastProgressAt?: string | null
  aiConfigId: number
  sysPromptId: number
  /** cron/manual */
  triggerType: string
  errorMessage: string
  /** Go *time.Time：没生成为 null */
  generatedAt: string | null
  /** 生成耗时（毫秒） */
  durationMs: number
}

export interface DailyReviewPage {
  list: DailyReviewRecord[] | null
  total: number
  page: number
  pageSize: number
  totalPages: number
}

/** models.MorningStrategy（盘前策略，同形，日期字段叫 strategyDate）。 */
export interface MorningStrategyRecord extends Omit<DailyReviewRecord, 'reviewDate'> {
  strategyDate: string
}

export interface MorningStrategyPage {
  list: MorningStrategyRecord[] | null
  total: number
  page: number
  pageSize: number
  totalPages: number
}

/** 事件 dailyReviewProgress：{date, chunk}（Go 每 ≈300ms 推一段增量）。 */
export interface ReviewProgressEvent {
  date: string
  chunk: string
}

/** 事件 dailyReviewGenerated：生成结束（success/failed 都在这里收尾）。 */
export interface ReviewGeneratedEvent {
  date: string
  status: string
  summary: string
  triggerType: string
  errorMessage: string
}

export interface HistoricalBarsQuery {
  code: string
  period: '1d' | '5m'
  start_date: string
  end_date: string
  time?: string
  before?: string
  page_days?: number
  online_fill?: boolean
}

export interface HistoricalSnapshotQuery {
  action?: string; date?: string; to_date?: string; time?: string; comparison_mode?: string
  group?: string; limit?: number; cursor?: string; transition?: string[]
}
export interface DatasetChanged {
  dataset: string
  subject?: string
  date?: string
  params?: string
  layer: string
  status: string
  asOf?: string
  fetchedAt?: string
  version: number
}

export interface Backend extends ChatBindings {
  kind: 'wails' | 'mock'
  /** 开发样板回放的是已归档的分时行情，来源仍由各路接口给出。 */
  minuteArchive?: {date: string; capturedAt: string}
  Greet(code: string): Promise<StockInfo>
  GetFollowList(groupId: number): Promise<FollowedStock[] | null>
  /** 批量实时行情（一次请求覆盖整张自选） */
  GetWatchQuotes(codes: string[]): Promise<WatchQuote[]>
  /** 该代码的实时行情实际走哪个数据商（腾讯/新浪），与后端取数同一处分流；空串＝不分流（合约） */
  QuoteProvider(code: string): Promise<string>
  /** A 股交易时段（含集合竞价）；旧宿主只有这条布尔绑定，轮询快慢据此切换 */
  IsTradingTime(): Promise<boolean>
  /** A 股交易阶段（closed / pre_open / continuous）；旧 exe 没有这条绑定 */
  TradingPhase?(): Promise<string>
  /** 日K（多源回退）：klt 101=日线；adjust qfq/hfq/none */
  GetStockKLineWithFallback(code: string, name: string, klt: string, limit: number, adjust: string): Promise<KLineSourceResult | null>
  /** 沪深北个股和交易所指数的在线日线。旧宿主及样板沿用通用绑定。 */
  GetStockDailyKLineWithActivity?(code: string, name: string, limit: number, adjust: string): Promise<KLineSourceResult | null>
  GetStockKLineHistoryPage?(code: string, name: string, klt: string, limit: number, adjust: string, pivot: string, provider: string): Promise<KLineSourceResult | null>
  onDailyKlineUpdate?(cb: (event: DailyKlineUpdate) => void): () => void
  onDatasetChanged?(cb: (event: DatasetChanged) => void): () => void
  /** 板块日K（东财 secid，如 90.BK0475） */
  GetStockEastMoneyKLine(secid: string, name: string, klt: string, limit: number): Promise<KLineBar[] | null>
  /** 当日分时（东财 trends2）：个股/指数/板块同一入口，secid 规则同日K */
  GetGlobalIndexTrend(stockCode: string): Promise<GlobalIndexTrendResult | null>
  /** 当日分时（通达信标准协议）：东财取不到时的个股回退 */
  GetTdxMinuteTimeData(stockCode: string): Promise<TdxMinuteTimeDataBundle | null>
  /** 大盘温度：五个指数当日分时 + 两市成交额今日/上一交易日累计（东财 trends2） */
  GetMarketTrend(): Promise<MarketTrend>
  /** 涨跌分布：全市场快照逐行算出的涨跌家数、涨跌停、11 档与中位数 */
  GetMarketOverview(): Promise<MarketOverview>
  /** 涨跌分布历史：只读本地复盘批次，不采集、不回写；没有记录就不补 0 */
  GetBreadthHistory(days: number): Promise<BreadthHistory>
  /** 指标带（R-WB-205/206）：11 项核心指标的今日值与前一交易日基准（prev_close / prev_same_time）。
   *  asOf 为空取当前时刻；时点由 Go 按交易日历对齐，前端不自己推。 */
  GetPrevMetrics(asOf: string): Promise<PrevMetricsWire>
  GetMarketTempMetrics(): Promise<PrevMetricsWire>
  GetSentimentMetrics(): Promise<PrevMetricsWire>
  GetBreadthMetrics(): Promise<PrevMetricsWire>
  /** 池子快照（东财涨停/炸板/跌停/昨涨停四池 + 同花顺原因）；date 为空取最近交易日。60 秒缓存 */
  GetPoolSnapshot(date: string): Promise<PoolSnapshot>
  /** 连板天梯：近 days 个交易日（1–15，默认 10）的涨停池按连板数分组，最新在前。5 分钟缓存 */
  GetLadderHistory(days: number): Promise<LadderHistory>
  /** 池子命名筛选清单（R-WB-205/206 FR-04）：预设、可过滤字段、运算符与题材分组规则 */
  GetPoolScreenPresets(): Promise<PoolScreenPresets>
  /** 一次命名筛选：预设或显式过滤条件，返回命中行、基数、条件回执与时点 */
  ScreenPool(q: ScreenQueryWire): Promise<ScreenResultWire>
  /** 全市场榜单：按指标排序取前 N（进程内全市场快照，多组件共用一轮行情） */
  GetMarketRank(req: MarketRankRequest): Promise<MarketRankResult>
  /** 板块排行/资金：行业或概念的实时快照，按涨幅（change）或主力净额（main）排序 */
  GetBoardRank(boardType: string, sortBy: string, asc: boolean, limit: number): Promise<BoardRankResult>
  /** 板块字典：东财行业（m:90+t:2）的 code/name */
  GetAllBKCodes(): Promise<BKCode[]>
  /** 板块字典：东财概念（m:90+t:3）的 code/name */
  GetAllConceptCodes(): Promise<BKCode[]>
  /** 板块/概念的成分股数据包（BK 代码，行业与概念通用）：C06 外壳 + source_total/fetched/failed_pages，
   *  状态来自翻页抓取本身（C10）。旧绑定 GetBKConstituentStocks 已由本包取代（2026-11-10）。 */
  GetBKConstituentsPacket(bkCode: string): Promise<BKConstituentsPacket>
  /** 财联社板块异动时间线；date 为空取当日 */
  GetSectorAnchors(date: string): Promise<SectorAnchor[]>
  /** 板块上下文看板：头部行情、分时与资金、近 15 日、成分股与涨停原因、板块异动，一次取齐；旧 exe 没有这条绑定 */
  GetBoardContext?(code: string, name: string): Promise<BoardContextWire>
  /** 一组股票的当日分时价（同组分时小图），一次最多 40 只；旧 exe 没有这条绑定 */
  GetMinuteSparks?(codes: string[]): Promise<MinuteSparksWire>
  /** 盘中脉搏：今天与前一交易日的 5 分钟广度/四池留存；旧 exe 没有这条绑定 */
  GetIntradayPulse?(): Promise<IntradayPulseWire>
  /** 板块资金线族：今天资金快照里流入、流出前 top 的板块主力累计（5 分钟对齐）；旧 exe 没有这条绑定 */
  GetBoardFlowLines?(kind: string, top: number): Promise<BoardFlowLinesWire>
  /** 行业板块目录（层级/父/家数）；旧 exe 没有这条绑定，调用方按「目录不可用」处理，不当作没有层级 */
  GetBoardTaxonomy?(code: string): Promise<BoardTaxonomyResult>
  /** 快讯列表（按 source 过滤：财联社电报 / 新浪财经 / 外媒）；只读库，不触发抓取 */
  GetTelegraphList(source: string): Promise<Telegraph[] | null>
  /** 快讯列表 + 顺带抓一轮；Go 侧把真正抓取压到 60 秒一次，期间只重新读库（复盘版列头刷新用的就是这条） */
  ReFleshTelegraphList(source: string): Promise<Telegraph[] | null>
  /** 市场热度/两市成交额/涨跌与涨跌停家数（财联社） */
  GetMarketEmotion(): Promise<MarketEmotion | null>
  /** A 股主要指数行情（财联社首页）；change 是小数 */
  GetIndexQuotes(): Promise<IndexQuoteItem[] | null>
  /** 全球主要股指（腾讯 indexRankDetail2）；返回按区域分组的原始 map */
  GlobalStockIndexes(): Promise<GlobalIndexes | null>
  /** 东财龙虎榜：某一交易日全部上榜记录（date 为空取最近交易日）。HTTP 失败时 Go 也返回空数组（无错误通道） */
  LongTigerRank(date: string): Promise<LongTigerRankData[] | null>
  /** 个股某交易日的买五/卖五席位（含机构/游资识别）；没上榜与拉取失败都返回空列表 */
  GetLhbSeatDetail(stockCode: string, date: string): Promise<LhbSeatDetailData | null>
  /** 当日龙虎榜按游资/机构聚合的动向（Go 侧缓存 10 分钟，首次约几秒） */
  GetLhbDailySummary(date: string): Promise<LhbDailySummary | null>
  /** 公司公告（东财 np-anotice-stock，按股票代码；多只可逗号拼接）。与 `wb_notices` 同一绑定 */
  StockNotice(code: string): Promise<NoticeRaw[] | null>
  /** 个股研报（东财 reportapi，近 7 日）。与 `wb_research_reports` 同一绑定 */
  StockResearchReport(code: string): Promise<ResearchRaw[] | null>
  /** 本地交易日志分页（只读）。与 `wb_trading_records` 同一绑定 */
  GetTradingRecordList(query: TradingRecordQuery): Promise<TradingRecordPageWire | null>
  /** 本地交易统计（含估值覆盖范围）。与 `wb_trading_records` 的 statistics 同一绑定 */
  GetTradingRecordStatistics(): Promise<TradingRecordStatisticsWire | null>
  Follow(code: string): Promise<string>
  UnFollow(code: string): Promise<string>
  /** 按名称/代码/拼音模糊查股票与指数（批量加自选认名称用） */
  GetStockList(key: string): Promise<StockBasic[]>
  /** 自选分组（Go 的 stock_groups，按 sort 升序） */
  GetGroupList(): Promise<Group[]>
  /** 全部「分组-股票」归属记录；一只股票可在多个组 */
  GetAllGroupStocks(): Promise<GroupStock[]>
  /** 新建分组：Go 只用 name/sort（ID 由库生成）；返回「添加成功/添加失败」 */
  AddGroup(group: {name: string; sort: number}): Promise<string>
  /** 把股票加入分组；返回「添加成功/添加失败」 */
  AddStockGroup(groupId: number, stockCode: string): Promise<string>
  /** 从分组移出股票（不动自选本身）；返回「移除成功/移除失败」 */
  RemoveStockGroup(code: string, name: string, groupId: number): Promise<string>
  /** 删除分组（组内归属一并删除，股票保留在自选）；返回「移除成功/移除失败」 */
  RemoveGroup(groupId: number): Promise<string>
  GetAiConfigsMasked(): Promise<AiConfigView[]>
  SaveAiConfig(input: AiConfigInput): Promise<AiConfigView>
  DeleteAiConfig(id: number): Promise<void>
  TestAiConfig(input: AiConfigInput): Promise<AiConfigTest>
  /** 探测模型的上限（Go 的 FetchAiModelInfo）；旧 exe 没有这条绑定。只回给调用方，不落库。 */
  FetchAiModelInfo?(baseUrl: string, apiKey: string, modelName: string, extraHeaders: string): Promise<AiModelInfo | null>
  ReadHistoricalBars?(input: HistoricalBarsQuery): Promise<string>
  ReadHistoricalSnapshot?(input: HistoricalSnapshotQuery): Promise<string>
  GetAgentCapabilities?(): Promise<AgentCapabilities>
  InspectAgentMCP?(name: string): Promise<AgentMCPInspection>
  OpenAgentResource?(kind: string, index: number): Promise<void>
  ChatStream?(id: string, aiConfigId: number, system: string, history: ChatTurn[]): Promise<void>
  // —— 会话（R-WB-153）——
  // Go 侧已交付（app.go 的 List/Get/Save/Rename/SetPinned/Delete），旧宿主没有这几条绑定：
  // 缺失时按「本次运行没有会话库」处理（ai/session.ts 用内存顶替界面，并当场写明），不假装存了。
  /** 会话列表：keyword 非空做标题/正文模糊搜；limit <= 0 时 Go 默认 10 条。置顶在前、其余按更新时间倒序。 */
  ListAiAssistantSessions?(keyword: string, limit: number): Promise<AiSessionMeta[] | null>
  /** 按 id 取回消息；sessionId 为空时 Go 返回最新一条。库翻不到时消息为空数组。 */
  GetAiAssistantSession?(sessionId: string): Promise<AiSessionResp | null>
  /** 整份覆盖写一个会话（空数组不落库）；Go 只写 messages 与 updated_at，不改标题与置顶。 */
  SaveAiAssistantSession?(sessionId: string, messages: AiSessionMessage[]): Promise<void>
  /** 写自定义标题（超过 40 字由 Go 截断；空串＝清除自定义，回退正文派生标题）。 */
  RenameAiAssistantSession?(sessionId: string, title: string): Promise<void>
  SetAiAssistantSessionPinned?(sessionId: string, pinned: boolean): Promise<void>
  /** 删除会话及其对话记忆；Go 会先中断该会话正在进行的运行。 */
  DeleteAiAssistantSession?(sessionId: string): Promise<void>
  /** 订阅桌面界面 MCP 执行请求（mcp:ui:exec）；旧宿主无事件时退化为空订阅。 */
  OnMCPUIExec?(cb: (req: MCPUIExecRequest) => void): () => void
  /** 将前端 execute(commandId, params, 'ai') 的结果回传给桌面命名管道桥。 */
  CompleteMCPUIExec?(callId: string, resultJSON: string, errMsg: string): Promise<void>
  /** 查询当前统一 MCP 启动器与界面管道桥状态。 */
  GetMCPConfigStatus?(): Promise<DesktopMCPStatusWire>
  /** 订阅 ACP 权限请求事件（acp:permission）。 */
  OnACPPermission?(cb: (req: ACPPermissionPromptEvent) => void): () => void
  /** 回传用户对 ACP 权限请求的决策（allow_once / reject / cancel）。 */
  RespondACPPermission?(requestId: string, choice: string, optionId: string): Promise<boolean>
  // 复盘工作流（app_workflow.go 10 个方法）：旧 exe 没有就是 undefined，页面按「宿主未接入」显示
  ListWorkflows?(): Promise<WorkflowWire[] | null>
  SaveWorkflow?(definition: WorkflowWire): Promise<void>
  RunWorkflow?(req: WorkflowRunRequestWire): Promise<WorkflowRunWire>
  RunWorkflowBranch?(req: WorkflowRunBranchRequestWire): Promise<WorkflowRunWire>
  CancelWorkflowRun?(runId: string): Promise<boolean>
  GetWorkflowRun?(runId: string): Promise<WorkflowRunWire>
  SolidifyScriptNode?(req: WorkflowSolidifyRequestWire): Promise<WorkflowSolidifyResultWire>
  ListTimelineEvents?(day: string): Promise<TimelineEventWire[] | null>
  AppendTimelineNote?(note: TimelineNoteWire): Promise<TimelineEventWire>
  GetDailyReviewDoc?(day: string): Promise<string>
  /** 订阅 workflow:run（运行快照，逐节点状态以此为准）。 */
  OnWorkflowRun?(cb: (run: WorkflowRunWire) => void): () => void
  /** 订阅 workflow:timeline（新增实况轴事件；落盘的 timeline 才是真值）。 */
  OnWorkflowTimeline?(cb: (event: TimelineEventWire) => void): () => void
  // ACP（app_acp.go 6 个方法；RespondACPPermission 见上）
  ListACPAgents?(): Promise<ACPAgentDeclarationWire[] | null>
  ProbeACPAgents?(): Promise<ACPAgentProbeWire[] | null>
  /** 一轮 ACP 对话；流式事件走 ai:chat（OnAiChat）。 */
  ACPChatStream?(turnId: string, sessionId: string, agentId: string, launch: ACPLaunchSpecWire, prompt: string): Promise<void>
  CancelACPChat?(sessionId: string): Promise<void>
  CloseACPSession?(sessionId: string): Promise<void>
  /** 订阅对话事件；返回取消订阅。 */
  OnAiChat(cb: (e: AiChatEvent) => void): () => void
  /** 计划批准闸（ai:plan，R-WB-155）：闸关着（GO_STOCK_PLAN_GATE）时没有事件，订阅了也只是不响。 */
  OnAiPlan?(cb: (e: AiPlanEvent) => void): () => void
  /** 对一份计划做决定；返回决定后的挂起记录（approved/rejected/canceled），失败 reject。 */
  PlanGateDecide?(runID: string, decision: string, steps: string[], note: string): Promise<PlanGateRecord>
  /** 本会话当前待批准/已批准的计划：Go 是 (record, bool)，各版本打包形状不同，调用方统一用 planGateModel.parseStatusResult 归一。 */
  PlanGateStatus?(sessionID: string): Promise<unknown>
  /** 订阅助手一轮的起止（wb:turn）；返回取消订阅。老 exe 没有这条事件时退化为空订阅。 */
  OnWorkbenchTurn(cb: (e: WorkbenchTurnEvent) => void): () => void
  /** 一键报问题（工具收拢 T7）：把一份 JSON 交 Go 写进数据目录 agent-feedback/，并截一张窗口图；返回 JSON 文件名。
   *  老 exe 没有这条绑定；没有时调用方如实提示未写入，不假装成功。 */
  ReportUiIssue?(payload: string): Promise<string>
  GetMarketProviderKeys?(): Promise<MarketProviderKeyStatus[]>
  SaveMarketProviderKey?(provider: string, apiKey: string): Promise<MarketProviderKeySaveResult>
  ClearMarketProviderKey?(provider: string): Promise<MarketProviderKeySaveResult>
  BatchAddToWatchlistGroup?(req: BatchWatchlistRequestWire): Promise<BatchWatchlistResultWire>
  BatchUndoWatchlistAdd?(req: BatchWatchlistUndoRequestWire): Promise<string>
  GetScreenerCatalog?(): Promise<ScreenerCatalogWire>
  ValidateScreenSpecDraft?(spec: ScreenSpecWire): Promise<ScreenSpecDraftValidationWire>
  ProposeScreenDraft?(aiConfigID: number, query: string, currentSpec: ScreenSpecWire): Promise<ScreenDraftProposalWire>
  RunStockScreener?(spec: ScreenSpecWire): Promise<ScreenerResultWire>
  StudyStockScreener?(req: ScreenerStudyRequestWire): Promise<StudyResultWire>
  ListCustomIndicators?(): Promise<CustomIndicatorSpecWire[]>
  SaveCustomIndicator?(spec: CustomIndicatorSpecWire): Promise<CustomIndicatorSpecWire>
  DeleteCustomIndicator?(id: string): Promise<void>
  ValidateCustomIndicatorDraft?(rawFormula: string, spec: CustomIndicatorSpecWire): Promise<CustomIndicatorDraftResultWire>
  EvalCustomIndicators?(req: EvalCustomIndicatorsRequestWire): Promise<EvalCustomIndicatorResultWire[]>
  ListDynamicBoards?(): Promise<ScreenSpecWire[]>
  SaveDynamicBoard?(spec: ScreenSpecWire): Promise<ScreenSpecWire>
  DeleteDynamicBoard?(id: string): Promise<void>
  EvaluateDynamicBoardSummaries?(): Promise<DynamicBoardSummaryWire[]>
  GetDynamicBoardState?(boardID: string): Promise<DynamicBoardStateWire>
  ListDynamicBoardEvents?(boardID: string, limit: number): Promise<DynamicBoardEventWire[]>
  RunDynamicBoardTick?(): Promise<DynamicBoardTickReportWire>
  OnDynamicBoardUpdate?(cb: (payload: DynamicBoardUpdateEventWire) => void): () => void
  /** 行业资金排名（新浪 MoneyFlow.ssl_bkzj_bk）：fenlei 固定 '0'，sort = avg_changeratio|netamount */
  GetIndustryMoneyRankSina(fenlei: string, sort: string): Promise<FundFlowSinaRow[]>
  /** 个股资金排名（新浪）：sort = netamount|ratioamount|r0_net|r3_net */
  GetMoneyRankSina(sort: string): Promise<FundFlowSinaRow[]>
  /** 某日各行业板块的最新快照（按主力净流入降序，最多 topN 条）；库里没有那天就是空数组 */
  GetBKFundFlowTopListByDate(date: string, topN: number): Promise<BKFundFlow[]>
  /** 某行业板块某日的当日分时净流入序列 */
  GetBKFundFlowListByDate(code: string, date: string): Promise<BKFundFlowPoint[]>
  /** 概念板块的当日最新快照（同行业口径） */
  GetConceptFundFlowTopListByDate(date: string, topN: number): Promise<BKFundFlow[]>
  /** 概念板块某日的当日分时净流入序列 */
  GetConceptFundFlowListByDate(code: string, date: string): Promise<BKFundFlowPoint[]>
  /** 基金关注表（分页 + 关键词；Go 每页顺带抓一轮净值/估值，所以 60 秒一取） */
  GetFollowedFundPaged(pageIndex: number, pageSize: number, keyword: string): Promise<FollowedFundPagedResult>
  /** 基金排行：marketType kf(场外)/fb(场内)，fundType all|gp|hh|zq|zs|qdii|fof 或 ct|etf|lof，sortField 如 jnzf */
  GetFundRanking(marketType: string, fundType: string, sortField: string, sortOrder: string, pageIndex: number, pageSize: number): Promise<FundRankingResult>
  /** 关注一只基金（写 Go 的 followed_fund，与复盘版同一张表）；返回「关注成功 / 基金信息不存在或获取失败」 */
  FollowFund(fundCode: string): Promise<string>
  /** 取消关注；返回「取消关注成功 / 基金信息不存在」 */
  UnFollowFund(fundCode: string): Promise<string>
  /** 基金十大持仓（占净资产比例，百分数）；Go 侧失败也回空数组 */
  GetFundTop10Holdings(fundCode: string): Promise<FundHoldingStock[]>
  /** 历史净值（pageSize 条，降序）；场内基金取收盘价口径 */
  GetFundHistoryNetValue(fundCode: string, pageSize: number, startDate: string, endDate: string): Promise<FundHistoryNetValue[]>
  /** 净值 K 线：klt 101=日、102=周、103=月；场内为真实开高低收，场外开高低收全等于净值 */
  GetFundKLine(fundCode: string, klt: string, limit: number): Promise<KLineSourceResult | null>
  /** 按代码/名称/拼音搜基金（关注用） */
  SearchFundCodes(keyword: string): Promise<FundSearchItem[]>
  /** 盘口异动（东财 getAllStockChanges）：changeTypes 空数组＝取全部；请求失败 Go 回 null，调用方按「本次未更新」 */
  GetStockChanges(changeTypes: number[], pageIndex: number, pageSize: number): Promise<StockChangesResult | null>
  /** 异动历史（本地库）：分页 + 代码/名称/类型/日期过滤。Go 出错回零值（page=0），与「真的没有记录」分开 */
  GetStockChangeHistory(query: StockChangeHistoryQuery): Promise<StockChangeHistoryPage>
  /** 涨停梯队（东财涨停热度的第三方镜像）：date 为 YYYY-MM-DD，limit = 取多少个热门板块 */
  GetUplimitHot(date: string, limit: number): Promise<UplimitHotResult | null>
  // —— 每日复盘 / 盘前策略（迁移序 17）——
  /** 手动生成每日复盘：Go 立刻回一句「复盘报告生成中，完成后将自动展示」，真正生成在后台协程；
   *  正文经 dailyReviewProgress 事件流出、dailyReviewGenerated 收尾。aiConfigId/sysPromptId 传 0＝默认配置/内置提示词 */
  ReadPolicyNewsArchive?(query: PolicyQuery): Promise<string>
  ReadDataCoverage?(): Promise<string>
  ReadFuturesCoverage?(): Promise<string>
  ReadFuturesDaily?(code: string): Promise<string>
  ReadFuturesHistory?(query: FuturesHistoryQuery): Promise<string>
  ReadReviewContext?(kind: string, date: string): Promise<ReviewContext>
  GenerateReview?(kind: string, date: string, aiConfigId: number, expectedDigest: string): Promise<string>
  /** 立即生成当日复盘 / 盘前策略（Go app.go 有这两个方法；旧 exe 可能没有） */
  GenerateDailyReviewNow?(date: string): Promise<string>
  GenerateMorningStrategyNow?(date: string): Promise<string>
  CancelReview?(kind: string, date: string): Promise<void>
  /** 按日取复盘：没有这天的记录时 Go 回 null（与「生成过但正文为空」分开） */
  GetDailyReviewByDate(date: string): Promise<DailyReviewRecord | null>
  /** 复盘历史（review_date DESC；列表不带正文） */
  GetDailyReviewList(page: number, pageSize: number): Promise<DailyReviewPage | null>
  /** 删除一条复盘；Go 只回中文结果（删除成功 / 删除失败：…），没有错误通道 */
  DeleteDailyReview(id: number): Promise<string>
  /** 判断卡与次日对账（STAGE4）：冻结/丢弃只经用户点击这两条绑定；候选列出与按日对照读。
   *  旧 exe 没有这几条，缺了就整个不挂，调用方按「本次未更新」处理。 */
  FreezeJudgmentCard?(candidateId: string): Promise<JudgmentRecordWire>
  DiscardJudgmentCard?(candidateId: string): Promise<void>
  ListJudgmentCards?(sessionId: string, status: string): Promise<JudgmentCandidateWire[] | null>
  GetJudgmentReview?(date: string): Promise<JudgmentReviewWire | null>
  /** 冻结前微调候选卡（只有候选状态可改）；旧 exe 没有这条时卡片明说不能微调 */
  UpdateJudgmentCard?(edit: JudgmentEditWire): Promise<JudgmentCandidateWire | null>
  /** 手动生成盘前策略（同上，事件为 morningStrategyProgress/Generated） */
  GetMorningStrategyByDate(date: string): Promise<MorningStrategyRecord | null>
  GetMorningStrategyList(page: number, pageSize: number): Promise<MorningStrategyPage | null>
  DeleteMorningStrategy(id: number): Promise<string>
  /** 订阅复盘流式增量；返回取消订阅。 */
  OnDailyReviewProgress(cb: (e: ReviewProgressEvent) => void): () => void
  /** 订阅复盘生成结束；返回取消订阅。 */
  OnDailyReviewGenerated(cb: (e: ReviewGeneratedEvent) => void): () => void
  OnMorningStrategyProgress(cb: (e: ReviewProgressEvent) => void): () => void
  OnMorningStrategyGenerated(cb: (e: ReviewGeneratedEvent) => void): () => void
}

interface WailsApp extends ChatBindings {
  Greet(code: string): Promise<StockInfo>
  GetFollowList(groupId: number): Promise<FollowedStock[] | null>
  /** 批量实时行情（一次请求覆盖整张自选） */
  GetWatchQuotes(codes: string[]): Promise<WatchQuote[]>
  /** 该代码的实时行情实际走哪个数据商（腾讯/新浪），与后端取数同一处分流；空串＝不分流（合约） */
  QuoteProvider(code: string): Promise<string>
  /** A 股交易时段（含集合竞价）；旧宿主只有这条布尔绑定，轮询快慢据此切换 */
  IsTradingTime(): Promise<boolean>
  /** A 股交易阶段（closed / pre_open / continuous）；旧 exe 没有这条绑定 */
  TradingPhase?(): Promise<string>
  /** 日K（多源回退）：klt 101=日线；adjust qfq/hfq/none */
  GetStockKLineWithFallback(code: string, name: string, klt: string, limit: number, adjust: string): Promise<KLineSourceResult | null>
  GetStockDailyKLineWithActivity?(code: string, name: string, limit: number, adjust: string): Promise<KLineSourceResult | null>
  GetStockKLineHistoryPage?(code: string, name: string, klt: string, limit: number, adjust: string, pivot: string, provider: string): Promise<KLineSourceResult | null>
  /** 板块日K（东财 secid，如 90.BK0475） */
  GetStockEastMoneyKLine(secid: string, name: string, klt: string, limit: number): Promise<KLineBar[] | null>
  GetGlobalIndexTrend(stockCode: string): Promise<GlobalIndexTrendResult | null>
  GetTdxMinuteTimeData(stockCode: string): Promise<TdxMinuteTimeDataBundle | null>
  GetMarketTrend(): Promise<MarketTrend>
  GetMarketOverview(): Promise<MarketOverview>
  GetBreadthHistory(days: number): Promise<BreadthHistory>
  /** 指标带；旧 exe 没有这条绑定，调用方按「本次未更新」处理 */
  GetPrevMetrics?(asOf: string): Promise<PrevMetricsWire>
  GetMarketTempMetrics(): Promise<PrevMetricsWire>
  GetSentimentMetrics?(): Promise<PrevMetricsWire>
  GetBreadthMetrics?(): Promise<PrevMetricsWire>
  /** 池子快照；旧 exe 没有这条绑定，调用方按「本次未更新」处理 */
  GetPoolSnapshot?(date: string): Promise<PoolSnapshot>
  /** 连板天梯；旧 exe 没有这条绑定 */
  GetLadderHistory?(days: number): Promise<LadderHistory>
  /** 池子命名筛选清单；旧 exe 没有这条绑定 */
  GetPoolScreenPresets?(): Promise<PoolScreenPresets>
  /** 池子命名筛选；旧 exe 没有这条绑定 */
  ScreenPool?(q: ScreenQueryWire): Promise<ScreenResultWire>
  GetMarketRank(req: MarketRankRequest): Promise<MarketRankResult>
  GetBoardRank(boardType: string, sortBy: string, asc: boolean, limit: number): Promise<BoardRankResult>
  GetAllBKCodes(): Promise<BKCode[]>
  GetAllConceptCodes(): Promise<BKCode[]>
  /** 旧 exe 没有这条绑定：调用方报「当前后端还没有 GetBKConstituentsPacket」，不拿行数推断状态 */
  GetBKConstituentsPacket?(bkCode: string): Promise<BKConstituentsPacket>
  GetSectorAnchors(date: string): Promise<SectorAnchor[]>
  GetBoardContext?(code: string, name: string): Promise<BoardContextWire>
  GetIntradayPulse?(): Promise<IntradayPulseWire>
  GetBoardFlowLines?(kind: string, top: number): Promise<BoardFlowLinesWire>
  GetMinuteSparks?(codes: string[]): Promise<MinuteSparksWire>
  /** 行业板块目录（层级/父/家数）；旧 exe 没有这条绑定，调用方按「目录不可用」处理，不当作没有层级 */
  GetBoardTaxonomy?(code: string): Promise<BoardTaxonomyResult>
  GetTelegraphList(source: string): Promise<Telegraph[] | null>
  ReFleshTelegraphList(source: string): Promise<Telegraph[] | null>
  GetMarketEmotion(): Promise<MarketEmotion | null>
  GetIndexQuotes(): Promise<IndexQuoteItem[] | null>
  GlobalStockIndexes(): Promise<GlobalIndexes | null>
  LongTigerRank(date: string): Promise<LongTigerRankData[] | null>
  GetLhbSeatDetail(stockCode: string, date: string): Promise<LhbSeatDetailData | null>
  GetLhbDailySummary(date: string): Promise<LhbDailySummary | null>
  /** 老绑定，旧 exe 也有；缺了按「本次未更新」报错 */
  StockNotice?(code: string): Promise<NoticeRaw[] | null>
  StockResearchReport?(code: string): Promise<ResearchRaw[] | null>
  GetTradingRecordList?(query: TradingRecordQuery): Promise<TradingRecordPageWire | null>
  GetTradingRecordStatistics?(): Promise<TradingRecordStatisticsWire | null>
  Follow(code: string): Promise<string>
  UnFollow(code: string): Promise<string>
  GetStockList(key: string): Promise<StockBasic[]>
  GetGroupList(): Promise<Group[]>
  GetAllGroupStocks(): Promise<GroupStock[]>
  AddGroup(group: {name: string; sort: number}): Promise<string>
  AddStockGroup(groupId: number, stockCode: string): Promise<string>
  RemoveStockGroup(code: string, name: string, groupId: number): Promise<string>
  RemoveGroup(groupId: number): Promise<string>
  GetAiConfigsMasked(): Promise<AiConfigView[]>
  SaveAiConfig(input: AiConfigInput): Promise<AiConfigView>
  DeleteAiConfig(id: number): Promise<void>
  TestAiConfig(input: AiConfigInput): Promise<AiConfigTest>
  /** 旧 exe 没有这条绑定 */
  FetchAiModelInfo?(baseUrl: string, apiKey: string, modelName: string, extraHeaders: string): Promise<AiModelInfo | null>
  ReadHistoricalBars?(input: HistoricalBarsQuery): Promise<string>
  ReadHistoricalSnapshot?(input: HistoricalSnapshotQuery): Promise<string>
  GetAgentCapabilities?(): Promise<AgentCapabilities>
  InspectAgentMCP?(name: string): Promise<AgentMCPInspection>
  OpenAgentResource?(kind: string, index: number): Promise<void>
  ChatStream?(id: string, aiConfigId: number, system: string, history: ChatTurn[]): Promise<void>
  /** 计划批准闸（R-WB-155）：旧 exe 没有这两条绑定（闸也没开），调用方按「没有闸」处理 */
  PlanGateDecide?(runID: string, decision: string, steps: string[], note: string): Promise<PlanGateRecord>
  PlanGateStatus?(sessionID: string): Promise<unknown>
  // 会话（R-WB-153）：Go 主线已交付；旧 exe 上可能还没有这几条绑定
  ListAiAssistantSessions?(keyword: string, limit: number): Promise<AiSessionMeta[] | null>
  GetAiAssistantSession?(sessionId: string): Promise<AiSessionResp | null>
  SaveAiAssistantSession?(sessionId: string, messages: AiSessionMessage[]): Promise<void>
  RenameAiAssistantSession?(sessionId: string, title: string): Promise<void>
  SetAiAssistantSessionPinned?(sessionId: string, pinned: boolean): Promise<void>
  DeleteAiAssistantSession?(sessionId: string): Promise<void>
  /** 一键报问题（工具收拢 T7）；旧 exe 没有 */
  ReportUiIssue?(payload: string): Promise<string>
  CompleteMCPUIExec?(callId: string, resultJSON: string, errMsg: string): Promise<void>
  GetMCPConfigStatus?(): Promise<DesktopMCPStatusWire>
  RespondACPPermission?(requestId: string, choice: string, optionId: string): Promise<boolean>
  ListWorkflows?(): Promise<WorkflowWire[] | null>
  SaveWorkflow?(definition: WorkflowWire): Promise<void>
  RunWorkflow?(req: WorkflowRunRequestWire): Promise<WorkflowRunWire>
  RunWorkflowBranch?(req: WorkflowRunBranchRequestWire): Promise<WorkflowRunWire>
  CancelWorkflowRun?(runId: string): Promise<boolean>
  GetWorkflowRun?(runId: string): Promise<WorkflowRunWire>
  SolidifyScriptNode?(req: WorkflowSolidifyRequestWire): Promise<WorkflowSolidifyResultWire>
  ListTimelineEvents?(day: string): Promise<TimelineEventWire[] | null>
  AppendTimelineNote?(note: TimelineNoteWire): Promise<TimelineEventWire>
  GetDailyReviewDoc?(day: string): Promise<string>
  ListACPAgents?(): Promise<ACPAgentDeclarationWire[] | null>
  ProbeACPAgents?(): Promise<ACPAgentProbeWire[] | null>
  ACPChatStream?(turnId: string, sessionId: string, agentId: string, launch: ACPLaunchSpecWire, prompt: string): Promise<void>
  CancelACPChat?(sessionId: string): Promise<void>
  CloseACPSession?(sessionId: string): Promise<void>
  GetMarketProviderKeys?(): Promise<MarketProviderKeyStatus[]>
  SaveMarketProviderKey?(provider: string, apiKey: string): Promise<MarketProviderKeySaveResult>
  ClearMarketProviderKey?(provider: string): Promise<MarketProviderKeySaveResult>
  BatchAddToWatchlistGroup?(req: BatchWatchlistRequestWire): Promise<BatchWatchlistResultWire>
  BatchUndoWatchlistAdd?(req: BatchWatchlistUndoRequestWire): Promise<string>
  GetScreenerCatalog?(): Promise<ScreenerCatalogWire>
  ValidateScreenSpecDraft?(spec: ScreenSpecWire): Promise<ScreenSpecDraftValidationWire>
  ProposeScreenDraft?(aiConfigID: number, query: string, currentSpec: ScreenSpecWire): Promise<ScreenDraftProposalWire>
  RunStockScreener?(spec: ScreenSpecWire): Promise<ScreenerResultWire>
  StudyStockScreener?(req: ScreenerStudyRequestWire): Promise<StudyResultWire>
  ListCustomIndicators?(): Promise<CustomIndicatorSpecWire[]>
  SaveCustomIndicator?(spec: CustomIndicatorSpecWire): Promise<CustomIndicatorSpecWire>
  DeleteCustomIndicator?(id: string): Promise<void>
  ValidateCustomIndicatorDraft?(rawFormula: string, spec: CustomIndicatorSpecWire): Promise<CustomIndicatorDraftResultWire>
  EvalCustomIndicators?(req: EvalCustomIndicatorsRequestWire): Promise<EvalCustomIndicatorResultWire[]>
  ListDynamicBoards?(): Promise<ScreenSpecWire[]>
  SaveDynamicBoard?(spec: ScreenSpecWire): Promise<ScreenSpecWire>
  DeleteDynamicBoard?(id: string): Promise<void>
  EvaluateDynamicBoardSummaries?(): Promise<DynamicBoardSummaryWire[]>
  GetDynamicBoardState?(boardID: string): Promise<DynamicBoardStateWire>
  ListDynamicBoardEvents?(boardID: string, limit: number): Promise<DynamicBoardEventWire[]>
  RunDynamicBoardTick?(): Promise<DynamicBoardTickReportWire>
  OnDynamicBoardUpdate?(cb: (payload: DynamicBoardUpdateEventWire) => void): () => void
  /** 资金流向/基金这批绑定（迁移序 15/20）：旧 exe 没有，调用方按「本次未更新」处理 */
  GetIndustryMoneyRankSina?(fenlei: string, sort: string): Promise<FundFlowSinaRow[]>
  GetMoneyRankSina?(sort: string): Promise<FundFlowSinaRow[]>
  GetBKFundFlowTopListByDate?(date: string, topN: number): Promise<BKFundFlow[]>
  GetBKFundFlowListByDate?(code: string, date: string): Promise<BKFundFlowPoint[]>
  GetConceptFundFlowTopListByDate?(date: string, topN: number): Promise<BKFundFlow[]>
  GetConceptFundFlowListByDate?(code: string, date: string): Promise<BKFundFlowPoint[]>
  GetFollowedFundPaged?(pageIndex: number, pageSize: number, keyword: string): Promise<FollowedFundPagedResult>
  GetFundRanking?(marketType: string, fundType: string, sortField: string, sortOrder: string, pageIndex: number, pageSize: number): Promise<FundRankingResult>
  FollowFund?(fundCode: string): Promise<string>
  UnFollowFund?(fundCode: string): Promise<string>
  GetFundTop10Holdings?(fundCode: string): Promise<FundHoldingStock[]>
  GetFundHistoryNetValue?(fundCode: string, pageSize: number, startDate: string, endDate: string): Promise<FundHistoryNetValue[]>
  GetFundKLine?(fundCode: string, klt: string, limit: number): Promise<KLineSourceResult | null>
  SearchFundCodes?(keyword: string): Promise<FundSearchItem[]>
  /** 异动监控 / 涨停梯队（迁移序 16）：老 exe 没有，调用方按「本次未更新」处理 */
  GetStockChanges?(changeTypes: number[], pageIndex: number, pageSize: number): Promise<StockChangesResult | null>
  GetStockChangeHistory?(query: StockChangeHistoryQuery): Promise<StockChangeHistoryPage>
  GetUplimitHot?(date: string, limit: number): Promise<UplimitHotResult | null>
  /** 每日复盘 / 盘前策略（迁移序 17）：老 exe 没有，调用方按「本次未更新」处理 */
  ReadPolicyNewsArchive?(query: PolicyQuery): Promise<string>
  ReadDataCoverage?(): Promise<string>
  ReadFuturesCoverage?(): Promise<string>
  ReadFuturesDaily?(code: string): Promise<string>
  ReadFuturesHistory?(query: FuturesHistoryQuery): Promise<string>
  ReadReviewContext?(kind: string, date: string): Promise<ReviewContext>
  GenerateReview?(kind: string, date: string, aiConfigId: number, expectedDigest: string): Promise<string>
  CancelReview?(kind: string, date: string): Promise<void>
  GetDailyReviewByDate?(date: string): Promise<DailyReviewRecord | null>
  GetDailyReviewList?(page: number, pageSize: number): Promise<DailyReviewPage | null>
  DeleteDailyReview?(id: number): Promise<string>
  /** 判断卡与次日对账（STAGE4）：冻结只经用户点击这两条绑定，工具不能冻结；老 exe 没有。 */
  FreezeJudgmentCard?(candidateId: string): Promise<JudgmentRecordWire>
  DiscardJudgmentCard?(candidateId: string): Promise<void>
  /** 列候选卡；sessionId/status 可为空串表示不限。 */
  ListJudgmentCards?(sessionId: string, status: string): Promise<JudgmentCandidateWire[] | null>
  /** 读某结算日的判断对照（Go 先结算再返回）。 */
  GetJudgmentReview?(date: string): Promise<JudgmentReviewWire | null>
  /** 冻结前微调候选卡（只有候选状态可改）。 */
  UpdateJudgmentCard?(edit: JudgmentEditWire): Promise<JudgmentCandidateWire | null>
  GetMorningStrategyByDate?(date: string): Promise<MorningStrategyRecord | null>
  GetMorningStrategyList?(page: number, pageSize: number): Promise<MorningStrategyPage | null>
  DeleteMorningStrategy?(id: number): Promise<string>
  /** 自绘窗口的状态（R-WB-175）：读回 window-chrome.json 全文 / 校验后原子写。老 exe 没有这两条 */
  GetWindowChromeState?(): Promise<string>
  SaveWindowChromeState?(state: string): Promise<void>
}

interface WailsRuntime {
  EventsOn(name: string, cb: (payload: unknown) => void): () => void
  EventsOff(name: string): void
  BrowserOpenURL?(url: string): void
  /** 自绘窗口（R-WB-175）：按钮与几何全走 Wails 原生 runtime，不写 Win32 消息。旧 exe 没有就按不可用处理 */
  WindowMinimise?(): Promise<void>
  WindowToggleMaximise?(): Promise<void>
  WindowIsMaximised?(): Promise<boolean>
  WindowGetPosition?(): Promise<{x: number; y: number}>
  WindowGetSize?(): Promise<{w: number; h: number}>
  Quit?(): Promise<void>
}

declare global {
  interface Window {
    go?: {main?: {App?: WailsApp}}
    runtime?: WailsRuntime
  }
}

export const AI_EXECUTOR_UNAVAILABLE = '当前桌面版本尚未接入侧栏对话。'

function wailsBackend(a: WailsApp): Backend {
  const chat = a.ChatStream?.bind(a)
  return {
    kind: 'wails',
    Greet: code => a.Greet(code),
    GetFollowList: groupId => a.GetFollowList(groupId),
    GetWatchQuotes: codes => a.GetWatchQuotes(codes),
    // 老 exe 里还没有这条绑定：按「来源未知」返回空串，不让页脚把整块盘口带崩
    QuoteProvider: async code => (typeof a.QuoteProvider === 'function' ? a.QuoteProvider(code) : ''),
    IsTradingTime: () => a.IsTradingTime(),
    TradingPhase: typeof a.TradingPhase === 'function' ? () => a.TradingPhase!() : undefined,
    GetStockKLineWithFallback: (code, name, klt, limit, adjust) => a.GetStockKLineWithFallback(code, name, klt, limit, adjust),
    GetStockDailyKLineWithActivity: typeof a.GetStockDailyKLineWithActivity === 'function'
      ? a.GetStockDailyKLineWithActivity.bind(a) : undefined,
    GetStockKLineHistoryPage: typeof a.GetStockKLineHistoryPage === 'function'
      ? a.GetStockKLineHistoryPage.bind(a) : undefined,
    onDailyKlineUpdate: cb => window.runtime?.EventsOn?.('market:dayk', payload => cb(payload as DailyKlineUpdate)) ?? (() => {}),
    onDatasetChanged: cb => window.runtime?.EventsOn?.('dataset:changed', payload => cb(payload as DatasetChanged)) ?? (() => {}),
    GetStockEastMoneyKLine: (secid, name, klt, limit) => a.GetStockEastMoneyKLine(secid, name, klt, limit),
    GetGlobalIndexTrend: secid => a.GetGlobalIndexTrend(secid),
    GetTdxMinuteTimeData: code => a.GetTdxMinuteTimeData(code),
    GetMarketTrend: () => a.GetMarketTrend(),
    GetMarketOverview: () => a.GetMarketOverview(),
    GetBreadthHistory: days => a.GetBreadthHistory(days),
    // 旧 exe 还没有指标带接口：明确报「本次未更新」，不拿空指标冒充「没有昨值」
    GetPrevMetrics: asOf =>
      typeof a.GetPrevMetrics === 'function'
        ? a.GetPrevMetrics(asOf)
        : Promise.reject(new Error('当前后端还没有指标带接口（GetPrevMetrics），本次未更新')),
    GetMarketTempMetrics: () => a.GetMarketTempMetrics(),
    GetSentimentMetrics: () =>
      typeof a.GetSentimentMetrics === 'function'
        ? a.GetSentimentMetrics()
        : typeof a.GetPrevMetrics === 'function'
          ? a.GetPrevMetrics('')
          : Promise.reject(new Error('当前后端还没有短线情绪指标接口（GetSentimentMetrics），本次未更新')),
    GetBreadthMetrics: () =>
      typeof a.GetBreadthMetrics === 'function'
        ? a.GetBreadthMetrics()
        : typeof a.GetPrevMetrics === 'function'
          ? a.GetPrevMetrics('')
          : Promise.reject(new Error('当前后端还没有广度指标接口（GetBreadthMetrics），本次未更新')),
    // 旧 exe 还没有池子接口：明确报「本次未更新」，不拿空快照冒充「当天没有涨停」
    GetPoolSnapshot: date =>
      typeof a.GetPoolSnapshot === 'function'
        ? a.GetPoolSnapshot(date)
        : Promise.reject(new Error('当前后端还没有池子接口（GetPoolSnapshot），本次未更新')),
    GetLadderHistory: days =>
      typeof a.GetLadderHistory === 'function'
        ? a.GetLadderHistory(days)
        : Promise.reject(new Error('当前后端还没有连板天梯接口（GetLadderHistory），本次未更新')),
    GetPoolScreenPresets: () =>
      typeof a.GetPoolScreenPresets === 'function'
        ? a.GetPoolScreenPresets()
        : Promise.reject(new Error('当前后端还没有池子筛选清单接口（GetPoolScreenPresets）')),
    ScreenPool: q =>
      typeof a.ScreenPool === 'function'
        ? a.ScreenPool(q)
        : Promise.reject(new Error('当前后端还没有池子命名筛选接口（ScreenPool），本次未更新')),
    GetMarketRank: req => a.GetMarketRank(req),
    GetBoardRank: (boardType, sortBy, asc, limit) => a.GetBoardRank(boardType, sortBy, asc, limit),
    GetAllBKCodes: () => a.GetAllBKCodes(),
    GetAllConceptCodes: () => a.GetAllConceptCodes(),
    GetBKConstituentsPacket: bkCode =>
      typeof a.GetBKConstituentsPacket === 'function'
        ? a.GetBKConstituentsPacket(bkCode)
        : Promise.reject(new Error('本次未更新：后端还没有 GetBKConstituentsPacket')),
    GetSectorAnchors: date => a.GetSectorAnchors(date),
    // 旧 exe 没有板块上下文：明确报「本次未更新」，不拿空包冒充「这个板块什么都没有」
    GetBoardContext: (code, name) =>
      typeof a.GetBoardContext === 'function'
        ? a.GetBoardContext(code, name)
        : Promise.reject(new Error('当前后端还没有板块上下文接口（GetBoardContext），请更新程序')),
    GetMinuteSparks: codes =>
      typeof a.GetMinuteSparks === 'function'
        ? a.GetMinuteSparks(codes)
        : Promise.reject(new Error('当前后端还没有批量分时接口（GetMinuteSparks）')),
    GetIntradayPulse: () =>
      typeof a.GetIntradayPulse === 'function'
        ? a.GetIntradayPulse()
        : Promise.reject(new Error('当前后端还没有盘中留存接口（GetIntradayPulse），请更新程序')),
    GetBoardFlowLines: (kind, top) =>
      typeof a.GetBoardFlowLines === 'function'
        ? a.GetBoardFlowLines(kind, top)
        : Promise.reject(new Error('当前后端还没有板块资金线族接口（GetBoardFlowLines），请更新程序')),
    // 板块目录：Go 侧 data.GetBoardTaxonomy 已交付，但旧 exe 的 App 上可能还没有这条绑定——
    // 按「目录不可用」报错，界面显示「未分类 / —」，不拿 mock 或猜测顶替
    GetBoardTaxonomy: code =>
      typeof a.GetBoardTaxonomy === 'function'
        ? a.GetBoardTaxonomy(code)
        : Promise.reject(new Error('当前后端还没有板块目录接口（GetBoardTaxonomy），本次未更新')),
    // 快讯/情绪/指数这三组是复盘版就在用的老绑定；旧 exe 万一没有，按「本次未更新」报错，不当空
    GetTelegraphList: source =>
      typeof a.GetTelegraphList === 'function'
        ? a.GetTelegraphList(source)
        : Promise.reject(new Error('当前后端还没有快讯接口（GetTelegraphList），本次未更新')),
    ReFleshTelegraphList: source =>
      typeof a.ReFleshTelegraphList === 'function'
        ? a.ReFleshTelegraphList(source)
        : Promise.reject(new Error('当前后端还没有快讯接口（ReFleshTelegraphList），本次未更新')),
    GetMarketEmotion: () =>
      typeof a.GetMarketEmotion === 'function'
        ? a.GetMarketEmotion()
        : Promise.reject(new Error('当前后端还没有市场情绪接口（GetMarketEmotion），本次未更新')),
    GetIndexQuotes: () =>
      typeof a.GetIndexQuotes === 'function'
        ? a.GetIndexQuotes()
        : Promise.reject(new Error('当前后端还没有指数行情接口（GetIndexQuotes），本次未更新')),
    GlobalStockIndexes: () =>
      typeof a.GlobalStockIndexes === 'function'
        ? a.GlobalStockIndexes()
        : Promise.reject(new Error('当前后端还没有全球指数接口（GlobalStockIndexes），本次未更新')),
    LongTigerRank: date =>
      typeof a.LongTigerRank === 'function'
        ? a.LongTigerRank(date)
        : Promise.reject(new Error('当前后端还没有龙虎榜接口（LongTigerRank），本次未更新')),
    GetLhbSeatDetail: (stockCode, date) =>
      typeof a.GetLhbSeatDetail === 'function'
        ? a.GetLhbSeatDetail(stockCode, date)
        : Promise.reject(new Error('当前后端还没有席位明细接口（GetLhbSeatDetail），本次未更新')),
    GetLhbDailySummary: date =>
      typeof a.GetLhbDailySummary === 'function'
        ? a.GetLhbDailySummary(date)
        : Promise.reject(new Error('当前后端还没有游资动向接口（GetLhbDailySummary），本次未更新')),
    StockNotice: code =>
      typeof a.StockNotice === 'function'
        ? a.StockNotice(code)
        : Promise.reject(new Error('当前后端还没有公告接口（StockNotice），本次未更新')),
    StockResearchReport: code =>
      typeof a.StockResearchReport === 'function'
        ? a.StockResearchReport(code)
        : Promise.reject(new Error('当前后端还没有研报接口（StockResearchReport），本次未更新')),
    GetTradingRecordList: query =>
      typeof a.GetTradingRecordList === 'function'
        ? a.GetTradingRecordList(query)
        : Promise.reject(new Error('当前后端还没有交易日志接口（GetTradingRecordList），本次未更新')),
    GetTradingRecordStatistics: () =>
      typeof a.GetTradingRecordStatistics === 'function'
        ? a.GetTradingRecordStatistics()
        : Promise.reject(new Error('当前后端还没有交易统计接口（GetTradingRecordStatistics），本次未更新')),
    Follow: code => a.Follow(code),
    UnFollow: code => a.UnFollow(code),
    GetStockList: key => a.GetStockList(key),
    GetGroupList: () => a.GetGroupList(),
    GetAllGroupStocks: () => a.GetAllGroupStocks(),
    AddGroup: group => a.AddGroup(group),
    AddStockGroup: (groupId, code) => a.AddStockGroup(groupId, code),
    RemoveStockGroup: (code, name, groupId) => a.RemoveStockGroup(code, name, groupId),
    RemoveGroup: groupId => a.RemoveGroup(groupId),
    GetAiConfigsMasked: () => a.GetAiConfigsMasked(),
    SaveAiConfig: input => a.SaveAiConfig(input),
    DeleteAiConfig: id => a.DeleteAiConfig(id),
    TestAiConfig: input => a.TestAiConfig(input),
    FetchAiModelInfo: a.FetchAiModelInfo?.bind(a),
    CancelChat: a.CancelChat?.bind(a),
    RewindChatSession: a.RewindChatSession?.bind(a),
    ReadHistoricalBars: a.ReadHistoricalBars?.bind(a),
    ReadHistoricalSnapshot: a.ReadHistoricalSnapshot?.bind(a),
    ChatStream: chat,
    GetAgentCapabilities: a.GetAgentCapabilities?.bind(a),
    InspectAgentMCP: a.InspectAgentMCP?.bind(a),
    OpenAgentResource: a.OpenAgentResource?.bind(a),
    // 会话（R-WB-153）：Go 主线已有，旧 exe 上可能还没有这条绑定。
    // 缺失就整个不挂——ai/session.ts 据此判断「本次运行没有会话库」，界面写「只在内存」，不假装存了。
    ListAiAssistantSessions: typeof a.ListAiAssistantSessions === 'function' ? (kw, limit) => a.ListAiAssistantSessions!(kw, limit) : undefined,
    GetAiAssistantSession: typeof a.GetAiAssistantSession === 'function' ? id => a.GetAiAssistantSession!(id) : undefined,
    SaveAiAssistantSession: typeof a.SaveAiAssistantSession === 'function' ? (id, messages) => a.SaveAiAssistantSession!(id, messages) : undefined,
    RenameAiAssistantSession: typeof a.RenameAiAssistantSession === 'function' ? (id, title) => a.RenameAiAssistantSession!(id, title) : undefined,
    SetAiAssistantSessionPinned: typeof a.SetAiAssistantSessionPinned === 'function' ? (id, pinned) => a.SetAiAssistantSessionPinned!(id, pinned) : undefined,
    DeleteAiAssistantSession: typeof a.DeleteAiAssistantSession === 'function' ? id => a.DeleteAiAssistantSession!(id) : undefined,
    OnAiChat(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn('ai:chat', payload => cb(payload as AiChatEvent))
    },
    OnAiPlan(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn('ai:plan', payload => cb(payload as AiPlanEvent))
    },
    // 计划闸的两条绑定：旧 exe 上没有，缺了就整个不挂（ai/planGate.ts 据此按「没有闸」处理）
    PlanGateDecide: typeof a.PlanGateDecide === 'function'
      ? (runID: string, decision: string, steps: string[], note: string) => a.PlanGateDecide!(runID, decision, steps, note)
      : undefined,
    PlanGateStatus: typeof a.PlanGateStatus === 'function'
      ? (sessionID: string) => a.PlanGateStatus!(sessionID)
      : undefined,
    OnWorkbenchTurn(cb) {
      const rt = window.runtime
      if (!chat || !rt?.EventsOn) return () => {}
      return rt.EventsOn('wb:turn', payload => cb(payload as WorkbenchTurnEvent))
    },
    // 资金流向与基金（迁移序 15/20）：旧 exe 没有这些绑定，明确报「本次未更新」，
    // 不拿空数组冒充「这一档真的没有数据」（空数组在视图里另有说明）。
    GetIndustryMoneyRankSina: (fenlei, sort) =>
      typeof a.GetIndustryMoneyRankSina === 'function'
        ? a.GetIndustryMoneyRankSina(fenlei, sort)
        : Promise.reject(new Error('当前后端还没有行业资金接口（GetIndustryMoneyRankSina），本次未更新')),
    GetMoneyRankSina: sort =>
      typeof a.GetMoneyRankSina === 'function'
        ? a.GetMoneyRankSina(sort)
        : Promise.reject(new Error('当前后端还没有个股资金接口（GetMoneyRankSina），本次未更新')),
    GetBKFundFlowTopListByDate: (date, topN) =>
      typeof a.GetBKFundFlowTopListByDate === 'function'
        ? a.GetBKFundFlowTopListByDate(date, topN)
        : Promise.reject(new Error('当前后端还没有板块资金快照接口（GetBKFundFlowTopListByDate），本次未更新')),
    GetBKFundFlowListByDate: (code, date) =>
      typeof a.GetBKFundFlowListByDate === 'function'
        ? a.GetBKFundFlowListByDate(code, date)
        : Promise.reject(new Error('当前后端还没有板块资金序列接口（GetBKFundFlowListByDate），本次未更新')),
    GetConceptFundFlowTopListByDate: (date, topN) =>
      typeof a.GetConceptFundFlowTopListByDate === 'function'
        ? a.GetConceptFundFlowTopListByDate(date, topN)
        : Promise.reject(new Error('当前后端还没有概念资金快照接口（GetConceptFundFlowTopListByDate），本次未更新')),
    GetConceptFundFlowListByDate: (code, date) =>
      typeof a.GetConceptFundFlowListByDate === 'function'
        ? a.GetConceptFundFlowListByDate(code, date)
        : Promise.reject(new Error('当前后端还没有概念资金序列接口（GetConceptFundFlowListByDate），本次未更新')),
    GetFollowedFundPaged: (pageIndex, pageSize, keyword) =>
      typeof a.GetFollowedFundPaged === 'function'
        ? a.GetFollowedFundPaged(pageIndex, pageSize, keyword)
        : Promise.reject(new Error('当前后端还没有基金关注接口（GetFollowedFundPaged），本次未更新')),
    GetFundRanking: (marketType, fundType, sortField, sortOrder, pageIndex, pageSize) =>
      typeof a.GetFundRanking === 'function'
        ? a.GetFundRanking(marketType, fundType, sortField, sortOrder, pageIndex, pageSize)
        : Promise.reject(new Error('当前后端还没有基金排行接口（GetFundRanking），本次未更新')),
    FollowFund: fundCode =>
      typeof a.FollowFund === 'function'
        ? a.FollowFund(fundCode)
        : Promise.reject(new Error('当前后端还没有基金关注绑定（FollowFund），本次未更新')),
    UnFollowFund: fundCode =>
      typeof a.UnFollowFund === 'function'
        ? a.UnFollowFund(fundCode)
        : Promise.reject(new Error('当前后端还没有基金取关绑定（UnFollowFund），本次未更新')),
    GetFundTop10Holdings: fundCode =>
      typeof a.GetFundTop10Holdings === 'function'
        ? a.GetFundTop10Holdings(fundCode)
        : Promise.reject(new Error('当前后端还没有基金持仓接口（GetFundTop10Holdings），本次未更新')),
    GetFundHistoryNetValue: (fundCode, pageSize, startDate, endDate) =>
      typeof a.GetFundHistoryNetValue === 'function'
        ? a.GetFundHistoryNetValue(fundCode, pageSize, startDate, endDate)
        : Promise.reject(new Error('当前后端还没有历史净值接口（GetFundHistoryNetValue），本次未更新')),
    GetFundKLine: (fundCode, klt, limit) =>
      typeof a.GetFundKLine === 'function'
        ? a.GetFundKLine(fundCode, klt, limit)
        : Promise.reject(new Error('当前后端还没有净值 K 线接口（GetFundKLine），本次未更新')),
    SearchFundCodes: keyword =>
      typeof a.SearchFundCodes === 'function'
        ? a.SearchFundCodes(keyword)
        : Promise.reject(new Error('当前后端还没有基金搜索接口（SearchFundCodes），本次未更新')),
    // 异动监控（迁移序 16）：老 exe 没有这四条绑定；异动/梯队都按「本次未更新」报错，不拿空当没有
    GetStockChanges: (changeTypes, pageIndex, pageSize) =>
      typeof a.GetStockChanges === 'function'
        ? a.GetStockChanges(changeTypes, pageIndex, pageSize)
        : Promise.reject(new Error('当前后端还没有异动接口（GetStockChanges），本次未更新')),
    GetStockChangeHistory: query =>
      typeof a.GetStockChangeHistory === 'function'
        ? a.GetStockChangeHistory(query)
        : Promise.reject(new Error('当前后端还没有异动历史接口（GetStockChangeHistory），本次未更新')),
    GetUplimitHot: (date, limit) =>
      typeof a.GetUplimitHot === 'function'
        ? a.GetUplimitHot(date, limit)
        : Promise.reject(new Error('当前后端还没有涨停梯队接口（GetUplimitHot），本次未更新')),
    // 每日复盘 / 盘前策略（迁移序 17）：旧 exe 没有这些绑定，明确报「本次未更新」，
    // 不拿「该日未生成」冒充——没接上就写没接上。
    ReadPolicyNewsArchive: a.ReadPolicyNewsArchive?.bind(a),
    ReadDataCoverage: a.ReadDataCoverage?.bind(a),
    ReadFuturesCoverage: a.ReadFuturesCoverage?.bind(a),
    ReadFuturesDaily: a.ReadFuturesDaily?.bind(a),
    ReadFuturesHistory: a.ReadFuturesHistory?.bind(a),
    ReadReviewContext: a.ReadReviewContext?.bind(a),
    GenerateReview: a.GenerateReview?.bind(a),
    CancelReview: a.CancelReview?.bind(a),
    GetDailyReviewByDate: date =>
      typeof a.GetDailyReviewByDate === 'function'
        ? a.GetDailyReviewByDate(date)
        : Promise.reject(new Error('当前后端还没有每日复盘查询接口（GetDailyReviewByDate），本次未更新')),
    GetDailyReviewList: (page, pageSize) =>
      typeof a.GetDailyReviewList === 'function'
        ? a.GetDailyReviewList(page, pageSize)
        : Promise.reject(new Error('当前后端还没有每日复盘历史接口（GetDailyReviewList），本次未更新')),
    DeleteDailyReview: id =>
      typeof a.DeleteDailyReview === 'function'
        ? a.DeleteDailyReview(id)
        : Promise.reject(new Error('当前后端还没有每日复盘删除接口（DeleteDailyReview），本次未更新')),
    // 判断卡（STAGE4）：旧 exe 没有这几条绑定，缺了就整个不挂，调用方按「本次未更新」处理。
    FreezeJudgmentCard: typeof a.FreezeJudgmentCard === 'function'
      ? (candidateId: string) => a.FreezeJudgmentCard!(candidateId)
      : undefined,
    DiscardJudgmentCard: typeof a.DiscardJudgmentCard === 'function'
      ? (candidateId: string) => a.DiscardJudgmentCard!(candidateId)
      : undefined,
    ListJudgmentCards: typeof a.ListJudgmentCards === 'function'
      ? (sessionId: string, status: string) => a.ListJudgmentCards!(sessionId, status)
      : undefined,
    GetJudgmentReview: typeof a.GetJudgmentReview === 'function'
      ? (date: string) => a.GetJudgmentReview!(date)
      : undefined,
    UpdateJudgmentCard: typeof a.UpdateJudgmentCard === 'function'
      ? (edit: JudgmentEditWire) => a.UpdateJudgmentCard!(edit)
      : undefined,
    GetMorningStrategyByDate: date =>
      typeof a.GetMorningStrategyByDate === 'function'
        ? a.GetMorningStrategyByDate(date)
        : Promise.reject(new Error('当前后端还没有盘前策略查询接口（GetMorningStrategyByDate），本次未更新')),
    GetMorningStrategyList: (page, pageSize) =>
      typeof a.GetMorningStrategyList === 'function'
        ? a.GetMorningStrategyList(page, pageSize)
        : Promise.reject(new Error('当前后端还没有盘前策略历史接口（GetMorningStrategyList），本次未更新')),
    DeleteMorningStrategy: id =>
      typeof a.DeleteMorningStrategy === 'function'
        ? a.DeleteMorningStrategy(id)
        : Promise.reject(new Error('当前后端还没有盘前策略删除接口（DeleteMorningStrategy），本次未更新')),
    // 生成进度/结束事件（Wails 事件，前端既有 EventsOn 封装；旧 exe 没有事件时退化为空订阅）
    OnDailyReviewProgress(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn('dailyReviewProgress', payload => cb(payload as ReviewProgressEvent))
    },
    OnDailyReviewGenerated(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn('dailyReviewGenerated', payload => cb(payload as ReviewGeneratedEvent))
    },
    OnMorningStrategyProgress(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn('morningStrategyProgress', payload => cb(payload as ReviewProgressEvent))
    },
    OnMorningStrategyGenerated(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn('morningStrategyGenerated', payload => cb(payload as ReviewGeneratedEvent))
    },
    // 一键报问题（T7）：旧 exe 没有这条绑定，报问题时如实提示未写入
    ReportUiIssue: typeof a.ReportUiIssue === 'function' ? payload => a.ReportUiIssue!(payload) : undefined,
    GetMarketProviderKeys: typeof a.GetMarketProviderKeys === 'function' ? () => a.GetMarketProviderKeys!() : undefined,
    SaveMarketProviderKey: typeof a.SaveMarketProviderKey === 'function'
      ? (provider, apiKey) => a.SaveMarketProviderKey!(provider, apiKey)
      : undefined,
    ClearMarketProviderKey: typeof a.ClearMarketProviderKey === 'function'
      ? provider => a.ClearMarketProviderKey!(provider)
      : undefined,
    BatchAddToWatchlistGroup: typeof a.BatchAddToWatchlistGroup === 'function'
      ? req => WailsAppBindings.BatchAddToWatchlistGroup(req as WailsData.BatchWatchlistRequest)
      : undefined,
    BatchUndoWatchlistAdd: typeof a.BatchUndoWatchlistAdd === 'function'
      ? req => WailsAppBindings.BatchUndoWatchlistAdd(req as WailsData.BatchWatchlistUndoRequest)
      : undefined,
    GetScreenerCatalog: typeof a.GetScreenerCatalog === 'function'
      ? () => WailsAppBindings.GetScreenerCatalog()
      : undefined,
    ValidateScreenSpecDraft: typeof a.ValidateScreenSpecDraft === 'function'
      ? spec => WailsAppBindings.ValidateScreenSpecDraft(spec as WailsScreener.ScreenSpec)
      : undefined,
    ProposeScreenDraft: typeof a.ProposeScreenDraft === 'function'
      ? (aiConfigID, query, currentSpec) =>
          WailsAppBindings.ProposeScreenDraft(
            aiConfigID,
            query,
            currentSpec as WailsScreener.ScreenSpec,
          ) as unknown as Promise<ScreenDraftProposalWire>
      : undefined,
    RunStockScreener: typeof a.RunStockScreener === 'function'
      ? spec => WailsAppBindings.RunStockScreener(spec as WailsScreener.ScreenSpec)
      : undefined,
    StudyStockScreener: typeof a.StudyStockScreener === 'function'
      ? req => WailsAppBindings.StudyStockScreener(req as WailsData.ScreenerStudyRequest)
      : undefined,
    ListCustomIndicators: typeof a.ListCustomIndicators === 'function'
      ? () => WailsAppBindings.ListCustomIndicators() as unknown as Promise<CustomIndicatorSpecWire[]>
      : undefined,
    SaveCustomIndicator: typeof a.SaveCustomIndicator === 'function'
      ? spec => WailsAppBindings.SaveCustomIndicator(spec as unknown as WailsScreener.CustomIndicatorSpec) as unknown as Promise<CustomIndicatorSpecWire>
      : undefined,
    DeleteCustomIndicator: typeof a.DeleteCustomIndicator === 'function'
      ? id => WailsAppBindings.DeleteCustomIndicator(id)
      : undefined,
    ValidateCustomIndicatorDraft: typeof a.ValidateCustomIndicatorDraft === 'function'
      ? (raw, spec) => WailsAppBindings.ValidateCustomIndicatorDraft(raw, spec as unknown as WailsScreener.CustomIndicatorSpec) as unknown as Promise<CustomIndicatorDraftResultWire>
      : undefined,
    EvalCustomIndicators: typeof a.EvalCustomIndicators === 'function'
      ? req => WailsAppBindings.EvalCustomIndicators(req as unknown as WailsData.EvalCustomIndicatorsRequest) as unknown as Promise<EvalCustomIndicatorResultWire[]>
      : undefined,
    ListDynamicBoards: typeof a.ListDynamicBoards === 'function'
      ? () => WailsAppBindings.ListDynamicBoards()
      : undefined,
    SaveDynamicBoard: typeof a.SaveDynamicBoard === 'function'
      ? spec => WailsAppBindings.SaveDynamicBoard(spec as WailsScreener.ScreenSpec)
      : undefined,
    DeleteDynamicBoard: typeof a.DeleteDynamicBoard === 'function'
      ? id => WailsAppBindings.DeleteDynamicBoard(id)
      : undefined,
    EvaluateDynamicBoardSummaries: typeof a.EvaluateDynamicBoardSummaries === 'function'
      ? () => WailsAppBindings.EvaluateDynamicBoardSummaries()
      : undefined,
    GetDynamicBoardState: typeof a.GetDynamicBoardState === 'function'
      ? id => WailsAppBindings.GetDynamicBoardState(id)
      : undefined,
    ListDynamicBoardEvents: typeof a.ListDynamicBoardEvents === 'function'
      ? (id, limit) => WailsAppBindings.ListDynamicBoardEvents(id, limit)
      : undefined,
    RunDynamicBoardTick: typeof a.RunDynamicBoardTick === 'function'
      ? () => WailsAppBindings.RunDynamicBoardTick()
      : undefined,
    OnDynamicBoardUpdate(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn('dynamicBoard:update', payload => cb(payload as DynamicBoardUpdateEventWire))
    },
    OnMCPUIExec(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn('mcp:ui:exec', payload => cb(payload as MCPUIExecRequest))
    },
    CompleteMCPUIExec: typeof a.CompleteMCPUIExec === 'function'
      ? (callId, resultJSON, errMsg) => a.CompleteMCPUIExec!(callId, resultJSON, errMsg)
      : undefined,
    GetMCPConfigStatus: typeof a.GetMCPConfigStatus === 'function'
      ? () => a.GetMCPConfigStatus!()
      : undefined,
    OnACPPermission(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn(ACP_EVENT_PERMISSION, payload => cb(payload as ACPPermissionPromptEvent))
    },
    RespondACPPermission: typeof a.RespondACPPermission === 'function'
      ? (requestId, choice, optionId) => a.RespondACPPermission!(requestId, choice, optionId)
      : undefined,
    ListWorkflows: typeof a.ListWorkflows === 'function' ? () => a.ListWorkflows!() : undefined,
    SaveWorkflow: typeof a.SaveWorkflow === 'function' ? definition => a.SaveWorkflow!(definition) : undefined,
    RunWorkflow: typeof a.RunWorkflow === 'function' ? req => a.RunWorkflow!(req) : undefined,
    RunWorkflowBranch: typeof a.RunWorkflowBranch === 'function' ? req => a.RunWorkflowBranch!(req) : undefined,
    CancelWorkflowRun: typeof a.CancelWorkflowRun === 'function' ? runId => a.CancelWorkflowRun!(runId) : undefined,
    GetWorkflowRun: typeof a.GetWorkflowRun === 'function' ? runId => a.GetWorkflowRun!(runId) : undefined,
    SolidifyScriptNode: typeof a.SolidifyScriptNode === 'function' ? req => a.SolidifyScriptNode!(req) : undefined,
    ListTimelineEvents: typeof a.ListTimelineEvents === 'function' ? day => a.ListTimelineEvents!(day) : undefined,
    AppendTimelineNote: typeof a.AppendTimelineNote === 'function' ? note => a.AppendTimelineNote!(note) : undefined,
    GetDailyReviewDoc: typeof a.GetDailyReviewDoc === 'function' ? day => a.GetDailyReviewDoc!(day) : undefined,
    OnWorkflowRun(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn(WORKFLOW_EVENT_RUN, payload => cb(payload as WorkflowRunWire))
    },
    OnWorkflowTimeline(cb) {
      const rt = window.runtime
      if (!rt?.EventsOn) return () => {}
      return rt.EventsOn(WORKFLOW_EVENT_TIMELINE, payload => cb(payload as TimelineEventWire))
    },
    ListACPAgents: typeof a.ListACPAgents === 'function' ? () => a.ListACPAgents!() : undefined,
    ProbeACPAgents: typeof a.ProbeACPAgents === 'function' ? () => a.ProbeACPAgents!() : undefined,
    ACPChatStream: typeof a.ACPChatStream === 'function'
      ? (turnId, sessionId, agentId, launch, prompt) => a.ACPChatStream!(turnId, sessionId, agentId, launch, prompt)
      : undefined,
    CancelACPChat: typeof a.CancelACPChat === 'function' ? sessionId => a.CancelACPChat!(sessionId) : undefined,
    CloseACPSession: typeof a.CloseACPSession === 'function' ? sessionId => a.CloseACPSession!(sessionId) : undefined,
  }
}

let cached: Backend | null = null
let workbenchBackend: Backend | null = null

export function setWorkbenchBackend(override: Backend | null): void {
  if (import.meta.env.DEV) workbenchBackend = override
}

/** 每次调用时判定，Wails 注入 window.go 晚于脚本加载也能接上。 */
export function backend(): Backend {
  const a = typeof window !== 'undefined' ? window.go?.main?.App : undefined
  if (a) {
    if (cached?.kind !== 'wails') cached = wailsBackend(a)
    return cached
  }
  return workbenchBackend ?? mockBackend
}

/** go-stock Follow 的成功返回值；其他字符串（已经关注了、关注失败、数量上限）都不算新增。 */
export const FOLLOW_OK = '关注成功'
