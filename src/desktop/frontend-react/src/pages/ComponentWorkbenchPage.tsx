import {useEffect, useMemo, useState, type ReactNode} from 'react'
import {ArrowUpRight, Layers, Maximize2, Minimize2, Moon, SlidersHorizontal, Sun} from 'lucide-react'
import {activeLayout, app, type PanelInstance} from '../core/appState'
import {resolveStockDblClickTarget} from '../superchart/target'
import {execute} from '../core/commands'
import type {MetricRow} from '../core/indicators'
import {useStore} from '../core/store'
import {PanelFrame} from '../canvas/PanelFrame'
import {PanelStatusBar} from '../canvas/PanelStates'
import {PointGuide, StageHost} from '../canvas/StageHost'
import {MaximizeHost} from '../canvas/MaximizeHost'
import {MetricCell} from '../components/MetricCell'
import {ConfirmDialog} from '../shell/ConfirmDialog'
import {ToastHost} from '../shell/ToastHost'
import {useDocumentTheme} from '../shell/useDocumentTheme'
import {InlineCitation, PopoverPanel} from '../ui/HoverCard'
import {Segmented} from '../ui/Segmented'
import {FupanShowroom} from './FupanShowroom'
import {SelectMenu} from '../ui/SelectMenu'
import {ToolbarButton, ToolbarSep} from '../ui/Toolbar'
import {DivergingBar, MeterBar} from '../views/Bars'
import {ChartLegend} from '../views/ChartLegend'
import {realSampleKline} from '../panels/klineTemplate/sampleRealQuotes'
import {MinuteView} from '../panels/minute/MinuteView'
import {NoticeView} from '../panels/notice/NoticeView'
import {OrderBookView} from '../panels/orderbook/OrderBookView'
import {ResearchView} from '../panels/research/ResearchView'
import {fetchLiveQuotes} from '../panels/superchartShowroom/liveMarketApi'
import {SuperchartShowroomView} from '../panels/superchartShowroom/SuperchartShowroomView'
import type {RightDrawerWidgetDef, WatchItem} from '../panels/superchartShowroom/RightDrawer'
import {PanelCoverageTable} from './showcase/PanelCoverageTable'
import {applyPalettePreset} from './showcase/paletteLab'
import {BreadthP1View} from './showcase/marketP1/BreadthP1View'
import {MarketTempP1View} from './showcase/marketP1/MarketTempP1View'
import {SentimentP1View} from './showcase/marketP1/SentimentP1View'
import {AnomalyP2View} from './showcase/monitorP2/AnomalyP2View'
import {FundFlowP2View} from './showcase/monitorP2/FundFlowP2View'
import {LadderP2View} from './showcase/monitorP2/LadderP2View'
import {OrderBookP2View, type OrderBookDemoMode} from './showcase/monitorP2/OrderBookP2View'
import {
  applySampleScenario,
  initSampleWorkbenchState,
  SAMPLE_PANEL_IDS,
  SAMPLE_SCENARIOS,
  SAMPLE_SECTORS,
  SAMPLE_SYMBOLS,
  type SampleScenario,
} from './componentWorkbenchScenarios'
import {minuteArchive} from './sampleMarketArchive/replay'

// 开发态组件样板台：
//  - 顶栏收拢为紧凑单行，默认隐藏外层重复校准头以 1:1 还原真实桌面视觉比例；
//  - 支持「超级图表」「市场三巨头」「新K线样板」「扩展四板」「首批三板」一键切换，共用同日快照与联动组。

type WorkbenchBatch = 'superchart' | 'market' | 'monitor' | 'kline' | 'batch2' | 'batch1' | 'fupan'
type MarketVersion = 'p1' | 'legacy' | 'compare'
type MonitorVersion = 'p2' | 'legacy' | 'compare'
type StageLayout = 'stage' | 'focus' | 'board'
type PanelKey =
  | 'markettemp'
  | 'breadth'
  | 'sentiment'
  | 'orderbook'
  | 'ladder'
  | 'fundflow'
  | 'anomaly'
  | 'kline'
  | 'minute'
  | 'pool'
  | 'constituents'
  | 'futures'
  | 'board'
  | 'ranking'
  | 'lhb'
type FocusWidthPreset = '1200' | '720' | '500' | '310' | '210'

const initialUrlParams = typeof location !== 'undefined' ? new URLSearchParams(location.search) : null
const initialScenarioParam = initialUrlParams?.get('scenario')
const startInArchive = initialScenarioParam === 'archive'
const initialBatchParam = initialUrlParams?.get('batch')
const initialBatch: WorkbenchBatch =
  initialBatchParam === 'superchart' ||
  initialBatchParam === 'market' ||
  initialBatchParam === 'monitor' ||
  initialBatchParam === 'kline' ||
  initialBatchParam === 'batch2' ||
  initialBatchParam === 'batch1' ||
  initialBatchParam === 'fupan'
    ? initialBatchParam
    : 'kline'
const initialMarketVersionParam = initialUrlParams?.get('v')
const initialMarketVersion: MarketVersion =
  initialMarketVersionParam === 'legacy' || initialMarketVersionParam === 'compare' || initialMarketVersionParam === 'p1'
    ? initialMarketVersionParam
    : 'p1'
const initialMonitorVersion: MonitorVersion =
  initialMarketVersionParam === 'legacy' || initialMarketVersionParam === 'compare' || initialMarketVersionParam === 'p2'
    ? initialMarketVersionParam
    : 'p2'
const initialScenario: SampleScenario =
  initialScenarioParam === 'live' || initialScenarioParam === 'archive' || initialScenarioParam === 'ok' ||
  initialScenarioParam === 'stale' || initialScenarioParam === 'partial' || initialScenarioParam === 'empty' ||
  initialScenarioParam === 'unavailable'
    ? initialScenarioParam
    : initialBatch === 'superchart'
      ? 'live'
      : 'ok'

const STORAGE_WATCHLIST_KEY = 'guanlan.showroom.watchlist.v1'

function selectArchivedStock() {
  void execute('link.setSymbol', {link: '1', ...minuteArchive.stock})
}

const FOCUS_WIDTHS: readonly {value: FocusWidthPreset; label: string; px: number; hint: string}[] = [
  {value: '1200', label: '宽屏 1200', px: 1200, hint: '桌面主看盘宽幅，多周期与副图充分展开'},
  {value: '720', label: '常规 720', px: 720, hint: '主舞台常规宽幅，全列舒展'},
  {value: '500', label: '半屏 500', px: 500, hint: '双栏并排宽度，次级筛选项自动收纳'},
  {value: '310', label: '窄宽 310', px: 310, hint: '检验按列预算收列、期货合约收进下拉菜单、图例收次要项'},
  {value: '210', label: '极窄 210', px: 210, hint: '检验涨停池退化为核心数摘要、表格主列保底截断'},
]

const SAMPLE_METRICS: readonly MetricRow[] = [
  {
    id: 'zt_count',
    label: '涨停数（越门槛样例）',
    unit: '家',
    precision: 0,
    compare_mode: 'prev_same_time',
    higher_is: 'up',
    value: 86,
    value_reason: null,
    prev_value: 54,
    prev_date: '2026-11-05',
    prev_as_of: null,
    prev_at: '10:30',
    prev_status: 'ok',
    prev_reason: null,
    delta: 32,
    delta_pct: null,
    position: {pct: 93, samples: 250, from: '2025-11-01', to: '2026-11-05', reason: null, intraday: false},
  },
  {
    id: 'up_count',
    label: '上涨家数（常规样例）',
    unit: '家',
    precision: 0,
    compare_mode: 'prev_same_time',
    higher_is: 'up',
    value: 2680,
    value_reason: null,
    prev_value: 2100,
    prev_date: '2026-11-05',
    prev_as_of: null,
    prev_at: '10:30',
    prev_status: 'ok',
    prev_reason: null,
    delta: 580,
    delta_pct: null,
    position: {pct: 62, samples: 99, from: '2026-06-12', to: '2026-11-05', reason: null, intraday: false},
  },
  {
    id: 'zb_count',
    label: '炸板数（未知昨值样例）',
    unit: '家',
    precision: 0,
    compare_mode: 'prev_close',
    higher_is: 'down',
    value: 9,
    value_reason: null,
    prev_value: null,
    prev_date: '',
    prev_as_of: null,
    prev_at: null,
    prev_status: 'unavailable',
    prev_reason: '缺少昨日留存，显示「—」而非 0',
    delta: null,
    delta_pct: null,
    position: {pct: null, samples: 3, from: '2026-11-03', to: '2026-11-05', reason: '样本少于 5 天', intraday: false},
  },
]

interface SpecItem {
  key: PanelKey
  batch: WorkbenchBatch
  tag: string
  title: string
  panelId: string
  file: string
  shared: readonly string[]
  focus: string
}

