import assert from 'node:assert/strict'
import {dynamicBoardDisplayAsOf, screenerRowToWatchRow} from './screenerRow.ts'
import {COL_MAP, formatCell} from './columns.ts'

// 运行：node --experimental-strip-types src/panels/watchlist/screenerRow.test.mjs
// 动态板块一行：直接消费后端 open/pre_close/high/low/amplitude/open_pct，不反推昨收、不写死 null；
// 缺 open/pre_close 时显示 '—'（null），停牌残留 0 也按未知。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

const wire = (p = {}) => ({
  code: 'sh600519', name: '贵州茅台',
  price: 1582.0, open: 1560.0, pre_close: 1550.0, high: 1590.0, low: 1545.0,
  change_amount: 31.99, change_pct: 2.06, open_pct: 0.65, amplitude: 2.9,
  amount: 52.8e8, volume: 3.5e5, volume_ratio: 1.12,
  ...p,
})

// 1. 正常行：逐字段取自后端，昨收不再由 price/(1+pct/100) 反推
const ok = screenerRowToWatchRow(wire())
eq(ok.code, 'sh600519', '代码归一')
eq(ok.price, 1582.0, '现价')
eq(ok.preClose, 1550.0, '昨收直接取自 pre_close')
eq(ok.open, 1560.0, '今开直接取自 open')
eq(ok.high, 1590.0, '最高直接取自 high')
eq(ok.low, 1545.0, '最低直接取自 low')
eq(ok.openPct, 0.65, '开盘涨幅直接取自 open_pct')
eq(ok.amplitude, 2.9, '振幅直接取自 amplitude')
eq(ok.pct, 2.06, '涨幅直接取自 change_pct')
eq(ok.change, 31.99, '涨跌额直接取自 change_amount')

// 2. 缺 open/pre_close/open_pct/amplitude → null，渲染为 '—'
const miss = screenerRowToWatchRow({code: 'sh600519', name: '停牌股'})
eq(miss.preClose, null, '缺昨收 → null')
eq(miss.open, null, '缺今开 → null')
eq(miss.openPct, null, '缺开盘涨幅 → null')
eq(miss.amplitude, null, '缺振幅 → null')
eq(miss.change, null, '缺昨收涨跌额未知')
eq(formatCell(COL_MAP.openPct, miss.openPct), '—', '开盘涨幅未知显示 —')
eq(formatCell(COL_MAP.amplitude, miss.amplitude), '—', '振幅未知显示 —')
eq(formatCell(COL_MAP.open, miss.open), '—', '今开未知显示 —')
eq(formatCell(COL_MAP.preClose, miss.preClose), '—', '昨收未知显示 —')

// 3. 停牌残留 0：后端已把 open_pct/amplitude 派生为 null，前端不伪造 0
const susp = screenerRowToWatchRow(wire({open: 0, pre_close: 0, change_amount: null, open_pct: null, amplitude: null}))
eq(susp.change, null, '后端未给涨跌额时保持未知')
eq(formatCell(COL_MAP.open, susp.open), '—', '停牌占位今开显示 —')
eq(formatCell(COL_MAP.preClose, susp.preClose), '—', '缺失昨收显示 —')
eq(susp.openPct, null, '停牌开盘涨幅 null')
eq(susp.amplitude, null, '停牌振幅 null')
eq(formatCell(COL_MAP.openPct, susp.openPct), '—', '停牌开盘涨幅显示 —')

const flat = screenerRowToWatchRow(wire({change_amount: 0, change_pct: 0, open_pct: 0}))
eq(flat.change, 0, '后端提供的零涨跌额保留')
eq(flat.pct, 0, '后端提供的零涨跌幅保留')
eq(flat.openPct, 0, '后端提供的零开盘涨幅保留')

// 4. 动态板块展示时点（dynamicBoardDisplayAsOf）：只用筛选快照自身 asOf，不串用自选 feed.asOf，也不拿取数时刻顶替
eq(dynamicBoardDisplayAsOf(null), null, '未加载动态板块时返回 null')
eq(dynamicBoardDisplayAsOf({asOf: '2026-12-07 09:35:02', targetDate: '2026-12-07'}), '2026-12-07 09:35:02', '展示筛选快照真实时点')
eq(dynamicBoardDisplayAsOf({asOf: '2026-12-04 15:00:00', targetDate: '2026-12-04', stale: true}), '2026-12-04 15:00:00', '历史回退时仍展示快照自身完整时点')
eq(dynamicBoardDisplayAsOf({asOf: null, fetchedAt: '2026-12-07 09:54:25'}), null, '缺行情时点时不拿取数时刻顶替')

console.log(`PASS watchlist.screenerRow: ${n} 条断言全部通过`)
