import assert from 'node:assert/strict'
import {INDEX_CODES, INDEX_NAMES, overviewFrom, overviewReady, overviewStale, stripRows} from './overviewModel.ts'

// 运行：node --experimental-strip-types src/core/overview.test.mjs
// 对应 WB-TOPBAR-INDEX-LIVE-FE 验收 e（源码里不留硬编码点位）与「未知就是未知」：
// 五个指数的取法、缺项留 —、名称回退、stale 判定（R-WB-161）。

let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 1. 五个 code 与名字固定，顺序就是顶栏显示顺序
eq(INDEX_CODES, ['sh000001', 'sz399001', 'sz399006', 'sh000688', 'bj899050'], '五个指数的顺序固定')
eq(INDEX_NAMES.sh000001, '上证指数', '上证的名字')
eq(INDEX_NAMES.bj899050, '北证50', '北证50 的名字')
ok(Object.values(INDEX_NAMES).every(v => !/\d{3,}/.test(v)), '名字表里只有名字，没有写死的点位')

// 2. Go 的包 → 界面形状：indices 逐个转，缺字段是 null 不是 0
const raw = {
  up: 3554, down: 1736, flat: 283, sample: 5573, limit_up: 68, limit_down: 12, median: 0.62,
  bins: [{key: 'limit_up', label: '涨停', direction: 'up', count: 68}],
  universe: 5400, quoted: 5274, date: '2026-11-09', as_of: '10:39:02', stale: false,
  indices: [
    {code: 'sh000001', name: '上证指数', price: 3672.67, change_pct: 0.42, change_amt: 15.31, amount: 5.2e11},
    {code: 'sz399001', name: '深证成指', price: 11267.46, change_pct: -0.35},
  ],
}
const d = overviewFrom(raw)
eq(d.up, 3554, '涨家数')
eq(d.limitUp, 68, '涨停数')
eq(d.indices.length, 2, '返回几个就转几个')
eq(d.indices[0].price, 3672.67, '价格原样')
eq(d.indices[1].changeAmt, null, '缺的字段是 null，不是 0')
eq(d.indexError, null, '没有 index_error 就是 null')
eq(d.stale, false, 'stale 原样')

// 3. 缺项留位：后端少给一个指数，那一项仍在（名字还在），数值为 null
const rows = stripRows(d)
eq(rows.length, 5, '永远是五项')
eq(rows.map(r => r.code), [...INDEX_CODES], '顺序与 INDEX_CODES 一致')
eq(rows[0].price, 3672.67, '上证取到真值')
eq(rows[0].name, '上证指数', '名字用后端给的')
eq(rows[1].pct, -0.35, '深成涨跌幅原样')
eq(rows[2].price, null, '创业板缺项 → null（界面显示 —）')
eq(rows[2].name, '创业板指', '缺项仍有名字，不退位')
eq(rows[4].pct, null, '北证50 缺项 → null')

// 4. 没有数据时：五项名字都在、数值全 null（冷启动加载形态）
const empty = stripRows(null)
eq(empty.length, 5, '没数据也是五项')
eq(empty.map(r => r.price), [null, null, null, null, null], '冷启动不出现任何点位')
eq(empty.map(r => r.name), ['上证指数', '深证成指', '创业板指', '科创50', '北证50'], '冷启动仍有名字')
eq(stripRows(overviewFrom(null)).length, 5, '空包同样五项')

// 5. 未知就是未知：price 是字符串 / 缺省 / 非有限值都当 null
const odd = overviewFrom({indices: [{code: 'sh000001', name: '', price: '--', change_pct: 'abc'}, {code: '', price: 1}]})
eq(odd.indices.length, 1, '没有 code 的条目丢掉，不占位')
eq(odd.indices[0].name, 'sh000001', '名字缺省回退到 code')
eq(odd.indices[0].price, null, '"--" 不是 0')
eq(odd.indices[0].changePct, null, '解析不出就是 null')
eq(stripRows(odd)[0].name, 'sh000001', '后端给了空名时用 code')

// 6. stale 判定：刷新失败、后端标 stale、指数那一路报错，三样任一成立都要标时点
const base = {code: 'sh000001', name: '上证指数', price: 3672.67, changePct: 0.42, changeAmt: null, amount: null}
const data = overviewFrom({...raw, indices: [base]})
const feed = (over) => ({data, asOf: '2026-11-09 10:39:02', fetchedAt: '2026-11-09 10:39:03', quality: 'ok', error: null, ...over})
eq(overviewStale(feed({})), false, '正常一轮不算 stale')
eq(overviewStale(feed({quality: 'error', error: '取数超时（60 秒）'})), true, '刷新失败沿用上一份 → stale')
eq(overviewStale(feed({data: {...data, stale: true}})), true, '后端标 stale → stale')
eq(overviewStale(feed({data: {...data, indexError: '指数取数失败'}})), true, '指数那一路报错 → stale')
eq(overviewStale({data: null, asOf: null, fetchedAt: null, quality: 'error', error: 'x'}), false, '一次都没取到过不叫 stale（那是没数据）')
eq(overviewStale({data: null, asOf: null, fetchedAt: null, quality: 'loading', error: null}), false, '加载中不算 stale')

// 7. 快照是否可用（从 panels/breadth/model.ts 移到 overviewModel）：quoted/sample 都为 0 视为未建好
ok(!overviewReady(0, 0), '空快照不算可用')
ok(!overviewReady(null, null), '缺字段不算可用')
ok(overviewReady(0, 5), '有样本就算可用')
ok(overviewReady(5274, 5182), '正常快照可用')
ok(!overviewReady(5920, 0), '只有返回行、没有有效涨跌样本时不可用')

const invalid = overviewFrom({up: 0, down: 0, flat: 0, sample: 0, quoted: 5920, limit_up: 0, limit_down: 0,
  bins: [{key: 'flat', label: '0%', direction: 'flat', count: 0}], stale: true, error: 'HTTP 502'})
eq([invalid.up, invalid.down, invalid.flat, invalid.limitUp, invalid.bins[0].count], [null, null, null, null, null], '无效快照不得显示成真实零')

console.log(`PASS core.overview: ${n} 条断言全部通过`)
