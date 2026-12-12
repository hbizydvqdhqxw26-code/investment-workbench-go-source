import {normalizeCode} from '../lib/format'
import screenerGoFixture from './screenerGoFixture.json' with {type: 'json'}
import type {
  CustomIndicatorDraftResultWire,
  CustomIndicatorSpecWire,
  DynamicBoardEventWire,
  DynamicBoardMemberWire,
  DynamicBoardStateWire,
  DynamicBoardSummaryWire,
  DynamicBoardTickReportWire,
  EvalCustomIndicatorResultWire,
  EvalCustomIndicatorsRequestWire,
  IndicatorGlossaryEntryWire,
  PatternBlockWire,
  RuleFunnelStatWire,
  ScreenExclusionsWire,
  ScreenFieldDefWire,
  ScreenRuleGroupWire,
  ScreenRuleNodeWire,
  ScreenRuleWire,
  ScreenDraftProposalWire,
  ScreenSpecDraftValidationWire,
  ScreenSpecWire,
  UnresolvedDraftItemWire,
  ScreenerCatalogWire,
  ScreenerGroupAggregateWire,
  ScreenerHistogramWire,
  ScreenerResultWire,
  ScreenerRowWire,
  ScreenerStudyRequestWire,
  StudyGroupStatWire,
  StudyHitWire,
  StudyHorizonStatWire,
  StudyResultWire,
} from './screenerWire'

const GO_CATALOG = screenerGoFixture.catalog as unknown as ScreenerCatalogWire
const GO_SAMPLE_BLOCK_DRAFT = screenerGoFixture.sampleCompiledBlockDraft as unknown as ScreenSpecDraftValidationWire

export const MOCK_SCREENER_FIELDS: ScreenFieldDefWire[] = GO_CATALOG.fields
export const MOCK_PATTERN_BLOCKS: PatternBlockWire[] = GO_CATALOG.blocks ?? []
export const MOCK_INDICATOR_GLOSSARY: IndicatorGlossaryEntryWire[] = GO_CATALOG.indicatorGlossary ?? []

let mockCustomIndicators: CustomIndicatorSpecWire[] = (GO_CATALOG.customIndicators ?? []).map(c => ({
  ...c,
  createdAt: c.createdAt || '2026-11-25T00:00:00Z',
  updatedAt: c.updatedAt || '2026-11-25T00:00:00Z',
  vars: (c.vars ?? []).map(v => ({...v})),
  outputs: (c.outputs ?? []).map(o => ({...o, rules: o.rules ? o.rules.map(r => ({...r})) : undefined})),
  glossary: {...c.glossary, legendGuide: c.glossary?.legendGuide ? c.glossary.legendGuide.map(g => ({...g})) : undefined},
}))

export function getMockScreenerCatalog(): ScreenerCatalogWire {
  return {
    fields: MOCK_SCREENER_FIELDS,
    readyCount: GO_CATALOG.readyCount ?? MOCK_SCREENER_FIELDS.filter(f => f.status !== 'planned').length,
    blocks: MOCK_PATTERN_BLOCKS,
    indicatorGlossary: MOCK_INDICATOR_GLOSSARY,
    customIndicators: listMockCustomIndicators(),
    scopes: GO_CATALOG.scopes ?? ['all', 'market', 'board', 'pool', 'group', 'codes'],
    futureLayers: GO_CATALOG.futureLayers ?? [],
  }
}

interface MockStockSeed {
  code: string
  name: string
  price: number
  changePct: number
  turnover: number
  volRatio: number
  amountYi: number
  floatMvYi: number
  peTtm: number
  pb: number
  roe: number
  revYoy: number
  profitYoy: number
  mainNetWan: number
  inLhb: boolean
  lhbNetWan: number
  pct5d: number
  pct20d: number
  dd20d: number
  volRatio5d: number
  consecUp: number
  ztCount20d: number
  bias20: number
  industry: string
  board: string
  listDays: number
  isSt?: boolean
  suspended?: boolean
  inZt?: boolean
  inYzt?: boolean
  inZb?: boolean
  boardCount?: number
  boardType?: string
  sealYi?: number
  firstSeal?: string
  reason?: string
  patterns: string[]
}

