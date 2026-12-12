import assert from 'node:assert/strict'
import test from 'node:test'
import {createServer} from 'vite'

test('业务日 K 与标准样板共读原生周月线，保留合法负复权价格', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  const previousWindow = globalThis.window
  const releases = []
  try {
    const {feedStats, retainFeed} = await server.ssrLoadModule('/src/core/feed.ts')
    const {trading} = await server.ssrLoadModule('/src/core/trading.ts')
    const {feedKey, loadDayK, peekDayK} = await server.ssrLoadModule('/src/panels/dayk/projection.ts')
    const {peekKlineTemplate} = await server.ssrLoadModule('/src/panels/klineTemplate/projection.ts')
    const {sourceStudyAvailable} = await server.ssrLoadModule('/src/panels/klineTemplate/klineEngine.ts')
    trading.set({phase: 'continuous', source: 'inject'})
    const calls = []
    globalThis.window = {go: {main: {App: {
      async GetStockKLineWithFallback(...args) {
        calls.push(args)
        const [, , period, , adjustment] = args
        const adjustedHistory = period === '103' && adjustment === 'qfq' ? [
          {day: '2018-06-29', open: '-5.423', high: '19.788', low: '-5.423', close: '17.794'},
          {day: '2018-07-31', open: '-5.25', high: '-1.1', low: '-6.25', close: '-2.2'},
        ] : []
        return {
          source: 'tencent', adjustment, cached: true, provisional: true, fetchedAt: '2026-11-20 10:12:34',
          data: [
            ...adjustedHistory,
            {day: period === '102' ? '2026-11-13' : '2026-10-30', open: '100', high: '112', low: '99', close: '108', volume: '1500', volumeUnit: 'hands'},
            {day: '2026-11-20', open: '108', high: '118', low: '105', close: '111', volume: '1900', volumeUnit: 'hands'},
          ],
        }
      },
      async GetStockDailyKLineWithActivity() { assert.fail('周月不应调用日线接口') },
      async GetWatchQuotes() { calls.push('盘口'); assert.fail('周月末根不应合并盘口') },
    }}}}
    const symbol = {code: '300750.SZ', name: '宁德时代'}
    for (const [period, adjust] of [['102', 'none'], ['103', 'hfq'], ['103', 'qfq']]) {
      const key = feedKey(symbol.code, adjust, period)
      releases.push(retainFeed(key, () => loadDayK(symbol, period, adjust), () => 60000))
      releases.push(retainFeed(feedKey('sz300750', adjust, period), () => assert.fail('共享键不应重复取数'), () => 60000))
      await new Promise(resolve => setImmediate(resolve))

      const business = peekDayK(symbol.code, adjust, period)
      const template = peekKlineTemplate({code: 'sz300750'}, adjust, period)
      assert.equal(template.key, business.key)
      assert.equal(template.quality, 'ok', '周期/复权适用说明不是行情缺失')
      assert.equal(template.data.bars, business.data.bars)
      assert.equal(template.data.rows, business.data.sourceRows)
      assert.equal(template.data.source, 'tencent')
      assert.equal(template.data.adjust, adjust)
      assert.equal(template.data.klt, period)
      assert.equal(template.data.barOrigin, 'native')
      assert.equal(template.data.cached, true)
      assert.equal(template.data.provisional, true)
      assert.equal(template.data.bars.at(-1).volume, 1900)
      if (adjust === 'qfq') {
        const [first, second, third] = template.data.bars
        assert.equal(first.day, '2018-06-29')
        assert.equal(first.open, -5.42)
        assert.equal(first.amp, null, '首根负开盘价时振幅保持未知')
        assert.equal(second.close, -2.2)
        assert.equal(third.amp, null)
        assert.equal(third.openPct, null, '非正前收无法作为相对涨跌幅分母')
      }
      const guard = template.data.periodGuard
      for (const study of ['tdSignal', 'boxZ']) assert.equal(sourceStudyAvailable(study, guard), false)
      assert.equal(guard.wma5HeapValid, false)
      assert.equal(guard.fishTierValid, false)
      assert.equal(feedStats().find(feed => feed.key === key)?.users, 2)
    }
    assert.deepEqual(calls, [
      ['sz300750', '宁德时代', '102', 670, 'none'],
      ['sz300750', '宁德时代', '103', 670, 'hfq'],
      ['sz300750', '宁德时代', '103', 670, 'qfq'],
    ])
  } finally {
    releases.forEach(release => release())
    if (previousWindow === undefined) delete globalThis.window
    else globalThis.window = previousWindow
    await server.close()
  }
})

