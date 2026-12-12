import assert from 'node:assert/strict'
import {codeWithMarket} from '../../lib/contract.ts'
import {fmtMoney, fmtPct, fmtYiNumber, localDate} from '../../lib/format.ts'
import {
  boardTagOf,
  DEFAULT_SORT,
  filterByReason,
  filterHotMoney,
  isMultiDayReason,
  latestLhbDate,
  lhbDateParam,
  LHB_BUDGET,
  LHB_COLS,
  reasonsOf,
  rowFrom,
  rowsFrom,
  seatsEmpty,
  seatsFrom,
  sortInstitutions,
  sortRows,
  splitSecucode,
  summaryFrom,
} from './model.ts'

// 运行：node --experimental-strip-types src/panels/lhb/lhb.test.mjs
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// ---------------- 1. 默认交易日（与 Go LatestLhbTradeDate 同口径，按上海时区） ----------------
const at = (y, m, d, h) => new Date(`${y}-${String(m).padStart(2, '0')}-${String(d).padStart(2, '0')}T${String(h).padStart(2, '0')}:30:00+08:00`)
// 2026-11-09 是周一
eq(latestLhbDate(at(2026, 11, 9, 18)), '2026-11-09', '上海工作日 17 点后取今天')
eq(latestLhbDate(at(2026, 11, 9, 16)), '2026-11-06', '上海工作日 17 点前取上一个工作日（周一→周五）')
eq(latestLhbDate(new Date('2026-11-09T04:30:00-05:00')), '2026-11-09', '美东 04:30 = 上海 17:30，应取当天 11-09')
eq(latestLhbDate(at(2026, 11, 7, 20)), '2026-11-06', '周六取周五')
eq(latestLhbDate(at(2026, 11, 8, 10)), '2026-11-06', '周日取周五')
eq(latestLhbDate(at(2026, 11, 10, 9)), '2026-11-09', '周二 9 点取周一')

// 日期框参数：只认 YYYY-MM-DD，空/坏值回默认（不把 '' 当今天）
eq(lhbDateParam('2026-10-30', at(2026, 11, 9, 18)), '2026-10-30', '合法日期原样用')
eq(lhbDateParam('', at(2026, 11, 9, 18)), '2026-11-09', '空值回默认交易日')
eq(lhbDateParam(undefined, at(2026, 11, 9, 16)), '2026-11-06', '没参数回默认交易日')
eq(lhbDateParam('2026/10/30', at(2026, 11, 9, 18)), '2026-11-09', '坏格式不猜，回默认')
eq(localDate(new Date('2026-01-05T00:00:00+08:00')), '2026-01-05', '上海日期补零')

// ---------------- 2. 行映射 ----------------
eq(splitSecucode('002241.SZ'), {code6: '002241', code: 'sz002241'}, 'SECUCODE 拆出市场')
eq(splitSecucode('600519.SH').code, 'sh600519')
eq(splitSecucode('sz000001').code, 'sz000001', '已是带前缀写法原样小写')

const raw = {
  ACCUM_AMOUNT: 6300000000, BILLBOARD_BUY_AMT: 345678901, BILLBOARD_DEAL_AMT: 2100000000,
  BILLBOARD_NET_AMT: 123456789, BILLBOARD_SELL_AMT: 222222112, CHANGE_RATE: 9.98,
  CLOSE_PRICE: 31.42, EXPLAIN: '日涨幅偏离值达到7%的前5只证券', EXPLANATION: '日涨幅偏离值达到7%的前5只证券',
  FREE_MARKET_CAP: 94500000000, SECUCODE: '002241.SZ', SECURITY_CODE: '002241',
  SECURITY_NAME_ABBR: '歌尔股份', TRADE_DATE: '2026-11-06', TURNOVERRATE: 8.66,
}
const row = rowFrom(raw)
eq(row.key, '2026-11-06|002241|日涨幅偏离值达到7%的前5只证券', '行稳定键＝日期+代码+原因')
eq(row.code6, '002241')
eq(row.code, 'sz002241', '展示代码带市场前缀（与自选/日K 一致）')
eq(row.name, '歌尔股份')
eq(row.netAmt, 123456789)
eq(row.changeRate, 9.98, '涨跌幅源已是百分数，不再乘 100')
eq(row.freeMarketCap, 94500000000, '流通市值源是元')
eq(rowFrom({SECUCODE: '002241.SZ', TRADE_DATE: '2026-11-06'}).key, '2026-11-06|002241|', '没有原因也能成行（键留空段）')
eq(rowFrom({TRADE_DATE: '2026-11-06', SECURITY_NAME_ABBR: '没有代码'}), null, '没有代码：丢行（点不了也联不了）')
eq(rowFrom(null), null)
eq(rowFrom('x'), null)
eq(rowFrom({SECUCODE: '600519.SH', SECURITY_CODE: ''}).code6, '600519', '缺 SECURITY_CODE 时从 SECUCODE 拆')