const MOCK_UNIVERSE: MockStockSeed[] = [
  {code: 'sz300750', name: '宁德时代', price: 248.6, changePct: 5.42, turnover: 4.18, volRatio: 1.92, amountYi: 68.4, floatMvYi: 9850, peTtm: 21.4, pb: 4.2, roe: 23.6, revYoy: 18.4, profitYoy: 31.2, mainNetWan: 52800, inLhb: false, lhbNetWan: 0, pct5d: 8.6, pct20d: 16.4, dd20d: -1.1, volRatio5d: 1.65, consecUp: 3, ztCount20d: 0, bias20: 5.2, industry: '新能源', board: '创业板', listDays: 2100, patterns: ['ma_bull_align', 'gentle_vol_expand', 'macd_golden_above_zero']},
  {code: 'sh688981', name: '中芯国际', price: 96.4, changePct: 7.85, turnover: 8.62, volRatio: 2.34, amountYi: 82.1, floatMvYi: 1920, peTtm: 68.5, pb: 4.8, roe: 7.4, revYoy: 27.6, profitYoy: 42.8, mainNetWan: 71200, inLhb: true, lhbNetWan: 38400, pct5d: 14.2, pct20d: 28.5, dd20d: -0.4, volRatio5d: 2.18, consecUp: 4, ztCount20d: 1, bias20: 9.8, industry: '半导体', board: '科创板', listDays: 1600, patterns: ['ma_bull_align', 'vol_breakout_high', 'new_high', 'recent_zt']},
  {code: 'sz002371', name: '北方华创', price: 412.8, changePct: 10.0, turnover: 5.84, volRatio: 2.68, amountYi: 54.6, floatMvYi: 2180, peTtm: 36.2, pb: 7.1, roe: 21.5, revYoy: 38.2, profitYoy: 52.4, mainNetWan: 46500, inLhb: true, lhbNetWan: 29100, pct5d: 15.8, pct20d: 24.3, dd20d: 0, volRatio5d: 2.41, consecUp: 3, ztCount20d: 2, bias20: 8.4, industry: '半导体', board: '主板', listDays: 4200, inZt: true, boardCount: 1, boardType: '自然板', sealYi: 4.2, firstSeal: '10:12:30', reason: '国产替代+半导体设备', patterns: ['ma_bull_align', 'vol_breakout_high', 'new_high', 'recent_zt', 'boll_break_upper']},
  {code: 'sz300308', name: '中际旭创', price: 162.3, changePct: 6.18, turnover: 6.95, volRatio: 1.85, amountYi: 74.2, floatMvYi: 1790, peTtm: 31.8, pb: 8.4, roe: 26.8, revYoy: 112.4, profitYoy: 168.5, mainNetWan: 38900, inLhb: false, lhbNetWan: 0, pct5d: 11.4, pct20d: 22.1, dd20d: -1.8, volRatio5d: 1.78, consecUp: 2, ztCount20d: 0, bias20: 6.1, industry: 'AI算力', board: '创业板', listDays: 3200, patterns: ['ma_bull_align', 'gentle_vol_expand', 'macd_golden_cross']},
  {code: 'sh601138', name: '工业富联', price: 28.45, changePct: 10.02, turnover: 7.42, volRatio: 2.95, amountYi: 91.5, floatMvYi: 5620, peTtm: 23.1, pb: 3.9, roe: 16.9, revYoy: 34.8, profitYoy: 39.2, mainNetWan: 84200, inLhb: true, lhbNetWan: 51200, pct5d: 18.2, pct20d: 31.6, dd20d: 0, volRatio5d: 2.62, consecUp: 4, ztCount20d: 2, bias20: 11.2, industry: 'AI算力', board: '主板', listDays: 2300, inZt: true, inYzt: true, boardCount: 2, boardType: '回封板', sealYi: 3.8, firstSeal: '09:58:15', reason: 'AI服务器放量', patterns: ['ma_bull_align', 'vol_breakout_high', 'recent_zt', 'boll_break_upper']},
  {code: 'sz000977', name: '浪潮信息', price: 54.12, changePct: 10.0, turnover: 11.2, volRatio: 3.12, amountYi: 49.8, floatMvYi: 795, peTtm: 32.4, pb: 4.1, roe: 12.8, revYoy: 48.6, profitYoy: 61.3, mainNetWan: 34600, inLhb: true, lhbNetWan: 19800, pct5d: 21.5, pct20d: 35.4, dd20d: 0, volRatio5d: 2.84, consecUp: 3, ztCount20d: 3, bias20: 12.4, industry: 'AI算力', board: '主板', listDays: 6800, inZt: true, inYzt: true, boardCount: 2, boardType: '自然板', sealYi: 2.9, firstSeal: '09:42:10', reason: '算力基建+液冷', patterns: ['vol_breakout_high', 'recent_zt', 'engulf_prev_bear']},
  {code: 'sh600519', name: '贵州茅台', price: 1582.0, changePct: 1.45, turnover: 0.42, volRatio: 1.12, amountYi: 52.8, floatMvYi: 19800, peTtm: 22.8, pb: 8.6, roe: 34.2, revYoy: 15.6, profitYoy: 16.2, mainNetWan: 18400, inLhb: false, lhbNetWan: 0, pct5d: 2.4, pct20d: 4.8, dd20d: -2.1, volRatio5d: 1.05, consecUp: 2, ztCount20d: 0, bias20: 1.3, industry: '白酒消费', board: '主板', listDays: 8400, patterns: ['pullback_ma', 'ma_converge']},
  {code: 'sz002594', name: '比亚迪', price: 312.5, changePct: 3.68, turnover: 2.85, volRatio: 1.48, amountYi: 46.2, floatMvYi: 5580, peTtm: 24.5, pb: 5.8, roe: 24.8, revYoy: 26.4, profitYoy: 34.5, mainNetWan: 29100, inLhb: false, lhbNetWan: 0, pct5d: 6.1, pct20d: 12.8, dd20d: -1.4, volRatio5d: 1.38, consecUp: 3, ztCount20d: 0, bias20: 3.8, industry: '新能源', board: '主板', listDays: 5100, patterns: ['ma_bull_align', 'gentle_vol_expand']},
  {code: 'sh601899', name: '紫金矿业', price: 18.92, changePct: 4.25, turnover: 2.34, volRatio: 1.62, amountYi: 38.4, floatMvYi: 3890, peTtm: 15.6, pb: 3.8, roe: 22.4, revYoy: 14.2, profitYoy: 45.8, mainNetWan: 26400, inLhb: false, lhbNetWan: 0, pct5d: 7.8, pct20d: 14.2, dd20d: -0.9, volRatio5d: 1.54, consecUp: 3, ztCount20d: 0, bias20: 4.2, industry: '有色金属', board: '主板', listDays: 6200, patterns: ['ma_bull_align', 'new_high', 'ma_golden_cross']},
  {code: 'sz002460', name: '赣锋锂业', price: 38.6, changePct: 2.94, turnover: 5.42, volRatio: 1.41, amountYi: 19.2, floatMvYi: 468, peTtm: 48.2, pb: 1.8, roe: 4.1, revYoy: -12.4, profitYoy: -24.5, mainNetWan: 8400, inLhb: false, lhbNetWan: 0, pct5d: 5.2, pct20d: 9.6, dd20d: -4.2, volRatio5d: 1.32, consecUp: 2, ztCount20d: 1, bias20: 1.9, industry: '新能源', board: '主板', listDays: 5200, patterns: ['pullback_ma', 'first_zt_pullback', 'kdj_low_golden_cross']},
  {code: 'sz300059', name: '东方财富', price: 24.85, changePct: 4.82, turnover: 6.45, volRatio: 1.74, amountYi: 112.6, floatMvYi: 3320, peTtm: 41.2, pb: 5.1, roe: 12.1, revYoy: 8.6, profitYoy: 14.3, mainNetWan: 61500, inLhb: false, lhbNetWan: 0, pct5d: 9.2, pct20d: 18.4, dd20d: -2.4, volRatio5d: 1.62, consecUp: 2, ztCount20d: 1, bias20: 4.9, industry: '券商金融', board: '创业板', listDays: 5400, patterns: ['ma_golden_cross', 'gentle_vol_expand', 'recent_zt']},
  {code: 'sh600030', name: '中信证券', price: 30.18, changePct: 3.12, turnover: 2.15, volRatio: 1.36, amountYi: 42.5, floatMvYi: 3680, peTtm: 19.4, pb: 1.6, roe: 8.9, revYoy: 6.4, profitYoy: 11.8, mainNetWan: 21500, inLhb: false, lhbNetWan: 0, pct5d: 5.8, pct20d: 11.2, dd20d: -1.9, volRatio5d: 1.28, consecUp: 2, ztCount20d: 0, bias20: 2.6, industry: '券商金融', board: '主板', listDays: 8200, patterns: ['ma_bull_align', 'sideways_base']},
  {code: 'sh688256', name: '寒武纪', price: 548.0, changePct: 12.45, turnover: 9.18, volRatio: 2.86, amountYi: 98.4, floatMvYi: 2280, peTtm: 185.0, pb: 28.4, roe: -3.2, revYoy: 65.4, profitYoy: 42.1, mainNetWan: 78500, inLhb: true, lhbNetWan: 41600, pct5d: 24.8, pct20d: 46.2, dd20d: 0, volRatio5d: 2.75, consecUp: 4, ztCount20d: 2, bias20: 15.6, industry: '半导体', board: '科创板', listDays: 1900, patterns: ['ma_bull_align', 'vol_breakout_high', 'new_high', 'boll_break_upper']},
  {code: 'sz002230', name: '科大讯飞', price: 52.3, changePct: 3.85, turnover: 5.12, volRatio: 1.52, amountYi: 32.4, floatMvYi: 1140, peTtm: 82.4, pb: 6.8, roe: 5.6, revYoy: 19.2, profitYoy: 22.8, mainNetWan: 15800, inLhb: false, lhbNetWan: 0, pct5d: 7.4, pct20d: 15.1, dd20d: -3.1, volRatio5d: 1.48, consecUp: 2, ztCount20d: 1, bias20: 3.1, industry: 'AI算力', board: '主板', listDays: 6100, patterns: ['ma_golden_cross', 'first_zt_pullback']},
  {code: 'sh603501', name: '韦尔股份', price: 118.4, changePct: 4.12, turnover: 3.64, volRatio: 1.58, amountYi: 24.8, floatMvYi: 1430, peTtm: 44.6, pb: 6.1, roe: 13.8, revYoy: 29.5, profitYoy: 184.2, mainNetWan: 19400, inLhb: false, lhbNetWan: 0, pct5d: 6.9, pct20d: 13.4, dd20d: -2.2, volRatio5d: 1.45, consecUp: 3, ztCount20d: 0, bias20: 3.4, industry: '半导体', board: '主板', listDays: 3200, patterns: ['ma_bull_align', 'macd_golden_above_zero']},
  {code: 'sz000001', name: '平安银行', price: 11.68, changePct: 0.86, turnover: 0.92, volRatio: 0.96, amountYi: 15.8, floatMvYi: 2260, peTtm: 4.9, pb: 0.54, roe: 11.2, revYoy: -4.2, profitYoy: 1.8, mainNetWan: 4200, inLhb: false, lhbNetWan: 0, pct5d: 1.4, pct20d: 3.2, dd20d: -2.8, volRatio5d: 0.92, consecUp: 1, ztCount20d: 0, bias20: 0.6, industry: '银行金融', board: '主板', listDays: 11000, patterns: ['sideways_base', 'extreme_shrink_vol']},
  {code: 'sh600036', name: '招商银行', price: 38.9, changePct: 1.18, turnover: 0.68, volRatio: 1.04, amountYi: 26.4, floatMvYi: 8020, peTtm: 6.6, pb: 0.95, roe: 15.8, revYoy: -1.8, profitYoy: 3.6, mainNetWan: 11200, inLhb: false, lhbNetWan: 0, pct5d: 2.1, pct20d: 5.4, dd20d: -1.5, volRatio5d: 1.02, consecUp: 2, ztCount20d: 0, bias20: 1.2, industry: '银行金融', board: '主板', listDays: 8600, patterns: ['pullback_ma', 'sideways_base']},
  {code: 'sz300274', name: '阳光电源', price: 98.5, changePct: 3.42, turnover: 4.86, volRatio: 1.44, amountYi: 34.1, floatMvYi: 1520, peTtm: 18.2, pb: 5.9, roe: 32.4, revYoy: 24.5, profitYoy: 28.6, mainNetWan: 16200, inLhb: false, lhbNetWan: 0, pct5d: 5.9, pct20d: 10.8, dd20d: -3.6, volRatio5d: 1.38, consecUp: 2, ztCount20d: 0, bias20: 2.4, industry: '新能源', board: '创业板', listDays: 4800, patterns: ['pullback_ma', 'macd_golden_cross']},
  {code: 'sh603259', name: '药明康德', price: 56.4, changePct: -1.25, turnover: 2.42, volRatio: 0.78, amountYi: 18.4, floatMvYi: 1410, peTtm: 17.8, pb: 2.8, roe: 16.4, revYoy: -3.5, profitYoy: -6.2, mainNetWan: -9600, inLhb: false, lhbNetWan: 0, pct5d: -2.8, pct20d: -4.1, dd20d: -8.6, volRatio5d: 0.72, consecUp: 0, ztCount20d: 0, bias20: -2.4, industry: '医药生物', board: '主板', listDays: 2900, patterns: ['extreme_shrink_vol', 'kdj_low_golden_cross']},
  {code: 'sz002050', name: '三花智控', price: 27.6, changePct: 10.0, turnover: 9.85, volRatio: 3.42, amountYi: 36.2, floatMvYi: 980, peTtm: 31.4, pb: 5.4, roe: 18.2, revYoy: 21.8, profitYoy: 29.4, mainNetWan: 41200, inLhb: true, lhbNetWan: 24500, pct5d: 16.4, pct20d: 26.8, dd20d: 0, volRatio5d: 3.12, consecUp: 3, ztCount20d: 1, bias20: 9.6, industry: '人形机器人', board: '主板', listDays: 7100, inZt: true, boardCount: 1, boardType: '自然板', sealYi: 2.4, firstSeal: '10:35:00', reason: '人形机器人执行器', patterns: ['vol_breakout_high', 'new_high', 'recent_zt', 'engulf_prev_bear']},
  {code: 'sz300124', name: '汇川技术', price: 66.8, changePct: 5.16, turnover: 3.92, volRatio: 1.76, amountYi: 29.5, floatMvYi: 1580, peTtm: 34.8, pb: 6.9, roe: 20.1, revYoy: 23.4, profitYoy: 18.9, mainNetWan: 22800, inLhb: false, lhbNetWan: 0, pct5d: 8.9, pct20d: 14.5, dd20d: -1.2, volRatio5d: 1.64, consecUp: 3, ztCount20d: 0, bias20: 4.5, industry: '人形机器人', board: '创业板', listDays: 5500, patterns: ['ma_bull_align', 'gentle_vol_expand']},
  {code: 'bj832982', name: '锦波生物', price: 224.0, changePct: 8.65, turnover: 6.42, volRatio: 2.15, amountYi: 9.4, floatMvYi: 96, peTtm: 29.5, pb: 12.4, roe: 42.5, revYoy: 88.2, profitYoy: 124.6, mainNetWan: 7600, inLhb: false, lhbNetWan: 0, pct5d: 12.6, pct20d: 29.4, dd20d: -0.6, volRatio5d: 1.96, consecUp: 3, ztCount20d: 1, bias20: 7.8, industry: '医药生物', board: '北交所', listDays: 540, patterns: ['ma_bull_align', 'new_high']},
  {code: 'sz002999', name: '天箭科技', price: 34.2, changePct: 4.55, turnover: 14.8, volRatio: 2.45, amountYi: 8.6, floatMvYi: 38, peTtm: 58.2, pb: 4.1, roe: 7.2, revYoy: 16.5, profitYoy: 19.4, mainNetWan: 4800, inLhb: false, lhbNetWan: 0, pct5d: 12.1, pct20d: 19.8, dd20d: -2.9, volRatio5d: 2.1, consecUp: 2, ztCount20d: 2, bias20: 5.4, industry: '国防军工', board: '主板', listDays: 1900, inZb: true, inYzt: true, boardCount: 0, boardType: '炸板', reason: '商业航天+军工电子', patterns: ['recent_zt', 'first_zt_pullback']},
  {code: 'sz301628', name: '强达电路', price: 82.4, changePct: 6.24, turnover: 22.5, volRatio: 1.98, amountYi: 7.2, floatMvYi: 28, peTtm: 46.5, pb: 5.8, roe: 14.5, revYoy: 22.1, profitYoy: 27.4, mainNetWan: 3400, inLhb: false, lhbNetWan: 0, pct5d: 9.8, pct20d: 18.2, dd20d: -3.2, volRatio5d: 1.85, consecUp: 2, ztCount20d: 1, bias20: 6.1, industry: '半导体', board: '创业板', listDays: 35, patterns: ['ma_golden_cross', 'recent_zt']},
  {code: 'sh600654', name: 'ST中安', price: 3.12, changePct: 5.05, turnover: 4.12, volRatio: 1.45, amountYi: 3.1, floatMvYi: 68, peTtm: -18.4, pb: 3.2, roe: -8.5, revYoy: -5.2, profitYoy: -14.8, mainNetWan: 1200, inLhb: false, lhbNetWan: 0, pct5d: 8.4, pct20d: 12.1, dd20d: -1.4, volRatio5d: 1.32, consecUp: 2, ztCount20d: 2, bias20: 4.1, industry: '安防科技', board: '主板', listDays: 9500, isSt: true, inZt: true, boardCount: 1, boardType: '自然板', reason: '摘帽预期', patterns: ['recent_zt']},
  {code: 'sz000625', name: '长安汽车', price: 14.2, changePct: 0, turnover: 0, volRatio: 0, amountYi: 0, floatMvYi: 1180, peTtm: 14.2, pb: 1.9, roe: 13.6, revYoy: 8.4, profitYoy: -11.2, mainNetWan: 0, inLhb: false, lhbNetWan: 0, pct5d: 0, pct20d: -1.2, dd20d: -4.5, volRatio5d: 0, consecUp: 0, ztCount20d: 0, bias20: -0.5, industry: '新能源', board: '主板', listDays: 9800, suspended: true, patterns: []},
]

