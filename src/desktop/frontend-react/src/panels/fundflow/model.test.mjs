import assert from 'node:assert/strict'
import {
  barMax, boardFlowDate, boardFlowSelection, boardFlowSeriesFrom, clampIndex, dateOf, extractTime, flowRowsOf,
  industryBoardSort, industryRowFromBoard, industryRowsOfBoard,
  industrySortOf, isSessionTime, isYmd, moneyYi, nextStockSort, pctText, playIntervalMs, pointAt,
  seriesFrom, shiftDate, sliceSeries, splitTop, stockRowFrom, stockRowsOf, stockSortOf, turnoverToPct,
} from './model.ts'

// 运行：node --experimental-strip-types src/panels/fundflow/model.test.mjs
// 对应 WB-PORT-FUNDFLOW 验收 e 的新增单测：排序切换、日期切换、空表、单位换算。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// —— 行业行：东财板块排行的字段换名 ——
{
  const r = industryRowFromBoard({
    code: 'BK0428', name: '电力', changePct: 1.23, mainNet: 3e7, mainPct: -0.45,
    leader: '长江电力', leaderPct: 5,
  })
  eq(r.code, 'BK0428', '行业行带东财板块代码')
  eq(r.changePct, 1.23, '行业涨跌幅原样（已是百分数）')
  eq(r.netPct, -0.45, '主力净占比原样（带符号）')
  eq(r.netAmount, 3e7, '主力净额保持元，视图层才换亿元')
  eq(r.leader, '长江电力', '领涨股')
  eq(r.leaderChangePct, 5, '领涨股涨跌幅')
  eq([r.inAmount, r.outAmount], [null, null], '源没有总流入/流出，留空不补 0')
  eq(industryRowFromBoard({name: '没有代码'}).code, null, '缺代码 → null（置灰不联动）')

  const s = stockRowFrom({symbol: 'sh600519', name: '贵州茅台', changeratio: -0.0212, turnover: 500, amount: 4.8e9})
  eq(s.changePct, -2.12, '个股涨跌幅：小数 ×100')
  eq(s.turnoverPct, 5, '换手率：0.01% → 百分数（500 = 5.00%）')
  eq(turnoverToPct(35), 0.35, '换手率换算同一处')
  eq(moneyYi(1.2345e8), '1.23亿', '金额换亿元两位')
  eq(moneyYi(null), '—', '未知金额不写 0')
  eq(pctText(null), '—', '未知比率不写 0%')
  eq(pctText(0), '0.00%', '真实 0 照常显示')
}

// —— 条形标尺（R-WB-149 第 6 条：排行榜改成条形）——
{
  eq(barMax([3, -9, null, 5]), 9, '标尺取最大绝对值，未知不参与')
  eq(barMax([]), 0, '空表标尺为 0')
  eq(barMax([null, 0]), 0, '全未知 / 全零标尺为 0')
}

// —— 未知保持 null，不补 0 ——
{
  const r = industryRowFromBoard({name: '煤炭'})
  eq(r.changePct, null, '缺涨跌幅 → null')
  eq(r.netAmount, null, '缺净额 → null')
  eq(r.leader, null, '缺领涨股 → null')
  const s = stockRowFrom({symbol: 'sz000002'})
  eq(s.name, 'sz000002', '缺名称退回代码')
  eq(s.price, null, '缺现价 → null')
  eq(s.mainNet, null, '缺主力净额 → null')
}

// —— 排序切换 ——
{
  eq(stockSortOf('r3_net'), 'r3_net', '认识的排序原样')
  eq(stockSortOf('netamount'), 'netamount', '缺省排序')
  eq(stockSortOf('nonsense'), 'netamount', '不认识的值回净流入额')
  eq(nextStockSort('netamount', 'r0_net'), 'r0_net', '切到主力')
  eq(nextStockSort('r0_net', 'r0_net'), null, '点当前页签不重复取数')
  eq(industrySortOf('money'), 'money', '行业资金页签')
  eq(industrySortOf(undefined), 'change', '行业缺省涨幅')
  eq(industryBoardSort('change'), 'change', '涨幅走东财 change 排序')
  eq(industryBoardSort('money'), 'main', '资金走东财 main 排序')
}

// —— 日期切换 ——
{
  eq(isYmd('2026-11-09'), true, '合法日期')
  eq(isYmd('2026-02-30'), false, '2 月没有 30 日')
  eq(isYmd('2026/11/09'), false, '格式不对')
  eq(dateOf('', new Date('2026-11-08T17:00:00Z')), '2026-11-09', '采集日期按上海时区')
  eq(dateOf('2026-11-09'), '2026-11-09', '合法日期原样用')
  eq(dateOf('乱写', new Date(2026, 10, 9)), '2026-11-09', '非法日期回当天')
  eq(dateOf('', new Date(2026, 10, 9)), '2026-11-09', '空日期回当天')
  eq(shiftDate('2026-11-30', 1), '2026-12-01', '跨月')
  eq(shiftDate('2026-01-01', -1), '2025-12-31', '跨年')
  eq(shiftDate('bad', 1), null, '非法输入不硬算')
}

// —— 空表 ——
{
  eq(industryRowsOfBoard([]), [], '行业空数组 → 空行')
  eq(industryRowsOfBoard(null), [], 'null 不当数组')
  eq(stockRowsOf([]), [], '个股空数组 → 空行')
  eq(flowRowsOf(undefined), [], '快照 null → 空行')
  eq(industryRowsOfBoard([{change_pct: 1}]), [], '没有名字的行丢掉')
  eq(stockRowsOf([{name: '没有代码'}]), [], '没有代码的行丢掉')
  const sp = splitTop([])
  eq([sp.inflow.length, sp.outflow.length, sp.zero], [0, 0, 0], '空表两边都是 0 行（真的空，不是错误）')
}

