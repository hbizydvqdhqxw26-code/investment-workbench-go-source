import assert from 'node:assert/strict'
import {
  bullClass, bullOf, CHANGE_TYPES, filterOf, HIST_PAGE_SIZE, historyQuery, historyView,
  liveRows, LIVE_CAP, pageText, presetOf, realtimeObservation, rowFrom, rowFromHistory, rowsFrom, rtFootHint, rtPollMs, timeText, typeLabel, typesOf,
  TYPE_PRESETS,
} from './model.ts'
import {fmtHandsShort, fmtMoney, fmtPct, fmtPrice} from '../../lib/format.ts'

// 运行：node --experimental-strip-types src/panels/anomaly/anomaly.test.mjs
// 迁移序 16：异动监控的换算 —— 值类型 0 的读法、类型分组、历史多条件与分页、
// 「失败」与「无记录」分开、实时新条目入列顶且断流保留上一份。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}
function ok(v, msg) {
  assert.ok(v, msg)
  n++
}

// —— 值类型 0：按异动类型没填的项，读作「没有」，不是 0 ——
{
  const gap = rowFrom({time: '14:05:44', code: '688256', name: '寒武纪', changeType: 8211, typeName: '向上缺口', price: 0, changeRate: 0, volume: 0, amount: 0, industry: '半导体', concept: ''})
  eq([gap.price, gap.changeRate, gap.volume, gap.amount], [null, null, null, null], '缺口类价量全 0 → null')
  eq(gap.concept, null, '空概念 → null')
  ok(gap.bull === true, '向上缺口算看多')
  eq(gap.date, null, '实时行没有日期')

  const real = rowFrom({time: '09:31:12', code: '300750', name: '宁德时代', changeType: 4, price: 295.4, changeRate: 10, volume: 128000, amount: 3.6e8})
  eq([real.price, real.changeRate, real.volume, real.amount], [295.4, 10, 128000, 3.6e8], '有值的照留')
  eq(real.typeName, '封涨停板', 'typeName 缺省按类型表补')
  eq(real.plates, undefined, '不凭空多字段')

  const down = rowFrom({time: '14:52:10', code: '600036', name: '招商银行', changeType: 8, changeRate: -10})
  ok(down.changeRate === -10 && down.bull === false, '跌停保持负值且算看空')

  const unknown = rowFrom({time: '10:00:00', code: '000001', name: '未知', changeType: 9999})
  ok(unknown.bull === null, '不在类型表里不猜方向')
  eq(unknown.typeName, '9999', '未知类型码原样显示')
}

// —— 去重键 ——
{
  const a = rowFrom({time: '10:00:00', code: '600000', changeType: 8193})
  const b = rowFrom({time: '10:00:00', code: '600000', changeType: 8193})
  const c = rowFrom({time: '10:00:00', code: '600000', changeType: 8194})
  eq(a.key, b.key, '同一秒同代码同类型 → 同一个键')
  ok(a.key !== c.key, '不同类型是两个键')
}

// —— 历史行 ——
{
  const r = rowFromHistory({changeDate: '2026-11-06', changeTime: '13:05:12', stockCode: '600000', stockName: '浦发银行', changeType: 4, typeName: '封涨停板', price: 11.4, changeRate: 10, volume: 210000, amount: 2.4e7, industry: '银行', concept: '化债'})
  eq(r.date, '2026-11-06', '历史行带日期')
  eq(r.code, '600000', '历史行代码来自 stockCode')
  eq(r.name, '浦发银行', '历史行名称来自 stockName')
  eq(timeText(r), '11-06 13:05:12', '历史行时间带月日')
  eq(timeText(rowFrom({time: '09:31:12'})), '09:31:12', '实时行只给时分秒')
  eq(timeText(rowFrom({})), '—', '没有时间是「—」')
}

// —— 类型分组 ——
{
  const all = typesOf('all')
  const bull = typesOf('bull')
  const bear = typesOf('bear')
  eq(all.length, CHANGE_TYPES.length, '全部 = 类型表')
  eq(all.length, 22, '22 类（与 Go changeTypeNames 同数）')
  eq(bull.length + bear.length, all.length, '看多+看空 = 全部')
  eq(bull.length, 12, '看多 12 类')
  eq(bear.length, 10, '看空 10 类')
  ok(all.every(c => bull.includes(c) !== bear.includes(c)), '两类不重叠')
  eq(typeLabel(8201), '火箭发射', '类型码 → 中文')
  eq(typeLabel(null), '—', '没有类型 → —')
  eq(bullOf(null), null, '没有类型不猜方向')
  eq(presetOf('bull'), 'bull', 'preset 取值')
  eq(presetOf('乱写'), 'all', 'preset 兜底 all')
  eq(TYPE_PRESETS.map(p => p.id), ['all', 'bull', 'bear'], '三个预设按钮')
}

