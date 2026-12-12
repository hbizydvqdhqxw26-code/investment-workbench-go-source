import assert from 'node:assert/strict'
import {
  DEFAULT_PERIOD, MINUTE_PERIODS, PERIODS, adjustOfSource, alignKey, barCategory, canCompareMinuteSources, daykFeedKey, isExMarketCode, isPeriod, liveBarTime, loadingText,
  periodName, periodOf, periodOption, periodText, periodTitle, supportsLivePeriod,
} from './period.ts'

// 运行：node --experimental-strip-types src/panels/dayk/period.test.mjs
// 对应 WB-PORT-12 验收第 3 条：feed key 含周期、不支持的周期不请求、复权/周期标签组合、
// 周/月对齐键（区间统计大盘对比用）。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

eq(PERIODS.map(p => p.klt), ['101', '102', '103', '1', '5', '15', '30', '60'], '日周月与已证实的分钟周期')
eq(PERIODS.slice(0, 3).map(p => p.short), ['日', '周', '月'], '日周月切换器单字')
eq(DEFAULT_PERIOD, '101', '默认日线')

// 2. params.klt → 周期：只认三档；其余一律日线（不支持的周期不请求）
eq(periodOf('101'), '101', '101 原样')
eq(periodOf('102'), '102', '102 原样')
eq(periodOf('103'), '103', '103 原样')
eq(periodOf(102), '102', '数字 102 也认（存档里可能是数字）')
eq(periodOf(' 102 '), '102', '两端空格裁掉')
eq(periodOf(undefined), '101', '缺省按日线')
eq(periodOf(null), '101', 'null 按日线')
eq(periodOf(''), '101', '空串按日线')
eq(periodOf('60'), '60', '分钟档独立发起请求')
eq(periodOf('105'), '101', '半年档不认，兜到日线')
eq(periodOf(60), '60', '数字分钟档仍是分钟线')
eq(periodOf({}), '101', '非字符串兜到日线')
eq(isPeriod('102'), true, 'isPeriod 认 102')
eq(isPeriod('60'), true, 'isPeriod 认 60')
eq(periodOption('103').name, '月线', 'periodOption 取档')
eq(periodOption('999').klt, '101', '非法档兜到第一档（防御）')
eq(periodName('102'), '周线', 'periodName')
eq(periodTitle('102'), '周K', 'periodTitle')

// 3. 周期 · 口径 组合（头部/页脚/区间统计页脚）
eq(periodText('101', '前复权'), '日线 · 前复权', '日线+前复权')
eq(periodText('102', '前复权'), '周线 · 前复权', '周线+前复权')
eq(periodText('103', '不复权'), '月线 · 不复权', '月线+不复权')
eq(periodText('102', '口径未知'), '周线 · 口径未知', '口径未知照写，不冒充前复权')
eq(periodText('102', '板块指数'), '周线 · 板块指数', '板块指数没有复权之说')
eq(periodText('103', ''), '月线', '没有口径时只写周期')
eq(loadingText('101'), '正在取日K…', '日线加载文案与原样一致')
eq(loadingText('102'), '正在取周K…', '周线加载文案')
eq(loadingText('103'), '正在取月K…', '月线加载文案')

// 4. 命中源 + 市场 → 实际复权口径：认不出就 unknown，不默认前复权
for (const s of ['tdx', 'eastmoney', 'mock']) {
  eq(adjustOfSource(s, 'sh600519'), 'qfq', `${s} → 前复权`)
}
for (const [source, code] of [['tencent', 'bj920489'], ['tencent(场内)', 'sh510300']]) {
  eq(adjustOfSource(source, code, 'qfq'), 'qfq', `${source} 已返回前复权`)
  eq(adjustOfSource(source, code, 'none'), 'none', `${source} 已返回不复权`)
  eq(adjustOfSource(source, code), 'unknown', `${source} 旧响应口径未知`)
}
eq(adjustOfSource('tdx-mac', 'sh600519'), 'qfq', 'A股 tdx-mac 走 MAC 主客户端（AdjustQFQ）→ 前复权')
eq(adjustOfSource('TDX-MAC', 'sz002088'), 'qfq', '大小写不敏感')
eq(adjustOfSource('tdx-mac'), 'qfq', '不带代码按 A股 口径（向后兼容调用方）')
eq(adjustOfSource('tdx-mac', 'HK00700'), 'none', '港股 tdx-mac 实为 ExKLine2（无复权参数）→ 不复权')
eq(adjustOfSource('tdx-mac', '00700.HK'), 'none', '港股 .HK 后缀同样判 ExKLine2')
eq(adjustOfSource('tdx-mac', 'AAPL.US'), 'none', '美股 tdx-mac 实为 ExKLine2 → 不复权')
eq(adjustOfSource('tdx-mac', '930599.CSI'), 'none', '中证指数走 ExKLine2 → 不复权')
eq(adjustOfSource('tdx-mac', '100.DJIA'), 'none', '海外指数 ExKLine2 → 不复权')
eq(adjustOfSource('tdx-mac-ex', 'HK00700'), 'none', 'tdx-mac-ex 只在 ExKLine2 分支出现 → 不复权')
eq(adjustOfSource('eastmoney', 'HK00700'), 'qfq', '港美股东财降级源带 fqt → 前复权')
eq(adjustOfSource('sina', 'sh600519'), 'none', '新浪（接口无复权参数，2026-11-08 实测与东财 fqt=0 同日收盘相等）')
eq(adjustOfSource(' sina ', 'sz002088'), 'none', '新浪带空格也认')
eq(adjustOfSource('somefuture', 'sh600519'), 'unknown', '认不出的源 → 口径未知')
eq(adjustOfSource('', 'sh600519'), 'unknown', '空源 → 口径未知')

