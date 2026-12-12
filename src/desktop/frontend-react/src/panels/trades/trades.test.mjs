import assert from 'node:assert/strict'
import {EMPTY_FILTER, TRADES_LIMIT, UNITS, filterOf, recordPacket, rowsFrom, statsFrom, tradesKey} from './model.ts'
import {CLOSE_KIND_LABEL, closeText, profitPctText, profitText, statsCells, valuationLine} from './cells.ts'

// 以下本地时钟样例以交易所所在时区构造，不依赖运行测试的机器时区。
process.env.TZ = 'Asia/Shanghai'

// 运行：node --experimental-strip-types src/panels/trades/trades.test.mjs
// 交易记录：线上形状是「基础字段按 Go 字段名、行内价格/盈亏按驼峰」的混合体，两种都收；
// 未知留 null；估值覆盖不全时统计不冒充组合口径。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// —— Go 字段名（基础字段没有 json tag）：全字段取对 ——
{
  const [r] = rowsFrom([{
    ID: 12,
    StockCode: '600519', StockName: '贵州茅台', Direction: '买入',
    Price: 1650.5, Volume: 200, Amount: 330100, Fee: 5.2,
    TradingTime: '2026-11-10T09:31:05+08:00',
    Reason: '回踩 MA20 承接', Mindset: '不追高',
    StopLossPrice: 1580, TakeProfitPrice: 1800,
    closePrice: 1688.0, profitAmount: 7500, profitPercent: 2.27,
    closePriceKind: 'close', closePriceDate: '2026-11-10', closePriceSource: '腾讯',
    profitKnown: true,
  }])
  eq([r.id, r.code, r.name, r.direction], [12, '600519', '贵州茅台', '买入'], '身份与方向')
  eq([r.price, r.shares, r.amount, r.fee], [1650.5, 200, 330100, 5.2], '价格/数量/金额/费用')
  eq([r.stopLoss, r.takeProfit], [1580, 1800], '止损止盈')
  eq([r.close, r.closeKind, r.closeDate, r.closeSource], [1688, 'close', '2026-11-10', '腾讯'], '行内价格与性质')
  eq([r.profit, r.profitPct, r.profitKnown], [7500, 2.27, true], '盈亏')
  eq([r.reason, r.mindset], ['回踩 MA20 承接', '不追高'], '理由与心态')
  eq([r.time, r.rawTime], ['11-10 09:31', '2026-11-10 09:31'], '界面短时间与包内完整时间')
}

// —— 驼峰形状（行内扩展字段本来就是驼峰；有些消费者给全驼峰）：也收 ——
{
  const [r] = rowsFrom([{
    stockCode: '000001', stockName: '平安银行', direction: '卖出',
    price: 11.2, volume: 1000, amount: 11200,
    tradingTime: '2026-11-07T14:55:00+08:00',
    closePrice: 11.05, profitAmount: -150, profitPercent: -1.34, profitKnown: true,
  }])
  eq([r.code, r.name, r.direction, r.shares], ['000001', '平安银行', '卖出', 1000], '驼峰形状照收')
  eq(r.profit, -150, '负盈亏保留符号')
  eq(r.time, '11-07 14:55', '驼峰时间同样转短格式')
}

// —— 未估值/未知：null，不当 0；profitKnown=false 与「没有盈亏字段」分开 ——
{
  const [r] = rowsFrom([{StockCode: '300750', StockName: '宁德时代', Direction: '买入', Price: 200, Volume: 100, Amount: 20000}])
  eq([r.close, r.profit, r.profitPct], [null, null, null], '没有行内价格 → null')
  eq(r.profitKnown, true, '没给 profitKnown 时按已知（与 Go 零值一致）')

  const [k] = rowsFrom([{StockCode: '300750', StockName: '宁德时代', closePriceKind: 'trade', profitKnown: false, profitAmount: 0}])
  eq(k.profitKnown, false, 'profitKnown=false 照实记（trade 回退价）')
  eq(k.profit, 0, '值本身照留；展示层按 profitKnown 写「—」，0 只表示这个回退价算出的值')
}

