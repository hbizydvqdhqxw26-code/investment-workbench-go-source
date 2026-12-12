import assert from 'node:assert/strict'
import test from 'node:test'
import {boardCtxOf, memberSortOf, readingOf, sortMembers, sparkHalf, sparkSeries, fundFlowDayHints} from './model.ts'

// 运行：node --experimental-strip-types --test src/panels/boardctx/model.test.mjs

const wire = {
  code: 'BK0477', name: '酿酒行业', kind: 'industry', trade_date: '2026-11-13', phase: 'continuous',
  as_of: '2026-11-13 10:39:58', fetched_at: '2026-11-13 10:40:01', provider: '东财',
  quote: {price: 1234, change_pct: 2.3, main_net: -3e8, main_pct: -1.2, up_count: 3, down_count: 9, amount: 6e9, leader: '五粮液', leader_pct: 10, leader_code: ''},
  amount_avg20: 4e9, amount_ratio: 1.5, amount_note: '盘中',
  trend: [{time: '09:31', pct: 0.5}, {time: '13:01', pct: null}, {time: 'bad', pct: 1}],
  flow: [{time: '10:01', main_net: 1e8}],
  days: [{date: '2026-11-13', change_pct: 2.3, amount: 6e9, main_net: null}],
  members: [
    {code: 'SH600519', name: '贵州茅台', price: 1500, pre_close: 1470, change_pct: 2.04, amount: 1e9, turnover: 0.3, main_net: null, limit_up: false, broken: false, board_count: null},
    {code: 'sz000858', name: '五粮液', price: 132, pre_close: 120, change_pct: 10, amount: 5e8, turnover: 1, main_net: 2e8, limit_up: true, broken: false, board_count: 2, reason: '提价'},
    {code: 'sh600809', name: '山西汾酒', price: null, pre_close: null, change_pct: null, amount: null, turnover: null, main_net: 5e7, limit_up: false, broken: false, board_count: null},
  ],
  member_total: 3, member_status: 'ok',
  summary: {count: 3, up: 2, down: 0, flat: 0, follow: 1, limit_up: 1, broken: 0},
  events: [{time: '09:50', kind: 'anchor', dir: 'down', text: '酿酒板块异动下挫'}],
  errors: {trend: 'x'},
}

test('线上包换视图模型：钟点换横坐标、认不出的点丢掉、代码统一小写、未知保持 null', () => {
  const c = boardCtxOf(wire)
  assert.equal(c.kind, 'industry')
  assert.deepEqual(c.trend, [{x: 1, y: 0.5}, {x: 121, y: null}])
  assert.deepEqual(c.flow, [{x: 31, y: 1e8}])
  assert.equal(c.members[0].code, 'sh600519')
  assert.equal(c.members[0].mainNet, null)
  assert.equal(c.members[2].changePct, null)
  assert.equal(c.events[0].dir, 'down')
  assert.deepEqual(c.errors, {trend: 'x'})
  const old = boardCtxOf({...wire, trend: null, members: null, events: null, summary: undefined, kind: ''})
  assert.deepEqual([old.trend, old.members, old.events, old.kind, old.summary.count], [[], [], [], null, 0])
})

test('成分股排序：降序，未知排最后', () => {
  const c = boardCtxOf(wire)
  assert.deepEqual(sortMembers(c.members, 'pct').map(m => m.code), ['sz000858', 'sh600519', 'sh600809'])
  assert.deepEqual(sortMembers(c.members, 'main').map(m => m.code), ['sz000858', 'sh600809', 'sh600519'])
  assert.equal(memberSortOf('amount'), 'amount')
  assert.equal(memberSortOf('x'), 'pct')
})