// 4b. 港美股/中证/海外指数的代码判定（对齐 Go 的四个 IsXxxCode）
eq(isExMarketCode('sh600519'), false, '沪市不是海外市场')
eq(isExMarketCode('sz002088'), false, '深市不是海外市场')
eq(isExMarketCode('bj430047'), false, '北交所不是海外市场')
eq(isExMarketCode('HK00700'), true, 'HK 前缀 = 港股')
eq(isExMarketCode('00700.HK'), true, '.HK 后缀 = 港股')
eq(isExMarketCode('AAPL.US'), true, '.US 后缀 = 美股')
eq(isExMarketCode('US.AAPL'), true, 'US 前缀 = 美股')
eq(isExMarketCode('GB_AAPL'), true, 'GB_ 前缀 = 美股')
eq(isExMarketCode('930599.CSI'), true, '.CSI = 中证指数')
eq(isExMarketCode('100.DJIA'), true, '100.+字母 = 海外指数')
eq(isExMarketCode('100.000001'), false, '100.+纯数字不算海外指数（对齐 Go）')
eq(isExMarketCode(''), false, '空代码不猜')

// 5. 共享投影键：周期进键，切周期不串缓存
eq(daykFeedKey('sz002088'), 'dayk:qfq:101:sz002088', '默认键（日线/前复权）')
eq(daykFeedKey('sz002088', 'qfq', '101'), 'dayk:qfq:101:sz002088', '日线键')
eq(daykFeedKey('sz002088', 'qfq', '102'), 'dayk:qfq:102:sz002088', '周线键')
eq(daykFeedKey('sz002088', 'none', '103'), 'dayk:none:103:sz002088', '不复权月线键')
assert.notEqual(daykFeedKey('sz002088', 'qfq', '101'), daykFeedKey('sz002088', 'qfq', '102'), '不同周期不同键')
assert.notEqual(daykFeedKey('sz002088', 'qfq', '102'), daykFeedKey('sz002088', 'none', '102'), '同周期不同口径不同键')
assert.notEqual(daykFeedKey('sz002088', 'qfq', '102'), daykFeedKey('sh600000', 'qfq', '102'), '同周期不同标的也不同键')
n += 3

// 6. 对齐键：日=当天；周=该周周一；月=YYYY-MM
eq(alignKey('2026-11-06', '101'), '2026-11-06', '日线按天')
eq(alignKey('2026-11-06', '102'), '2026-11-02', '周五 → 本周一')
eq(alignKey('2026-11-02', '102'), '2026-11-02', '周一 → 自己')
eq(alignKey('2026-11-08', '102'), '2026-11-02', '周日 → 本周一')
eq(alignKey('2026-01-01', '102'), '2025-12-29', '跨年周按所在周的周一')
eq(alignKey('2026-11-06', '103'), '2026-11', '月线按年月')
eq(alignKey('2026-12-31', '103'), '2026-12', '年末月键')
eq(alignKey('', '102'), '', '空日期原样')
eq(alignKey('2026/11/06', '102'), '2026/11/06', '非法格式原样（不猜）')
eq(alignKey('2026-11-06', '103'), alignKey('2026-11-30', '103'), '同月两根月K同一键')

for (const klt of MINUTE_PERIODS) {
  eq(supportsLivePeriod('sh600519', klt), true, '沪市有原生分钟入口')
  eq(supportsLivePeriod('bj920007', klt), false, '北交所无已验证的在线分钟入口')
  eq(liveBarTime('2026-11-13', klt), null, '没有时刻的回包不能作为分钟 K')
  eq(adjustOfSource('tencent', 'sh600519', 'none', klt), 'none', '原生腾讯分钟显示不复权')
  eq(adjustOfSource('tdx-mac', 'sh600519', undefined, klt), 'unknown', '未证实的通达信分钟复权明确未知')
}
const b = liveBarTime('2026-11-13 09:35:00', '5')
eq(b, {day: '2026-11-13', time: '09:35'}, '同一天内保留独立时刻')
eq(alignKey(barCategory(b), '5'), '2026-11-13 09:35', '大盘对比按完整分钟时间')
eq(liveBarTime('2026-11-13 00:00:00', '101'), {day: '2026-11-13'}, '日线仍是当天身份')
assert.notEqual(daykFeedKey('sz000001', 'qfq', '5'), daykFeedKey('sz000001', 'qfq', '15'))

eq(canCompareMinuteSources('5', 'sina', 'tencent', 'none', 'none'), true, '已核对新浪与腾讯五分钟收盘时钟一致')
eq(canCompareMinuteSources('5', 'sina', 'tencent', 'none', 'qfq'), false, '不同价格口径不能做分钟对比')
eq(canCompareMinuteSources('1', 'sina', 'tencent', 'none', 'none'), false, '未核对跨源一分钟时钟')
eq(canCompareMinuteSources('5', 'sina', 'tdx', 'none', 'none'), false, '不比较未经核对来源的分钟时钟')

console.log(`PASS panels.dayk.period: ${n} 条断言全部通过`)