function seedToRow(s: MockStockSeed): ScreenerRowWire {
  const preClose = Number((s.price / (1 + s.changePct / 100)).toFixed(2))
  const codeNum = parseInt(s.code.slice(2), 10) || 1
  const isBJ = s.code.startsWith('bj')
  const indexTags: string[] = []
  if (s.floatMvYi >= 1200) indexTags.push('沪深300')
  else if (s.floatMvYi >= 300) indexTags.push('中证500')
  else if (!isBJ) indexTags.push('中证1000')
  if (s.board === '创业板' && s.floatMvYi >= 200) indexTags.push('创业板指')
  if (s.board === '科创板' && s.floatMvYi >= 200) indexTags.push('科创50')
  const forecastTypes = ['预增', '略增', '扭亏', '续盈', '预减']
  const forecastType = forecastTypes[codeNum % forecastTypes.length]
  const pePct3Y = s.peTtm > 0 ? Number((15 + (codeNum * 17) % 75).toFixed(1)) : null
  const pbPct3Y = s.pb > 0 ? Number((12 + (codeNum * 13) % 78).toFixed(1)) : null
  return {
    code: s.code,
    name: s.name,
    price: s.price,
    open: Number((preClose * (1 + (s.changePct * 0.35) / 100)).toFixed(2)),
    pre_close: preClose,
    high: Number((s.price * (s.inZt ? 1 : 1.018)).toFixed(2)),
    low: Number((preClose * (1 - 0.012)).toFixed(2)),
    change_pct: s.changePct,
    amplitude: Number((Math.abs(s.changePct) + 2.4).toFixed(2)),
    turnover: s.turnover,
    volume_ratio: s.volRatio,
    amount: s.amountYi * 1e8,
    float_mv: s.floatMvYi * 1e8,
    total_mv: Number((s.floatMvYi * 1.18).toFixed(0)) * 1e8,
    pe_ttm: s.peTtm,
    pb: s.pb,
    dividend_yield: s.peTtm > 0 ? Number((0.4 + ((codeNum * 7) % 45) / 10).toFixed(2)) : 0,
    pe_percentile_3y: pePct3Y,
    pb_percentile_3y: pbPct3Y,
    roe: s.roe,
    revenue_yoy: s.revYoy,
    profit_yoy: s.profitYoy,
    gross_margin: Number((22 + Math.abs(s.roe) * 0.9).toFixed(1)),
    main_net: s.mainNetWan * 1e4,
    main_net_pct: s.amountYi > 0 ? Number(((s.mainNetWan * 1e4) / (s.amountYi * 1e8) * 100).toFixed(2)) : 0,
    margin_balance: isBJ ? null : Number((Math.max(1.2, s.floatMvYi * 0.028)).toFixed(2)) * 1e8,
    margin_net_buy: isBJ ? null : Number((((codeNum % 11) - 4) * 1800).toFixed(0)) * 1e4,
    northbound_ratio: isBJ ? null : Number((0.3 + ((codeNum * 11) % 68) / 10).toFixed(2)),
    in_lhb: s.inLhb,
    lhb_net_buy: s.inLhb ? s.lhbNetWan * 1e4 : null,
    concept_tags: [s.industry, s.reason || '国产替代', s.floatMvYi >= 1000 ? '核心资产' : '专精特新'].filter(Boolean).join(','),
    index_tags: indexTags.join(','),
    earnings_forecast_type: forecastType,
    forecast_profit_yoy: forecastType === '预减' ? -18.5 : Number((15 + (codeNum * 9) % 120).toFixed(1)),
    unlock_days: codeNum % 4 === 0 ? 15 + (codeNum % 140) : null,
    reduce_plan: codeNum % 5 === 0,
    buyback_active: codeNum % 3 === 0,
    pledge_ratio: isBJ ? null : Number((((codeNum * 5) % 240) / 10).toFixed(2)),
    inst_survey_30d: codeNum % 2 === 0 ? 1 + (codeNum % 8) : 0,
    hot_rank: s.inZt || s.changePct >= 5 ? 1 + (codeNum % 45) : null,
    pct_5d: s.pct5d,
    pct_20d: s.pct20d,
    drawdown_20d: s.dd20d,
    vol_ratio_5d: s.volRatio5d,
    consec_up: s.consecUp,
    zt_count_20d: s.ztCount20d,
    bias_20: s.bias20,
    atr14_pct: Number((2.2 + Math.abs(s.changePct) * 0.35).toFixed(2)),
    industry: s.industry,
    board: s.board,
    list_days: s.listDays,
    is_st: !!s.isSt,
    suspended: !!s.suspended,
    in_zt: !!s.inZt,
    in_yzt: !!s.inYzt,
    in_zb: !!s.inZb,
    in_dt: false,
    board_count: s.boardCount ?? null,
    board_type: s.boardType ?? '',
    seal_fund: s.sealYi ? s.sealYi * 1e8 : null,
    first_seal: s.firstSeal ?? '',
    reason: s.reason ?? '',
    as_of: '2026-11-20 15:00:00',
    hit_reasons: [],
    hit_evidence: [
      {
        summary: s.inZt ? `${s.boardType || '自然板'} · ${s.reason || s.industry}` : `${s.industry} · 量比 ${s.volRatio}`,
        signalDate: '2026-11-20',
        triggerDate: '2026-11-20',
        keyBars: [
          {date: '2026-11-18', label: '启动阳'},
          {date: '2026-11-20', label: s.inZt ? '涨停突破' : '放量确认'},
        ],
      },
    ],
  }
}

export let mockDynamicBoards: ScreenSpecWire[] = [
  {
    id: 'dyn_first_board',
    name: '首板涨停·非ST',
    description: '今日涨停池首板（连板数 = 1），排除 ST 与停牌',
    scope: {kind: 'pool', value: 'zt'},
    mode: 'live',
    excludeSt: true,
    exclude: {excludeSt: true, excludeSuspended: true},
    rules: [{id: 'r1', field: 'board_count', op: '==', value: 1, enabled: true}],
    sortBy: 'amount',
    sortDir: 'desc',
    builtIn: true,
  },
  {
    id: 'dyn_active_breakout',
    name: '放量突破多头',
    description: '涨幅 ≥ 3%、成交额 ≥ 10 亿、均线多头排列',
    scope: {kind: 'all'},
    mode: 'live',
    excludeSt: true,
    exclude: {excludeSt: true, excludeSuspended: true, excludeNewDays: 60},
    rules: [
      {id: 'r_chg', field: 'change_pct', op: '>=', value: 3, enabled: true},
      {id: 'r_amt', field: 'amount', op: '>=', value: 10e8, enabled: true},
      {id: 'r_blk', field: 'block', op: 'eval', value: 'ma_bull_align', enabled: true},
    ],
    sortBy: 'change_pct',
    sortDir: 'desc',
    groupBy: 'industry',
    builtIn: true,
  },
  {
    id: 'dyn_yzt',
    name: '昨日涨停连板池',
    description: '前一交易日收盘涨停标的跟踪',
    scope: {kind: 'pool', value: 'yzt'},
    mode: 'live',
    excludeSt: true,
    exclude: {excludeSt: true},
    rules: [],
    sortBy: 'change_pct',
    sortDir: 'desc',
    builtIn: true,
  },
  {
    id: 'dyn_value_growth',
    name: '高ROE绩优成长',
    description: 'ROE ≥ 15% 且净利同比 ≥ 20%，剔除高估值泡沫',
    scope: {kind: 'all'},
    mode: 'live',
    excludeSt: true,
    exclude: {excludeSt: true, excludeSuspended: true},
    rules: [
      {id: 'r_roe', field: 'roe', op: '>=', value: 15, enabled: true},
      {id: 'r_py', field: 'profit_yoy', op: '>=', value: 20, enabled: true},
      {id: 'r_pe', field: 'pe_ttm', op: 'between', value: 0, value2: 40, enabled: true},
    ],
    sortBy: 'profit_yoy',
    sortDir: 'desc',
    groupBy: 'industry',
    builtIn: true,
  },
]

function resolveExclusions(spec: ScreenSpecWire): ScreenExclusionsWire {
  const ex = spec.exclude ?? {}
  return {
    excludeSt: ex.excludeSt ?? spec.excludeSt ?? false,
    excludeSuspended: ex.excludeSuspended ?? false,
    excludeNewDays: ex.excludeNewDays ?? 0,
    excludeBoards: ex.excludeBoards ?? [],
  }
}