// —— 流入/流出 Top：净额 0 两边都不进，流出最负的在前 ——
{
  const rows = [
    {code: 'a', name: 'A', netInflow: 5e8, snapTime: '2026-11-06 15:00:00'},
    {code: 'b', name: 'B', netInflow: -2e8, snapTime: '2026-11-06 15:00:00'},
    {code: 'c', name: 'C', netInflow: 0, snapTime: '2026-11-06 15:00:00'},
    {code: 'd', name: 'D', netInflow: -9e8, snapTime: '2026-11-06 15:00:00'},
    {code: 'e', name: 'E', netInflow: null, snapTime: '2026-11-06 15:00:00'},
  ]
  const sp = splitTop(rows, 2)
  eq(sp.inflow.map(r => r.code), ['a'], '流入只留正数')
  eq(sp.outflow.map(r => r.code), ['d', 'b'], '流出榜最负的在前')
  eq(sp.zero, 1, '净额 0 单独计数，不凑榜')
  eq(sp.inflow.length + sp.outflow.length, 3, '未知行不参与两边')
}

// —— 分时演变序列 ——
{
  eq(extractTime('2026-11-06 10:31:05'), '10:31', '取 HH:MM')
  eq(isSessionTime('09:28'), false, '9:28 之前的快照丢掉')
  eq(isSessionTime('09:29'), true, '9:29 起保留')
  eq(isSessionTime('bad'), false, '非法时间丢掉')

  const pts = seriesFrom([
    {snapTime: '2026-11-06 10:31:00', netInflow: 3},
    {snapTime: '2026-11-06 09:28:00', netInflow: 9},
    {snapTime: '2026-11-06 10:30:00', netInflow: -1},
    {snapTime: '2026-11-06 10:31:00', netInflow: 4},
    {snapTime: '2026-11-06 10:32:00'},
  ])
  eq(pts, [{time: '10:30', value: -1}, {time: '10:31', value: 4}], '去重、升序、9:29 前与缺值都丢掉')

  eq(clampIndex(-3, 5), 0, '下标下限夹 0')
  eq(clampIndex(9, 5), 5, '下标上限夹到总数')
  eq(clampIndex('x', 5), 0, '非法下标回 0')
  eq(sliceSeries(pts, 1).map(p => p.time), ['10:30'], '播放到第 1 格只画 1 个点')
  eq(pointAt(pts, 0), null, '播放位置 0 时没有当前点')
  eq(pointAt(pts, 2)?.value, 4, '播放到第 2 格取第 2 个点')
  eq(pointAt([], 3), null, '没有点返回 null')
  eq(playIntervalMs(1), 300, '1x = 300ms 一格')
  eq(playIntervalMs(8), 50, '8x 也不快于 50ms')
  eq(playIntervalMs(0), 300, '非法倍速按 1x')
}

// —— 板块看板的资金序列：以价格分时实际交易日为准 ——
{
  const date = '2026-11-06'
  eq(boardFlowSelection({tab: 'sector'}), null, '市场榜单仍是排行模式')
  eq(boardFlowSelection({tab: 'concept', sel: 'bk1042', selName: ' 电池 '}), {
    kind: 'concept', code: 'BK1042', name: '电池',
  }, '已保存的看板参数仍定位到所选板块')
  eq(boardFlowSelection({tab: 'concept', sel: '886042.ti', selName: '存储芯片'}), {
    kind: 'concept', code: '886042.TI', name: '存储芯片',
  }, '同花顺资金按原生板块代码读取')
  eq(boardFlowDate('20261106'), date, '认得来源交易日')
  eq(boardFlowDate('15:00'), null, '只有时间不补交易日')
  const fallback = {code: 'BK1042', snapTime: '2026-11-19 11:20:00', netInflow: 500}
  eq(boardFlowSeriesFrom([fallback], 'BK1042', date), {
    points: [], collectedAt: null, otherDate: '2026-11-19',
  }, '异日回退不作为同日证据')
  eq(boardFlowSeriesFrom([
    {snapTime: '2026-11-06 11:20:53', netInflow: 0},
    {snapTime: '2026-11-06 11:20:06', netInflow: 4},
    fallback,
    {code: 'BK9999', snapTime: '2026-11-06 11:21:00', netInflow: 7},
    {snapTime: '2026-11-06 11:22:00', netInflow: null},
    {snapTime: '2026-11-06 12:11:00', netInflow: 4},
    {snapTime: '2026-11-06 13:15:00', netInflow: -1},
  ], 'BK1042', date), {
    points: [{time: '11:20', value: 0}, {time: '13:15', value: -1}],
    collectedAt: '2026-11-06 13:15:00',
    otherDate: '2026-11-19',
  }, '同分钟以本交易日有效样本中最近一笔为准，保留真实零')
  eq(boardFlowSeriesFrom([
    {snapTime: '2026-11-20 10:28:00', netInflow: 400},
    {snapTime: '2026-11-23 10:28:30', netInflow: 0},
    {snapTime: '2026-11-23 10:29:07', netInflow: -10},
    {snapTime: '2026-11-20 10:29:00', netInflow: 300},
    {snapTime: '2026-11-24 09:20:00', netInflow: 55},
    {code: 'BK9999', snapTime: '2026-11-24 10:29:00', netInflow: 99},
  ], 'BK0545', null), {
    points: [{time: '10:28', value: 0}, {time: '10:29', value: -10}],
    collectedAt: '2026-11-23 10:29:07',
    otherDate: null,
  }, '价格日期不可用时以资金自己的最新有效采集日显示，跨日、时段外及他板数据不混入')
}

console.log(`fundflow model: ${n} 项通过`)
