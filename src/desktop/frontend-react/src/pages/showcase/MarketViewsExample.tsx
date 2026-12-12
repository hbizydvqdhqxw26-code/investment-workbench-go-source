import {useState} from 'react'
import {Segmented} from '../../ui/Segmented'
import {BreadthHeatStrip, type BreadthHeatDay} from '../../views/BreadthHeatStrip'
import {DistributionStrip, type DistributionBin} from '../../views/DistributionStrip'
import {EventTrack, type MarketEventItem} from '../../views/EventTrack'
import {PromotionLadder, type PromotionRung, type YztOutcomeSummary} from '../../views/PromotionLadder'
import {StackedSeries, type StackedRow} from '../../views/StackedSeries'

const CASES = [
  {value: 'normal', label: '常规'},
  {value: 'partial', label: '断层/缺值'},
  {value: 'empty', label: '空态'},
] as const

const SAMPLE_RUNGS: readonly PromotionRung[] = [
  {boards: 4, label: '4板', todayCount: 2, prevBaseCount: 3, promoRate: 66.7, prevAvgPct: 3.4, names: ['盛剑科技', '真视通']},
  {boards: 3, label: '3板', todayCount: 0, prevBaseCount: 2, promoRate: 0, prevAvgPct: -4.55, names: []},
  {boards: 2, label: '2板', todayCount: 1, prevBaseCount: 18, promoRate: 5.6, prevAvgPct: -4.4, names: ['中京电子']},
  {boards: 1, label: '首板', todayCount: 25, prevBaseCount: null, promoRate: null, prevAvgPct: null, names: ['易天股份', '凡拓数创', '满坤科技']},
]

const SAMPLE_OUTCOME: YztOutcomeSummary = {
  total: 23,
  limitUp: 3,
  red: 4,
  green: 13,
  limitDown: 3,
  avgPct: -3.4,
  redRate: 30.4,
}

const SAMPLE_BINS: readonly DistributionBin[] = [
  {key: 'limit_down', label: '跌停', shortLabel: '跌停', count: 68, prevCount: 24, tone: 'down'},
  {key: 'lt_n7', label: '<-7%', shortLabel: '<-7', count: 1064, prevCount: 220, tone: 'down'},
  {key: 'n5_n7', label: '-5%~-7%', shortLabel: '-5', count: 1730, prevCount: 410, tone: 'down'},
  {key: 'n2_n5', label: '-2%~-5%', shortLabel: '-2', count: 1818, prevCount: 1120, tone: 'down'},
  {key: '0_n2', label: '0%~-2%', shortLabel: '-0', count: 556, prevCount: 1480, tone: 'down'},
  {key: 'flat', label: '0%', shortLabel: '0', count: 369, prevCount: 180, tone: 'flat'},
  {key: '0_2', label: '0%~2%', shortLabel: '+0', count: 186, prevCount: 1290, tone: 'up'},
  {key: '2_5', label: '2%~5%', shortLabel: '+2', count: 73, prevCount: 510, tone: 'up'},
  {key: '5_7', label: '5%~7%', shortLabel: '+5', count: 8, prevCount: 112, tone: 'up'},
  {key: 'gt7', label: '>7%', shortLabel: '>7', count: 16, prevCount: 48, tone: 'up'},
  {key: 'limit_up', label: '涨停', shortLabel: '涨停', count: 30, prevCount: 45, tone: 'up'},
]

const SAMPLE_HEAT_DAYS: readonly BreadthHeatDay[] = [
  {date: '2026-11-10', label: '11-10', up: 4154, flat: 146, down: 1116, sample: 5416, sourceLabel: '日线归档'},
  {date: '2026-11-11', label: '11-11', up: 3440, flat: 207, down: 1775, sample: 5422, sourceLabel: '日线归档'},
  {date: '2026-11-12', label: '11-12', up: 833, flat: 62, down: 4529, sample: 5424, sourceLabel: '日线归档'},
  {date: '2026-11-13', label: '11-13', up: 763, flat: 58, down: 4750, sample: 5571, sourceLabel: '日线归档'},
  {date: '2026-11-16', label: '11-16', up: 1134, flat: 93, down: 4343, sample: 5570, sourceLabel: '日线归档'},
  {date: '2026-11-17', label: '11-17', up: 1283, flat: 127, down: 4010, sample: 5420, sourceLabel: '日线归档'},
  {date: '2026-11-18', label: '11-18', up: 2710, flat: 160, down: 2680, sample: 5550, sourceLabel: '日线归档'},
  {date: '2026-11-19', label: '11-19', up: 1920, flat: 145, down: 3510, sample: 5575, sourceLabel: '日线归档'},
  {date: '2026-11-20', label: '今日', up: 313, flat: 369, down: 5236, sample: 5918, live: true, sourceLabel: '全市场收盘'},
]