function activeGroupsOf(spec: ScreenSpecWire): ScreenRuleGroupWire[] {
  if (spec.ruleGroups && spec.ruleGroups.length > 0) {
    return spec.ruleGroups.filter(g => g.enabled)
  }
  if (spec.rules && spec.rules.length > 0) {
    return [{id: 'g_default', name: '条件', logic: 'and', enabled: true, rules: spec.rules}]
  }
  return []
}

function hasCustomBlockParams(ruleValue: unknown, blk: PatternBlockWire | undefined): boolean {
  if (!blk || !ruleValue || typeof ruleValue !== 'object') return false
  const rawParams = (ruleValue as Record<string, unknown>).params
  if (!rawParams || typeof rawParams !== 'object') return false
  return Object.entries(rawParams as Record<string, unknown>).some(([k, v]) => {
    const def = blk.params?.find(p => p.key === k)
    return def !== undefined && Number(v) !== def.default
  })
}

function evalSingleMockRule(row: ScreenerRowWire, seed: MockStockSeed, rule: ScreenRuleWire): 'pass' | 'miss' | 'unknown' {
  if (rule.field === 'block') {
    const blockId = typeof rule.value === 'string'
      ? rule.value
      : (rule.value && typeof rule.value === 'object' ? String((rule.value as Record<string, unknown>).id ?? '') : '')
    if (!blockId) return 'pass'
    const blk = MOCK_PATTERN_BLOCKS.find(b => b.id === blockId)
    if (hasCustomBlockParams(rule.value, blk)) return 'unknown'
    return seed.patterns.includes(blockId) ? 'pass' : 'miss'
  }
  if (rule.field === 'expr') {
    const expr = String(rule.value ?? '').trim()
    if (!expr) return 'unknown'
    // 浏览器离线演示不伪造 Go AST 求值；仅对与 Go 编译样例完全一致的表达式走固定夹具，其余诚实返回 unknown
    const sampleExpr = GO_SAMPLE_BLOCK_DRAFT.compiledExprs?.[0]?.trim()
    if (sampleExpr && expr === sampleExpr) {
      return seed.patterns.includes('ma_bull_align') ? 'pass' : 'miss'
    }
    return 'unknown'
  }
  const raw = (row as unknown as Record<string, unknown>)[rule.field]
  if (rule.field === 'index_tags') {
    const tags = String(raw ?? '').split(',').map(s => s.trim()).filter(Boolean)
    if (rule.op === 'in') {
      const list = Array.isArray(rule.value) ? rule.value.map(String) : String(rule.value ?? '').split(/[,，/\s]+/).filter(Boolean)
      return list.some(v => tags.includes(v.trim())) ? 'pass' : 'miss'
    }
    const target = String(rule.value ?? '').trim()
    if (!target) return 'pass'
    const has = tags.includes(target)
    return rule.op === '!=' ? (has ? 'miss' : 'pass') : (has ? 'pass' : 'miss')
  }
  if (raw === undefined || raw === null || raw === '') return 'unknown'
  if (typeof rule.value === 'boolean') {
    const match = Boolean(raw) === rule.value
    return rule.op === '!=' ? (match ? 'miss' : 'pass') : (match ? 'pass' : 'miss')
  }
  if (rule.op === 'in') {
    const list = Array.isArray(rule.value) ? rule.value.map(String) : String(rule.value ?? '').split(/[,，/\s]+/).filter(Boolean)
    return list.includes(String(raw)) ? 'pass' : 'miss'
  }
  if (rule.op === 'contains') return String(raw).includes(String(rule.value ?? '')) ? 'pass' : 'miss'
  if (rule.op === 'not_contains') return !String(raw).includes(String(rule.value ?? '')) ? 'pass' : 'miss'
  if (rule.op === '==' && typeof raw === 'string') return raw === String(rule.value ?? '') ? 'pass' : 'miss'
  if (rule.op === '!=' && typeof raw === 'string') return raw !== String(rule.value ?? '') ? 'pass' : 'miss'

  const nv = Number(raw)
  const rv = Number(rule.value)
  if (!Number.isFinite(nv) || !Number.isFinite(rv)) return 'unknown'
  if (rule.op === '>=') return nv >= rv ? 'pass' : 'miss'
  if (rule.op === '<=') return nv <= rv ? 'pass' : 'miss'
  if (rule.op === '>') return nv > rv ? 'pass' : 'miss'
  if (rule.op === '<') return nv < rv ? 'pass' : 'miss'
  if (rule.op === '==') return Math.abs(nv - rv) < 1e-6 ? 'pass' : 'miss'
  if (rule.op === '!=') return Math.abs(nv - rv) >= 1e-6 ? 'pass' : 'miss'
  if (rule.op === 'between') {
    const rv2 = Number(rule.value2)
    if (!Number.isFinite(rv2)) return nv >= rv ? 'pass' : 'miss'
    return nv >= Math.min(rv, rv2) && nv <= Math.max(rv, rv2) ? 'pass' : 'miss'
  }
  return 'pass'
}

function buildHistogram(rows: ScreenerRowWire[], field: string, label: string, unit: string, binCount = 12): ScreenerHistogramWire | null {
  const vals = rows
    .map(r => (r as unknown as Record<string, unknown>)[field])
    .filter((v): v is number => typeof v === 'number' && Number.isFinite(v))
  if (vals.length < 2) return null
  const min = Math.min(...vals)
  const max = Math.max(...vals)
  const span = max - min || 1
  const step = span / binCount
  const bins = Array.from({length: binCount}, (_, i) => ({
    min: min + i * step,
    max: i === binCount - 1 ? max : min + (i + 1) * step,
    count: 0,
  }))
  for (const v of vals) {
    const idx = Math.min(binCount - 1, Math.max(0, Math.floor((v - min) / step)))
    bins[idx].count += 1
  }
  return {field, label, unit, min, max, bins}
}

function aggregateMockGroups(rows: ScreenerRowWire[], groupBy: string): ScreenerGroupAggregateWire[] {
  const key = (groupBy || 'industry').trim().toLowerCase()
  const buckets = new Map<string, {label: string; rows: ScreenerRowWire[]}>()
  for (const r of rows) {
    let k = ''
    let lbl = ''
    if (key === 'board') {
      k = r.board || '未知板块'
      lbl = k
    } else if (key === 'board_count') {
      if (r.board_count != null && r.board_count > 0) {
        k = String(r.board_count)
        lbl = r.board_count === 1 ? '首板' : `${r.board_count}连板`
      } else {
        k = '0'
        lbl = '未连板'
      }
    } else if (key === 'board_type') {
      k = r.board_type || '非涨停/未知'
      lbl = k
    } else if (key === 'reason') {
      const raw = (r.reason || '').trim()
      const primary = raw ? raw.split(/[+＋、/;；]/)[0].trim() : '无主因'
      k = primary || '无主因'
      lbl = k
    } else {
      k = r.industry || '未分类'
      lbl = k
    }
    const entry = buckets.get(k) ?? {label: lbl, rows: []}
    entry.rows.push(r)
    buckets.set(k, entry)
  }
  const total = rows.length || 1
  return [...buckets.entries()]
    .map(([k, {label, rows: list}]) => {
      const pcts = list.map(r => r.change_pct).filter((v): v is number => typeof v === 'number' && Number.isFinite(v)).sort((a, b) => a - b)
      const avg = pcts.length ? Number((pcts.reduce((a, b) => a + b, 0) / pcts.length).toFixed(2)) : null
      const mid = pcts.length ? pcts[Math.floor(pcts.length / 2)] : null
      const sorted = [...list].sort((a, b) => (b.change_pct ?? -999) - (a.change_pct ?? -999))
      const leader = sorted[0]
      return {
        key: k,
        label,
        count: list.length,
        sharePct: Number(((list.length / total) * 100).toFixed(1)),
        avgChangePct: avg,
        medianChangePct: mid,
        upCount: list.filter(r => (r.change_pct ?? 0) > 0).length,
        downCount: list.filter(r => (r.change_pct ?? 0) < 0).length,
        flatCount: list.filter(r => (r.change_pct ?? 0) === 0).length,
        limitUpCount: list.filter(r => r.in_zt).length,
        totalAmount: list.reduce((a, r) => a + (r.amount ?? 0), 0),
        leaderCode: leader?.code,
        leaderName: leader?.name,
        leaderChangePct: leader?.change_pct ?? null,
        sampleCodes: sorted.slice(0, 5).map(r => r.code),
      }
    })
    .sort((a, b) => b.count - a.count || (b.avgChangePct ?? -999) - (a.avgChangePct ?? -999))
}

