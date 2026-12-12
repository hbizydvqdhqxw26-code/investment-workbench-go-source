import assert from 'node:assert/strict'
import {
  barsFrom, cardFrom, clampPage, codeFieldOf, followOutcome, fundKltOf, fundTabOf, fundTypeOf, growthText,
  historyFrom, holdingsFrom, isOnExchangeFund, marketOf, navText, nextSort, pageOf, pagingOf,
  FUND_BUDGET, RANK_COLS, RANK_GROWTH_COLS, rankRowFrom, ratioText, scaleText, sortFieldOf, sortOrderOf,
} from './model.ts'
import {num} from '../../lib/contract.ts'

// 运行：node --experimental-strip-types src/panels/fund/model.test.mjs
// 对应 WB-PORT-FUND 验收 e 的新增单测：排序/翻页、弹窗周期、空值（未知不写 0）。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// —— 入参归一：'' / '-' / '--' 都是未知，不是 0 ——
{
  eq(num(''), null, '空串 → null')
  eq(num('-'), null, '占位横杠 → null')
  eq(num('--'), null, '双横杠 → null')
  eq(num(null), null, 'null → null')
  eq(num('abc'), null, '非数字 → null')
  eq(num(0), 0, '真实 0 保留')
  eq(num('1.23'), 1.23, '数字字符串照常转')
}

// —— 显示格式：未知一律「—」，真实 0 照常 ——
{
  eq(navText(null), '—', '未知净值「—」')
  eq(navText(0), '—', '净值 0 不是有效净值，也「—」')
  eq(navText(1.23456), '1.2346', '净值四位小数')
  eq(growthText(null), '—', '未知涨跌「—」')
  eq(growthText(0), '0.00%', '真实 0 写 0.00%')
  eq(growthText(1.5), '+1.50%', '正数带 +')
  eq(growthText(-2.345), '-2.35%', '负数带 -')
  eq(scaleText(null), '—', '未知规模「—」')
  eq(scaleText(12.345), '12.35', '规模两位小数')
  eq(ratioText(null), '—', '未知占比「—」')
  eq(ratioText(3.456), '3.46%', '占比带 %')
}

// —— 场内/场外 ——
{
  eq(isOnExchangeFund('510300'), true, '51 开头场内')
  eq(isOnExchangeFund('159915'), true, '15 开头场内')
  eq(isOnExchangeFund('161725'), true, '16 开头场内')
  eq(isOnExchangeFund('000001'), false, '00 开头场外')
  eq(isOnExchangeFund('110022'), false, '11 开头场外')
  eq(isOnExchangeFund('5'), false, '太短不算')
  eq(isOnExchangeFund(null), false, 'null 不算')
}

// —— 包里的代码字段（C02）：场内带前缀的 code，场外 6 位原样 fund_code ——
{
  eq(codeFieldOf('510300'), {code: 'sh510300'}, '沪 ETF 带前缀')
  eq(codeFieldOf('159915'), {code: 'sz159915'}, '深 ETF 带前缀')
  eq(codeFieldOf('161725'), {code: 'sz161725'}, '深 LOF 带前缀')
  eq(codeFieldOf('110022'), {fund_code: '110022'}, '场外不按号段表加前缀（11 段是沪可转债）')
  eq(codeFieldOf('000001'), {fund_code: '000001'}, '场外股票型 6 位原样')
  eq(codeFieldOf(' 110022 '), {fund_code: '110022'}, '首尾空白去掉')
}

// —— 自选卡片：顶层优先，缺了退 fundBasic，未知不补 0 ——
{
  const c = cardFrom({
    code: '000001', name: '华夏成长', netUnitValue: 1.2, netUnitValueDate: '2026-11-07',
    netEstimatedUnit: 1.21, netEstimatedRate: 0.83, netEstimatedUnitTime: '2026-11-07 15:00',
    netUnitValuePrev: 1.19, netActualRate: null,
    fundBasic: {
      fullName: '华夏成长混合', type: '混合型', company: '华夏基金', manager: '张三', scale: '12.5',
      netUnitValue: 9.99, netGrowth1: 1.5, netGrowthYTD: -2.5,
    },
  })
  eq(c.name, '华夏成长混合', '全称优先于简称')
  eq(c.type, '混合型', '类型来自 fundBasic')
  eq(c.scale, 12.5, '规模字符串转数字')
  eq(c.nav, 1.2, '顶层净值优先（不是 fundBasic 的 9.99）')
  eq(c.estimate, 1.21, '估算净值')
  eq(c.actualRate, 0.84, '没给实际涨跌就用 (1.2/1.19-1) 算两位')
  eq(c.onExchange, false, '场外')
  eq(c.growths.find(g => g.key === 'netGrowth1')?.value, 1.5, '近1月')
  eq(c.growths.find(g => g.key === 'netGrowthYTD')?.value, -2.5, '今年来')
  eq(c.growths.find(g => g.key === 'netGrowth3')?.value, null, '缺的成长项是 null，不是 0')

  const bare = cardFrom({code: '159915', name: '创业板ETF'})
  eq(bare.nav, null, '没有净值 → null')
  eq(bare.actualRate, null, '算不出涨跌 → null')
  eq(bare.estimate, null, '没有估值 → null')
  eq(bare.onExchange, true, '159 开头是场内')
  eq(bare.growths.every(g => g.value === null), true, '成长全未知')

  eq(cardFrom({name: '没有代码'}), null, '没有代码的卡片丢掉')
  eq(cardFrom(null), null, 'null 入参')
}