const rows = rowsFrom([raw, null, {SECUCODE: '300750.SZ', SECURITY_CODE: '300750', SECURITY_NAME_ABBR: '宁德时代', CHANGE_RATE: -3.1, TRADE_DATE: '2026-11-06', EXPLANATION: '日振幅值达到15%的前5只证券', BILLBOARD_NET_AMT: -56666666}])
eq(rows.map(r => r.key.slice(0, 10)), ['2026-11-06', '2026-11-06'], '坏行跳过，其余顺序不变')

// 同一只股票两条原因 = 两行（东财本来就这么给）
const dup = rowsFrom([raw, {...raw, EXPLANATION: '连续三个交易日内涨幅偏离值累计达到20%'}])
eq(dup.length, 2, '同代码不同原因各占一行')
ok(dup[0].key !== dup[1].key, '两行键不同')

// ---------------- 3. 原因过滤 ----------------
eq(reasonsOf(rows), ['日涨幅偏离值达到7%的前5只证券', '日振幅值达到15%的前5只证券'], '原因候选按出现顺序去重')
eq(reasonsOf([{...rows[0], reason: ''}]), [], '空原因不占一项')
eq(filterByReason(rows, '').length, 2, '空＝不过滤')
eq(filterByReason(rows, '日振幅值达到15%的前5只证券').map(r => r.name), ['宁德时代'], '按原因过滤只留匹配的')
eq(filterByReason(rows, '不存在的原样看').length, 0, '没有匹配就是空（视图写「这个原因下没有」）')
ok(filterByReason(rows, '') !== rows, '过滤返回新数组，不改入参')

// ---------------- 4. 列头排序 ----------------
const sortedDesc = sortRows(rows, 'net', false)
eq(sortedDesc.map(r => r.name), ['歌尔股份', '宁德时代'], '净买额降序')
eq(sortRows(rows, 'net', true).map(r => r.name), ['宁德时代', '歌尔股份'], '升序反过来')
const withNull = rowsFrom([
  {...raw, SECUCODE: '002241.SZ', TURNOVERRATE: null},
  {...raw, SECUCODE: '300750.SZ', SECURITY_NAME_ABBR: '宁德时代', TURNOVERRATE: 5},
])
const byTurn = sortRows(withNull, 'turnover', false)
eq(byTurn.map(r => r.name), ['宁德时代', '歌尔股份'], '未知值恒排最后（降序也是）')
eq(sortRows(withNull, 'turnover', true).map(r => r.name), ['宁德时代', '歌尔股份'], '未知值升序也在最后')
eq(DEFAULT_SORT, {key: 'turnover', asc: false}, '默认排序＝换手率降序（与接口给的序一致）')

// 列顺序与缩容规则：名称/净买额留到最后，原因最先收。
// 阈值由 planColumns 按契约算（主列 82 + Σ keep≤k 的列宽），测试断言的是算出来的结果，不是手写值。
eq(LHB_COLS.map(c => c.key), ['code', 'name', 'close', 'change', 'net', 'buy', 'sell', 'deal', 'turnover', 'mv', 'reason'], '列序照复盘版')
eq(LHB_COLS.find(c => c.key === 'reason').cls, undefined, '列声明只剩下语义（key/标题/能否排序），不留断点类')
eq(LHB_BUDGET.threshold('net'), 168, '净买额：82 + 86（卡面点名的关键列，最先回来）')
eq(LHB_BUDGET.threshold('code'), 318, '代码在更窄时先让位，名称+净买额优先')
eq(LHB_BUDGET.threshold('reason'), 812, '上榜原因在成交额之前出现（原因比成交额更该看得见）')
eq(LHB_BUDGET.threshold('deal'), 896, '成交额满宽才看到（82 + 十列 814）')
eq(LHB_BUDGET.threshold('name'), null, '名称列永不收起')
eq(LHB_BUDGET.visibleAt(376).has('close'), false, '376 宽：收盘价还进不来')
eq(LHB_BUDGET.visibleAt(376).has('code'), true, '376 宽：代码、涨跌幅、净买额已经在')
eq(LHB_BUDGET.visibleAt(811).has('reason'), false, '811 宽差 1px 也先不给上榜原因')
// lib/tableCols 的数值恒等式在 tableCols.test.mjs 里验算过；这里只验龙虎榜声明的阈值与列宽自洽
{
  const shown = [86, 66, 84, 70, 62, 82, 80, 80, 120, 84]
  const keys = ['net', 'change', 'code', 'close', 'turnover', 'mv', 'buy', 'sell', 'reason', 'deal']
  const bad = keys.filter((k, i) => LHB_BUDGET.threshold(k) - shown.slice(0, i + 1).reduce((s, w) => s + w, 0) !== 82)
  eq(bad, [], '任何一档出现时名称都还能拿到 82px（内容 64）')
}