export function evalMockScreener(spec: ScreenSpecWire): ScreenerResultWire {
  const seedMap = new Map(MOCK_UNIVERSE.map(s => [s.code, s]))
  const allRows = MOCK_UNIVERSE.map(seedToRow)
  const ex = resolveExclusions(spec)

  // 1. Scope filter
  const scoped = allRows.filter(r => {
    const kind = spec.scope?.kind || 'all'
    if (kind === 'pool') {
      if (spec.scope.value === 'zt') return !!r.in_zt
      if (spec.scope.value === 'yzt') return !!r.in_yzt
      if (spec.scope.value === 'zb') return !!r.in_zb
      if (spec.scope.value === 'dt') return !!r.in_dt
    }
    if (kind === 'market' && spec.scope.value) return r.board === spec.scope.value
    if (kind === 'codes' && spec.scope.codes?.length) {
      const set = new Set(spec.scope.codes.map(c => normalizeCode(c).toLowerCase()))
      return set.has(normalizeCode(r.code).toLowerCase())
    }
    return true
  })

  const funnel: RuleFunnelStatWire[] = [
    {
      id: 'scope', kind: 'scope', groupLogic: 'scope', label: `母集范围`,
      beforeCount: allRows.length, passCount: scoped.length, missCount: allRows.length - scoped.length,
      afterCount: scoped.length, standaloneHit: scoped.length,
    },
  ]

  // 2. Exclusions funnel
  let cur = [...scoped]
  if (ex.excludeSt) {
    const before = cur.length
    cur = cur.filter(r => !r.is_st)
    funnel.push({
      id: 'exclude_st', kind: 'exclude', groupLogic: 'exclude', label: '排除 ST',
      beforeCount: before, passCount: cur.length, missCount: before - cur.length,
      afterCount: cur.length, standaloneHit: scoped.filter(r => !r.is_st).length,
    })
  }
  if (ex.excludeSuspended) {
    const before = cur.length
    cur = cur.filter(r => !r.suspended)
    funnel.push({
      id: 'exclude_suspended', kind: 'exclude', groupLogic: 'exclude', label: '排除停牌',
      beforeCount: before, passCount: cur.length, missCount: before - cur.length,
      afterCount: cur.length, standaloneHit: scoped.filter(r => !r.suspended).length,
    })
  }
  if ((ex.excludeNewDays ?? 0) > 0) {
    const days = ex.excludeNewDays!
    const before = cur.length
    cur = cur.filter(r => (r.list_days ?? 9999) >= days)
    funnel.push({
      id: 'exclude_new', kind: 'exclude', groupLogic: 'exclude', label: `排除上市<${days}天`,
      beforeCount: before, passCount: cur.length, missCount: before - cur.length,
      afterCount: cur.length, standaloneHit: scoped.filter(r => (r.list_days ?? 9999) >= days).length,
    })
  }
  if (ex.excludeBoards?.length) {
    const banned = new Set(ex.excludeBoards)
    const before = cur.length
    cur = cur.filter(r => !banned.has(r.board || ''))
    funnel.push({
      id: 'exclude_boards', kind: 'exclude', groupLogic: 'exclude', label: `排除${ex.excludeBoards.join('/')}`,
      beforeCount: before, passCount: cur.length, missCount: before - cur.length,
      afterCount: cur.length, standaloneHit: scoped.filter(r => !banned.has(r.board || '')).length,
    })
  }

  const postExclude = [...cur]
  const fieldLabelMap = new Map(MOCK_SCREENER_FIELDS.map(f => [f.id, f.label]))
  const blockNameMap = new Map(MOCK_PATTERN_BLOCKS.map(b => [b.id, b.name]))

  // 3. Recursive rule tree evaluation (supports spec.where + backward-compatible ruleGroups/rules)
  function liftSpecToTree(s: ScreenSpecWire): ScreenRuleNodeWire {
    if (s.where && (s.where.kind === 'all' || s.where.kind === 'any' || s.where.kind === 'rule')) {
      return s.where
    }
    const groups = activeGroupsOf(s)
    const children: ScreenRuleNodeWire[] = groups.map(g => ({
      id: g.id,
      kind: (g.logic || 'and').toLowerCase() === 'or' ? 'any' : 'all',
      name: g.name,
      enabled: g.enabled !== false,
      children: (g.rules ?? []).map(r => ({id: `nr_${r.id}`, kind: 'rule', enabled: Boolean(r.enabled), rule: r})),
    }))
    return {id: 'root', kind: 'all', enabled: true, children}
  }

  function ruleLabelOf(rule: ScreenRuleWire): string {
    if (rule.field === 'block') {
      const val = rule.value && typeof rule.value === 'object' ? String((rule.value as Record<string, unknown>).id ?? '') : String(rule.value ?? '')
      return blockNameMap.get(val) ?? (val || '形态')
    }
    return fieldLabelMap.get(rule.field) ?? rule.field
  }

  type EvalTri = 'pass' | 'miss' | 'unknown'
  function evalNodeOnRows(
    node: ScreenRuleNodeWire,
    pool: ScreenerRowWire[],
    parentId: string,
    depth: number,
  ): Map<string, EvalTri> {
    const out = new Map<string, EvalTri>()
    if (!node.enabled) {
      for (const r of pool) out.set(r.code, 'pass')
      return out
    }
    if (node.kind === 'rule' && node.rule) {
      const rule = node.rule
      if (!rule.enabled) {
        for (const r of pool) out.set(r.code, 'pass')
        return out
      }
      let pass = 0
      let miss = 0
      let unk = 0
      let standalone = 0
      for (const r of postExclude) {
        if (evalSingleMockRule(r, seedMap.get(r.code)!, rule) === 'pass') standalone++
      }
      for (const r of pool) {
        const st = evalSingleMockRule(r, seedMap.get(r.code)!, rule)
        out.set(r.code, st)
        if (st === 'pass') pass++
        else if (st === 'unknown') unk++
        else miss++
      }
      funnel.push({
        id: rule.id,
        groupId: parentId,
        parentId,
        depth,
        nodeKind: 'rule',
        kind: 'rule',
        field: rule.field,
        label: ruleLabelOf(rule),
        beforeCount: pool.length,
        passCount: pass,
        missCount: miss,
        unknownCount: unk,
        afterCount: pass,
        standaloneHit: standalone,
      })
      return out
    }

    const activeKids = (node.children ?? []).filter(c => c.enabled && (c.kind !== 'rule' || c.rule?.enabled))
    if (!activeKids.length) {
      for (const r of pool) out.set(r.code, 'pass')
      return out
    }

    if (node.kind === 'any') {
      const childMaps = activeKids.map(c => evalNodeOnRows(c, pool, node.id, depth + 1))
      let pass = 0
      let miss = 0
      let unk = 0
      for (const r of pool) {
        let acc: EvalTri = 'miss'
        for (const m of childMaps) {
          const st = m.get(r.code) ?? 'miss'
          if (st === 'pass') {
            acc = 'pass'
            break
          }
          if (st === 'unknown') acc = 'unknown'
        }
        out.set(r.code, acc)
        if (acc === 'pass') pass++
        else if (acc === 'unknown') unk++
        else miss++
      }
      funnel.push({
        id: node.id,
        groupId: node.id,
        parentId,
        depth,
        nodeKind: 'any',
        groupLogic: 'or',
        kind: 'group',
        label: node.name || '任一满足',
        beforeCount: pool.length,
        passCount: pass,
        missCount: miss,
        unknownCount: unk,
        afterCount: pass,
        standaloneHit: pass,
      })
      return out
    }

    let alive = pool
    const finalStatus = new Map<string, EvalTri>()
    for (const r of pool) finalStatus.set(r.code, 'pass')
    for (const c of activeKids) {
      const m = evalNodeOnRows(c, alive, node.id, depth + 1)
      const nextAlive: ScreenerRowWire[] = []
      for (const r of alive) {
        const st = m.get(r.code) ?? 'miss'
        if (st === 'pass') {
          nextAlive.push(r)
        } else {
          finalStatus.set(r.code, st)
        }
      }
      alive = nextAlive
    }
    let pass = 0
    let miss = 0
    let unk = 0
    for (const r of pool) {
      const st = finalStatus.get(r.code) ?? 'miss'
      out.set(r.code, st)
      if (st === 'pass') pass++
      else if (st === 'unknown') unk++
      else miss++
    }
    if (depth > 0) {
      funnel.push({
        id: node.id,
        groupId: node.id,
        parentId,
        depth,
        nodeKind: 'all',
        groupLogic: 'and',
        kind: 'group',
        label: node.name || '全部满足',
        beforeCount: pool.length,
        passCount: pass,
        missCount: miss,
        unknownCount: unk,
        afterCount: pass,
        standaloneHit: pass,
      })
    }
    return out
  }

  const rootTree = liftSpecToTree(spec)
  const finalMap = evalNodeOnRows(rootTree, postExclude, '', 0)
  cur = postExclude.filter(r => finalMap.get(r.code) === 'pass')

  // Enrich hit reasons + optional SortExpr score
  const matched = cur.map(r => {
    const seed = seedMap.get(r.code)!
    const reasons: string[] = []
    if (r.in_zt) reasons.push(r.board_count && r.board_count > 1 ? `${r.board_count}连板` : '首板涨停')
    if (seed.patterns.length) {
      const bName = blockNameMap.get(seed.patterns[0])
      if (bName) reasons.push(bName)
    }
    if (r.in_lhb) reasons.push('龙虎榜')
    const score = spec.sortExpr?.trim()
      ? Number(((r.change_pct ?? 0) * 0.6 + (r.turnover ?? 0) * 0.4).toFixed(2))
      : undefined
    return {...r, hit_reasons: reasons, sort_score: score}
  })

  // Sorting
  const dir = spec.sortDir === 'asc' ? 1 : -1
  const sortKey = spec.sortExpr?.trim() ? 'sort_score' : (spec.sortBy || 'change_pct')
  matched.sort((a, b) => {
    const va = Number((a as unknown as Record<string, unknown>)[sortKey])
    const vb = Number((b as unknown as Record<string, unknown>)[sortKey])
    const aOk = Number.isFinite(va)
    const bOk = Number.isFinite(vb)
    if (!aOk && !bOk) return 0
    if (!aOk) return 1
    if (!bOk) return -1
    return (va - vb) * dir
  })

  const pcts = matched.map(r => r.change_pct).filter((v): v is number => typeof v === 'number' && Number.isFinite(v)).sort((a, b) => a - b)
  const avg = pcts.length ? Number((pcts.reduce((a, b) => a + b, 0) / pcts.length).toFixed(2)) : null
  const med = pcts.length ? pcts[Math.floor(pcts.length / 2)] : null
  const leader = matched[0]

  const histograms = [
    buildHistogram(postExclude, 'change_pct', '涨跌幅', '%'),
    buildHistogram(postExclude, 'turnover', '换手率', '%'),
    buildHistogram(postExclude, 'amount', '成交额', '元'),
    buildHistogram(postExclude, 'float_mv', '流通市值', '元'),
    buildHistogram(postExclude, 'pe_ttm', '市盈率(TTM)', '倍'),
    buildHistogram(postExclude, 'volume_ratio', '量比', '倍'),
  ].filter((h): h is ScreenerHistogramWire => h !== null)

  return {
    ruleFunnel: funnel,
    groups: aggregateMockGroups(matched, spec.groupBy || 'industry'),
    spec,
    rows: matched,
    universeCount: allRows.length,
    scopeCount: scoped.length,
    evaluableCount: postExclude.length,
    unknownCount: 0,
    matchedCount: matched.length,
    dataStatus: 'ok',
    targetDate: '2026-11-20',
    quoteDate: '2026-11-20',
    pendingSettlement: false,
    truncated: false,
    summary: {
      avgChangePct: avg,
      medianChangePct: med,
      upCount: matched.filter(r => (r.change_pct ?? 0) > 0).length,
      downCount: matched.filter(r => (r.change_pct ?? 0) < 0).length,
      flatCount: matched.filter(r => (r.change_pct ?? 0) === 0).length,
      limitUpCount: matched.filter(r => r.in_zt).length,
      totalAmount: matched.reduce((a, r) => a + (r.amount ?? 0), 0),
      leaderCode: leader?.code,
      leaderName: leader?.name,
      leaderChangePct: leader?.change_pct ?? null,
    },
    histograms,
    asOf: '2026-11-20 15:00:00',
    fetchedAt: '2026-11-20 15:00:00',
    provider: '模拟快照',
    stale: false,
  }
}