// —— 没有代码也没有名称的行丢掉；空数组就是「确实没有记录」 ——
{
  eq(rowsFrom([{Price: 10, Volume: 100}]).length, 0, '既无代码也无名称 → 不算一条')
  eq(rowsFrom([]), [], '空列表 → 空行集')
}

// —— 时间解析不了：原样截，不编时间 ——
{
  const [r] = rowsFrom([{StockCode: '1', TradingTime: '坏时间字符串'}])
  eq([r.time, r.rawTime], ['坏时间字符串', '坏时间字符串'], '坏时间原样保留')
}

// —— 统计：覆盖不全时把 known 带出来，视图据此写「—」而不是 0 ——
{
  const s = statsFrom({
    totalBuyAmount: 1e5, totalSellAmount: 2e4, totalProfit: 8000, profitRate: 6.2,
    holdingsAmount: 5e4, currentValue: 5.4e4, stockCount: 2, realizedProfit: 3000, unrealizedProfit: 5000,
    totalFee: 12, costOfSoldShares: 2e4, todayBuyAmount: 0,
    valuation: {state: 'partial', unpricedCodes: ['600000'], unpricedCount: 1, currentValueKnown: false, totalProfitKnown: false, profitRateKnown: false},
  })
  eq([s.totalProfit, s.profitRate, s.stockCount], [8000, 6.2, 2], '数值照取')
  eq([s.currentValueKnown, s.profitRateKnown, s.valuationState], [false, false, 'partial'], '覆盖不全照实记')
  eq(statsFrom(null), null, '没有统计 → null（不从记录里凑一个）')
  const okState = statsFrom({valuation: {state: 'ok'}})
  eq([okState.currentValueKnown, okState.profitRateKnown], [true, true], '没有 known 字段时按可用（与 Go 零值一致）')
}

// —— 过滤参数：只认买入/卖出，其余当不过滤 ——
{
  const f = filterOf({keyword: '茅台', direction: '买入', start: '2026-11-01', end: '2026-11-11'})
  eq(f, {keyword: '茅台', direction: '买入', start: '2026-11-01', end: '2026-11-11'}, '四个过滤参数照收')
  eq(filterOf({direction: '全部'}).direction, '', '不认识的板块方向当不过滤')
  eq(filterOf(undefined), EMPTY_FILTER, '没有参数 → 空过滤')
  eq(tradesKey(f), 'trades:茅台|买入|2026-11-01|2026-11-11', '缓存键含全部过滤条件')
  eq(tradesKey(EMPTY_FILTER), 'trades:|||', '空过滤也是一个键')
}

// —— 单位：数量是股（Amount = Price × Volume），不是手 ——
eq(UNITS.volume, '股', 'volume 是股')
eq(UNITS.profit_pct, '百分数（3.5 表示 3.5%）', '盈亏率是百分数')
eq(TRADES_LIMIT, 20, '面板一次取 20 笔（与 Go 默认同档）')