// ---------------- 5. 席位明细 ----------------
const seatRaw = {
  stockCode: '002241', tradeDate: '2026-11-06', explanation: '日涨幅偏离值达到7%的前5只证券',
  buySeats: [
    {operateDeptName: '机构专用', buy: 88400000, sell: 0, buyRatio: 0.0421, sellRatio: 0, seatType: '机构', hotMoneyName: '', tier: '', style: '', riskLevel: ''},
    {operateDeptName: '华鑫证券上海分公司', buy: 61200000, sell: 0, buyRatio: 0.0291, seatType: '游资', hotMoneyName: '游资甲', tier: '元老级百亿', style: '打板接力', riskLevel: '高'},
    {operateDeptName: '某营业部（源没给数）', buy: 0, sell: 0, buyRatio: 0, sellRatio: 0, seatType: '营业部'},
  ],
  sellSeats: [{operateDeptName: '机构专用', buy: 0, sell: 51000000, sellRatio: 0.0243, seatType: '机构'}],
}
const seats = seatsFrom(seatRaw)
eq(seats.code, '002241')
eq(seats.date, '2026-11-06')
eq(seats.explanation, '日涨幅偏离值达到7%的前5只证券')
eq(seats.buy.length, 3)
eq(seats.buy[0].type, '机构', '机构席位有标记')
eq(seats.buy[0].amount, 88400000)
eq(seats.buy[0].ratio, 4.21, 'Go 的占比是小数，页面换百分数')
eq(seats.buy[1].hotMoney, '游资甲')
eq(seats.buy[1].note, '元老级百亿｜打板接力｜风险:高', '梯队/风格/风险拼成一句说明')
eq(seats.buy[2].amount, null, '买卖额与占比都是 0：源没给，写未知（不是 0）')
eq(seats.buy[2].ratio, null)
eq(seats.sell[0].amount, 51000000)
eq(seats.sell[0].ratio, 2.43)
eq(seatsFrom({
  stockCode: 'x', tradeDate: '2026-11-06',
  buySeats: Array.from({length: 9}, (_, i) => ({operateDeptName: `席${i}`, buy: 100, buyRatio: 0.01})),
  sellSeats: [],
}).buy.length, 5, '只收前五席')
eq(seatsFrom(null), null)
eq(seatsEmpty(seats), false)
eq(seatsEmpty(seatsFrom({stockCode: 'x', buySeats: [], sellSeats: []})), true, '两侧都空＝真的没有席位明细')
eq(seatsEmpty(null), true)

// ---------------- 6. 游资/机构聚合与筛选 ----------------
const sumRaw = {
  date: '2026-11-06', stockCount: 5,
  hotMoneyActivities: [
    {hotMoneyName: '游资甲', tier: '元老级百亿', style: '打板接力', riskLevel: '高', totalBuy: 240000000, totalSell: 30000000,
      stocks: [{stockCode: '002241', stockName: '歌尔股份', changeRate: 9.98, buy: 210000000, sell: 0, net: 210000000},
        {stockCode: '300750', stockName: '宁德时代', changeRate: -3.1, buy: 0, sell: 30000000, net: -30000000}]},
    {hotMoneyName: '游资乙', tier: '新晋', style: '低吸', riskLevel: '中', totalBuy: 86000000, totalSell: 0,
      stocks: [{stockCode: '688981', stockName: '中芯国际', changeRate: 8.11, buy: 86000000, sell: 0, net: 86000000}]},
  ],
  institutionActions: [
    {stockCode: '002241', stockName: '歌尔股份', changeRate: 9.98, buyCount: 2, sellCount: 1, buy: 118000000, sell: 41000000, net: 77000000},
    {stockCode: '600519', stockName: '贵州茅台', changeRate: -7.2, buyCount: 1, sellCount: 3, buy: 22000000, sell: 96000000, net: -74000000},
  ],
}
const sum = summaryFrom(sumRaw)
eq(sum.date, '2026-11-06')
eq(sum.stockCount, 5)
eq(sum.hotMoney.map(h => h.name), ['游资甲', '游资乙'])
eq(sum.hotMoney[0].stocks.map(s => s.code), ['sz002241', 'sz300750'], '汇总里的裸代码补市场前缀')
eq(sum.hotMoney[0].stocks[0].changeRate, 9.98)
eq(sum.hotMoney[0].note, '打板接力｜风险:高')
eq(sum.institutions[1].code, 'sh600519', '6 开头补 sh')
eq(sum.institutions[1].buyCount, 1)
eq(sum.institutions[1].net, -74000000)