export function validateMockDraft(spec: ScreenSpecWire): ScreenSpecDraftValidationWire {
  const errors: string[] = []
  const warnings: string[] = []
  const historyBlockers: string[] = []
  const compiledBlocks: {ruleId: string; blockId: string; summary: string; expr: string}[] = []
  const compiledExprs: string[] = []
  const datasets = new Set<string>(['quotes.market'])
  let requiredBars = 1

  const fieldMap = new Map(MOCK_SCREENER_FIELDS.map(f => [f.id, f]))
  const blockMap = new Map(MOCK_PATTERN_BLOCKS.map(b => [b.id, b]))
  const ex = resolveExclusions(spec)
  if ((ex.excludeNewDays ?? 0) > 0) {
    historyBlockers.push('排除次新(excludeNewDays) 仅支持实时快照，暂不参与历史回放')
  }

  function collectWhereRules(node?: ScreenRuleNodeWire): ScreenRuleWire[] {
    if (!node || !node.enabled) return []
    if (node.kind === 'rule') return node.rule && node.rule.enabled ? [node.rule] : []
    return (node.children ?? []).flatMap(collectWhereRules)
  }

  const allRules = spec.where
    ? collectWhereRules(spec.where)
    : [
        ...(spec.rules ?? []),
        ...(spec.ruleGroups ?? []).flatMap(g => g.rules ?? []),
      ].filter(r => r.enabled)

  for (const r of allRules) {
    if (r.field === 'block') {
      const valObj = r.value && typeof r.value === 'object' ? (r.value as Record<string, unknown>) : null
      const bid = typeof r.value === 'string' ? r.value : String(valObj?.id ?? '')
      const blk = blockMap.get(bid)
      if (!blk) {
        errors.push(`未找到形态积木「${bid || '空'}」`)
      } else {
        const goCompiled = GO_SAMPLE_BLOCK_DRAFT.compiledBlocks?.find(cb => cb.blockId === blk.id)
        const rawParams = valObj?.params && typeof valObj.params === 'object' ? (valObj.params as Record<string, unknown>) : null
        const paramsMatchSample = !!goCompiled && (!rawParams || Object.entries(rawParams).every(([k, v]) => {
          const def = blk.params?.find(p => p.key === k)
          return def !== undefined && Number(v) === def.default
        }))
        if (paramsMatchSample && goCompiled) {
          compiledBlocks.push({ruleId: r.id, blockId: blk.id, summary: goCompiled.summary, expr: goCompiled.expr})
          compiledExprs.push(goCompiled.expr)
          datasets.add('tdx.daily')
          requiredBars = Math.max(requiredBars, GO_SAMPLE_BLOCK_DRAFT.requiredBars)
        } else if (rawParams && Object.entries(rawParams).some(([k, v]) => {
          const def = blk.params?.find(p => p.key === k)
          return def !== undefined && Number(v) !== def.default
        })) {
          warnings.push(`浏览器离线演示未按自定义参数重编译积木「${blk.name}」，请在 Wails 桌面端经 Go 引擎校验`)
          datasets.add('tdx.daily')
          requiredBars = Math.max(requiredBars, 60)
        } else {
          compiledBlocks.push({ruleId: r.id, blockId: blk.id, summary: blk.name, expr: blk.defaultExpr})
          compiledExprs.push(blk.defaultExpr)
          datasets.add('tdx.daily')
          requiredBars = Math.max(requiredBars, 60)
        }
      }
      continue
    }
    if (r.field === 'expr') {
      const expr = String(r.value ?? '').trim()
      if (!expr) errors.push(`公式条件 ${r.id} 为空`)
      else {
        const sampleExpr = GO_SAMPLE_BLOCK_DRAFT.compiledExprs?.[0]?.trim()
        if (sampleExpr && expr === sampleExpr) {
          compiledExprs.push(sampleExpr)
          datasets.add('tdx.daily')
          requiredBars = Math.max(requiredBars, GO_SAMPLE_BLOCK_DRAFT.requiredBars)
        } else {
          warnings.push(`浏览器离线演示不编译任意公式「${expr}」，请在 Wails 桌面端经 Go AST 引擎校验`)
        }
      }
      continue
    }
    const def = fieldMap.get(r.field)
    if (!def) {
      errors.push(`未知字段「${r.field}」`)
      continue
    }
    if (def.status === 'planned') {
      errors.push(`字段「${def.label}」属于 M4 预留槽，暂未接入数据源`)
      continue
    }
    if (def.dataset) datasets.add(def.dataset)
    if (def.historyMode === 'snapshot_only') {
      historyBlockers.push(`字段「${def.label}」仅支持实时/截面快照，历史验证将跳过或不支持`)
    }
    if (def.layer === 'L2') requiredBars = Math.max(requiredBars, 20)
  }

  if (spec.scope?.kind === 'codes' && (!spec.scope.codes || spec.scope.codes.length === 0)) {
    warnings.push('代码集范围为空，请至少输入 1 个股票代码')
  }

  const summaryParts: string[] = []
  if (ex.excludeSt) summaryParts.push('排除ST')
  if (ex.excludeSuspended) summaryParts.push('排除停牌')
  if (ex.excludeBoards?.length) summaryParts.push(`排除${ex.excludeBoards.join('/')}`)
  summaryParts.push(`${allRules.length} 条启用条件`)

  return {
    valid: errors.length === 0,
    errors: errors.length ? errors : undefined,
    warnings: warnings.length ? warnings : undefined,
    normalized: {
      ...spec,
      excludeSt: !!ex.excludeSt,
      exclude: ex,
    },
    summary: `${spec.name || '选股草案'}（${summaryParts.join(' · ')}）`,
    compiledBlocks: compiledBlocks.length ? compiledBlocks : undefined,
    compiledExprs: compiledExprs.length ? compiledExprs : undefined,
    requiredBars,
    requiredDatasets: [...datasets],
    historyCompatible: errors.length === 0 && historyBlockers.length === 0,
    historyBlockers: historyBlockers.length ? historyBlockers : undefined,
  }
}

export function proposeMockScreenDraft(
  _aiConfigID: number,
  query: string,
  currentSpec: ScreenSpecWire,
): ScreenDraftProposalWire {
  const q = query.trim()
  const base: ScreenSpecWire = {
    ...currentSpec,
    id: '',
    builtIn: false,
    excludeSt: true,
    exclude: {excludeSt: true, excludeSuspended: true},
    rules: [],
    ruleGroups: undefined,
    where: undefined,
  }

  if (q.includes('昨首板') || (q.includes('首板') && q.includes('红盘'))) {
    const spec: ScreenSpecWire = {
      ...base,
      name: '昨首板今红盘放量',
      scope: {kind: 'pool', value: 'yzt'},
      where: {
        id: 'root',
        kind: 'all',
        enabled: true,
        children: [
          {id: 'nr_prev', kind: 'rule', enabled: true, rule: {id: 'r_ai_prev', field: 'prev_board', op: '==', value: 1, enabled: true}},
          {id: 'nr_red', kind: 'rule', enabled: true, rule: {id: 'r_ai_red', field: 'change_pct', op: '>', value: 0, enabled: true}},
          {id: 'nr_amt', kind: 'rule', enabled: true, rule: {id: 'r_ai_amt', field: 'amount', op: '>=', value: 5e8, enabled: true}},
        ],
      },
    }
    return {
      mode: 'llm',
      model: 'mock-llm-preview',
      explanation: '限定昨日涨停池中昨1板标的，叠加今日红盘与成交额≥5亿过滤承接流动性。',
      spec,
      validation: validateMockDraft(spec),
    }
  }

  if (q.includes('或') && (q.includes('ROE') || q.includes('roe') || q.includes('涨停'))) {
    const spec: ScreenSpecWire = {
      ...base,
      name: '绩优成长 或 首板强封',
      scope: {kind: 'all'},
      where: {
        id: 'root',
        kind: 'any',
        enabled: true,
        children: [
          {
            id: 'g_value',
            kind: 'all',
            name: '绩优成长分支',
            enabled: true,
            children: [
              {id: 'nr_roe', kind: 'rule', enabled: true, rule: {id: 'r_ai_roe', field: 'roe', op: '>=', value: 15, enabled: true}},
              {id: 'nr_pyoy', kind: 'rule', enabled: true, rule: {id: 'r_ai_pyoy', field: 'profit_yoy', op: '>=', value: 20, enabled: true}},
            ],
          },
          {
            id: 'g_zt',
            kind: 'all',
            name: '强封短线分支',
            enabled: true,
            children: [
              {id: 'nr_zt', kind: 'rule', enabled: true, rule: {id: 'r_ai_zt', field: 'in_zt', op: '==', value: true, enabled: true}},
              {id: 'nr_seal', kind: 'rule', enabled: true, rule: {id: 'r_ai_seal', field: 'seal_fund', op: '>=', value: 1e8, enabled: true}},
            ],
          },
        ],
      },
    }
    return {
      mode: 'llm',
      model: 'mock-llm-preview',
      explanation: '用顶层「或」并联「高ROE高增速」与「今日涨停且封单≥1亿」两条策略路径。',
      spec,
      validation: validateMockDraft(spec),
    }
  }

  if (q.includes('早盘承接') || q.includes('半导体') || q.includes('放量上涨')) {
    const unresolved: UnresolvedDraftItemWire[] = []
    if (q.includes('早盘承接')) {
      unresolved.push({
        text: '早盘承接好',
        reason: '目录暂不含逐笔/分时承接强度直接字段',
        suggestedFeature: '改用「量比 ≥ 1.5」近似表达盘口承接活跃度',
        suggestedFieldId: 'volume_ratio',
      })
    }
    const children: ScreenRuleNodeWire[] = []
    if (q.includes('放量上涨') || q.includes('5日')) {
      children.push(
        {id: 'nr_p5', kind: 'rule', enabled: true, rule: {id: 'r_ai_p5', field: 'pct_5d', op: '>=', value: 5, enabled: true}},
        {id: 'nr_vr', kind: 'rule', enabled: true, rule: {id: 'r_ai_vr', field: 'vol_ratio_5d', op: '>=', value: 1.5, enabled: true}},
      )
    }
    if (q.includes('半导体')) {
      children.push({id: 'nr_ind', kind: 'rule', enabled: true, rule: {id: 'r_ai_ind', field: 'industry', op: 'contains', value: '半导体', enabled: true}})
    }
    const spec: ScreenSpecWire = {
      ...base,
      name: '放量半导体草案',
      scope: {kind: 'all'},
      where: {id: 'root', kind: 'all', enabled: true, children},
    }
    return {
      mode: 'llm',
      model: 'mock-llm-preview',
      explanation: '已将明确量化条件结构化，并将主观盘口短语列入下方澄清建议供确认。',
      spec,
      validation: validateMockDraft(spec),
      unresolved,
    }
  }

  const fallbackSpec: ScreenSpecWire = {
    ...base,
    name: q.slice(0, 14) || 'AI 选股草案',
    scope: {kind: 'all'},
    where: {
      id: 'root',
      kind: 'all',
      enabled: true,
      children: [
        {id: 'nr_chg', kind: 'rule', enabled: true, rule: {id: 'r_ai_chg', field: 'change_pct', op: '>=', value: 3, enabled: true}},
        {id: 'nr_amt', kind: 'rule', enabled: true, rule: {id: 'r_ai_amt', field: 'amount', op: '>=', value: 5e8, enabled: true}},
      ],
    },
  }
  return {
    mode: 'offline_fallback',
    explanation: '浏览器演示模式未匹配到专用样本，已切换本地关键词离线解析。',
    spec: fallbackSpec,
    validation: validateMockDraft(fallbackSpec),
  }
}