// —— 页签 / 市场 / 类型 ——
{
  eq(fundTabOf('rank'), 'rank', '排行页签')
  eq(fundTabOf('nope'), 'follow', '不认识的值回自选')
  eq(marketOf('fb'), 'fb', '场内')
  eq(marketOf(undefined), 'kf', '缺省场外')
  eq(fundTypeOf('fb', 'all'), 'ct', '场内的 all 不是合法类型，回 ct')
  eq(fundTypeOf('fb', 'etf'), 'etf', '场内的 etf 保留')
  eq(fundTypeOf('kf', 'ct'), 'all', '场外不吃 ct')
  eq(fundTypeOf('kf', 'gp'), 'gp', '场外的 gp 保留')
}

// —— 排序：换列默认降序，同列翻转 ——
{
  eq(sortFieldOf('rzdf'), 'rzdf', '认识的字段')
  eq(sortFieldOf('乱写'), 'jnzf', '不认识回今年来')
  eq(sortOrderOf('asc'), 'asc', '升序')
  eq(sortOrderOf('x'), 'desc', '缺省降序')
  eq(nextSort('jnzf', 'desc', 'rzdf'), {field: 'rzdf', order: 'desc'}, '换列默认降序')
  eq(nextSort('jnzf', 'desc', 'jnzf'), {field: 'jnzf', order: 'asc'}, '同列第一次点翻成升序')
  eq(nextSort('jnzf', 'asc', 'jnzf'), {field: 'jnzf', order: 'desc'}, '再点回降序')
}

// —— 翻页 ——
{
  eq(pageOf(1), 1, '第 1 页')
  eq(pageOf('3'), 3, '字符串页码')
  eq(pageOf(0), 1, '0 页回 1')
  eq(pageOf(-2), 1, '负数回 1')
  eq(pageOf('x'), 1, '非法回 1')
  eq(clampPage(9, 3), 3, '超过总页数夹到最后一页')
  eq(clampPage(2, 0), 2, '总页数未知时不夹上界')
  const pg = pagingOf({items: [], totalCount: 120, pageIndex: 2, pageSize: 50, totalPages: 3})
  eq(pg, {total: 120, pages: 3, page: 2}, '分页信息')
  eq(pagingOf(null), {total: 0, pages: 0, page: 1}, '没有结果时 0 页')
}

// —— 排行行：缺字段一律 null ——
{
  const r = rankRowFrom({
    code: '110022', name: '易方达消费行业', netValueDate: '2026-11-07', netUnitValue: 3.4567,
    dailyGrowth: 1.2, ytdGrowth: -8.8, scale: 88.12, fundTypeDetail: '股票型', purchasable: false,
  })
  eq(r.nav, 3.4567, '单位净值')
  eq(r.growth.daily, 1.2, '日涨幅')
  eq(r.growth.ytd, -8.8, '今年来')
  eq(r.growth.week, null, '缺的近1周是 null（不补 0）')
  eq(r.scale, 88.12, '规模')
  eq(r.purchasable, false, '不可申购')
  eq(r.typeDetail, '股票型', '类型明细')
  eq(rankRowFrom({name: '没有代码'}), null, '没有代码的行丢掉')
}