// —— 过滤：参数 → 查询 ——
{
  const f = filterOf({keyword: ' 600000 ', type: '8201', start: '2026-11-01', end: '2026-11-06', page: '3'})
  eq(f, {keyword: '600000', type: '8201', start: '2026-11-01', end: '2026-11-06', page: 3}, '参数去空白、页码转数字')
  eq(historyQuery(f), {stockCode: '600000', changeTypes: [8201], startDate: '2026-11-01', endDate: '2026-11-06', page: 3, pageSize: HIST_PAGE_SIZE}, '纯数字关键词走代码')
  eq(historyQuery(filterOf({keyword: '宁德'})).stockName, '宁德', '非数字关键词走名称')
  eq(historyQuery(filterOf({keyword: '宁德'})).stockCode, undefined, '名称查询不带代码')
  eq(historyQuery(filterOf({})).page, 1, '页码兜底 1')
  eq(historyQuery(filterOf({page: '0'})).page, 1, '页码 0 → 1')
  eq(historyQuery(filterOf({type: ''})).changeTypes, undefined, '不限类型就不传')
  eq(historyQuery(filterOf({type: 'bull'})).changeTypes.length, 12, '整组看多 → 12 类')
  eq(historyQuery(filterOf({type: 'bear'})).changeTypes.length, 10, '整组看空 → 10 类')
  eq(historyQuery(filterOf({type: '8204'})).changeTypes, [8204], '单个类型码一个条件')
  eq(historyQuery(filterOf({type: '乱写'})).changeTypes, undefined, '认不出的类型不传（不退化成全部被过滤掉）')
  eq(historyQuery(filterOf({})).pageSize, 20, '每页 20 条')
}

// —— 分页与「失败 / 无记录」 ——
{
  const empty = historyView({list: [], total: 0, page: 1, pageSize: 20, totalPages: 0})
  eq(empty.state, 'empty', 'page≥1、total=0 → 无记录')
  eq(empty.note, '无记录', '空页写「无记录」')
  eq(pageText(empty), '无记录', '页脚同样写无记录，不写 0 条')

  // Go 查询出错时回零值：page=0。它不是「第 0 页」，也不是「没有记录」
  const failed = historyView({list: null, total: 0, page: 0, pageSize: 0, totalPages: 0})
  eq(failed.state, 'error', 'page=0 → 本次未更新')
  eq(failed.rows, [], '失败不给行')
  ok(/未更新|失败/.test(failed.note ?? ''), '失败文案说明不是没有记录')
  eq(pageText(failed), '未取到', '页脚写未取到')
  eq(historyView(null).state, 'error', '没有回包也是失败')
  eq(historyView(null, '超时').note, '超时', '带上 feed 给的失败原因')

  const page2 = historyView({
    list: [{changeDate: '2026-11-06', changeTime: '13:05:12', stockCode: '600000', stockName: '浦发银行', changeType: 4, typeName: '封涨停板', price: 11.4, changeRate: 10}],
    total: 42, page: 2, pageSize: 20, totalPages: 3,
  })
  eq(page2.state, 'ok', '有行就是 ok')
  eq([page2.total, page2.page, page2.pages], [42, 2, 3], '总数/页码/总页数原样')
  eq(pageText(page2), '42 条 · 第 2/3 页', '页脚文案')
  eq(page2.rows[0].code, '600000', '行已转成视图行')
  eq(historyView({list: [], total: 0, page: 1, pageSize: 20, totalPages: 0}).rows.length, 0, '空页没有行')
}