test('分时小图：用同日分时的昨收换算；整组共用一个纵轴档位', () => {
  const c = boardCtxOf(wire)
  const s = sparkSeries({items: [
    {code: 'SZ000858', date: c.tradeDate, pre_close: 100, points: [
      {time: '09:30', price: 100}, {time: '13:17', price: 105}, {time: '13:18', price: null},
    ]},
    {code: 'sh600809', date: '2000-01-01', pre_close: 10, points: [{time: '09:30', price: 12}]},
  ], fetched_at: ''}, c.tradeDate)
  assert.deepEqual(s.get('sz000858').map(p => [p.x, p.y == null ? null : +p.y.toFixed(6)]), [[0, 0], [137, 5], [138, null]])
  assert.equal(s.has('sh600809'), false)
  assert.equal(sparkHalf(s.values(), c.members), 10)
  assert.equal(sparkHalf([], []), 2)
  assert.equal(sparkHalf([[{x: 0, y: 19.9}]], []), 20)
  assert.equal(sparkHalf([[{x: 0, y: 10.02}]], []), 10, '涨停四舍五入后略过 10 不跳档')
  assert.equal(sparkHalf([[{x: 0, y: 10.5}]], []), 20)
})

test('读法：价资背离、量能、涨停与跟风', () => {
  const r = readingOf(boardCtxOf(wire))
  assert.ok(r.includes('涨而主力净流出'))
  assert.ok(r.some(x => x.startsWith('涨停 1')))
  assert.ok(r.some(x => x.startsWith('放量')))
  assert.deepEqual(readingOf(boardCtxOf({...wire, quote: null, amount_ratio: null, summary: {count: 0}})), [])
})

const archive = {
  layer: 'frozen', provider: 'eastmoney', projection: 'fund_flow_history', params: {},
  as_of: '2026-11-13', fetched_at: '2026-11-13 15:10:00', status: 'partial', errors: {}, note: null, units: {net_inflow: '元'},
  data: {current_state: {code: 'BK0477', kind: 'industry', rows: 2, complete_days: 1, partial_days: 1, missing_dates: ['2026-11-11'], calendar_unknown_dates: []},
    process: [
      {date: '2026-11-12', name: '酿酒行业', net_inflow: 0, complete: true, fetched_at: '2026-11-12 15:10:00'},
      {date: '2026-11-13', name: '酿酒行业', net_inflow: -3e8, complete: false, fetched_at: '2026-11-13 10:30:00'},
    ], evidence: [], gaps: ['11-11 没有归档']},
}

test('日 K 失败也展示资金归档，零/缺失/非终值分别呈现', () => {
  const c = boardCtxOf({...wire, days: [], fund_flow_history: archive})
  assert.deepEqual(c.days.map(d => [d.date, d.changePct, d.mainNet]), [
    ['2026-11-11', null, null], ['2026-11-12', null, 0], ['2026-11-13', null, -3e8],
  ])
  assert.equal(c.fundFlowHistory, archive)
  const hints = fundFlowDayHints(c)
  assert.match(hints[0], /没有可用资金归档/)
  assert.match(hints[1], /收盘后采集/)
  assert.match(hints[2], /非全天终值.*10:30:00/)
})

test('日期对齐复用同一资金回包，不接受旧 days 内的冲突资金值', () => {
  const c = boardCtxOf({...wire, days: [
    {date: '2026-11-11', change_pct: 2, amount: 10, main_net: 999},
    {date: '2026-11-13', change_pct: -1, amount: 20, main_net: 999},
  ], fund_flow_history: archive})
  assert.deepEqual(c.days.map(d => [d.changePct, d.mainNet]), [[2, null], [null, 0], [-1, -3e8]])
})

test('资金读取失败保留日 K，不能借旧资金值伪装成功', () => {
  const c = boardCtxOf({...wire, days: [{date: '2026-11-13', change_pct: 2, amount: 10, main_net: 999}],
    fund_flow_history: {...archive, status: 'unavailable', data: null}})
  assert.equal(c.days[0].changePct, 2)
  assert.equal(c.days[0].mainNet, null)
})
