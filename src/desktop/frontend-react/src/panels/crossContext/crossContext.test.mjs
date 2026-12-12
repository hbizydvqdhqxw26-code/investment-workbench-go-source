import assert from 'node:assert/strict'
import {snapshotFrom} from '../pool/model.ts'
import {rowsFrom as lhbRowsFrom, seatsFrom, summaryFrom} from '../lhb/model.ts'
import {
  bareCode6,
  buildSectorCrossMap,
  buildStockCrossMap,
  calcRangePosition,
  classifyLhbVerdict,
  cleanSectorName,
  datesCompatible,
  findDualSideSeats,
  futuresCrossSpec,
  lookupSectorCross,
  mergeIntradayEvents,
  normDate,
} from './model.ts'

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }

// 1. 日期归一与防跨日张冠李戴
eq(normDate('20261106'), '2026-11-06')
eq(normDate('2026-11-06 15:00:00'), '2026-11-06')
eq(normDate(''), null)
eq(datesCompatible('20261106', '2026-11-06'), true, '同日不同格式允许跨源合流')
eq(datesCompatible('20261106', '2026-10-29'), false, '历史日期与实时日期不混贴标签')
eq(datesCompatible(null, '2026-11-06'), true, '未标日期侧允许汇入')

// 2. 代码与板块名归一
eq(bareCode6('sz300750'), '300750')
eq(bareCode6('688256.SH'), '688256')
eq(bareCode6('1.600000'), '600000')
eq(cleanSectorName('半导体概念'), '半导体')
eq(cleanSectorName('银行Ⅱ'), '银行')

// 3. 个股与板块同日跨源编织
const pool = snapshotFrom({
  date: '20261106',
  zt: [
    {code: '300750', name: '宁德时代', price: 295.2, board_count: 5, days: 7, boards: 5, first_seal: '09:31:12', last_seal: '14:32:05', seal_fund: 3.21e8, seal_breaks: 0, industry: '电池', reason: '固态电池+储能'},
    {code: '688256', name: '寒武纪', price: 1524, board_count: 4, first_seal: '10:02:18', last_seal: '14:05:44', seal_breaks: 2, industry: '半导体', reason: '国产算力'},
  ],
  zb: [{code: '000002', name: '万科A', price: 10.21, first_seal: '10:12:33', limit_price: 10.78, seal_breaks: 2, industry: '房地产'}],
  dt: [],
  yzt: [],
})

const lhbRows = lhbRowsFrom([
  {SECUCODE: '300750.SZ', SECURITY_CODE: '300750', SECURITY_NAME_ABBR: '宁德时代', TRADE_DATE: '2026-11-06', CHANGE_RATE: 20, BILLBOARD_NET_AMT: 321000000, BILLBOARD_BUY_AMT: 542000000, BILLBOARD_SELL_AMT: 221000000, DEAL_NET_RATIO: 3.73, EXPLANATION: '日收盘价格涨幅达到15%'},
  {SECUCODE: '688981.SH', SECURITY_CODE: '688981', SECURITY_NAME_ABBR: '中芯国际', TRADE_DATE: '2026-11-06', CHANGE_RATE: -1.8, BILLBOARD_NET_AMT: -64000000, BILLBOARD_BUY_AMT: 146000000, BILLBOARD_SELL_AMT: 210000000, DEAL_NET_RATIO: -1.39, EXPLANATION: '日振幅值达到15%'},
])

const lhbSummary = summaryFrom({
  date: '2026-11-06',
  stockCount: 2,
  hotMoneyActivities: [{hotMoneyName: '游资甲', tier: '百亿', totalBuy: 2e8, totalSell: 0, stocks: [{stockCode: '300750', stockName: '宁德时代', net: 1.92e8}]}],
  institutionActions: [{stockCode: '300750', stockName: '宁德时代', buyCount: 3, sellCount: 0, buy: 2.68e8, sell: 0, net: 2.68e8}],
})

const anchors = [{id: '1', time: '2026-11-06 09:35:00', name: '半导体', dir: 'up'}]

const stockMap = buildStockCrossMap({
  targetDate: '2026-11-06',
  pool,
  lhbRows,
  lhbSummary,
  anchors,
})

const catl = stockMap.get('300750')
ok(catl?.pool?.shortLabel === '5板', '宁德时代拿到四池 5板 身位')
eq(catl?.lhb?.verdict, '3机构净买', '多机构纯买定性为 3机构净买')
eq(stockMap.get('688981')?.lhb?.verdict, '席位净卖', '净买为负定性为席位净卖')
eq(stockMap.get('688256')?.sectorPulse?.hm, '09:35', '半导体个股关联到同刻板块异动')

// 跨日隔离测试：查 2026-10-20 历史龙虎榜时，2026-11-06 的实时池子不混入
const histMap = buildStockCrossMap({targetDate: '2026-10-20', pool, lhbRows})
eq(histMap.get('300750')?.pool ?? null, null, '不同日期绝不混贴今日连板签')

// 4. 板块跨源画像（含涨停原因题材归入概念）
const sectorMap = buildSectorCrossMap({targetDate: '2026-11-06', pool, anchors})
eq(lookupSectorCross(sectorMap, '电池')?.ztCount, 1)
eq(lookupSectorCross(sectorMap, '固态电池')?.maxBoard, 5, '涨停原因中的固态电池同步赋予概念板块爆发力')
eq(lookupSectorCross(sectorMap, '半导体概念')?.pulse?.hm, '09:35', '概念后缀归一后命中财联社异动')

// 5. 席位双边做 T 识别与定性分类
const seats = seatsFrom({
  stockCode: '002241',
  tradeDate: '2026-11-06',
  buySeats: [{operateDeptName: '机构专用', buy: 88000000, buyRatio: 0.04}, {operateDeptName: '东方财富拉萨东环路', buy: 22000000, buyRatio: 0.01}],
  sellSeats: [{operateDeptName: '机构专用', sell: 51000000, sellRatio: 0.02}],
})
eq([...findDualSideSeats(seats.buy, seats.sell)], ['机构专用'], '识别买卖同现席位')
eq(classifyLhbVerdict({netAmt: 5e7, netRatio: 3, instBuyCount: 2, instSellCount: 1, instNetAmt: 3e7, hotMoney: []}).verdict, '机构做T(2买1卖)')

// 6. 分钟事件轨合成
const mergedEv = mergeIntradayEvents({
  slotIndex: t => (t === '09:35' ? 5 : t === '10:02' ? 32 : t === '14:05' ? 185 : null),
  marks: [],
  pool: stockMap.get('688256')?.pool,
  sectorPulse: stockMap.get('688256')?.sectorPulse,
})
eq(mergedEv.map(e => e.time), ['09:35', '10:02', '14:05'], '板块点火 → 首封 → 回封按分钟顺序合并到同一时间轴')

// 7. 期货跨市场映射与区间位置
eq(futuresCrossSpec('IF2612')?.spotIndex?.code, 'sh000300')
eq(futuresCrossSpec('LC0')?.mappedSector?.name, '电池')
eq(calcRangePosition([{low: 100, high: 120, close: 110}, {low: 105, high: 140, close: 130}], 60)?.pct, 75)

console.log(`PASS crossContext: ${n} 条断言全部通过`)