// —— 实时：新条目入列顶、断流保留上一份 ——
{
  const a = rowFrom({time: '09:31:12', code: '300750', name: '宁德时代', changeType: 4})
  const b = rowFrom({time: '09:34:40', code: '300308', name: '中际旭创', changeType: 8193})
  const c = rowFrom({time: '09:45:03', code: '300059', name: '东方财富', changeType: 8202})

  const first = liveRows([], {data: [b, a], quality: 'ok', error: null})
  eq(first.rows.map(r => r.code), ['300308', '300750'], '首轮就是服务端顺序')
  eq(first.fresh.length, 0, '首轮不叫「新增」')

  const next = liveRows(first.rows, {data: [c, b, a], quality: 'ok', error: null})
  eq(next.rows.map(r => r.code), ['300059', '300308', '300750'], '新条目在最前')
  eq(next.fresh.map(r => r.code), ['300059'], '只报这一轮新到的')
  eq(next.stale, false, '取到了就不 stale')

  // 同一批再来一次（服务端顺序不变）→ 必须是同一个数组，界面不重排、滚动不跳
  const again = liveRows(next.rows, {data: [c, b, a], quality: 'ok', error: null})
  ok(again.rows === next.rows, '没有新键就不换数组')
  eq(again.fresh.length, 0, '没有新条目')

  // 老行掉了（服务端只给最近一页），本地累积不能丢
  const dropped = liveRows(next.rows, {data: [c, b], quality: 'ok', error: null})
  eq(dropped.rows.map(r => r.code), ['300059', '300308', '300750'], '服务端少给的老行仍留在累积里')

  // 断流：拿到上一份数据但这一轮失败 → 一条不动，标 stale
  const stale = liveRows(next.rows, {data: next.rows, quality: 'error', error: '模拟失败：anomaly'})
  ok(stale.rows === next.rows, '断流时行一条不动')
  eq(stale.stale, true, '标记沿用上一份')
  ok((stale.note ?? '').includes('本次未更新'), '文案写本次未更新')

  // 断流且手上什么都没有
  const dead = liveRows([], {data: null, quality: 'error', error: '超时'})
  eq([dead.rows.length, dead.stale, dead.note], [0, true, '超时'], '没有上一份就如实报错')

  // 首轮加载中：不算失败
  const loading = liveRows([], {data: null, quality: 'loading', error: null})
  eq([loading.rows.length, loading.stale, loading.note], [0, false, null], '加载中不标 stale')

  // 上限
  const many = Array.from({length: LIVE_CAP + 5}, (_, i) => rowFrom({time: `09:00:${String(i % 60).padStart(2, '0')}`, code: String(600000 + i), changeType: 8193}))
  ok(liveRows([], {data: many, quality: 'ok', error: null}).rows.length === LIVE_CAP, '首轮按上限截断')
  ok(liveRows(many, {data: [c], quality: 'ok', error: null}).rows.length <= LIVE_CAP, '合并后也不超上限')

  eq(rowsFrom(null), [], 'null 行列表 → 空数组')
  const draft = realtimeObservation({
    data: [{time: '09:30:01', code: '600000'}], status: 'stale', tradeDate: '2026-11-20',
    asOf: '2026-11-20 09:30:01', fetchedAt: '2026-11-20 09:30:02',
  })
  eq([draft.stale, draft.asOf, draft.fetchedAt, draft.data[0].date],
    [true, '2026-11-20 09:30:01', '2026-11-20 09:30:02', '2026-11-20'], '保留草稿状态和观测时间')
  eq(liveRows([], {data: draft.data, quality: 'error', error: null}).stale, true, '首次加载的草稿也标旧数据')
  const nextDay = rowsFrom([{time: '09:30:01', code: '600000'}], '2026-11-23')
  eq(liveRows(draft.data, {data: nextDay, quality: 'ok', error: null}).rows, nextDay, '开盘切日清掉上一交易日累积')
  const empty = realtimeObservation({data: [], status: 'empty', tradeDate: '2026-11-23'})
  eq(liveRows(draft.data, {data: empty.data, quality: 'ok', error: null}).rows, [], '确认空页清掉旧累积')
  assert.throws(() => realtimeObservation({data: [], status: 'unavailable'}), /异动暂不可用/)
}

// —— 显示 ——（格式化函数已并进 lib/format，这里验的是异动列的口径没变）
{
  eq(fmtHandsShort(128000) + '手', '1280手', '股 → 手（1 手 100 股）')
  eq(fmtHandsShort(1e7) + '手', '10.00万手', '万手')
  eq(fmtHandsShort(null), '—', '没有量 → —')
  eq(fmtMoney(3.6e8), '3.60亿', '金额亿')
  eq(fmtMoney(2.4e7), '2400.00万', '金额万')
  eq(fmtMoney(null), '—', '没有额 → —')
  eq(fmtPct(10), '+10.00%', '涨幅带正号')
  eq(fmtPct(-3.2), '-3.20%', '跌幅负号')
  eq(fmtPct(null), '—', '没有涨幅 → —')
  eq(fmtPrice(11.4), '11.40', '价格两位')
  eq(fmtPrice(null), '—', '没有价格 → —')
  eq(bullClass(true), 'text-up', '看多红')
  eq(bullClass(false), 'text-down', '看空绿')
  eq(bullClass(null), 'text-faint', '未知灰，不猜红绿')
}

// —— 刷新节奏提示：非盘中不写「盘中 10 秒刷新」 ——
{
  eq(rtFootHint('continuous'), '盘中 10 秒刷新', '连续竞价才是盘中刷新')
  eq(rtFootHint('pre_open'), '集合竞价 10 秒刷新', '集合竞价单列，不冒充盘中')
  eq(rtFootHint('closed'), '已收盘 · 显示最近观测', '收盘显示最近观测')
  eq(rtPollMs('closed'), 0, '收盘停止轮询')
  eq(rtPollMs('continuous'), 10000, '开盘恢复轮询')
  ok(!rtFootHint('closed').includes('盘中'), '休市绝不写盘中')
  ok(!rtFootHint('pre_open').includes('盘中 10 秒'), '集合竞价不写盘中 10 秒')
}

console.log(`PASS anomaly: ${n} 条断言全部通过`)