const SAMPLE_EVENTS: readonly MarketEventItem[] = [
  {id: 'e1', time: '09:42', title: '半导体元件快速拉升', category: 'sector', direction: 'up', entity: '元件', source: '财联社'},
  {id: 'e2', time: '10:35', title: '算力硬件分歧回落', category: 'sector', direction: 'down', entity: '通信设备', source: '财联社'},
  {id: 'e3', time: '13:18', title: '央行公开市场操作公告', category: 'policy', source: '部委归档'},
  {id: 'e4', time: '14:20', title: '跌停家数突破 80 分位', category: 'alert', source: '异常规则'},
]

function buildSamplePulse(withGaps: boolean): readonly StackedRow[] {
  const zt = [
    {x: 0, y: 6}, {x: 15, y: 12}, {x: 30, y: withGaps ? null : 15}, {x: 45, y: 18},
    {x: 75, y: 21}, {x: 105, y: 25}, {x: 120, y: 27},
    {x: 135, y: withGaps ? null : 26}, {x: 150, y: withGaps ? null : 26}, {x: 165, y: 27}, {x: 210, y: 28}, {x: 240, y: 28},
  ]
  const zb = [
    {x: 0, y: 1}, {x: 15, y: 2}, {x: 30, y: 3}, {x: 45, y: 4},
    {x: 75, y: 5}, {x: 105, y: 6}, {x: 120, y: 6},
    {x: 135, y: 7}, {x: 150, y: withGaps ? null : 8}, {x: 165, y: 7}, {x: 210, y: 7}, {x: 240, y: 7},
  ]
  const prevZt = [
    {x: 0, y: 9}, {x: 30, y: 16}, {x: 60, y: 19}, {x: 120, y: 21}, {x: 180, y: 23}, {x: 240, y: 23},
  ]
  return [{
    key: 'zt-zb',
    label: '涨停 / 炸板',
    points: [],
    domain: 'fit',
    format: v => `${Math.round(v)}家`,
    lines: [
      {key: 'zt', label: '涨停', points: zt, cls: 'text-up'},
      {key: 'zb', label: '炸板', points: zb, cls: 'text-warn'},
    ],
    ref: prevZt,
  }]
}

export function MarketViewsExample() {
  const [scenario, setScenario] = useState<(typeof CASES)[number]['value']>('normal')
  const [lastClick, setLastClick] = useState<string>('点击任意柱子 / 板位 / 事件节点测试下钻')

  const empty = scenario === 'empty'
  const partial = scenario === 'partial'

  return (
    <div className="flex flex-col gap-4" data-market-views-example>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[12px] text-muted">{lastClick}</span>
        <Segmented ariaLabel="市场读法样例场景" options={CASES} value={scenario} onChange={setScenario} />
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div className="rounded-ctl bg-tile p-3">
          <PromotionLadder
            rungs={empty ? [] : SAMPLE_RUNGS}
            yztOutcome={empty ? null : SAMPLE_OUTCOME}
            onPickRung={b => setLastClick(`已触发下钻：今日 ${b === 1 ? '首板' : `${b}板`} 涨停股`)}
            onPickOutcome={seg => setLastClick(`已触发下钻：昨涨停今日去向 (${seg})`)}
          />
        </div>
        <div className="rounded-ctl bg-tile p-3">
          <DistributionStrip
            bins={empty ? [] : SAMPLE_BINS}
            indexPct={empty ? null : -1.23}
            medianPct={empty ? null : -4.88}
            onPickBin={key => setLastClick(`已触发下钻：涨跌分布档位 (${key})`)}
          />
        </div>
      </div>

      <div className="rounded-ctl bg-tile p-3">
        <BreadthHeatStrip days={empty ? [] : SAMPLE_HEAT_DAYS} />
      </div>

      <div className="rounded-ctl bg-tile p-3">
        <StackedSeries rows={empty ? [{key: 'empty', label: '涨停 / 炸板', points: [], domain: 'fit', format: v => `${Math.round(v)}家`, empty: '暂无盘中 5 分钟留存'}] : buildSamplePulse(partial)} />
        <EventTrack
          className="mt-2"
          events={empty ? [] : SAMPLE_EVENTS}
          onPickEvent={ev => setLastClick(`已触发下钻：事件「${ev.title}」(${ev.time})`)}
        />
      </div>
    </div>
  )
}