const SPECS: Record<PanelKey, SpecItem> = {
  markettemp: {
    key: 'markettemp',
    batch: 'market',
    tag: '市场三巨头',
    title: '大盘温度',
    panelId: SAMPLE_PANEL_IDS.markettemp,
    file: 'src/panels/markettemp/MarketTempView.tsx',
    shared: ['views/EventTrack', 'views/ChartLegend', 'components/MetricPosition', 'canvas/PanelStates'],
    focus: '回答市场整体强弱、权重与多数股是否背离、两市量能相对昨日同刻放缩。作为 P1 重构基线纳入样板台前后对照。',
  },
  breadth: {
    key: 'breadth',
    batch: 'market',
    tag: '市场三巨头',
    title: '涨跌分布',
    panelId: SAMPLE_PANEL_IDS.breadth,
    file: 'src/panels/breadth/BreadthView.tsx',
    shared: ['views/DistributionStrip', 'views/BreadthHeatStrip', 'views/StackedSeries', 'components/MetricCell'],
    focus: '回答多数股票真实体感、11 档分布左右偏移与近十日强弱位置。纳入样板台便于隔离验证 P1 分布直方与热力块替换。',
  },
  sentiment: {
    key: 'sentiment',
    batch: 'market',
    tag: '市场三巨头',
    title: '短线情绪',
    panelId: SAMPLE_PANEL_IDS.sentiment,
    file: 'src/panels/sentiment/SentimentView.tsx',
    shared: ['views/PromotionLadder', 'views/Bars', 'views/StackedSeries', 'components/MetricCell'],
    focus: '回答赚钱效应扩散或退潮、连板接力是否断层与封板质量。纳入样板台便于隔离验证 P1 晋级阶梯合并与极值表达。',
  },
  kline: {
    key: 'kline',
    batch: 'kline',
    tag: '标准K线新样板',
    title: '标准K线（TradingView 叠加与多副图）',
    panelId: SAMPLE_PANEL_IDS.kline,
    file: 'src/panels/klineTemplate/KlineTemplateView.tsx',
    shared: ['panels/klineTemplate/registry', 'panels/klineTemplate/KlineChartCanvas', 'core/sourceIndicatorTypes', 'ui/Toolbar', 'ui/SelectMenu'],
    focus: '先立零策略污染的标准 K 线底座（日/周/月/分钟多周期、前/后/不复权、红涨绿跌、OHLCV标头），再通过 TradingView 式「+ 指标」自由挂载主图叠加（MA/BOLL/顶底信号/横盘Z）与可拖拽多副图栈（VOL/MACD/KDJ/完美量能WMA5/捕捞），支持纯裸K / 标准经典 / 4组原式一键切换。',
  },
  futures: {
    key: 'futures',
    batch: 'batch2',
    tag: 'K线与跨市样板',
    title: '期货日线',
    panelId: SAMPLE_PANEL_IDS.futures,
    file: 'src/panels/futures/FuturesView.tsx',
    shared: ['panels/crossContext', 'views/Bars', 'canvas/PanelStates', 'ui/Toolbar', 'ui/HoverCard'],
    focus: '期指同日并列现货涨跌与期现基差（升贴水），商品期货一键映射并跳转 A 股关联行业板块；顶栏内嵌 60 日区间分位条，宽屏左侧分组导航、窄宽自动折叠下拉。',
  },
  board: {
    key: 'board',
    batch: 'batch2',
    tag: '层级与象限样板',
    title: '板块榜单',
    panelId: SAMPLE_PANEL_IDS.board,
    file: 'src/panels/board/BoardView.tsx',
    shared: ['panels/crossContext', 'views/Quadrant', 'ui/Segmented', 'ui/SelectMenu', 'lib/tableCols'],
    focus: '融合「资金广度 × 涨停梯队爆发力 × 财联社盘中异动脉搏」：关系象限气泡为含涨停/异动板块描高亮圈，明细与异动行内联披露涨停家数、最高阵眼与异动时刻。',
  },
  ranking: {
    key: 'ranking',
    batch: 'batch2',
    tag: '全市场排行样板',
    title: '行情排行',
    panelId: SAMPLE_PANEL_IDS.ranking,
    file: 'src/panels/ranking/RankingView.tsx',
    shared: ['panels/crossContext', 'ui/HoverCard', 'canvas/PanelStates', 'lib/tableCols'],
    focus: '零冗余顶部排序框，直接点击列头切换排序并在激活列叠加量级微条；跨源注入自选星标、四池身位（5板/首板/曾炸）、龙虎榜底牌与所属行业盘中异动向标。',
  },
  lhb: {
    key: 'lhb',
    batch: 'batch2',
    tag: '事件与席位样板',
    title: '龙虎榜',
    panelId: SAMPLE_PANEL_IDS.lhb,
    file: 'src/panels/lhb/LhbView.tsx',
    shared: ['panels/crossContext', 'ui/Segmented', 'views/Bars', 'canvas/PanelStates', 'lib/tableCols'],
    focus: '对齐「全部 / 机构 / 游资」三榜直切，跨源融合同日四池连板身位与题材（严格校验日期防错配）；行内展开买五/卖五双极条并自动标出买卖双边对倒/做 T 席位。',
  },
  minute: {
    key: 'minute',
    batch: 'batch1',
    tag: '图表与同刻样板',
    title: '分时走势',
    panelId: SAMPLE_PANEL_IDS.minute,
    file: 'src/panels/minute/MinuteView.tsx',
    shared: ['panels/crossContext', 'ui/Toolbar', 'ui/HoverCard', 'views/ChartLegend', 'lib/chartTheme'],
    focus: '同零轴叠加所属板块/宽基指数虚线并实时算相对超额（α）；顶栏织入同日四池身位与龙虎榜底牌，底部统一分钟事件条（首封/回封/板块异动/盘口异动）悬停直跳对应分钟。',
  },
  pool: {
    key: 'pool',
    batch: 'batch1',
    tag: '梯队与接力样板',
    title: '涨停池',
    panelId: SAMPLE_PANEL_IDS.pool,
    file: 'src/panels/pool/ZtPoolView.tsx',
    shared: ['panels/crossContext', 'views/Bars', 'ui/Segmented', 'ui/HoverCard', 'lib/tableCols'],
    focus: '首屏立「空间板 · 封板率条 · 昨板溢价/晋级率 · 前3题材集中度」接力摘要带；按题材分组带视觉占比条，个股行内联消费同日龙虎榜席位定性与自选星标。',
  },
  constituents: {
    key: 'constituents',
    batch: 'batch1',
    tag: '板块协同样板',
    title: '板块成分股',
    panelId: SAMPLE_PANEL_IDS.constituents,
    file: 'src/panels/constituents/ConstituentsView.tsx',
    shared: ['panels/crossContext', 'views/ChangeDistribution', 'views/MiniTrendGrid', 'ui/Segmented'],
    focus: '并排看板块涨幅、成分中位数与涨跌家数。同组分时叠加共用交易分钟和昨收零轴，可查看各股同刻涨幅。小图与表格可切换查看。',
  },
  orderbook: {
    key: 'orderbook',
    batch: 'monitor',
    tag: 'P2 盯盘样板',
    title: '盘口五档',
    panelId: SAMPLE_PANEL_IDS.orderbook,
    file: 'src/panels/orderbook/OrderBookView.tsx',
    shared: ['panels/crossContext', 'canvas/PanelStates', 'ui/ScrollArea'],
    focus: '保留完整五档价量 0 悬停直读，新增挂单金额、委比委差、涨跌停封单状态、今日高低区间与均价偏离，以及跨源身份签（自选/涨停板数/龙虎榜）。',
  },
  ladder: {
    key: 'ladder',
    batch: 'monitor',
    tag: 'P2 盯盘样板',
    title: '连板天梯',
    panelId: SAMPLE_PANEL_IDS.ladder,
    file: 'src/panels/ladder/LadderView.tsx',
    shared: ['panels/pool', 'panels/crossContext', 'canvas/PanelStates'],
    focus: '顶置近 10 日空间高度周期摘要与当日主线题材一键高亮，悬停/点选个股全矩阵串联高亮跨日晋级路径，最新列融合板型（一/T）、自选星标与封单/题材读数。',
  },
  fundflow: {
    key: 'fundflow',
    batch: 'monitor',
    tag: 'P2 盯盘样板',
    title: '资金流向（合资金方向）',
    panelId: SAMPLE_PANEL_IDS.fundflow,
    file: 'src/panels/fundflow/FundFlowView.tsx',
    shared: ['panels/board', 'panels/crossContext', 'views/Bars', 'views/EmphasisLines', 'views/HeatGrid'],
    focus: '合并「资金流向」与「资金方向」：收敛为行业/概念/个股三入口，默认双极流入/流出并置，补回超大单、板块涨跌家数与领涨股，顶置拐头/价资背离/连续流入信号，个股榜唤醒主力vs散户博弈定性。',
  },
  anomaly: {
    key: 'anomaly',
    batch: 'monitor',
    tag: 'P2 盯盘样板',
    title: '异动监控',
    panelId: SAMPLE_PANEL_IDS.anomaly,
    file: 'src/panels/anomaly/AnomalyView.tsx',
    shared: ['panels/anomaly/aggregate', 'panels/crossContext', 'ui/Segmented', 'ui/SelectMenu', 'canvas/PanelStates'],
    focus: '顶置多空冲刺脉冲条、5分钟板块共振/财联社信号与最热异动行业 Top 4 一键筛选，接入自选/连板/龙虎榜身份签与「仅自选/连板」过滤，全量替换旧 .seg 与原生下拉框，按容器宽度分级收列。',
  },
}

const ALL_PANEL_KEYS: readonly PanelKey[] = [
  'markettemp',
  'breadth',
  'sentiment',
  'anomaly',
  'fundflow',
  'orderbook',
  'ladder',
  'kline',
  'futures',
  'board',
  'ranking',
  'lhb',
  'pool',
  'minute',
  'constituents',
]

function SampleCardHeader({
  spec,
  widthBadge,
  extra,
}: {
  spec: SpecItem
  widthBadge?: string
  extra?: ReactNode
}) {
  return (
    <div className="flex items-center justify-between gap-2 px-1">
      <div className="flex items-center gap-2 text-[11.5px]">
        <span className="font-medium text-muted">{spec.tag} · {spec.title}</span>
        {widthBadge && <span className="num rounded bg-seg px-1.5 py-0.5 text-[10.5px] text-faint">{widthBadge}</span>}
      </div>
      <div className="flex items-center gap-1.5">
        {extra}
        <InlineCitation
          label="校准依据"
          heading={`${spec.tag} · ${spec.title}`}
          badge="真实面板"
          width={320}
          facts={[
            {label: '组件源码', value: spec.file},
            {label: '复用原语', value: spec.shared.join(' · ')},
          ]}
        >
          {spec.focus}
        </InlineCitation>
      </div>
    </div>
  )
}