test('业务日 K 和超图保留负复权日线，未复权仍要求正价', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  const previousWindow = globalThis.window
  try {
    const {loadDayK} = await server.ssrLoadModule('/src/panels/dayk/projection.ts')
    const {loadKlineTemplate} = await server.ssrLoadModule('/src/panels/klineTemplate/projection.ts')
    globalThis.window = {go: {main: {App: {
      async GetStockDailyKLineWithActivity(_code, _name, _limit, adjustment) {
        return {
          source: 'tickflow', adjustment,
          data: [
            {day: '2018-06-28', open: '-4', high: '-2', low: '-5', close: '-3'},
            {day: '2018-06-29', open: '8', high: '11', low: '7', close: '10'},
          ],
        }
      },
    }}}}
    const symbol = {code: 'sz300750', name: '宁德时代'}
    for (const adjust of ['qfq', 'hfq', 'none']) {
      const expected = adjust === 'none' ? [10] : [-3, 10]
      const daily = (await loadDayK(symbol, '101', adjust)).data
      const template = (await loadKlineTemplate(symbol, '101', adjust)).data
      assert.deepEqual(daily.bars.map(bar => bar.close), expected, adjust)
      assert.deepEqual(template.bars.map(bar => bar.close), expected, adjust)
      assert.equal(daily.bars.at(-1).openPct, null, '负的前收不能作为相对涨跌幅分母')
    }
  } finally {
    if (previousWindow === undefined) delete globalThis.window
    else globalThis.window = previousWindow
    await server.close()
  }
})

test('业务日 K 与标准样板共读同一份 ETF 在线投影和来源状态', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  const previousWindow = globalThis.window
  let release
  try {
    const {retainFeed} = await server.ssrLoadModule('/src/core/feed.ts')
    const {feedKey, loadDayK, peekDayK} = await server.ssrLoadModule('/src/panels/dayk/projection.ts')
    const {peekKlineTemplate} = await server.ssrLoadModule('/src/panels/klineTemplate/projection.ts')
    const source = {
      source: 'fuyao', adjustment: 'qfq', cached: true, provisional: true,
      fetchedAt: '2026-11-20 10:12:34', note: '1 根日线缺成交额',
      data: [
        {day: '2026-11-19', open: '3.821', high: '3.833', low: '3.815', close: '3.828', volume: '945500', volumeUnit: 'shares', amount: '3610000'},
        {day: '2026-11-20', open: '3.826', high: '3.861', low: '3.806', close: '3.840', volume: '9671', volumeUnit: 'hands'},
      ],
    }
    const calls = []
    globalThis.window = {go: {main: {App: {
      async GetStockDailyKLineWithActivity(...args) { calls.push(args); return source },
      async GetStockKLineWithFallback() { assert.fail('日线不应回退到另一入口') },
      async GetWatchQuotes() { assert.fail('日线不应合并另一数据源的盘口') },
    }}}}
    const symbol = {code: '510300.SH', name: '沪深300ETF'}
    const key = feedKey(symbol.code, 'qfq', '101')
    release = retainFeed(key, () => loadDayK(symbol, '101'), () => 60000)
    await new Promise(resolve => setImmediate(resolve))

    assert.deepEqual(calls, [['sh510300', '沪深300ETF', 1000, 'qfq']])
    const daily = peekDayK('sh510300', 'qfq', '101')
    const template = peekKlineTemplate({code: 'sh510300'}, 'qfq', '101')
    assert.equal(template.key, daily.key)
    assert.equal(template.quality, 'partial')
    assert.equal(template.fetchedAt, source.fetchedAt)
    assert.equal(template.data.source, source.source)
    assert.equal(template.data.cached, true)
    assert.equal(template.data.provisional, true)
    assert.equal(template.data.std, daily.data.indicators)
    assert.equal(template.data.rows, daily.data.sourceRows)
    assert.equal(template.data.bars, daily.data.bars)
    assert.deepEqual(template.data.bars.map(bar => [bar.close, bar.volume, bar.amount, bar.turnover]), [
      [3.828, 9455, 3610000, null], [3.84, 9671, null, null],
    ])
    assert.equal(template.data.periodGuard.wma5HeapValid, true)
  } finally {
    release?.()
    if (previousWindow === undefined) delete globalThis.window
    else globalThis.window = previousWindow
    await server.close()
  }
})