// —— 十大持仓 / 历史净值 / K 线 ——
{
  eq(holdingsFrom(null), [], '持仓 null → 空')
  const h = holdingsFrom([{stockCode: '600519', stockName: '贵州茅台', ratio: 9.876, price: null, changeRate: -1.2, quarter: '2026Q3'}])
  eq(h[0].ratio, 9.876, '持仓占比原值')
  eq(h[0].price, null, '缺价格 → null（视图「—」）')
  eq(h[0].rank, 1, '没有 rank 时按顺序补齐')

  const hist = historyFrom([
    {date: '2026-11-07', netValue: 1.2345, accumValue: 3.4, dailyGrowth: 0.5, buyStatus: '开放申购', sellStatus: '开放赎回'},
    {date: '2026-11-06', netValue: 0, accumValue: 0, dailyGrowth: 0},
    {date: '2026-11-05', netValue: null, accumValue: null, dailyGrowth: null},
  ])
  eq(hist[0].netValue, 1.2345, '净值')
  eq(hist[0].buyStatus, '开放申购', '申购状态')
  eq(hist[1].netValue, null, '净值 0 → null（「—」，不是 0.0000）')
  eq(hist[1].dailyGrowth, 0, '日涨幅真实 0 保留')
  eq(hist[2].netValue, null, '缺净值 → null')

  const bars = barsFrom([
    {day: '2026-11-07 00:00:00', open: '1.2', close: '1.3', high: '1.35', low: '1.18', volume: '0'},
    {day: '2026-11-06', open: '', close: '1.2'},
    {close: '1.1'},
  ])
  eq(bars.length, 2, '没有日期的 K 线丢掉')
  eq(bars[0].day, '2026-11-07', '日期取日部分')
  eq([bars[0].close, bars[0].volume], [1.3, 0], '收盘价与量')
  eq([bars[1].open, bars[1].high], [null, null], '缺开高低 → null')
}

// —— 弹窗周期：只认 101/102/103 ——
{
  eq(fundKltOf('102'), '102', '周')
  eq(fundKltOf('103'), '103', '月')
  eq(fundKltOf('5'), '101', '分钟档不认，回日')
  eq(fundKltOf(undefined), '101', '缺省日')
}

// —— 关注回执：只有明确成功才算成功 ——
{
  eq(followOutcome('关注成功'), 'ok', '关注成功')
  eq(followOutcome('取消关注成功'), 'ok', '取关成功')
  eq(followOutcome('已经关注了'), 'duplicate', '已关注是幂等成功')
  eq(followOutcome('关注失败'), 'fail', '失败不假装成功')
  eq(followOutcome('基金信息不存在或获取失败'), 'fail', '取不到基金信息也是失败')
  eq(followOutcome(''), 'fail', '空回执算失败')
  eq(followOutcome(undefined), 'fail', '没有回执算失败')
}

// —— 排行表列预算（前端视图层规范 §4.1）：常量与声明一致，阈值随声明走 ——
{
  eq(FUND_BUDGET.minWidth, 186, '最窄 82（主列）+ 104（常驻操作列）')
  eq(FUND_BUDGET.threshold('ops'), null, '操作列常驻，永不收起')
  eq(FUND_BUDGET.widthOf('name'), null, '主列不给固定宽（吃剩余宽度）')
  eq(FUND_BUDGET.threshold('nav'), 264, '单位净值：186 + 78（旧手写 196 时名称只剩 14）')
  eq(FUND_BUDGET.threshold('type'), 186 + 78 + 70 + 72 + 68 + 68 + 78 + 68 + 68 + 68 + 68 + 72 + 66 + 72, '类型最后出现（186 + 十三列 916 = 1102）')
  // 每一档出现时名称都还有 64 内容宽：阈值 − 该档已显示列宽合计 === 82
  const widths = ['nav', 'daily', 'ytd', 'month', 'threeMonth', 'acc', 'week', 'sixMonth', 'year', 'threeYear', 'sinceInception', 'scale', 'type']
    .map(k => FUND_BUDGET.widthOf(k))
  const sum = widths.reduce((acc, w) => acc + w, 0)
  eq(FUND_BUDGET.threshold('type') - sum, 186, '最满一档：扣掉全部可收列后正好回到最窄档 186（主列 82 + 常驻操作 104）')
  eq(FUND_BUDGET.visibleAt(263).has('nav'), false, '263 宽：单位净值还没进来')
  eq([...FUND_BUDGET.visibleAt(264)].join(','), 'name,ops,nav', '264 宽：名称 + 常驻操作 + 单位净值')
  eq(FUND_BUDGET.visibleAt(5000).size, 15, '够宽时 14 列 + 常驻操作列全在')
  // 声明与预算必须一一对上：RANK_COLS 每一列都有预算，预算是主列的只有 name，常驻的只有 ops
  eq(RANK_COLS.every(c => FUND_BUDGET.threshold(c.key) !== undefined), true, '每列都能查到阈值')
  eq(RANK_COLS.length, 14, '排行 14 列（名称 + 净值 2 + 涨跌 9 + 规模 + 类型）')
  eq(RANK_COLS[0].key, 'name', '名称是第一列（主列）')
}

console.log(`fund model: ${n} 项通过`)

assert.deepEqual(Object.fromEntries(RANK_GROWTH_COLS.map(c => [c.key, c.field])), {daily:"rzdf",week:"zzf",month:"1yzf",threeMonth:"3yzf",sixMonth:"6yzf",year:"1nzf",threeYear:"3nzf",ytd:"jnzf",sinceInception:"lnzf"})
