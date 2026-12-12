import {StrictMode, useEffect, useId, useState} from 'react'
import {createRoot} from 'react-dom/client'
import '../styles/components.css'
import './showcase/showcasePreview.css'
import {BoardPanelExample} from '../panels/board/BoardPanelExample'
import {ConstituentOverlayPlot} from '../panels/constituents/ConstituentOverlayPlot'
import {CONSTITUENT_OVERLAY_EXAMPLE} from '../panels/constituents/constituentOverlayExample'
import {FuturesDailyExample} from '../panels/futures/FuturesDailyExample'
import {LhbRankExample} from '../panels/lhb/LhbRankExample'
import {PoolTable} from '../panels/pool/PoolTable'
import {RankingTableExample} from '../panels/ranking/RankingTableExample'
import {InlineCitation, PopoverPanel} from '../ui/HoverCard'
import {Segmented, SegmentedPanels} from '../ui/Segmented'
import {ToolbarButton} from '../ui/Toolbar'
import {ChartLegend, type LegendItem} from '../views/ChartLegend'
import {MarketViewsExample} from './showcase/MarketViewsExample'
import {MinuteChart, type MinuteSeries} from '../views/MinuteChart'
import {QuoteHeadline} from '../views/QuoteHeadline'
import {SLOTS} from '../lib/minuteSeries'
import {LazyMount} from './showcase/LazyMount'
import {PanelCoverageTable} from './showcase/PanelCoverageTable'
import {ShowcaseDoDont} from './showcase/ShowcaseDoDont'
import {ShowcaseFoundations} from './showcase/ShowcaseFoundations'
import {ShowcasePrimitives} from './showcase/ShowcasePrimitives'

const PERIODS = [
  {value: 'day', label: '日线'},
  {value: 'week', label: '周线'},
] as const

// 三标尺压力样例（正常、真实 0、未知 null、超长名称）：共用 2026-11-06 真实语义场景。
const POOL_EXAMPLE = [
  {code: 'sz300750', name: '宁德时代', changePct: 4.26, price: 295.2},
  {code: 'sh601318', name: '中国平安', changePct: 0, price: 54.8},
  {code: 'sz002611', name: '*ST东方精工智能装备', changePct: 10.02, price: 8.79},
  {code: 'sh113050', name: '南银转债', changePct: null, price: null},
] as const

const TABS = [
  {value: 'quote', label: '快照'},
  {value: 'pending', label: '待更新', disabled: true},
  {value: 'detail', label: '明细'},
] as const

const READOUT_CASES = [
  {value: 'normal', label: '常规读数'},
  {value: 'long', label: '长读数'},
  {value: 'missing', label: '缺读数'},
] as const

const READOUTS = {
  normal: {price: 23.60, changePct: 1.37, avg: '23.43'},
  long: {price: 1234.56, changePct: -12.34, avg: '1,233.90'},
  missing: {price: null, changePct: null, avg: null},
}

const OUTLINE_GROUPS = [
  {
    title: '设计基石 Foundations',
    items: [
      {href: '#foundations-colors', label: '色彩与对比度'},
      {href: '#foundations-type', label: '字阶与数字'},
      {href: '#foundations-surface', label: '五层表面'},
      {href: '#foundations-channels', label: '五通道语义'},
    ],
  },
  {
    title: '控件原语 Primitives',
    items: [
      {href: '#primitives-matrix', label: '钉死状态矩阵'},
      {href: '#segmented-heading', label: '分段与页签'},
      {href: '#citation-heading', label: '来源引用与浮层'},
      {href: '#chart-legend', label: '主读数与图例'},
    ],
  },
  {
    title: '业务视图 Views',
    items: [
      {href: '#minute-heading', label: '分时图'},
      {href: '#pool-heading', label: '涨停池表格'},
      {href: '#overlay-heading', label: '成分股对照'},
      {href: '#futures-heading', label: '期货日线'},
      {href: '#board-heading', label: '板块榜单'},
      {href: '#ranking-heading', label: '行情榜单'},
      {href: '#lhb-heading', label: '龙虎榜'},
      {href: '#market-views-heading', label: '情绪与广度原语'},
    ],
  },
  {
    title: '规范与台账 Governance',
    items: [
      {href: '#do-dont', label: 'Do / Don’t 对照'},
      {href: '#coverage-heading', label: '面板覆盖台账'},
    ],
  },
] as const