test('日 K 预取见底时，首屏裁掉的历史仍可续页', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  const previousWindow = globalThis.window
  try {
    const {DAYS, loadDayK} = await server.ssrLoadModule('/src/panels/dayk/projection.ts')
    const start = Date.UTC(2024, 0, 2)
    const bars = Array.from({length: 600}, (_, i) => ({
      day: new Date(start + i * 86400000).toISOString().slice(0, 10),
      open: '100', high: '110', low: '98', close: '105',
    }))
    let history = bars
    globalThis.window = {go: {main: {App: {
      async GetStockDailyKLineWithActivity() {
        return {source: 'tickflow', adjustment: 'qfq', historyExhausted: true, data: history}
      },
    }}}}

    const symbol = {code: 'sh600519', name: '贵州茅台'}
    const cropped = (await loadDayK(symbol, '101')).data
    assert.equal(cropped.bars.length, DAYS)
    assert.equal(cropped.bars[0].day, bars[bars.length - DAYS].day)
    assert.equal(cropped.historyExhausted, false)

    history = bars.slice(-DAYS)
    const full = (await loadDayK(symbol, '101')).data
    assert.equal(full.bars[0].day, history[0].day)
    assert.equal(full.historyExhausted, true)
  } finally {
    if (previousWindow === undefined) delete globalThis.window
    else globalThis.window = previousWindow
    await server.close()
  }
})

test('日 K 与板块日 K 消费 Go 下发的 4 组原式并保留 250 根预热窗', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  const previousWindow = globalThis.window
  try {
    const {DAYS, loadDayK} = await server.ssrLoadModule('/src/panels/dayk/projection.ts')
    const {emptySourceIndicatorRow} = await server.ssrLoadModule('/src/core/sourceIndicatorTypes.ts')
    const start = Date.UTC(2023, 0, 2)
    const total = 700
    const bars = Array.from({length: total}, (_, i) => ({
      day: new Date(start + i * 86400000).toISOString().slice(0, 10),
      open: '100', high: '110', low: '98', close: '105',
    }))
    const sourceIndicators = bars.map((_, i) => ({
      ...emptySourceIndicatorRow(),
      heapWma5: +(1 + i / 1000).toFixed(2),
      heapStatus: 'ok',
      isYellow: i % 2 === 0,
      tdText: i % 2 === 0 ? '顶·黄K' : '—',
      marks: i === total - 1 ? ['◆共振'] : [],
    }))
    const sectorCalls = []
    globalThis.window = {go: {main: {App: {
      async GetStockDailyKLineWithActivity() {
        return {
          source: 'tickflow', adjustment: 'qfq', providerQfq: true,
          providerQfqSince: bars[0].day, providerQfqThrough: bars.at(-1).day,
          data: bars, sourceIndicators,
        }
      },
      async GetStockKLineWithFallback(...args) {
        sectorCalls.push(args)
        return {
          source: 'eastmoney', adjustment: 'none',
          data: bars, sourceIndicators,
        }
      },
    }}}}

    const stock = (await loadDayK({code: 'sz300750', name: '宁德时代'}, '101', 'qfq')).data
    assert.equal(stock.bars.length, DAYS)
    assert.equal(stock.sourceRows.length, DAYS)
    assert.equal(stock.sourceRows[0].heapWma5, sourceIndicators[total - DAYS].heapWma5)
    assert.deepEqual(stock.sourceRows.at(-1).marks, ['◆共振'])

    const sector = (await loadDayK({code: 'BK1042', name: '电池', type: 'sector'}, '101')).data
    assert.equal(sectorCalls.length, 1)
    assert.equal(sectorCalls[0][0], '90.BK1042')
    assert.equal(sectorCalls[0][3], 1000, '板块日 K 须带预热窗请求 1000 根而非 420 根')
    assert.equal(sectorCalls[0][4], 'none')
    assert.equal(sector.periodGuard.priceBasis, 'board')
    assert.equal(sector.sourceRows.length, DAYS)
    assert.equal(sector.sourceRows[0].isYellow, sourceIndicators[total - DAYS].isYellow)
  } finally {
    if (previousWindow === undefined) delete globalThis.window
    else globalThis.window = previousWindow
    await server.close()
  }
})
