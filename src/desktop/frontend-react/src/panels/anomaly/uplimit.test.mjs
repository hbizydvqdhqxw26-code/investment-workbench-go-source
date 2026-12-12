import assert from 'node:assert/strict'
import {
  barPct, boardText, expandedOf, fdText, parseUplimit, scoreText, summaryText, typeClass, typeText, UP_VIEWS,
  viewOf, yiText,
} from './uplimitModel.ts'

// 运行：node --experimental-strip-types src/panels/anomaly/uplimit.test.mjs
// 迁移序 16：涨停梯队四视图的换算 —— 家数以全量为准、明细缺了要写出来、
// 回包失败 / 该日无数据 / 真的有 0 家 三者分开，四视图与视图参数同一份数据。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}
function ok(v, msg) {
  assert.ok(v, msg)
  n++
}

/** 一份带缺口的样本：3 板 1 只（无明细）、2 板 2 只（明细 1 只）、1 板 2 只（明细 2 只）；炸板 2 只（万科A 在两个板块里重复）。 */
const RAW = {
  code: 20000,
  message: 'ok',
  data: {
    today: true,
    max_count: 3,
    stocks: '300750,300308,600000,600519,300124',
    ban_info: {3: {count: 1}, 2: {count: 2}, 1: {count: 2}},
    plate: [['算力', 'BK9001', 632.4], ['高股息', 'BK9004', 455], ['地产链', 'BK9006', 320]],
    plate_info: {BK9001: {name: '算力'}},
    plate_stocks: {
      BK9001: [{stock_code: '300308', stock_name: '中际旭创', up_limit_keep_times: 2, up_limit_type: 'T', up_limit_time: '09:34:40', fd_max: 2.1, fd_close: 1.2, amount: 61, market_c: 5400}],
      BK9004: [
        {stock_code: '600000', stock_name: '浦发银行', up_limit_keep_times: 1, up_limit_type: '自', up_limit_time: '13:05:12', fd_max: 0.4, amount: 22, market_c: 3300},
        {stock_code: '600519', stock_name: '贵州茅台', up_limit_keep_times: 1, up_limit_type: '自', up_limit_time: '', amount: '0', market_c: 20000},
      ],
    },
    plate_stocks_zb: {
      BK9006: [{stock_code: '000002', stock_name: '万科A', up_limit_keep_times: 1, up_limit_type: '炸', up_limit_time: '10:12:33', fd_max: 1.4, amount: 28, market_c: 1000}],
      BK9001: [{stock_code: '000002', stock_name: '万科A', up_limit_keep_times: 1, up_limit_type: '炸', up_limit_time: '10:12:33', amount: 30}],
      BK9004: [{stock_code: '601888', stock_name: '中国中免', up_limit_keep_times: 2, up_limit_type: '炸', up_limit_time: '13:44:08', fd_max: 0.9}],
    },
    stock_info: {
      '300308': {plates: ['算力', 'CPO']},
      '600000': {plates: ['高股息', '化债']},
      '600519': {plates: ['高股息', '白酒']},
      '000002': {plates: ['地产链', '化债']},
    },
    stocks_hot: {'300308': 7.8, '688256': 9.2, '600000': 3.2},
    stocks_hot_n: 7,
  },
}

const parsed = parseUplimit(RAW)
const d = parsed.data

// —— 家数以全量为准，明细缺口单独写 ——
{
  eq(parsed.state, 'ok', '正常回包')
  eq(d.empty, false, '有数据不是空日')
  eq(d.totalZt, 5, '涨停家数来自 stocks（全量，不是明细条数）')
  eq(d.maxCount, 3, '最高板来自 max_count')
  eq(d.levels.map(l => l.boards), [3, 2, 1], '最高板在上')
  eq(d.levels.map(l => l.count), [1, 2, 2], '每级家数来自 ban_info')
  eq(d.levels.map(l => l.stocks.length), [0, 1, 2], '明细只覆盖部分板块')
  eq(d.levels.map(l => l.missing), [1, 1, 0], '缺的只数 = 家数 − 明细')
  eq(d.levels[2].stocks.map(s => s.code), ['600000', '600519'], '同级按封板时间升序，没有时间排末位')
  eq(d.levels[1].stocks[0].plates, ['算力', 'CPO'], '板块名来自 stock_info')
  eq(d.levels[1].stocks[0].type, 'T', '板型原样')
  eq(d.levels[2].stocks[1].amount, null, '字符串 "0" 的成交额读作没有')
}

// —— 板块热度 ——
{
  eq(d.plates.map(p => p.name), ['算力', '高股息', '地产链'], '板块顺序按回包（服务端已排好）')
  eq(d.plates.map(p => p.score), [632.4, 455, 320], '热度分不换算')
  eq(d.plates.map(p => p.zt), [1, 2, null], '没有板块明细的板块是 null，不是 0 只')
  eq(d.plates.map(p => p.zb), [1, 1, 1], '炸板只数从明细数')
  eq(d.plates[0].code, 'BK9001', '板块代码原样')
}

// —— 个股热度 ——
{
  eq(d.hot.map(h => h.code), ['688256', '300308', '600000'], '按热度降序')
  eq(d.hot.map(h => h.score), [9.2, 7.8, 3.2], '热度分原样')
  eq(d.hot.map(h => h.name), ['', '中际旭创', '浦发银行'], '明细里没有名字就留空（不编）')
  eq(d.hot.map(h => h.superHot), [true, true, false], '≥ stocks_hot_n 算超级热门')
  eq(d.hotN, 7, '门槛原样')
  eq(d.hot[1].plates, ['算力', 'CPO'], '热度行带板块')
}