export function studyMockScreener(req: ScreenerStudyRequestWire): StudyResultWire {
  const horizons: StudyHorizonStatWire[] = [
    {horizon: 1, samples: 186, winCount: 102, winRatePct: 54.8, meanPct: 0.92, medianPct: 0.45, p10Pct: -4.2, p90Pct: 6.8, marketMeanPct: 0.14, excessMeanPct: 0.78},
    {horizon: 3, samples: 184, winCount: 105, winRatePct: 57.1, meanPct: 2.15, medianPct: 1.32, p10Pct: -6.8, p90Pct: 11.4, marketMeanPct: 0.41, excessMeanPct: 1.74},
    {horizon: 5, samples: 180, winCount: 104, winRatePct: 57.8, meanPct: 3.04, medianPct: 1.85, p10Pct: -8.9, p90Pct: 15.2, marketMeanPct: 0.68, excessMeanPct: 2.36},
    {horizon: 10, samples: 175, winCount: 98, winRatePct: 56.0, meanPct: 4.18, medianPct: 2.12, p10Pct: -11.5, p90Pct: 21.8, marketMeanPct: 1.24, excessMeanPct: 2.94},
    {horizon: 20, samples: 168, winCount: 91, winRatePct: 54.2, meanPct: 5.62, medianPct: 2.68, p10Pct: -15.4, p90Pct: 28.6, marketMeanPct: 2.18, excessMeanPct: 3.44},
  ]
  const byYear: StudyGroupStatWire[] = [
    {key: '2022', rawSignals: 92, dedupSignals: 48, tradableHits: 42, pendingCount: 0, horizons: [{...horizons[2], samples: 42, winRatePct: 47.6, meanPct: -0.85, excessMeanPct: 1.12}]},
    {key: '2023', rawSignals: 118, dedupSignals: 54, tradableHits: 49, pendingCount: 0, horizons: [{...horizons[2], samples: 49, winRatePct: 55.1, meanPct: 2.18, excessMeanPct: 1.85}]},
    {key: '2024', rawSignals: 164, dedupSignals: 68, tradableHits: 58, pendingCount: 0, horizons: [{...horizons[2], samples: 58, winRatePct: 62.1, meanPct: 4.92, excessMeanPct: 2.88}]},
    {key: '2025', rawSignals: 142, dedupSignals: 56, tradableHits: 48, pendingCount: 0, horizons: [{...horizons[2], samples: 48, winRatePct: 58.3, meanPct: 3.65, excessMeanPct: 2.41}]},
    {key: '2026', rawSignals: 88, dedupSignals: 41, tradableHits: 36, pendingCount: 0, horizons: [{...horizons[2], samples: 36, winRatePct: 61.1, meanPct: 4.12, excessMeanPct: 2.75}]},
  ]
  const bySignalDate: StudyGroupStatWire[] = Array.from({length: 12}, (_, i) => {
    const day = `2026-${String(Math.min(11, 5 + Math.floor(i / 2))).padStart(2, '0')}-${String(5 + (i % 2) * 12).padStart(2, '0')}`
    const mean = Number((((i % 5) - 1.4) * 2.4 + 1.5).toFixed(2))
    return {
      key: day,
      rawSignals: 12 + (i % 7) * 3,
      dedupSignals: 8 + (i % 5) * 2,
      tradableHits: 7 + (i % 4) * 2,
      pendingCount: 0,
      horizons: [{...horizons[2], samples: 7 + (i % 4) * 2, meanPct: mean, excessMeanPct: Number((mean - 0.5).toFixed(2)), winRatePct: mean >= 0 ? 64 : 38}],
    }
  })
  const hits: StudyHitWire[] = MOCK_UNIVERSE.slice(0, 12).map((s, i) => ({
    code: s.code,
    name: s.name,
    signalDate: `2026-10-${String(8 + i).padStart(2, '0')}`,
    triggerDate: `2026-10-${String(8 + i).padStart(2, '0')}`,
    entryDate: `2026-10-${String(9 + i).padStart(2, '0')}`,
    signalClose: Number((s.price * 0.92).toFixed(2)),
    entryOpen: Number((s.price * 0.93).toFixed(2)),
    tradable: i !== 5,
    untradableReason: i === 5 ? 'T+1 一字涨停无法买入' : undefined,
    returns: {
      '1': Number((((i % 5) - 1.2) * 1.9 + 0.8).toFixed(2)),
      '3': Number((((i % 6) - 1.5) * 2.8 + 1.6).toFixed(2)),
      '5': Number((((i % 7) - 1.8) * 3.4 + 2.4).toFixed(2)),
      '10': Number((((i % 7) - 1.6) * 4.5 + 3.1).toFixed(2)),
      '20': Number((((i % 8) - 2.0) * 5.2 + 4.2).toFixed(2)),
    },
    keyBars: [
      {date: `2026-10-${String(6 + i).padStart(2, '0')}`, label: '蓄势'},
      {date: `2026-10-${String(8 + i).padStart(2, '0')}`, label: '触发日'},
    ],
  }))

  return {
    expressions: req.expressions?.length ? req.expressions : ['ma(close, 5) > ma(close, 20) and change_pct >= 3'],
    startDate: req.startDate || '2022-01-04',
    endDate: req.endDate || '2026-11-20',
    tradingDays: req.lookbackDays || 120,
    requiredBars: 60,
    universeCount: MOCK_UNIVERSE.length,
    cooldownDays: req.cooldownDays ?? 10,
    rawSignals: 604,
    dedupSignals: 267,
    tradableSignals: 186,
    pendingCount: 6,
    untradableCount: 19,
    pointInTimeQfq: true,
    entryBenchmark: 'T+1开盘',
    horizons,
    byYear,
    bySignalDate,
    hits,
    hitsTruncated: false,
  }
}

export function getMockDynamicBoardState(boardId: string): DynamicBoardStateWire {
  const board = mockDynamicBoards.find(b => b.id === boardId) ?? mockDynamicBoards[0]
  const res = evalMockScreener(board)
  const members: Record<string, DynamicBoardMemberWire> = {}
  res.rows.slice(0, 6).forEach((r, idx) => {
    members[r.code] = {
      code: r.code,
      name: r.name,
      enteredAt: idx < 2 ? '2026-11-20 10:15:30' : '2026-11-20 09:42:30',
      enterDate: '2026-11-20',
      enterPrice: r.price != null ? Number((r.price * 0.985).toFixed(2)) : null,
      lastPrice: r.price ?? null,
      changePct: r.change_pct ?? null,
      hitReasons: r.hit_reasons,
    }
  })
  return {
    boardId: board.id,
    boardName: board.name,
    specHash: `mock_${board.id}`,
    lastTargetDate: '2026-11-20',
    lastEvalAt: '2026-11-20 14:55:30',
    lastDataStatus: 'ok',
    lastSettledDate: '2026-11-20',
    members,
    recentEvents: getMockDynamicBoardEvents(board.id, 20),
  }
}

export function getMockDynamicBoardEvents(boardId: string, limit = 30): DynamicBoardEventWire[] {
  const b0 = mockDynamicBoards[0]
  const b1 = mockDynamicBoards[1] ?? b0
  const b2 = mockDynamicBoards[2] ?? b0
  const b3 = mockDynamicBoards[3] ?? b0
  const all: DynamicBoardEventWire[] = [
    {id: 'ev_1', boardId: b0.id, boardName: b0.name, kind: 'enter', code: 'sz002371', name: '北方华创', tradeDate: '2026-11-26', at: '2026-11-26 14:32:18', price: 406.5, changePct: 10.0, hitReasons: ['首板涨停', '放量突破前高']},
    {id: 'ev_2', boardId: b1.id, boardName: b1.name, kind: 'enter', code: 'sz002050', name: '三花智控', tradeDate: '2026-11-26', at: '2026-11-26 13:45:10', price: 27.18, changePct: 10.0, hitReasons: ['放量突破', '阳包阴反包']},
    {id: 'ev_3', boardId: b1.id, boardName: b1.name, kind: 'exit', code: 'sz002999', name: '天箭科技', tradeDate: '2026-11-26', at: '2026-11-26 13:18:30', price: 34.2, changePct: 4.55, hitReasons: ['炸板出池']},
    {id: 'ev_4', boardId: b2.id, boardName: b2.name, kind: 'enter', code: 'sh688981', name: '中芯国际', tradeDate: '2026-11-26', at: '2026-11-26 10:35:30', price: 93.8, changePct: 7.85, hitReasons: ['均线多头排列', '龙虎榜']},
    {id: 'ev_5', boardId: b3.id, boardName: b3.name, kind: 'enter', code: 'sz300750', name: '宁德时代', tradeDate: '2026-11-26', at: '2026-11-26 10:15:30', price: 268.42, changePct: 3.82, hitReasons: ['高ROE绩优', '放量走强']},
    {id: 'ev_6', boardId: b0.id, boardName: b0.name, kind: 'exit', code: 'sz002475', name: '立讯精密', tradeDate: '2026-11-26', at: '2026-11-26 09:48:30', price: 39.12, changePct: 2.15, hitReasons: ['回落出池']},
  ]
  const id = boardId.trim()
  const list = id ? all.filter(ev => ev.boardId === id) : all
  return list.slice(0, limit)
}