/** 样板间可拖拽缩放容器：底边拖高度，若传 onWidthChange 则支持右边与右下角自由二维缩放。 */
function ResizablePanelBox({
  height,
  onHeightChange,
  width,
  onWidthChange,
  minH = 360,
  maxH = 960,
  minW = 220,
  maxW = 1560,
  children,
}: {
  height: number
  onHeightChange: (h: number) => void
  width?: number
  onWidthChange?: (w: number) => void
  minH?: number
  maxH?: number
  minW?: number
  maxW?: number
  children: ReactNode
}) {
  function startDrag(axis: 'x' | 'y' | 'xy', e: React.PointerEvent<HTMLDivElement>) {
    e.preventDefault()
    const startX = e.clientX
    const startY = e.clientY
    const baseW = width ?? 0
    const baseH = height
    const target = e.currentTarget
    target.setPointerCapture(e.pointerId)
    const onMove = (ev: PointerEvent) => {
      if ((axis === 'y' || axis === 'xy')) {
        onHeightChange(Math.max(minH, Math.min(maxH, Math.round(baseH + (ev.clientY - startY)))))
      }
      if ((axis === 'x' || axis === 'xy') && onWidthChange) {
        onWidthChange(Math.max(minW, Math.min(maxW, Math.round(baseW + (ev.clientX - startX)))))
      }
    }
    const onUp = () => {
      target.removeEventListener('pointermove', onMove)
      target.removeEventListener('pointerup', onUp)
      target.removeEventListener('pointercancel', onUp)
    }
    target.addEventListener('pointermove', onMove)
    target.addEventListener('pointerup', onUp)
    target.addEventListener('pointercancel', onUp)
  }

  return (
    <div className="relative w-full" style={{height}}>
      <div className="h-full w-full">{children}</div>
      {/* 底边拖拽条：自由拉高/压矮容器 */}
      <div
        role="separator"
        aria-orientation="horizontal"
        title="按住上下拖动调整容器高度"
        onPointerDown={e => startDrag('y', e)}
        className="group absolute inset-x-4 -bottom-2 z-20 flex h-3.5 cursor-ns-resize items-center justify-center"
      >
        <span className="h-1 w-12 rounded-full bg-line transition-colors group-hover:bg-accent/70" />
      </div>
      {/* 右边与右下角拖拽柄（仅单卡二维缩放模式启用） */}
      {onWidthChange && (
        <>
          <div
            role="separator"
            aria-orientation="vertical"
            title="按住左右拖动调整容器宽度"
            onPointerDown={e => startDrag('x', e)}
            className="group absolute inset-y-4 -right-2 z-20 flex w-3.5 cursor-ew-resize items-center justify-center"
          >
            <span className="h-12 w-1 rounded-full bg-line transition-colors group-hover:bg-accent/70" />
          </div>
          <div
            role="separator"
            title="按住拖动同时缩放容器宽高"
            onPointerDown={e => startDrag('xy', e)}
            className="group absolute -bottom-2 -right-2 z-30 flex size-4 cursor-nwse-resize items-center justify-center"
          >
            <span className="size-2 rounded-br-[3px] border-b-2 border-r-2 border-faint transition-colors group-hover:border-accent" />
          </div>
        </>
      )}
    </div>
  )
}

const SAMPLE_SECTOR_BY_CODE: Record<string, {bk: string; name: string}> = {
  sz300750: {bk: 'BK1042', name: '电池'},
  sh688256: {bk: 'BK1000', name: '半导体'},
  sz300308: {bk: 'BK1000', name: '半导体'},
}

function buildSuperchartUniverse(): WatchItem[] {
  return SAMPLE_SYMBOLS.map(s => {
    const code = s.code.toLowerCase()
    const real = realSampleKline(code, 'qfq')
    const last = real && real.length > 0 ? real[real.length - 1] : null
    const price = last ? Number(last.close) : null
    const pct = last && last.changePercent !== '' && last.changePercent != null
      ? Number(last.changePercent)
      : null
    const kind: WatchItem['kind'] = /^(sh000|sz399|bj899)/.test(code)
      ? '指数'
      : /^(sh11|sz12)/.test(code)
        ? '转债'
        : '个股'
    return {
      code: s.code,
      name: s.name,
      kind,
      price: price != null && Number.isFinite(price) ? price : null,
      pct: pct != null && Number.isFinite(pct) ? pct : null,
      sector: SAMPLE_SECTOR_BY_CODE[code],
      note: s.tag,
    }
  })
}

const MARKET_VERSION_OPTIONS = [
  {value: 'p1', label: 'P1 新版'},
  {value: 'legacy', label: '现网旧版'},
  {value: 'compare', label: '新旧对照'},
] as const

function P1MarketFrame({
  kind,
  title,
  panel,
  dotClass = 'bg-accent',
}: {
  kind: 'markettemp' | 'breadth' | 'sentiment'
  title: string
  panel: PanelInstance
  dotClass?: string
}) {
  return (
    <article
      aria-label={`${title}（P1 样板）`}
      className="flex h-full min-h-0 flex-col overflow-hidden rounded-panel border border-line bg-panel shadow-panel"
    >
      <header className="flex h-9 flex-none items-center justify-between gap-2 overflow-hidden border-b border-row-line px-3.5">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <span className={`inline-block size-2 flex-none rounded-full ${dotClass}`} aria-hidden />
          <h2 className="min-w-0 truncate text-[13.5px] font-semibold text-fg">{title}</h2>
          <span className="flex-none rounded-[4px] bg-tile px-1.5 py-0.5 text-[10.5px] leading-none font-medium text-muted">
            P1 样板
          </span>
        </div>
        <span className="min-w-0 max-w-[42%] truncate text-right text-[11px] text-faint">未改动现网面板</span>
      </header>
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
        {kind === 'markettemp' && <MarketTempP1View panel={panel} />}
        {kind === 'breadth' && <BreadthP1View panel={panel} />}
        {kind === 'sentiment' && <SentimentP1View panel={panel} />}
      </div>
    </article>
  )
}

const MONITOR_VERSION_OPTIONS = [
  {value: 'p2', label: 'P2 新版'},
  {value: 'legacy', label: '现网旧版'},
  {value: 'compare', label: '新旧对照'},
] as const

const ORDERBOOK_DEMO_OPTIONS = [
  {value: 'live', label: '当前联动标的'},
  {value: 'limit_up', label: '涨停封板态'},
  {value: 'limit_down', label: '跌停封死态'},
] as const

function P2MonitorFrame({
  kind,
  title,
  panel,
  symbolLabel,
  subtitle,
  demoMode,
}: {
  kind: 'orderbook' | 'ladder' | 'fundflow' | 'anomaly'
  title: string
  panel: PanelInstance
  symbolLabel?: string
  subtitle?: string
  demoMode?: OrderBookDemoMode
}) {
  return (
    <article
      aria-label={`${title}（P2 样板）`}
      className="flex h-full min-h-0 flex-col overflow-hidden rounded-panel border border-line bg-panel shadow-panel"
    >
      <header className="flex h-9 flex-none items-center justify-between gap-2 overflow-hidden border-b border-row-line px-3.5">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <span className="inline-block size-2 flex-none rounded-full bg-muted" aria-hidden />
          <h2 className="min-w-0 truncate text-[13.5px] font-semibold text-fg">{title}</h2>
          {symbolLabel && <span className="num truncate text-[12px] text-muted">{symbolLabel}</span>}
          <span className="flex-none rounded-[4px] bg-tile px-1.5 py-0.5 text-[10.5px] leading-none font-medium text-muted">
            P2 样板
          </span>
        </div>
        <span className="min-w-0 max-w-[42%] truncate text-right text-[11px] text-faint">{subtitle ?? '未改动现网面板'}</span>
      </header>
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
        {kind === 'orderbook' && <OrderBookP2View panel={panel} demoMode={demoMode} />}
        {kind === 'ladder' && <LadderP2View panel={panel} />}
        {kind === 'fundflow' && <FundFlowP2View panel={panel} />}
        {kind === 'anomaly' && <AnomalyP2View panel={panel} />}
      </div>
    </article>
  )
}