// —— C11：profit_known 区分「真实盈亏为 0」与「盈亏未知」；close_kind 四种取值各有可见标签 ——
{
  const [zero] = rowsFrom([{StockCode: '600519', StockName: '贵州茅台', closePriceKind: 'close', closePrice: 1688, profitAmount: 0, profitPercent: 0, profitKnown: true}])
  const [unknown] = rowsFrom([{StockCode: '600519', StockName: '贵州茅台', closePriceKind: 'trade', closePrice: 1688, profitAmount: 0, profitPercent: 0, profitKnown: false}])
  eq([profitText(zero), profitPctText(zero)], ['0.00', '0.00%'], '真实 0 → 0.00 / 0.00%，不写成「—」')
  eq([profitText(unknown), profitPctText(unknown)], ['—', '—'], 'profit_known=false → 「—」，绝不渲染成 0.00')
  eq(recordPacket(zero).code, 'sh600519', '包里的代码按 C02 补交易所前缀')
  eq(recordPacket(zero).profit, 0, '快照照留真实 0')
  eq(recordPacket(zero).profit_known, true, '快照标 profit_known=true')
  eq(recordPacket(unknown).profit, 0, '快照照留源值 0（不是把它改成 null）')
  eq(recordPacket(unknown).profit_known, false, '快照标 profit_known=false，模型据此不把 0 当真实盈亏')

  const kinds = ['close', 'quote', 'snapshot', 'trade']
  const texts = kinds.map(kind => closeText(rowsFrom([{StockCode: '1', closePrice: 10.5, closePriceKind: kind}])[0]))
  eq(texts, ['10.50 收盘', '10.50 报价', '10.50 快照', '10.50 成交价'], 'close_kind 四种取值的标签各不相同')
  eq(Object.keys(CLOSE_KIND_LABEL).sort(), [...kinds].sort(), '标签覆盖 C11 的全部取值')
  eq(closeText(rowsFrom([{StockCode: '1', closePriceKind: 'close', closePrice: null}])[0]), '—', '没有行内价格 → —')
  eq(closeText(rowsFrom([{StockCode: '1', closePrice: 10.5}])[0]), '10.50', '性质未知时只写值，不猜')
  eq(recordPacket(rowsFrom([{StockCode: '1', closePrice: 10.5, closePriceKind: 'trade', closePriceDate: '2026-11-10', closePriceSource: 'recorded', profitKnown: false}])[0]).close_kind, 'trade', 'close_kind 逐字进快照')
}

// —— C11 估值：缺报价的持仓点名，统计条与估值来源行都不把缺的当 0 ——
{
  const s = statsFrom({
    totalProfit: 0, profitRate: 0, currentValue: 0, stockCount: 2,
    valuation: {
      state: 'partial', unpricedCodes: ['600000'], unpricedCount: 1,
      currentValueKnown: false, totalProfitKnown: false, profitRateKnown: false,
      errors: {600000: '无报价'},
    },
  })
  eq([s.unpricedCodes, s.unpricedCount, s.valuationErrors], [['600000'], 1, {600000: '无报价'}], '缺报价代码与原因照取')
  eq([s.currentValueKnown, s.totalProfitKnown, s.profitRateKnown], [false, false, false], '三项 known 分开记')
  const cells = statsCells(s)
  eq([cells[0].text, cells[1].text, cells[2].text], ['—', '—', '—'], '覆盖不全时合计/收益率/市值都写 —（真实值 0 不能被当成全组合口径）')
  assert.match(cells[0].hint, /1 只缺报价/, '浮动盈亏的提示写明缺几只')
  eq(valuationLine(s), '估值覆盖不全：1 只持仓缺报价（600000 无报价）；市值、合计盈亏与收益率只按已估值持仓计算', '估值来源行点名缺报价持仓与影响范围')

  const ok = statsFrom({totalProfit: 0, profitRate: 0, currentValue: 0, stockCount: 1, valuation: {state: 'ok', unpricedCodes: [], unpricedCount: 0}})
  eq(statsCells(ok)[0].text, '0.00', 'ok 且合计为 0 → 0.00（真实 0，不是未知）')
  eq(valuationLine(ok), '估值覆盖：全部持仓都有行情报价', 'ok 时的估值来源行')

  const none = statsFrom({valuation: {state: 'unavailable', unpricedCodes: ['600000', '000001'], unpricedCount: 2, totalProfitKnown: false, currentValueKnown: false, profitRateKnown: false}})
  eq(valuationLine(none), '估值不可用：2 只持仓都没有报价（600000、000001）；市值、合计盈亏与收益率只按已估值持仓计算', '全部缺报价时写「不可用」，代码逐只列出')
  eq(valuationLine(null), null, '没有统计 → 不编估值行')
  eq(statsCells(null).map(c => c.text), ['—', '—', '—', '—'], '没有统计 → 四格都是 —')
}

console.log(`trades: ${n} 条断言通过`)