export function runMockDynamicBoardTick(): DynamicBoardTickReportWire {
  const summaries: DynamicBoardSummaryWire[] = mockDynamicBoards.map(b => {
    const res = evalMockScreener(b)
    return {
      id: b.id,
      name: b.name,
      description: b.description,
      matchedCount: res.matchedCount,
      evaluableCount: res.evaluableCount,
      unknownCount: res.unknownCount,
      dataStatus: res.dataStatus,
      targetDate: res.targetDate,
      quoteDate: res.quoteDate,
      avgChangePct: res.summary.avgChangePct,
      upCount: res.summary.upCount,
      downCount: res.summary.downCount,
      limitUpCount: res.summary.limitUpCount,
      totalAmount: res.summary.totalAmount,
      leaderCode: res.summary.leaderCode,
      leaderName: res.summary.leaderName,
      leaderChangePct: res.summary.leaderChangePct,
      ruleCount: (b.rules ?? []).filter(r => r.enabled).length + (b.ruleGroups ?? []).reduce((a, g) => a + g.rules.filter(r => r.enabled).length, 0),
      builtIn: b.builtIn,
      asOf: res.asOf,
      provider: res.provider,
    }
  })
  return {
    at: new Date().toISOString(),
    targetDate: '2026-11-20',
    phase: 'after_close',
    settled: true,
    events: getMockDynamicBoardEvents(mockDynamicBoards[0].id, 10),
    summaries,
  }
}

export function setMockDynamicBoards(next: ScreenSpecWire[]): void {
  mockDynamicBoards = next
}

export function listMockCustomIndicators(): CustomIndicatorSpecWire[] {
  return mockCustomIndicators.map(c => ({
    ...c,
    vars: (c.vars ?? []).map(v => ({...v})),
    outputs: (c.outputs ?? []).map(o => ({...o, rules: o.rules ? o.rules.map(r => ({...r})) : undefined})),
    glossary: {...c.glossary, legendGuide: c.glossary?.legendGuide ? c.glossary.legendGuide.map(g => ({...g})) : undefined},
  }))
}

export function saveMockCustomIndicator(spec: CustomIndicatorSpecWire): CustomIndicatorSpecWire {
  const summary = spec.glossary?.summary?.trim() ?? ''
  if (!summary) {
    throw new Error('术语解释 summary 必填：请用一句话说明指标含义')
  }
  const id = (spec.id || '').trim().toLowerCase()
  if (!/^[a-z][a-z0-9_]{0,39}$/.test(id)) {
    throw new Error('指标 ID 需以小写字母开头，仅含小写字母、数字、下划线')
  }
  const now = new Date().toISOString()
  const saved: CustomIndicatorSpecWire = {
    ...spec,
    id,
    createdAt: spec.createdAt || now,
    updatedAt: now,
  }
  const idx = mockCustomIndicators.findIndex(c => c.id === id)
  if (idx >= 0) {
    if (!spec.createdAt) {
      throw new Error(`自定义指标 ID "${id}" 已存在，请更换唯一 ID 或在列表中点击编辑`)
    }
    if (mockCustomIndicators[idx]!.createdAt !== spec.createdAt) {
      throw new Error(`自定义指标 ID "${id}" 属于其他已有指标，禁止编辑覆盖`)
    }
    const updated: CustomIndicatorSpecWire = {
      ...saved,
      createdAt: mockCustomIndicators[idx]!.createdAt,
    }
    mockCustomIndicators = [...mockCustomIndicators.slice(0, idx), updated, ...mockCustomIndicators.slice(idx + 1)]
    return updated
  }
  if (spec.createdAt) {
    throw new Error(`自定义指标 "${id}" 不存在或已被删除，请刷新后重新创建`)
  }
  mockCustomIndicators = [...mockCustomIndicators, saved]
  return saved
}

export function deleteMockCustomIndicator(id: string): void {
  const key = id.trim().toLowerCase()
  mockCustomIndicators = mockCustomIndicators.filter(c => c.id !== key)
}

export function validateMockCustomIndicatorDraft(
  rawFormula: string,
  spec: CustomIndicatorSpecWire,
): CustomIndicatorDraftResultWire {
  const errors: string[] = []
  const warnings: string[] = []
  const id = (spec.id || '').trim().toLowerCase()
  if (!/^[a-z][a-z0-9_]{0,39}$/.test(id)) errors.push('指标 ID 需以小写字母开头，仅含小写字母、数字、下划线')
  if (!(spec.name || '').trim()) errors.push('指标名称必填')
  if (!(spec.abbr || '').trim()) errors.push('指标短标必填')
  if (!(spec.glossary?.summary || '').trim()) errors.push('术语解释 summary 必填')
  const visible = (spec.outputs ?? []).filter(o => o.type !== 'none')
  if (visible.length === 0) errors.push('至少需要 1 条可视输出')
  const refs = id ? visible.map(o => `custom.${id}.${o.key}`) : []
  return {
    spec: {...spec, id, rawFormula: rawFormula || spec.rawFormula},
    validation: {
      valid: errors.length === 0,
      errors: errors.length ? errors : undefined,
      warnings: warnings.length ? warnings : undefined,
      minBars: 20,
      references: refs,
    },
  }
}

export function evalMockCustomIndicators(req: EvalCustomIndicatorsRequestWire): EvalCustomIndicatorResultWire[] {
  const bars = req.bars ?? []
  if (bars.length === 0) return []
  const byId = new Map(mockCustomIndicators.map(c => [c.id, c]))
  const targets: CustomIndicatorSpecWire[] = []
  const seen = new Set<string>()
  for (const id of req.indicatorIds ?? []) {
    const hit = byId.get(id.trim().toLowerCase())
    if (hit && !seen.has(hit.id)) {
      targets.push(hit)
      seen.add(hit.id)
    }
  }
  for (const d of req.drafts ?? []) {
    if (d.id && seen.has(d.id)) continue
    targets.push(d)
    if (d.id) seen.add(d.id)
  }
  const close = bars.map(b => Number(b.close))
  const open = bars.map(b => Number(b.open))
  const vol = bars.map(b => Number(b.volume))
  const ma = (arr: number[], n: number): (number | null)[] =>
    arr.map((_, i) => {
      if (i + 1 < n) return null
      let s = 0
      for (let j = i - n + 1; j <= i; j++) s += arr[j]!
      return s / n
    })
  const ema = (arr: (number | null)[], n: number): (number | null)[] => {
    const k = 2 / (n + 1)
    let prev: number | null = null
    return arr.map(v => {
      if (v == null || !Number.isFinite(v)) return null
      prev = prev == null ? v : prev * (1 - k) + v * k
      return prev
    })
  }
  const maVol5 = ma(vol, 5)
  const maClose10 = ma(close, 10)
  // Synthetic XYS momentum for browser preview parity
  const rawXys = close.map((c, i) => {
    const base = maClose10[i]
    if (base == null || base <= 0) return null
    return ((c - base) / base) * 100
  })
  const xys0 = ema(ema(rawXys, 6), 6)
  const xys1 = xys0.map((_, i) => (i >= 1 && xys0[i] != null && xys0[i - 1] != null ? (xys0[i]! + xys0[i - 1]!) / 2 : null))
  const xys2 = xys0.map((_, i) => (i >= 1 && xys0[i] != null && xys0[i - 1] != null ? (xys0[i]! * 0.4 + xys0[i - 1]! * 0.6) : null))

  return targets.map(spec => {
    const series = (spec.outputs ?? []).filter(o => o.type !== 'none').map((out, oIdx) => {
      if (out.type === 'cond_bar') {
        const values = vol.map(v => (Number.isFinite(v) ? v : null))
        const colors = bars.map((_, i) => {
          const v = vol[i]!
          const mv = maVol5[i]
          const isUp = close[i]! >= open[i]!
          if (mv != null && v >= mv * 1.5 && isUp) return out.rules?.[0]?.color ?? 'up'
          if (mv != null && v >= mv * 1.5 && !isUp) return out.rules?.[1]?.color ?? 'warn'
          if (mv != null && v <= mv * 0.7 && isUp) return out.rules?.[2]?.color ?? 'cyan'
          return out.rules?.[3]?.color ?? (isUp ? 'up' : 'down')
        })
        return {key: out.key, label: out.label, type: out.type, color: out.color, values, colors}
      }
      if (out.type === 'hline') {
        const level = Number(out.expression)
        const val = Number.isFinite(level) ? level : 0
        return {key: out.key, label: out.label, type: out.type, color: out.color, values: bars.map(() => val)}
      }
      const keyLower = out.key.toLowerCase()
      if (keyLower.includes('xys1')) {
        return {key: out.key, label: out.label, type: out.type, color: out.color, values: xys1}
      }
      if (keyLower.includes('xys2')) {
        return {key: out.key, label: out.label, type: out.type, color: out.color, values: xys2}
      }
      if (keyLower.includes('vol') || keyLower.includes('mv')) {
        return {key: out.key, label: out.label, type: out.type, color: out.color, values: maVol5}
      }
      return {
        key: out.key,
        label: out.label,
        type: out.type,
        color: out.color,
        values: spec.kind === 'overlay' ? ma(close, 5 + oIdx * 5) : xys0,
      }
    })
    return {
      id: spec.id,
      name: spec.name,
      abbr: spec.abbr,
      kind: spec.kind,
      series,
      minBars: 10,
    }
  })
}