export function ComponentWorkbenchPage() {
  useDocumentTheme()
  const [ready, setReady] = useState(false)
  const [batch, setBatch] = useState<WorkbenchBatch>(initialBatch)
  const [stageLayout, setStageLayout] = useState<StageLayout>(startInArchive ? 'focus' : 'stage')
  const [focusKey, setFocusKey] = useState<PanelKey>(startInArchive ? 'minute' : 'kline')
  const [focusPreset, setFocusPreset] = useState<FocusWidthPreset>('1200')
  const [focusPx, setFocusPx] = useState<number>(1120)
  const [focusH, setFocusH] = useState<number>(680)
  const [klineStageH, setKlineStageH] = useState<number>(680)
  const [klineWide, setKlineWide] = useState<boolean>(false)
  const [scenario, setScenario] = useState<SampleScenario>(initialScenario)
  const [demoMenuVal, setDemoMenuVal] = useState('change_pct')
  const [showPrimitives, setShowPrimitives] = useState(false)
  const [showCardHeaders, setShowCardHeaders] = useState(false)
  const [marketVersion, setMarketVersion] = useState<MarketVersion>(initialMarketVersion)
  const [monitorVersion, setMonitorVersion] = useState<MonitorVersion>(initialMonitorVersion)
  const [orderbookDemo, setOrderbookDemo] = useState<OrderBookDemoMode>('live')
  const [legacyFlowKind, setLegacyFlowKind] = useState<'fundflow' | 'flowbars'>('fundflow')
  const [docTick, setDocTick] = useState(0)

  const [superchartUniverse, setSuperchartUniverse] = useState<WatchItem[]>(() => {
    const base = buildSuperchartUniverse()
    try {
      const saved = window.localStorage.getItem(STORAGE_WATCHLIST_KEY)
      if (!saved) return base
      const extras = JSON.parse(saved) as WatchItem[]
      const existing = new Set(base.map(b => b.code.toLowerCase()))
      const merged = [...base]
      for (const it of extras) {
        if (it?.code && !existing.has(it.code.toLowerCase())) {
          existing.add(it.code.toLowerCase())
          merged.push(it)
        }
      }
      return merged
    } catch {
      return base
    }
  })

  // 真实实时行情模式下批量刷新自选最新价与涨跌幅（每 20 秒同步）
  const universeCodesKey = useMemo(
    () => superchartUniverse.map(u => u.code.toLowerCase()).join(','),
    [superchartUniverse],
  )
  useEffect(() => {
    if (scenario !== 'live') {
      // 切离实时行情态时，把内置样例标的恢复到固定归档价，避免腾讯实时价残留到演示模式
      const baseByCode = new Map(buildSuperchartUniverse().map(b => [b.code.toLowerCase(), b]))
      setSuperchartUniverse(prev =>
        prev.map(item => {
          const base = baseByCode.get(item.code.toLowerCase())
          return base ? {...item, price: base.price, pct: base.pct, note: base.note} : item
        }),
      )
      return
    }
    let alive = true
    const refresh = () => {
      const codes = universeCodesKey.split(',').filter(Boolean)
      if (codes.length === 0) return
      void fetchLiveQuotes(codes).then(list => {
        if (!alive || list.length === 0) return
        const byCode = new Map(list.map(q => [q.code.toLowerCase(), q]))
        setSuperchartUniverse(prev =>
          prev.map(item => {
            const q = byCode.get(item.code.toLowerCase())
            if (!q) return item
            return {
              ...item,
              name: q.name || item.name,
              price: q.price ?? item.price,
              pct: q.pct ?? item.pct,
              note: q.date ? `实时行情 ${q.date}${q.time ? ` ${q.time}` : ''}` : item.note,
            }
          }),
        )
      }).catch(() => {})
    }
    refresh()
    const id = window.setInterval(refresh, 20_000)
    return () => { alive = false; window.clearInterval(id) }
  }, [scenario, universeCodesKey])

  useEffect(() => {
    const mo = new MutationObserver(() => setDocTick(t => t + 1))
    mo.observe(document.documentElement, {attributes: true, attributeFilter: ['data-theme', 'data-updown', 'data-palette']})
    return () => mo.disconnect()
  }, [])

  // 样板间交互验证：双击任意个股名称/代码统一打开「个股上下文」展台（指数直跳超级图表）
  useEffect(() => {
    const onDoubleClick = (event: MouseEvent) => {
      const hit = resolveStockDblClickTarget(event.target)
      if (!hit) return
      const {code: lower, name} = hit
      event.preventDefault()
      event.stopPropagation()
      if (/^(sh000|sz399|bj899)/.test(lower)) {
        void execute('link.setSymbol', {link: '1', code: lower, name})
        setBatch('superchart')
        return
      }
      const sec = SAMPLE_SECTOR_BY_CODE[lower]
      void execute('stock.openContext', {
        code: lower,
        name,
        ...(sec ? {bk: sec.bk, sector: sec.name} : {}),
      })
    }
    document.addEventListener('dblclick', onDoubleClick, true)
    return () => document.removeEventListener('dblclick', onDoubleClick, true)
  }, [])

  useEffect(() => {
    initSampleWorkbenchState()
    if (initialScenario !== 'ok') {
      applySampleScenario(initialScenario)
      if (initialScenario === 'archive') selectArchivedStock()
    }
    setReady(true)
  }, [])

  const theme = useStore(app, s => s.theme)
  const upDown = useStore(app, s => s.upDown)
  const density = useStore(app, s => s.density)
  const panels = useStore(app, s => s.panels)
  const currentLink = useStore(app, s => activeLayout(s).links['1'])

  const activeTheme: 'light' | 'dark' = theme === 'dark' ? 'dark' : 'light'

  useEffect(() => {
    // 清理早期试色卡可能残留在 documentElement 上的行内变量，唯一信任 theme.css
    applyPalettePreset('default', activeTheme)
  }, [activeTheme])
  const currentSym = currentLink?.symbol?.code ?? 'sz300750'
  const currentBk = currentLink?.sector?.bk ?? 'BK1042'
  const activeScenario = SAMPLE_SCENARIOS.find(s => s.id === scenario) ?? SAMPLE_SCENARIOS[0]

  function pickScenario(next: SampleScenario) {
    setScenario(next)
    applySampleScenario(next)
    if (next === 'archive') {
      setBatch('kline')
      setStageLayout('focus')
      setFocusKey('minute')
      selectArchivedStock()
    }
  }

  function pickBatch(next: WorkbenchBatch) {
    setBatch(next)
    if (next === 'superchart' || next === 'fupan') {
      setStageLayout('stage')
      return
    }
    if (stageLayout === 'focus') {
      setFocusKey(
        next === 'market'
          ? 'markettemp'
          : next === 'monitor'
            ? 'anomaly'
            : next === 'kline'
              ? 'kline'
              : next === 'batch2'
                ? 'futures'
                : 'pool',
      )
    }
  }

  function pickFocusPreset(next: FocusWidthPreset) {
    setFocusPreset(next)
    const found = FOCUS_WIDTHS.find(w => w.value === next)
    if (found) setFocusPx(found.px)
  }

  const minutePanelForDrawer = panels[SPECS.minute.panelId]
  const superchartDrawerWidgets = useMemo<readonly RightDrawerWidgetDef[] | undefined>(() => {
    if (!minutePanelForDrawer) return undefined
    return [
      {id: 'watchlist', label: '自选', render: ctx => ctx.defaultWatchlist},
      {id: 'minute', label: '分时', render: () => <MinuteView panel={minutePanelForDrawer} />},
      {id: 'overview', label: '概览', render: ctx => ctx.defaultOverview},
      {id: 'orderbook', label: '盘口', render: () => <OrderBookView panel={minutePanelForDrawer} />},
      {id: 'notice', label: '公告', render: () => <NoticeView panel={minutePanelForDrawer} />},
      {id: 'research', label: '研报', render: () => <ResearchView panel={minutePanelForDrawer} />},
    ]
  }, [minutePanelForDrawer])

  if (!ready) return null

  const scenarioDot =
    scenario === 'ok' || scenario === 'live'
      ? 'bg-live'
      : scenario === 'stale' || scenario === 'partial' || scenario === 'unavailable'
        ? 'bg-warn'
        : 'bg-faint'
  const replaying = scenario === 'archive'

  const marketTempPanel = panels[SPECS.markettemp.panelId]
  const breadthPanel = panels[SPECS.breadth.panelId]
  const sentimentPanel = panels[SPECS.sentiment.panelId]
  const klinePanel = panels[SPECS.kline.panelId]
  const minutePanel = panels[SPECS.minute.panelId]
  const poolPanel = panels[SPECS.pool.panelId]
  const consPanel = panels[SPECS.constituents.panelId]
  const futuresPanel = panels[SPECS.futures.panelId]
  const boardPanel = panels[SPECS.board.panelId]
  const rankingPanel = panels[SPECS.ranking.panelId]
  const lhbPanel = panels[SPECS.lhb.panelId]
  const orderbookPanel = panels[SPECS.orderbook.panelId]
  const ladderPanel = panels[SPECS.ladder.panelId]
  const fundflowPanel = panels[SPECS.fundflow.panelId]
  const flowbarsPanel = panels[SAMPLE_PANEL_IDS.flowbars]
  const anomalyPanel = panels[SPECS.anomaly.panelId]
  const focusedSpec = SPECS[focusKey]
  const focusedPanel = panels[focusedSpec.panelId]

  return (
    <div className="flex h-screen min-w-0 flex-col bg-bg text-fg">
      <ConfirmDialog />
      <ToastHost />
      <MaximizeHost />
      <StageHost />
      <PointGuide />

      {/* 精简单行顶栏：批次切换 + 场景联动 + 检视与工具收纳 */}
      <header className="z-20 flex min-h-[46px] flex-none flex-wrap items-center justify-between gap-2.5 border-b border-line bg-panel/92 px-4 py-1.5 backdrop-blur-md">
        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-1.5">
            <span className="size-2 rounded-full bg-accent" aria-hidden />
            <h1 className="text-[13px] font-semibold tracking-tight">观澜 · 样板台</h1>
            <InlineCitation
              tone="accent"
              align="start"
              width={308}
              label={scenario === 'live' ? '实时行情' : replaying ? '分时归档' : '演示快照'}
              heading={scenario === 'live' ? '开发态实时 A 股行情代理' : replaying ? '腾讯分时归档' : '开发态统一模拟快照（11 块面板）'}
              badge={scenario === 'live' ? '腾讯直连' : replaying ? minuteArchive.date : '2026-11-06'}
              facts={scenario === 'live' ? [
                {label: 'K 线范围', value: '全市场 A 股 / 指数 / ETF / 转债，日周月及 1–60 分钟'},
                {label: '复权与指标', value: '真实前/后/不复权，含逐日换手率与成交额'},
                {label: '隔离策略', value: '仅浏览器开发态有效，绝不写入正式桌面配置'},
              ] : replaying ? [
                {label: '覆盖标的', value: minuteArchive.stock.name},
                {label: '归档范围', value: '个股分时。板块价格分时缺档'},
                {label: '其他面板', value: '独立演示资料'},
              ] : [
                {label: '对齐口径', value: '全量样板共用同一份 2026-11-06 证券快照与盘中脉搏'},
                {label: '数据日期', value: '2026-11-06 15:00'},
                {label: '页脚规则', value: '保留已知日期在前，来源缺失合并为一句'},
              ]}
            >
              仅作开发态样式与跨面板联动校准，不写入用户桌面布局或自选存档。
            </InlineCitation>
          </div>

          <Segmented
            ariaLabel="样板批次"
            value={batch}
            options={[
              {value: 'superchart', label: '超图', title: '四区超级图表样板（画线、回放、结构对象、自选速切与 AI 共享口径）'},
              {value: 'market', label: '三巨头', count: 3, title: '核心看盘三巨头：大盘温度 · 涨跌分布 · 短线情绪'},
              {value: 'monitor', label: '盯盘', count: 4, title: 'P2 盯盘与资金全四板：异动监控 + 盘口五档 + 资金流向（合资金方向） + 连板天梯'},
              {value: 'kline', label: 'K线', count: 2, title: '统一 K 线新样板（4组原式）+ 分时走势并排联动'},
              {value: 'batch2', label: '四板', count: 4, title: '扩展四板：期货日线 · 板块榜单 · 行情排行 · 龙虎榜'},
              {value: 'batch1', label: '三板', count: 3, title: '首批三板：分时走势 · 涨停池 · 板块成分股'},
              {value: 'fupan', label: '复盘', count: 4, title: '复盘工作台：ACP 通用会话页 · 每日报告只读 · 实况情绪轴 · ACP 权限弹层'},
            ]}
            onChange={pickBatch}
          />
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <SelectMenu
            ariaLabel="数据状态样例"
            leadingDot={scenarioDot}
            value={scenario}
            menuMinWidth={256}
            options={SAMPLE_SCENARIOS.map(s => ({
              value: s.id,
              label: s.label,
              hint: s.summary,
            }))}
            onChange={pickScenario}
            title={activeScenario.summary}
          />
          {!replaying && (
            <>
              <ToolbarSep />
              <SelectMenu
                ariaLabel="联动组标的"
                prefix="标的 · "
                value={currentSym.toLowerCase()}
                menuMinWidth={228}
                options={(() => {
                  const baseOpts = SAMPLE_SYMBOLS.map(sym => ({
                    value: sym.code.toLowerCase(),
                    label: sym.name,
                    badge: sym.code,
                    hint: sym.tag,
                  }))
                  const curLow = currentSym.toLowerCase()
                  if (baseOpts.some(o => o.value === curLow)) return baseOpts
                  const curItem = superchartUniverse.find(u => u.code.toLowerCase() === curLow)
                  return [
                    {
                      value: curLow,
                      label: currentLink?.symbol?.name ?? curItem?.name ?? currentSym,
                      badge: currentSym,
                      hint: curItem?.note ?? '当前实时搜索标的',
                    },
                    ...baseOpts,
                  ]
                })()}
                onChange={code => {
                  const found =
                    SAMPLE_SYMBOLS.find(s => s.code.toLowerCase() === code) ??
                    superchartUniverse.find(u => u.code.toLowerCase() === code)
                  if (found) void execute('link.setSymbol', {link: '1', code: found.code, name: found.name})
                }}
              />
              <SelectMenu
                ariaLabel="联动组板块"
                prefix="板块 · "
                value={currentBk.toUpperCase()}
                menuMinWidth={218}
                options={(() => {
                  const baseOpts = SAMPLE_SECTORS.map(sec => ({
                    value: sec.bk,
                    label: sec.name,
                    badge: sec.bk,
                    hint: sec.hint,
                  }))
                  const curUp = currentBk.toUpperCase()
                  if (baseOpts.some(o => o.value === curUp)) return baseOpts
                  return [
                    {
                      value: curUp,
                      label: currentLink?.sector?.name ?? curUp,
                      badge: curUp,
                      hint: '当前联动选中板块',
                    },
                    ...baseOpts,
                  ]
                })()}
                onChange={bk => {
                  const found = SAMPLE_SECTORS.find(s => s.bk === bk)
                  if (found) void execute('link.setSector', {link: '1', bk: found.bk, name: found.name})
                }}
              />
            </>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          {batch !== 'superchart' && (
            <SelectMenu
              ariaLabel="画布检视布局"
              variant="quiet"
              value={stageLayout}
              menuMinWidth={196}
              options={[
                {value: 'stage', label: '主次舞台', hint: '1:1 桌面视觉比例，支持底边拖高'},
                {value: 'focus', label: '单卡缩放', hint: '单块面板自由二维拖拽宽高'},
                {value: 'board', label: '并排全景', hint: '同屏并排核对高密度呼吸感'},
              ]}
              onChange={setStageLayout}
            />
          )}

          <button
            type="button"
            className="ib"
            aria-label={activeTheme === 'dark' ? '切回浅色瓷面' : '切到深色主题'}
            title={activeTheme === 'dark' ? '切回浅色瓷面' : '切到深色主题'}
            onClick={() => void execute('settings.setTheme', {value: activeTheme === 'dark' ? 'light' : 'dark'})}
          >
            {activeTheme === 'dark' ? <Sun size={15} /> : <Moon size={15} />}
          </button>

          <PopoverPanel
            ariaLabel="工作台外观与检视设置"
            width={264}
            trigger={({open, toggle, ref}) => (
              <ToolbarButton ref={ref} active={open || showPrimitives || showCardHeaders} onClick={toggle}>
                <SlidersHorizontal size={13} />
                <span>外观与校准</span>
              </ToolbarButton>
            )}
          >
            {() => (
              <div className="flex flex-col gap-3">
                <div className="flex flex-col gap-1.5">
                  <span className="text-[11px] text-faint">主题表面</span>
                  <Segmented
                    ariaLabel="主题切换"
                    value={activeTheme}
                    options={[
                      {value: 'light', label: '浅色瓷面'},
                      {value: 'dark', label: '深色暗底'},
                    ]}
                    onChange={t => void execute('settings.setTheme', {value: t})}
                    className="w-full justify-between"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <span className="text-[11px] text-faint">涨跌语义色</span>
                  <Segmented
                    ariaLabel="涨跌色映射"
                    value={upDown}
                    options={[
                      {value: 'red-up', label: '红涨绿跌'},
                      {value: 'green-up', label: '绿涨红跌'},
                    ]}
                    onChange={mode => void execute('settings.setUpDown', {value: mode})}
                    className="w-full justify-between"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <span className="text-[11px] text-faint">表格行高呼吸度</span>
                  <Segmented
                    ariaLabel="行高密度"
                    value={density}
                    options={[
                      {value: 'standard', label: '32px 舒展'},
                      {value: 'compact', label: '26px 紧凑'},
                    ]}
                    onChange={d => void execute('settings.setDensity', {value: d})}
                    className="w-full justify-between"
                  />
                </div>
                {batch !== 'superchart' && (
                  <div className="flex flex-col gap-1.5 border-t border-row-line pt-2.5">
                    <span className="text-[11px] text-faint">样板校准辅助</span>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[12px] text-muted">卡片外层校准头</span>
                      <ToolbarButton
                        variant="subtle"
                        active={showCardHeaders}
                        onClick={() => setShowCardHeaders(v => !v)}
                      >
                        {showCardHeaders ? '已显示' : '已隐藏'}
                      </ToolbarButton>
                    </div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[12px] text-muted">原语基线与覆盖台账</span>
                      <ToolbarButton
                        variant="subtle"
                        active={showPrimitives}
                        onClick={() => setShowPrimitives(v => !v)}
                      >
                        <Layers size={12} />
                        <span>{showPrimitives ? '收起' : '展开'}</span>
                      </ToolbarButton>
                    </div>
                  </div>
                )}
                <div className="border-t border-row-line pt-2">
                  <a
                    href="/component-examples.html"
                    className="flex items-center justify-between rounded-ctl px-2 py-1.5 text-[12px] text-fg transition-colors hover:bg-hover"
                  >
                    <span>设计基石与纯原语规范页</span>
                    <ArrowUpRight size={13} className="text-faint" />
                  </a>
                </div>
              </div>
            )}
          </PopoverPanel>
        </div>
      </header>

      {/* 非正常态时仅浮现一条克制的单行提示，平时（含真实实时行情与正常态）完全隐去 */}
      {scenario !== 'ok' && scenario !== 'live' && (
        <div className="anim-status-in flex flex-none items-center justify-between gap-3 border-b border-line-soft bg-tile px-5 py-1.5 text-[11.5px] text-muted">
          <span>
            <b className="font-medium text-fg">{activeScenario.label}：</b>
            {activeScenario.summary}
          </span>
          <ToolbarButton onClick={() => pickScenario('ok')}>{replaying ? '返回演示' : '恢复正常态'}</ToolbarButton>
        </div>
      )}

      {/* 主画布：超级图表走整屏工作台，其余批次走宽裕留白主次舞台 */}
      {batch === 'superchart' ? (
        <main className="flex min-h-0 flex-1 flex-col p-2.5">
          <div className="min-h-0 flex-1">
            <SuperchartShowroomView
              symbol={currentLink?.symbol ?? {code: 'sz300750', name: '宁德时代', type: 'stock'}}
              universe={superchartUniverse}
              themeKey={`${theme}:${upDown}:${docTick}`}
              liveMarket={scenario === 'live'}
              drawerWidgets={superchartDrawerWidgets}
              defaultTopWidgetId="watchlist"
              defaultBottomWidgetId="overview"
              onChangeSymbol={item => {
                void execute('link.setSymbol', {link: '1', code: item.code, name: item.name})
              }}
              onAddToUniverse={item => {
                setSuperchartUniverse(prev => {
                  if (prev.some(u => u.code.toLowerCase() === item.code.toLowerCase())) return prev
                  const next = [item, ...prev]
                  try {
                    const baseCodes = new Set(SAMPLE_SYMBOLS.map(s => s.code.toLowerCase()))
                    const extras = next.filter(u => !baseCodes.has(u.code.toLowerCase()))
                    window.localStorage.setItem(STORAGE_WATCHLIST_KEY, JSON.stringify(extras))
                  } catch {}
                  return next
                })
              }}
            />
          </div>
        </main>
      ) : batch === 'fupan' ? (
        <main className="flex min-h-0 flex-1 flex-col overflow-auto p-2.5">
          <FupanShowroom />
        </main>
      ) : (
      <main className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex max-w-[1640px] flex-col gap-5 p-5">
          {batch === 'market' && (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-[11px] bg-panel/85 px-4 py-2 ring-1 ring-line-soft">
              <div className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5 text-[12px]">
                <span className="font-semibold text-fg">市场三巨头 · P1 样板原型</span>
                <span className="text-[11.5px] text-muted">
                  大盘温度（原位防压轴异动 + 剪刀差诊断 + 红绿量能比）· 涨跌分布（11档直方 + 分市场/超5% + 10日热力）· 短线情绪（晋级阶梯 + 昨涨停去向 + 主线题材 + 盘中脉冲）
                </span>
              </div>
              <Segmented
                ariaLabel="三巨头版本对照切换"
                value={marketVersion}
                options={MARKET_VERSION_OPTIONS}
                onChange={setMarketVersion}
              />
            </div>
          )}

          {stageLayout === 'stage' && batch === 'market' && marketVersion === 'compare' && (
            <section aria-label="市场三巨头新旧对照" className="flex flex-col gap-6">
              {marketTempPanel && (
                <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
                  <div className="flex min-w-0 flex-col gap-1.5">
                    <span className="px-1 text-[11.5px] font-medium text-muted">现网旧版 · 大盘温度</span>
                    <div className="h-[510px] w-full"><PanelFrame panel={marketTempPanel} /></div>
                  </div>
                  <div className="flex min-w-0 flex-col gap-1.5">
                    <span className="px-1 text-[11.5px] font-medium text-accent">P1 新版 · 大盘温度（原位防压轴异动 + 剪刀差结论 + 红绿量能比）</span>
                    <div className="h-[510px] w-full"><P1MarketFrame kind="markettemp" title="大盘温度" panel={marketTempPanel} dotClass="bg-chart-price" /></div>
                  </div>
                </div>
              )}
              {breadthPanel && (
                <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
                  <div className="flex min-w-0 flex-col gap-1.5">
                    <span className="px-1 text-[11.5px] font-medium text-muted">现网旧版 · 涨跌分布</span>
                    <div className="h-[530px] w-full"><PanelFrame panel={breadthPanel} /></div>
                  </div>
                  <div className="flex min-w-0 flex-col gap-1.5">
                    <span className="px-1 text-[11.5px] font-medium text-accent">P1 新版 · 涨跌分布（竖向直方 + 常驻分市场/超5% + 10日热力 + 盘中曲线）</span>
                    <div className="h-[530px] w-full"><P1MarketFrame kind="breadth" title="涨跌分布" panel={breadthPanel} dotClass="bg-muted" /></div>
                  </div>
                </div>
              )}
              {sentimentPanel && (
                <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
                  <div className="flex min-w-0 flex-col gap-1.5">
                    <span className="px-1 text-[11.5px] font-medium text-muted">现网旧版 · 短线情绪</span>
                    <div className="h-[520px] w-full"><PanelFrame panel={sentimentPanel} /></div>
                  </div>
                  <div className="flex min-w-0 flex-col gap-1.5">
                    <span className="px-1 text-[11.5px] font-medium text-accent">P1 新版 · 短线情绪（合并晋级梯 + 昨涨停去向 + 主线题材 + 封板率脉冲）</span>
                    <div className="h-[520px] w-full"><P1MarketFrame kind="sentiment" title="短线情绪" panel={sentimentPanel} dotClass="bg-up" /></div>
                  </div>
                </div>
              )}
            </section>
          )}

          {stageLayout === 'stage' && batch === 'market' && marketVersion !== 'compare' && (
            <section aria-label="市场三巨头主次舞台" className="grid grid-cols-1 gap-5 xl:grid-cols-12">
              {marketTempPanel && (
                <div className="flex min-w-0 flex-col gap-1.5 xl:col-span-7">
                  {showCardHeaders && <SampleCardHeader spec={SPECS.markettemp} />}
                  <div className="h-[510px] w-full">
                    {marketVersion === 'p1'
                      ? <P1MarketFrame kind="markettemp" title="大盘温度" panel={marketTempPanel} dotClass="bg-chart-price" />
                      : <PanelFrame panel={marketTempPanel} />}
                  </div>
                </div>
              )}
              {breadthPanel && (
                <div className="flex min-w-0 flex-col gap-1.5 xl:col-span-5">
                  {showCardHeaders && <SampleCardHeader spec={SPECS.breadth} />}
                  <div className="h-[510px] w-full">
                    {marketVersion === 'p1'
                      ? <P1MarketFrame kind="breadth" title="涨跌分布" panel={breadthPanel} dotClass="bg-muted" />
                      : <PanelFrame panel={breadthPanel} />}
                  </div>
                </div>
              )}
              {sentimentPanel && (
                <div className="flex min-w-0 flex-col gap-1.5 xl:col-span-12">
                  {showCardHeaders && <SampleCardHeader spec={SPECS.sentiment} />}
                  <div className="h-[510px] w-full">
                    {marketVersion === 'p1'
                      ? <P1MarketFrame kind="sentiment" title="短线情绪" panel={sentimentPanel} dotClass="bg-up" />
                      : <PanelFrame panel={sentimentPanel} />}
                  </div>
                </div>
              )}
            </section>
          )}

          {batch === 'monitor' && (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-[11px] bg-panel/85 px-4 py-2 ring-1 ring-line-soft">
              <div className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5 text-[12px]">
                <span className="font-semibold text-fg">P2 盯盘与资金全四板 · 4/4 异动监控 + 盘口五档 + 资金流向（合资金方向） + 连板天梯</span>
                <span className="text-[11.5px] text-muted">
                  点选异动个股、资金个股或天梯股票均实时联动右侧盘口五档；点击行业同步联动组板块
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {monitorVersion !== 'legacy' && (
                  <Segmented
                    ariaLabel="盘口状态演示"
                    value={orderbookDemo}
                    options={ORDERBOOK_DEMO_OPTIONS}
                    onChange={setOrderbookDemo}
                  />
                )}
                <Segmented
                  ariaLabel="盯盘版本对照切换"
                  value={monitorVersion}
                  options={MONITOR_VERSION_OPTIONS}
                  onChange={setMonitorVersion}
                />
              </div>
            </div>
          )}

          {stageLayout === 'stage' && batch === 'monitor' && (
            monitorVersion === 'compare' ? (
              <section aria-label="盯盘新旧对照" className="flex flex-col gap-6">
                {anomalyPanel && (
                  <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
                    <div className="flex min-w-0 flex-col gap-1.5">
                      <span className="px-1 text-[11.5px] font-medium text-muted">现网旧版 · 异动监控</span>
                      <div className="h-[545px] w-full"><PanelFrame panel={anomalyPanel} /></div>
                    </div>
                    <div className="flex min-w-0 flex-col gap-1.5">
                      <span className="px-1 text-[11.5px] font-medium text-accent">P2 新版 · 异动监控（多空冲刺条 + 共振快报 + 热门行业/自选连板一键筛 + 跨源身份）</span>
                      <div className="h-[545px] w-full">
                        <P2MonitorFrame
                          kind="anomaly"
                          title="异动监控"
                          subtitle="单击联动盘口 · 右键上下文/加自选"
                          panel={anomalyPanel}
                        />
                      </div>
                    </div>
                  </div>
                )}
                {fundflowPanel && (
                  <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
                    <div className="flex min-w-0 flex-col gap-1.5">
                      <div className="flex items-center justify-between gap-2 px-1">
                        <span className="text-[11.5px] font-medium text-muted">
                          现网旧版 · {legacyFlowKind === 'fundflow' ? '资金流向' : '资金方向'}（原两张面板）
                        </span>
                        <Segmented
                          ariaLabel="旧版资金面板对照切换"
                          value={legacyFlowKind}
                          options={[
                            {value: 'fundflow', label: '旧·资金流向'},
                            {value: 'flowbars', label: '旧·资金方向'},
                          ]}
                          onChange={setLegacyFlowKind}
                        />
                      </div>
                      <div className="h-[560px] w-full">
                        <PanelFrame panel={legacyFlowKind === 'flowbars' && flowbarsPanel ? flowbarsPanel : fundflowPanel} />
                      </div>
                    </div>
                    <div className="flex min-w-0 flex-col gap-1.5">
                      <span className="px-1 py-1 text-[11.5px] font-medium text-accent">
                        P2 新版 · 资金流向（已合并「资金方向」双极视野 + 超大单/涨跌家数 + 盘中信号 + 主力vs散户）
                      </span>
                      <div className="h-[560px] w-full">
                        <P2MonitorFrame
                          kind="fundflow"
                          title="资金流向"
                          subtitle="已合并资金方向 · 单击联动 · 双击看板"
                          panel={fundflowPanel}
                        />
                      </div>
                    </div>
                  </div>
                )}
                {ladderPanel && (
                  <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
                    <div className="flex min-w-0 flex-col gap-1.5">
                      <span className="px-1 text-[11.5px] font-medium text-muted">现网旧版 · 连板天梯</span>
                      <div className="h-[460px] w-full"><PanelFrame panel={ladderPanel} /></div>
                    </div>
                    <div className="flex min-w-0 flex-col gap-1.5">
                      <span className="px-1 text-[11.5px] font-medium text-accent">P2 新版 · 连板天梯（空间高度周期 + 主线题材高亮 + 跨日轨迹串联 + 板型/封单）</span>
                      <div className="h-[460px] w-full">
                        <P2MonitorFrame kind="ladder" title="连板天梯" panel={ladderPanel} />
                      </div>
                    </div>
                  </div>
                )}
                {orderbookPanel && (
                  <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
                    <div className="flex min-w-0 flex-col gap-1.5">
                      <span className="px-1 text-[11.5px] font-medium text-muted">现网旧版 · 盘口五档</span>
                      <div className="h-[545px] w-full max-w-[460px]"><PanelFrame panel={orderbookPanel} /></div>
                    </div>
                    <div className="flex min-w-0 flex-col gap-1.5">
                      <span className="px-1 text-[11.5px] font-medium text-accent">P2 新版 · 盘口五档（挂单额 + 委比 + 封板态 + 日内区间 + 跨源身份）</span>
                      <div className="h-[545px] w-full max-w-[460px]">
                        <P2MonitorFrame
                          kind="orderbook"
                          title="盘口五档"
                          symbolLabel={`${currentLink?.symbol?.name ?? ''} ${currentSym}`.trim()}
                          panel={orderbookPanel}
                          demoMode={orderbookDemo}
                        />
                      </div>
                    </div>
                  </div>
                )}
              </section>
            ) : monitorVersion === 'legacy' ? (
              <section aria-label="盯盘现网旧版" className="grid grid-cols-1 gap-5 xl:grid-cols-12">
                {anomalyPanel && (
                  <div className="h-[545px] w-full xl:col-span-8"><PanelFrame panel={anomalyPanel} /></div>
                )}
                {orderbookPanel && (
                  <div className="h-[545px] w-full xl:col-span-4"><PanelFrame panel={orderbookPanel} /></div>
                )}
                {fundflowPanel && (
                  <div className="h-[540px] w-full xl:col-span-12"><PanelFrame panel={fundflowPanel} /></div>
                )}
                {ladderPanel && (
                  <div className="h-[440px] w-full xl:col-span-12"><PanelFrame panel={ladderPanel} /></div>
                )}
              </section>
            ) : (
              <section aria-label="盯盘 P2 样板" className="grid grid-cols-1 gap-5 xl:grid-cols-12">
                {anomalyPanel && (
                  <div className="flex min-w-0 flex-col gap-1.5 xl:col-span-8">
                    {showCardHeaders && <SampleCardHeader spec={SPECS.anomaly} />}
                    <div className="h-[545px] w-full">
                      <P2MonitorFrame
                        kind="anomaly"
                        title="异动监控"
                        subtitle="多空冲刺 · 板块共振 · 单击联动盘口"
                        panel={anomalyPanel}
                      />
                    </div>
                  </div>
                )}
                {orderbookPanel && (
                  <div className="flex min-w-0 flex-col gap-1.5 xl:col-span-4">
                    {showCardHeaders && <SampleCardHeader spec={SPECS.orderbook} />}
                    <div className="h-[545px] w-full">
                      <P2MonitorFrame
                        kind="orderbook"
                        title="盘口五档"
                        symbolLabel={`${currentLink?.symbol?.name ?? ''} ${currentSym}`.trim()}
                        panel={orderbookPanel}
                        demoMode={orderbookDemo}
                      />
                    </div>
                  </div>
                )}
                {fundflowPanel && (
                  <div className="flex min-w-0 flex-col gap-1.5 xl:col-span-12">
                    {showCardHeaders && <SampleCardHeader spec={SPECS.fundflow} />}
                    <div className="h-[560px] w-full">
                      <P2MonitorFrame
                        kind="fundflow"
                        title="资金流向"
                        subtitle="合并原资金方向 · 单击联动 · 双击看板"
                        panel={fundflowPanel}
                      />
                    </div>
                  </div>
                )}
                {ladderPanel && (
                  <div className="flex min-w-0 flex-col gap-1.5 xl:col-span-12">
                    {showCardHeaders && <SampleCardHeader spec={SPECS.ladder} />}
                    <div className="h-[430px] w-full">
                      <P2MonitorFrame kind="ladder" title="连板天梯" subtitle="悬停串联跨日路径 · 点击联动右侧盘口" panel={ladderPanel} />
                    </div>
                  </div>
                )}
              </section>
            )
          )}

          {stageLayout === 'stage' && batch === 'kline' && (
            <section aria-label="新K线样板主次舞台" className="grid grid-cols-1 gap-5 xl:grid-cols-12">
              {klinePanel && (
                <div className={klineWide ? 'flex min-w-0 flex-col gap-1.5 xl:col-span-12' : 'flex min-w-0 flex-col gap-1.5 xl:col-span-8'}>
                  {showCardHeaders ? (
                    <SampleCardHeader
                      spec={SPECS.kline}
                      widthBadge={`高 ${klineStageH}px · 底边可拖`}
                      extra={
                        <ToolbarButton
                          variant="subtle"
                          active={klineWide}
                          onClick={() => setKlineWide(v => !v)}
                          title={klineWide ? '还原 8:4 并排视图' : '横向占满全宽检视 K 线'}
                        >
                          {klineWide ? <Minimize2 size={12} /> : <Maximize2 size={12} />}
                          <span>{klineWide ? '还原并排' : '全宽展开'}</span>
                        </ToolbarButton>
                      }
                    />
                  ) : (
                    <div className="flex items-center justify-end gap-2 px-1">
                      <span className="num text-[11px] text-faint">高 {klineStageH}px · 底边可拖</span>
                      <ToolbarButton
                        variant="quiet"
                        active={klineWide}
                        onClick={() => setKlineWide(v => !v)}
                        title={klineWide ? '还原 8:4 并排视图' : '横向占满全宽检视 K 线'}
                      >
                        {klineWide ? <Minimize2 size={12} /> : <Maximize2 size={12} />}
                        <span>{klineWide ? '还原并排' : '全宽展开'}</span>
                      </ToolbarButton>
                    </div>
                  )}
                  <ResizablePanelBox height={klineStageH} onHeightChange={setKlineStageH}>
                    <PanelFrame panel={klinePanel} />
                  </ResizablePanelBox>
                </div>
              )}
              {minutePanel && !klineWide && (
                <div className="flex min-w-0 flex-col gap-1.5 xl:col-span-4">
                  {showCardHeaders ? <SampleCardHeader spec={SPECS.minute} /> : <div className="h-[26px]" aria-hidden />}
                  <div className="w-full" style={{height: klineStageH}}>
                    <PanelFrame panel={minutePanel} />
                  </div>
                </div>
              )}
            </section>
          )}

          {stageLayout === 'stage' && batch === 'batch2' && (
            <section aria-label="扩展四板主次舞台" className="grid grid-cols-1 gap-5 xl:grid-cols-12">
              <div className="flex min-w-0 flex-col gap-5 xl:col-span-7">
                {futuresPanel && (
                  <div className="flex min-w-0 flex-col gap-1.5">
                    {showCardHeaders && <SampleCardHeader spec={SPECS.futures} />}
                    <div className="h-[360px] w-full">
                      <PanelFrame panel={futuresPanel} />
                    </div>
                  </div>
                )}
                {lhbPanel && (
                  <div className="flex min-w-0 flex-col gap-1.5">
                    {showCardHeaders && <SampleCardHeader spec={SPECS.lhb} />}
                    <div className="h-[410px] w-full">
                      <PanelFrame panel={lhbPanel} />
                    </div>
                  </div>
                )}
              </div>

              <div className="flex min-w-0 flex-col gap-5 xl:col-span-5">
                {boardPanel && (
                  <div className="flex min-w-0 flex-col gap-1.5">
                    {showCardHeaders && <SampleCardHeader spec={SPECS.board} />}
                    <div className="h-[380px] w-full">
                      <PanelFrame panel={boardPanel} />
                    </div>
                  </div>
                )}
                {rankingPanel && (
                  <div className="flex min-w-0 flex-col gap-1.5">
                    {showCardHeaders && <SampleCardHeader spec={SPECS.ranking} />}
                    <div className="h-[390px] w-full">
                      <PanelFrame panel={rankingPanel} />
                    </div>
                  </div>
                )}
              </div>
            </section>
          )}

          {stageLayout === 'stage' && batch === 'batch1' && (
            <section aria-label="首批三板主次舞台" className="grid grid-cols-1 gap-4 lg:grid-cols-12">
              {minutePanel && (
                <div className="flex min-w-0 flex-col gap-1.5 lg:col-span-7">
                  {showCardHeaders && <SampleCardHeader spec={SPECS.minute} />}
                  <div className="h-[340px] w-full lg:h-[clamp(388px,46vh,420px)]">
                    <PanelFrame panel={minutePanel} />
                  </div>
                </div>
              )}
              {consPanel && (
                <div className="flex min-w-0 flex-col gap-1.5 lg:col-span-5">
                  {showCardHeaders && <SampleCardHeader spec={SPECS.constituents} />}
                  <div className="h-[420px] w-full lg:h-[clamp(388px,46vh,420px)]">
                    <PanelFrame panel={consPanel} />
                  </div>
                </div>
              )}
              {poolPanel && (
                <div className="flex min-w-0 flex-col gap-1.5 lg:col-span-12">
                  {showCardHeaders && <SampleCardHeader spec={SPECS.pool} />}
                  <div className="h-[360px] w-full">
                    <PanelFrame panel={poolPanel} />
                  </div>
                </div>
              )}
            </section>
          )}

          {stageLayout === 'focus' && focusedPanel && (
            <section aria-label="单卡缩放检视" className="flex flex-col items-center gap-4">
              <div className="flex w-full max-w-[1280px] flex-wrap items-center justify-between gap-3 rounded-[11px] border border-line bg-panel px-4 py-2.5 shadow-panel">
                <SelectMenu
                  ariaLabel="选择精调样板"
                  prefix="当前组件 · "
                  value={focusKey}
                  menuMinWidth={240}
                  options={ALL_PANEL_KEYS.map(k => ({
                    value: k,
                    label: SPECS[k].title,
                    badge: SPECS[k].tag,
                    hint: SPECS[k].file,
                  }))}
                  onChange={k => setFocusKey(k)}
                />
                <div className="flex flex-wrap items-center gap-2.5">
                  <Segmented
                    ariaLabel="宽度预设档位"
                    value={focusPreset}
                    options={FOCUS_WIDTHS.map(w => ({value: w.value, label: w.label, title: w.hint}))}
                    onChange={pickFocusPreset}
                  />
                  <label className="inline-flex items-center gap-1.5 text-[11.5px] text-muted">
                    <span>宽</span>
                    <input
                      type="range"
                      min={210}
                      max={1520}
                      step={10}
                      value={focusPx}
                      onChange={e => setFocusPx(Number(e.target.value))}
                      className="h-1.5 w-24 accent-[var(--accent)]"
                    />
                    <span className="num w-[44px] font-medium text-fg">{focusPx}</span>
                  </label>
                  <label className="inline-flex items-center gap-1.5 text-[11.5px] text-muted">
                    <span>高</span>
                    <input
                      type="range"
                      min={360}
                      max={920}
                      step={10}
                      value={focusH}
                      onChange={e => setFocusH(Number(e.target.value))}
                      className="h-1.5 w-20 accent-[var(--accent)]"
                    />
                    <span className="num w-[40px] font-medium text-fg">{focusH}</span>
                  </label>
                </div>
              </div>

              <div className="flex max-w-full flex-col gap-1.5" style={{width: focusPx}}>
                <SampleCardHeader spec={focusedSpec} widthBadge={`${focusPx} × ${focusH} · 边角可拖`} />
                <ResizablePanelBox
                  width={focusPx}
                  onWidthChange={setFocusPx}
                  height={focusH}
                  onHeightChange={setFocusH}
                >
                  {marketVersion !== 'legacy' && (focusKey === 'markettemp' || focusKey === 'breadth' || focusKey === 'sentiment')
                    ? <P1MarketFrame kind={focusKey} title={focusedSpec.title} panel={focusedPanel} />
                    : monitorVersion !== 'legacy' && (focusKey === 'orderbook' || focusKey === 'ladder' || focusKey === 'fundflow' || focusKey === 'anomaly')
                      ? <P2MonitorFrame kind={focusKey} title={focusedSpec.title} panel={focusedPanel} demoMode={orderbookDemo} />
                      : <PanelFrame panel={focusedPanel} />}
                </ResizablePanelBox>
              </div>
            </section>
          )}

          {stageLayout === 'board' && (
            <section
              aria-label="并排全景样板"
              className={batch === 'batch1' || batch === 'market' ? 'grid grid-cols-1 gap-4 xl:grid-cols-3' : 'grid grid-cols-1 gap-4 xl:grid-cols-2'}
            >
              {(batch === 'market'
                ? (['markettemp', 'breadth', 'sentiment'] as const)
                : batch === 'monitor'
                  ? (['anomaly', 'orderbook', 'fundflow', 'ladder'] as const)
                  : batch === 'kline'
                    ? (['kline', 'minute'] as const)
                    : batch === 'batch2'
                      ? (['futures', 'board', 'ranking', 'lhb'] as const)
                      : (['pool', 'minute', 'constituents'] as const)
              ).map(key => {
                const spec = SPECS[key]
                const inst = panels[spec.panelId]
                if (!inst) return null
                return (
                  <div key={key} className="flex min-w-0 flex-col gap-1.5">
                    {showCardHeaders && <SampleCardHeader spec={spec} />}
                    <div className={batch === 'kline' ? 'h-[540px] w-full' : batch === 'batch2' ? 'h-[430px] w-full' : 'h-[580px] w-full'}>
                      {marketVersion !== 'legacy' && (key === 'markettemp' || key === 'breadth' || key === 'sentiment')
                        ? <P1MarketFrame kind={key} title={spec.title} panel={inst} />
                        : monitorVersion !== 'legacy' && (key === 'orderbook' || key === 'ladder' || key === 'fundflow' || key === 'anomaly')
                          ? <P2MonitorFrame kind={key} title={spec.title} panel={inst} demoMode={orderbookDemo} />
                          : <PanelFrame panel={inst} />}
                    </div>
                  </div>
                )
              })}
            </section>
          )}

          {/* 按需展开的公共原语基线与覆盖台账抽屉：默认收起，保持主画布纯净 */}
          {showPrimitives && (
            <section
              aria-label="公共控件与读法原语基准"
              className="anim-rise flex flex-col gap-5 rounded-panel border border-line bg-panel p-5 shadow-panel"
            >
              <div className="grid grid-cols-1 gap-5 lg:grid-cols-3">
                <div className="flex flex-col gap-3 lg:border-r lg:border-row-line lg:pr-5">
                  <div className="flex items-baseline justify-between">
                    <h2 className="text-[13px] font-semibold">1. 流体分段、幽灵工具与键盘菜单</h2>
                    <code className="text-[11px] text-faint">src/ui/*</code>
                  </div>
                  <div className="flex flex-wrap items-center gap-2 rounded-[9px] bg-tile p-2.5">
                    <Segmented
                      ariaLabel="示例切换"
                      value={demoMenuVal === 'amount' ? 'mini' : 'table'}
                      options={[{value: 'table', label: '表格'}, {value: 'mini', label: '小图'}]}
                      onChange={v => setDemoMenuVal(v === 'mini' ? 'amount' : 'change_pct')}
                    />
                    <SelectMenu
                      ariaLabel="示例键盘菜单"
                      variant="quiet"
                      prefix="按"
                      value={demoMenuVal}
                      options={[
                        {value: 'change_pct', label: '涨幅'},
                        {value: 'amount', label: '成交额'},
                        {value: 'main_net', label: '主力净流入'},
                      ]}
                      onChange={setDemoMenuVal}
                    />
                    <ToolbarButton active={demoMenuVal === 'main_net'} onClick={() => setDemoMenuVal('main_net')}>
                      题材归组
                    </ToolbarButton>
                  </div>
                  <div className="flex flex-col gap-1.5">
                    <PanelStatusBar tone="stale" asOf="2026-11-06 15:00" className="mx-0 my-0">
                      本次未更新：网络超时（旧数据时点醒目，不压曲线）
                    </PanelStatusBar>
                    <PanelStatusBar tone="partial" className="mx-0 my-0">
                      已取 12 / 源共 28 只（第 2 页超时）
                    </PanelStatusBar>
                    <PanelStatusBar tone="empty" className="mx-0 my-0">
                      源确认命中 0 家（中性底色，不报黄警）
                    </PanelStatusBar>
                  </div>
                </div>

                <div className="flex flex-col gap-3 lg:border-r lg:border-row-line lg:pr-5">
                  <div className="flex items-baseline justify-between">
                    <h2 className="text-[13px] font-semibold">2. 指标读数：昨同期参照与极值警示</h2>
                    <code className="text-[11px] text-faint">MetricCell.tsx</code>
                  </div>
                  <div className="grid grid-cols-3 gap-2.5">
                    {SAMPLE_METRICS.map(row => (
                      <div key={row.id} className="rounded-[9px] bg-tile p-2.5">
                        <MetricCell row={row} size="sm" tone={row.id === 'zt_count' ? 'text-up' : undefined} />
                      </div>
                    ))}
                  </div>
                </div>

                <div className="flex flex-col gap-3">
                  <div className="flex items-baseline justify-between">
                    <h2 className="text-[13px] font-semibold">3. 图例与画法：未知画斜纹，绝不当 0</h2>
                    <code className="text-[11px] text-faint">src/views/*</code>
                  </div>
                  <ChartLegend
                    items={[
                      {key: 'p', label: '价格', swatch: 'solid', color: 'var(--chart-price)', value: '295.20', valueClass: 'text-up'},
                      {key: 'a', label: '均价', swatch: 'dashed', color: 'var(--chart-avg)', value: '286.15'},
                      {key: 'c', label: '昨收', swatch: 'dotted', color: 'var(--faint)', value: '246.00'},
                      {key: 'h', label: '未知斜纹', swatch: 'hatch'},
                    ]}
                  />
                  <div className="flex flex-col gap-2.5 rounded-[9px] bg-tile p-3 text-[11.5px]">
                    <div className="grid grid-cols-[76px_1fr_54px] items-center gap-2.5">
                      <span className="text-muted">主力净流入</span>
                      <DivergingBar value={12.4} maxAbs={20} posClass="bg-up" negClass="bg-down" className="h-2 rounded-[2px]" />
                      <span className="num text-right font-medium text-up">+12.4亿</span>
                    </div>
                    <div className="grid grid-cols-[76px_1fr_54px] items-center gap-2.5">
                      <span className="text-muted">真实为零</span>
                      <MeterBar value={0} max={20} fillClass="bg-up" className="h-2 rounded-[2px]" />
                      <span className="num text-right text-fg">0</span>
                    </div>
                    <div className="grid grid-cols-[76px_1fr_54px] items-center gap-2.5">
                      <span className="text-muted">缺数据未知</span>
                      <MeterBar value={null} max={20} fillClass="bg-up" className="h-2 rounded-[2px]" title="字段缺失：画斜纹轨道，与 0 严格区分" />
                      <span className="num text-right text-faint">—</span>
                    </div>
                  </div>
                </div>
              </div>

              <div className="border-t border-row-line pt-4">
                <PanelCoverageTable />
              </div>
            </section>
          )}
        </div>
      </main>
      )}
    </div>
  )
}