function ReadoutExample() {
  const [scenario, setScenario] = useState<keyof typeof READOUTS>('normal')
  const [showAverage, setShowAverage] = useState(true)
  const {price, changePct, avg} = READOUTS[scenario]
  const items: readonly LegendItem[] = [
    {key: 'price', label: '分时', swatch: 'solid', color: 'var(--chart-price)'},
    {
      key: 'avg', label: '均价', swatch: 'dashed', color: 'var(--chart-avg)',
      value: avg, valueWidth: 'number', optional: true,
      visible: showAverage, onToggle: () => setShowAverage(visible => !visible),
    },
    {key: 'previous', label: '昨收', swatch: 'dotted', color: 'var(--faint)', value: '23.28', optional: true},
  ]
  return (
    <section aria-labelledby="chart-legend" className="flex flex-col gap-3 rounded-panel bg-panel p-4 sm:p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="chart-legend" className="text-[14px] font-semibold">主读数与图例</h2>
        <Segmented ariaLabel="读数场景" options={READOUT_CASES} value={scenario} onChange={setScenario} />
      </div>
      <div className="@container flex w-full max-w-[440px] flex-col items-start gap-2 rounded-ctl bg-tile px-2.5 py-2" data-legend-example="wide">
        <QuoteHeadline price={price} changePct={changePct} />
        <ChartLegend items={items} />
      </div>
      <div className="@container w-full max-w-[300px]" data-legend-example="narrow">
        <ChartLegend items={items} className="rounded-ctl bg-tile px-2.5 py-1.5" />
      </div>
    </section>
  )
}

const MINUTE_CASES = [
  {value: 'normal', label: '正常'},
  {value: 'noPreClose', label: '缺昨收'},
  {value: 'empty', label: '空序列'},
] as const

const MINUTE_SAMPLE: MinuteSeries = {
  date: '2026-11-06',
  preClose: 23.28,
  // 留出一段实际缺点，画面保留时间槽，键盘选到缺点时仍读作未知。
  points: SLOTS.flatMap((t, index) => {
    if (index >= 90 && index < 110) return []
    const elapsed = index / (SLOTS.length - 1)
    return [{
      t,
      price: Number((23.28 + 0.6 * elapsed + 0.2 * Math.sin(index / 17) * Math.sin(Math.PI * elapsed)).toFixed(2)),
      avg: Number((23.28 + 0.34 * elapsed).toFixed(2)),
      volume: index === 0 ? 0 : 400 + index % 17 * 9,
    }]
  }),
}

const MINUTE_SAMPLES = {
  normal: MINUTE_SAMPLE,
  noPreClose: {...MINUTE_SAMPLE, preClose: null},
  empty: {...MINUTE_SAMPLE, points: []},
}