// —— 炸板股：多板块重复要按代码去重，缺的时间排末位 ——
{
  eq(d.zb.map(s => s.code), ['000002', '601888'], '按封板时间升序')
  eq(d.zb.length, 2, '同一只出现在两个板块里只算一次')
  eq(d.zb[0].amount, 28, '重复出现时以第一条为准')
  eq(d.zb[0].plates, ['地产链', '化债'], '炸板股也带板块')
  eq(d.zb[1].amount, null, '没有成交额就是 null')
  eq(d.zb[1].type, '炸', '板型炸')
}

// —— 回包异常：失败 / 该日无数据 / 真的有数据 ——
{
  eq(parseUplimit(null).state, 'error', '没有回包 → 失败')
  eq(parseUplimit(null).data, null, '失败不给数据')
  const bad = parseUplimit({code: 50000, message: '模拟失败：uplimit'})
  eq(bad.state, 'error', 'code≠20000 → 失败')
  eq(bad.reason, '模拟失败：uplimit', '带上服务端原话')
  eq(parseUplimit({code: 20000}).state, 'error', '没有 data → 失败（不是空日）')
  eq(parseUplimit({code: 20000, data: null}).reason, '涨停梯队返回的形状不对（没有 data）', '形状说明')

  const empty = parseUplimit({code: 20000, message: 'ok', data: {stocks: '', plate: [], ban_info: {}, plate_stocks: {}}})
  eq(empty.state, 'empty', 'stocks 与 plate 都空 → 该日无数据')
  ok(empty.data.empty === true, '带上空日标记')
  eq(empty.data.totalZt, null, '空日的家数是 null，不是 0')
  eq(empty.data.levels, [], '空日没有分档')
  ok(/不是 0 家|非交易日/.test(empty.reason ?? ''), '空日文案说清楚不是 0 家')
}

// —— 没有 ban_info 时退化成明细条数，且不谎报缺口 ——
{
  const noBan = parseUplimit({
    code: 20000,
    data: {
      stocks: '300308',
      plate_stocks: {BK1: [{stock_code: '300308', stock_name: '中际旭创', up_limit_keep_times: 2}]},
    },
  })
  eq(noBan.state, 'ok', '只有明细也算有数据')
  eq(noBan.data.totalZt, 1, '家数来自 stocks')
  eq(noBan.data.levels.map(l => [l.boards, l.count, l.missing]), [[2, null, 0]], '没有 ban_info 时家数未知（null），不编缺口')
  eq(noBan.data.maxCount, 2, '没有 max_count 时按明细最高板')
}

// —— 视图参数与四视图 ——
{
  eq(UP_VIEWS.map(v => v.id), ['ladder', 'plate', 'hot', 'zb'], '四个视图')
  eq(UP_VIEWS.map(v => v.label), ['涨停高度', '板块热度', '个股热度', '炸板股'], '视图名与旧版一致')
  eq(viewOf('plate'), 'plate', '参数取视图')
  eq(viewOf('乱写'), 'ladder', '认不出就回涨停高度')
  eq(viewOf(undefined), 'ladder', '缺省涨停高度')
  eq(expandedOf(d.levels), [3, 2, 1], '默认展开前 3 档非空')
  eq(expandedOf([{boards: 4, count: 0, stocks: [], missing: 0}, {boards: 3, count: 2, stocks: [], missing: 2}, {boards: 2, count: 1, stocks: [], missing: 1}, {boards: 1, count: 5, stocks: [], missing: 5}]), [3, 2, 1], '空档不占展开位')
}

// —— 显示 ——
{
  eq(typeText('一'), '一字', '一字')
  eq(typeText('T'), 'T字', 'T字')
  eq(typeText('自'), '自然', '自然')
  eq(typeText('烂1'), '烂1板', '烂板')
  eq(typeText('炸'), '炸板', '炸板')
  eq(typeText(''), '', '没有板型就不显示')
  eq(typeClass('一'), 'text-up', '一字红')
  eq(typeClass('T'), 'text-warn', 'T字警示')
  eq(typeClass('烂2'), 'text-warn', '烂板警示')
  eq(typeClass('炸'), 'text-faint', '炸板灰')
  eq(typeClass('自'), 'text-muted', '自然中性')
  eq(fdText(2.1), '2.10%', '封单比两位小数')
  eq(fdText(null), '—', '没有封单 → —')
  eq(yiText(61), '61.00亿', '成交额单位是亿')
  eq(yiText(null), '—', '没有额 → —')
  eq(boardText(3), '3 板', '板数')
  eq(boardText(null), '—', '没有板数 → —')
  eq(scoreText(632.4), '632', '热度取整显示')
  eq(barPct(632.4, 632.4), 100, '最高分满格')
  eq(Math.round(barPct(320, 632.4)), 51, '按最高分归一')
  eq(barPct(null, 632.4), 0, '没有分不画条')
  eq(barPct(100, 0), 0, '最高分为 0 不画条')
  eq(summaryText('ladder', d), '涨停 5 只 · 最高 3 板', '涨停高度摘要')
  eq(summaryText('plate', d), '3 个板块', '板块热度摘要')
  eq(summaryText('hot', d), '3 只热门', '个股热度摘要')
  eq(summaryText('zb', d), '2 只炸板', '炸板股摘要')
}

console.log(`PASS uplimit: ${n} 条断言全部通过`)
