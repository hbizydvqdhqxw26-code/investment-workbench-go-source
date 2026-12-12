import assert from 'node:assert/strict'
import {
  INDEX_LINK_TABLE, defaultNameLinkMatcher, nameLinkPlanOf, nameLinkSegmentsOf, nameLinkTable, setSectorLinkTable,
} from './nameLinkModel.ts'

// 运行：node --experimental-strip-types src/ai/nameLinkModel.test.mjs
// 卡面验收 3（WB-AI-DISPLAY-POLISH-FE-20261111-01）：常见指数与真实板块名可点、点击指令映射正确；
// 普通中文日常词汇零误触；只用精确词表（R-WB-204 C02），不做正则猜词。

// ── 指数名表：从 overviewModel 的五码派生 ──────────────────────────────
assert.deepEqual(INDEX_LINK_TABLE, {
  '上证指数': 'sh000001',
  '深证成指': 'sz399001',
  '创业板指': 'sz399006',
  '科创50': 'sh000688',
  '北证50': 'bj899050',
}, '五个指数名与联动码逐项一致（不抄第二份表）')

// ── 板块名录：运行时由 Go 的字典装进来；单测装一份真实形态的夹具 ────────
setSectorLinkTable({
  '半导体': 'BK1036',
  '传媒': 'BK0486',
  '银行': 'BK0475',
  '光伏设备': 'BK1031',
  '半导体设备': 'BK1041',
})

const indexText = '上证指数 3663.72 +0.08%，深证成指、创业板指、科创50、北证50 全绿'
const idx = nameLinkSegmentsOf(indexText)
assert.deepEqual(idx.map(x => [x.kind, x.name, x.code]), [
  ['index', '上证指数', 'sh000001'],
  ['index', '深证成指', 'sz399001'],
  ['index', '创业板指', 'sz399006'],
  ['index', '科创50', 'sh000688'],
  ['index', '北证50', 'bj899050'],
], '五个常见指数都命中，且按正文出现顺序')
assert.deepEqual(idx.map(x => indexText.slice(x.start, x.end)), idx.map(x => x.name), '起止下标能切回原名')

const sectorText = '半导体领涨，传媒和光伏设备走强，银行回落'
const sec = nameLinkSegmentsOf(sectorText)
assert.deepEqual(sec.map(x => [x.kind, x.name, x.code]), [
  ['sector', '半导体', 'BK1036'],
  ['sector', '传媒', 'BK0486'],
  ['sector', '光伏设备', 'BK1031'],
  ['sector', '银行', 'BK0475'],
], '真实板块名逐个命中，板块码来自词表')

// 最长优先：「半导体设备」不再拆出「半导体」
const longest = nameLinkSegmentsOf('半导体设备今天走强')
assert.deepEqual(longest.map(x => [x.name, x.code]), [['半导体设备', 'BK1041']], '长名优先，不重复命中子串')

// ── 普通中文日常词汇零误触：这些词都不在两张表里 ──────────────────────
for (const text of [
  '今天大盘震荡，资金观望。',
  '我们复盘的成交额数据还有时间再看。',
  '关注换手率与量价关系，不猜消息。',
  '这一轮只出了 4 步计划，没有直接调用工具。',
  '开盘半小时后行情转弱，板块内部也分化。',
]) {
  assert.deepEqual(nameLinkSegmentsOf(text), [], `日常词汇不命中：${text}`)
}

// 一段话里指数、板块与个股代码混排：只认词表，代码不参与名字匹配
const mixed = '今天上证指数涨 1.2%，半导体领涨；关注 600519.SH 的换手'
const mix = nameLinkSegmentsOf(mixed)
assert.deepEqual(mix.map(x => x.name), ['上证指数', '半导体'], '混排里只命中两个词表名字')

// ASCII 边界：表里若有「AI」，不能从 AIGC 里抠出来
const ascii = nameLinkSegmentsOf('AIGC 与 AI 都热', {index: {}, sector: {AI: 'BK9999'}})
assert.deepEqual(ascii.map(x => x.name), ['AI'], 'AIGC 里的 AI 不算命中，独立的 AI 才算')
assert.deepEqual(nameLinkSegmentsOf('AIGC 热', {index: {}, sector: {AI: 'BK9999'}}), [], '英文词中间不命中')

// 单字与纯数字不收：正文里到处误触
assert.deepEqual(nameLinkSegmentsOf('银行 5 2026', {index: {}, sector: {银: 'BK1', '5': 'BK2'}}), [], '单字与纯数字不进词表')

// ── 点击指令映射：指数走 link.setSymbol（与大盘面板同一口径），板块走 link.setSector ──
assert.deepEqual(nameLinkPlanOf(idx[0], '2'), {
  id: 'link.setSymbol',
  params: {link: '2', code: 'sh000001', name: '上证指数', type: 'stock'},
}, '点指数 → 联动组切到该指数')
assert.deepEqual(nameLinkPlanOf(sec[0], '3'), {
  id: 'link.setSector',
  params: {link: '3', bk: 'BK1036', name: '半导体'},
}, '点板块 → 联动组看该板块（BK 码逐字回传）')

// 词表装卸：空/脏条目丢弃；返回的是副本，调用方改不到内部
setSectorLinkTable({' ': 'BK0', '有名字没码': '', '好板块': 'BK777'})
assert.deepEqual(nameLinkTable().sector, {'好板块': 'BK777'}, '脏条目丢弃，合法条目保留')
const copy = nameLinkTable()
copy.sector['被改了'] = 'BK000'
assert.deepEqual(nameLinkSegmentsOf('被改了'), [], '改副本不影响已装的词表')
const loadedMatcher = defaultNameLinkMatcher()
assert.equal(defaultNameLinkMatcher(), loadedMatcher, '连续渲染共享同一个编译结果，不能重复复制和排序词表')
setSectorLinkTable({'好板块': 'BK777'})
assert.notEqual(defaultNameLinkMatcher(), loadedMatcher, '重新装载词表时才重建编译结果')
setSectorLinkTable(null)
assert.deepEqual(nameLinkTable().sector, {}, '清空后不再认板块名')
assert.deepEqual(nameLinkSegmentsOf('半导体'), [], '清空后原板块名不再命中')

console.log('PASS nameLinkModel: 五个指数、真实板块名、最长匹配、日常词汇零误触、点击映射与词表装卸')