function ComponentExamples() {
  const [theme, setTheme] = useState<'light' | 'dark'>('light')
  const [upDown, setUpDown] = useState<'red-up' | 'green-up'>('red-up')
  const [tab, setTab] = useState<(typeof TABS)[number]['value']>('quote')
  const [minuteCase, setMinuteCase] = useState<(typeof MINUTE_CASES)[number]['value']>('normal')
  const tabsId = useId()

  useEffect(() => {
    document.documentElement.dataset.theme = theme
  }, [theme])

  useEffect(() => {
    document.documentElement.dataset.updown = upDown
  }, [upDown])

  return (
    <div className="min-h-dvh overflow-x-clip bg-bg font-sans text-[12.5px] leading-[1.45] text-fg">
      <header className="sticky top-0 z-20 border-b border-line bg-panel/95 backdrop-blur-md">
        <div className="mx-auto flex max-w-[1380px] flex-wrap items-center justify-between gap-2.5 px-4 py-2.5 sm:px-6">
          <div className="flex min-w-0 items-center gap-2.5">
            <span className="size-2 flex-none rounded-full bg-accent" aria-hidden />
            <h1 className="truncate text-[15px] font-semibold tracking-tight">观澜组件示例</h1>
            <span className="hidden text-[11.5px] text-muted sm:inline">设计基石 · 原语状态 · 无后端视图契约</span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <a
              href="/component-workbench.html"
              className="inline-flex h-[26px] items-center rounded-[7px] px-2 text-[11.5px] text-muted transition-colors hover:bg-hover hover:text-fg"
            >
              业务样板台 →
            </a>
            <Segmented
              ariaLabel="涨跌语义映射"
              value={upDown}
              options={[{value: 'red-up', label: '红涨'}, {value: 'green-up', label: '绿涨'}]}
              onChange={setUpDown}
            />
            <Segmented
              ariaLabel="示例主题"
              value={theme}
              options={[{value: 'light', label: '浅色'}, {value: 'dark', label: '深色'}]}
              onChange={setTheme}
            />
          </div>
        </div>
      </header>

      <div className="mx-auto flex max-w-[1380px] items-start gap-6 px-4 py-6 sm:px-6">
        <aside
          aria-label="规范目录"
          className="sticky top-[62px] hidden w-[176px] flex-none flex-col gap-4 lg:flex"
        >
          {OUTLINE_GROUPS.map(group => (
            <nav key={group.title} aria-label={group.title} className="flex flex-col gap-1">
              <div className="px-2 text-[11px] font-medium text-faint">{group.title}</div>
              {group.items.map(item => (
                <a
                  key={item.href}
                  href={item.href}
                  className="rounded-ctl px-2 py-1 text-[12px] text-muted transition-colors hover:bg-hover hover:text-fg"
                >
                  {item.label}
                </a>
              ))}
            </nav>
          ))}
        </aside>

        <main className="flex min-w-0 flex-1 flex-col gap-6">
          <ShowcaseFoundations />

          <ShowcasePrimitives />

          <section aria-labelledby="segmented-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <h2 id="segmented-heading" className="mb-3 text-[14px] font-semibold">分段控件</h2>
            <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
              <Segmented ariaLabel="图表周期" options={PERIODS} />
              <Segmented ariaLabel="示例页签" role="tablist" tabsId={tabsId} value={tab} options={TABS} onChange={setTab} />
            </div>
            <SegmentedPanels tabsId={tabsId} value={tab} options={TABS} className="mt-3 w-fit text-[13px] text-muted">
              {tab === 'quote' ? '最新价 23.60' : '收盘快照 · 15:00'}
            </SegmentedPanels>
          </section>

          <section aria-labelledby="citation-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <h2 id="citation-heading" className="mb-3 text-[14px] font-semibold">来源引用</h2>
            <div className="flex flex-wrap items-center gap-3">
              <InlineCitation
                label="东财行情 · 15:00"
                tone="subtle"
                heading="行情时点"
                facts={[{label: '来源', value: '全市场归档'}, {label: '时间', value: '15:00'}, {label: '成交量', value: '未提供'}]}
              />
              <InlineCitation label="引用原文" tone="accent" heading="图例来源" interactive>
                <a href="#chart-legend" className="text-link underline underline-offset-2">查看示例原文</a>
              </InlineCitation>
              <PopoverPanel
                ariaLabel="行情口径操作"
                trigger={({toggle, ref}) => <ToolbarButton onClick={toggle} ref={ref}>更多口径</ToolbarButton>}
              >
                {close => <ToolbarButton onClick={close}>完成</ToolbarButton>}
              </PopoverPanel>
            </div>
          </section>

          <ReadoutExample />

          <section aria-labelledby="minute-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
              <h2 id="minute-heading" className="text-[14px] font-semibold">分时图</h2>
              <Segmented ariaLabel="分时样例场景" value={minuteCase} options={MINUTE_CASES} onChange={setMinuteCase} />
            </div>
            <p className="mb-2 text-[12px] text-muted">2026-11-06 归档口径 · 点击图例切换曲线，聚焦图表后用方向键选时点</p>
            <MinuteChart series={MINUTE_SAMPLES[minuteCase]} />
          </section>

          <section aria-labelledby="pool-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
              <h2 id="pool-heading" className="text-[14px] font-semibold">涨停池表格（三标尺压力样例）</h2>
              <span className="text-[11.5px] text-muted">同屏校验：常规标的 · 真实 0% · 超长简称 · 缺值「—」</span>
            </div>
            <PoolTable rows={POOL_EXAMPLE} />
          </section>

          <section aria-labelledby="overlay-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <h2 id="overlay-heading" className="mb-2 text-[14px] font-semibold">成分股对照</h2>
            <p className="mb-2 text-[12px] text-muted">2026-11-06 同交易日样本 · 第三只证券午间含缺值断线验证</p>
            <ConstituentOverlayPlot {...CONSTITUENT_OVERLAY_EXAMPLE} />
          </section>

          <section aria-labelledby="futures-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <h2 id="futures-heading" className="mb-2 text-[14px] font-semibold">期货日线</h2>
            <LazyMount minHeight={260}>
              <FuturesDailyExample />
            </LazyMount>
          </section>

          <section aria-labelledby="board-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <h2 id="board-heading" className="mb-2 text-[14px] font-semibold">板块榜单</h2>
            <LazyMount minHeight={320}>
              <BoardPanelExample />
            </LazyMount>
          </section>

          <section aria-labelledby="ranking-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <h2 id="ranking-heading" className="mb-2 text-[14px] font-semibold">行情榜单</h2>
            <LazyMount minHeight={260}>
              <RankingTableExample />
            </LazyMount>
          </section>

          <section aria-labelledby="lhb-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <h2 id="lhb-heading" className="mb-2 text-[14px] font-semibold">龙虎榜</h2>
            <LazyMount minHeight={280}>
              <LhbRankExample />
            </LazyMount>
          </section>

          <section aria-labelledby="market-views-heading" className="rounded-panel bg-panel p-4 sm:p-5">
            <h2 id="market-views-heading" className="mb-2 text-[14px] font-semibold">情绪与广度读法原语</h2>
            <LazyMount minHeight={360}>
              <MarketViewsExample />
            </LazyMount>
          </section>

          <ShowcaseDoDont />

          <section id="coverage-heading" aria-label="面板规范化覆盖台账" className="rounded-panel bg-panel p-4 sm:p-5">
            <PanelCoverageTable />
          </section>
        </main>
      </div>
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<StrictMode><ComponentExamples /></StrictMode>)