// 点游资名：只看这一个游资当日全部上榜
eq(filterHotMoney(sum, '游资甲').map(h => h.name), ['游资甲'], '按游资筛')
eq(filterHotMoney(sum, '游资甲')[0].stocks.length, 2, '筛出的游资带它的全部上榜')
eq(filterHotMoney(sum, null).length, 2, '不筛＝全部')
eq(filterHotMoney(sum, '不存在').length, 0)
eq(filterHotMoney(null, '游资甲'), [], '还没取到：空，不抛')

// 形状不对/缺字段：不抛，空的照实给
eq(summaryFrom(null), null)
eq(summaryFrom({date: '2026-11-06', hotMoneyActivities: null, institutionActions: []}),
  {date: '2026-11-06', stockCount: 0, hotMoney: [], institutions: []}, '缺字段＝空数组、0 只（都是源真没给）')
eq(codeWithMarket('002241'), 'sz002241')
eq(codeWithMarket('600519'), 'sh600519')
eq(codeWithMarket('830799'), 'bj830799')
eq(codeWithMarket('sz002241'), 'sz002241', '已带前缀不动')
eq(codeWithMarket(''), '')

// ---------------- 7. 空日 ----------------
// 该日真的没有榜单：空数组，一行都不造；视图据此写「该日无榜单」而不是空表
eq(rowsFrom([]), [])
eq(summaryFrom({date: '2026-10-05', stockCount: 0, hotMoneyActivities: [], institutionActions: []}),
  {date: '2026-10-05', stockCount: 0, hotMoney: [], institutions: []}, '空日汇总：0 只、两份空列表（真实空）')

// ---------------- 8. 金额与涨跌幅写法 ----------------
eq(fmtMoney(123456789), '1.23亿')
eq(fmtMoney(-56666666), '-5666.67万')
eq(fmtMoney(0), '0', '真实 0 写 0，不写 —')
eq(fmtMoney(null), '—', '未知写 —')
eq(fmtPct(9.98), '+9.98%')
eq(fmtPct(-3.1), '-3.10%')
eq(fmtPct(0), '0.00%')
eq(fmtPct(null), '—')
eq(fmtYiNumber(94500000000), '945.00')
eq(fmtYiNumber(null), '—')

// ---------------- 9. 板块短签、榜期与机构排序 ----------------
eq(boardTagOf('sz300750'), {label: '创', kind: 'cy'})
eq(boardTagOf('sh688256'), {label: '科', kind: 'kc'})
eq(boardTagOf('bj430047'), {label: '北', kind: 'bj'})
eq(boardTagOf('sh600519'), null, '主板不标冗余短签')
eq(isMultiDayReason('连续三个交易日内，涨幅偏离值累计达到20%的证券'), true)
eq(isMultiDayReason('日涨幅偏离值达到7%的前5只证券'), false)
eq(row.netRatio, 5.88, '缺 DEAL_NET_RATIO 时按净买额/成交额推算占比')
eq(rowFrom({...raw, DEAL_NET_RATIO: 6.12}).netRatio, 6.12, '源给了 DEAL_NET_RATIO 直接采信')
eq(sortInstitutions(sum.institutions, 'net', false).map(i => i.name), ['歌尔股份', '贵州茅台'])
eq(sortInstitutions(sum.institutions, 'net', true).map(i => i.name), ['贵州茅台', '歌尔股份'])

console.log(`PASS lhbModel: ${n} 条断言全部通过`)
