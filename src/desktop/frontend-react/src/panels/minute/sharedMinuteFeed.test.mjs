import assert from 'node:assert/strict'
import test from 'node:test'
import {createServer} from 'vite'

test('沪深北分时保留实际来源和旧图日期，板块和海外沿既有入口', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  const previousWindow = globalThis.window
  const calls = []
  try {
    await server.ssrLoadModule('/src/panels/minute/index.ts')
    await server.ssrLoadModule('/src/panels/dayk/index.ts')
    await server.ssrLoadModule('/src/panels/fundflow/index.ts')
    await server.ssrLoadModule('/src/commands/stage.ts')
    const {execute} = await server.ssrLoadModule('/src/core/commands.ts')
    const {stage} = await server.ssrLoadModule('/src/core/stage.ts')
    const {feedKey, loadMinute} = await server.ssrLoadModule('/src/panels/minute/projection.ts')
    const {loadDayK} = await server.ssrLoadModule('/src/panels/dayk/projection.ts')
    const {loadSeries} = await server.ssrLoadModule('/src/panels/fundflow/projection.ts')
    globalThis.window = {innerWidth: 1440, innerHeight: 900, go: {main: {App: {
      async GetMinuteSparks([code]) {
        calls.push(code)
        const fetched_at = '2026-11-23 10:01:02'
        const point = {time: '15:00', price: 10, volume: 0}
        const item = {code: code.toLowerCase(), date: '2026-11-20', pre_close: 9, points: [point], provider: '腾讯'}
        if (code === 'sz000001') {
          return {items: [{...item, points: [{...point, volume: null}], provider: 'eastmoney',
            stale: true, fetched_at: '2026-11-20 15:01:00'}], retry_error: '本轮行情未到', fetched_at}
        }
        if (code === 'bj899050') return {items: [{...item, points: []}], fetched_at}
        if (code === 'sh000001') return {items: [{...item, provider: 'TickFlow'}], fetched_at}
        if (code === '881121.TI' || code === '886042.TI') return {items: [{...item, pre_close: 9.003, provider: '同花顺'}], fetched_at}
        if (code === 'BK1136') return {items: [{...item, code: 'BK1136', points: [{...point, volume: null}], provider: '东财'}], fetched_at}
        if (code === 'sh600001') return {items: [], errors: {SH600001: '来源超时'}, fetched_at}
        return {items: [item], fetched_at}
      },
      async GetGlobalIndexTrend() {
        assert.fail('BK 板块分时应走共享 GetMinuteSparks，不再走 GetGlobalIndexTrend 旁路')
      },
      async GetBoardContext() {
        assert.fail('BK 板块分时不得回退到整包 GetBoardContext')
      },
      async GetStockDailyKLineWithActivity(code, _name, _limit, adjust) {
        calls.push([code, adjust])
        return {source: 'fuyao', adjustment: 'none',
          data: [{day: '2026-11-19', open: '9.020', close: '9.003', high: '10.001', low: '9.001'}]}
      },
      async GetStockEastMoneyKLine() { assert.fail('原生板块日线不能进东财接口') },
      async GetBKFundFlowListByDate(code, date) {
        calls.push(['flow', code, date])
        return [{snapTime: `${date} 13:05:00`, netInflow: -1000000}]
      },
      async GetTdxMinuteTimeData(code) {
        assert.equal(code, 'hk00700')
        calls.push(code)
        return {date: '2026-11-20', preClose: 9, items: [{time: '10:00', price: 10, vol: 0}]}
      },
    }}}}

    assert.equal(feedKey('510300.SH'), feedKey('sh510300'))
    const etf = await loadMinute({code: '510300.SH'})
    assert.equal(etf.data.source, 'tencent')
    assert.equal(etf.data.points[0].volume, 0)
    const stale = await loadMinute({code: 'sz000001'})
    assert.equal(stale.data.source, 'eastmoney')
    assert.equal(stale.data.points[0].volume, null)
    assert.equal(stale.asOf, '2026-11-20 15:00')
    assert.equal(stale.fetchedAt, '2026-11-20 15:01:00')
    assert.equal(stale.stale, true)
    assert.equal(stale.retryError, '本轮行情未到')
    const board = await loadMinute({code: 'bk1136', type: 'sector'})
    assert.equal(board.asOf, '2026-11-20 15:00')
    assert.equal(board.data.source, 'eastmoney')
    assert.deepEqual((await loadMinute({code: 'bj899050'})).data.points, [])
    const index = await loadMinute({code: 'sh000001'})
    assert.equal(index.data.source, 'tickflow')
    assert.equal(index.data.volumeUnit, 'hands')
    assert.equal(feedKey(' 881121.ti '), feedKey('881121.TI'))
    const opened = await execute('board.openContext', {bk: ' 881121.ti ', name: '行业样本', kind: 'industry'}, 'user')
    assert.equal(opened.ok, true, JSON.stringify(opened))
    const panels = Object.values(stage.get().panels)
    assert.deepEqual(panels.map(panel => [panel.type, panel.params?.sel ?? panel.symbol?.code]),
      [['minute', '881121.TI'], ['dayk', '881121.TI'], ['fundflow', '881121.TI']])
    const daily = await loadDayK(panels[1].symbol)
    assert.equal(daily.data.bars[0].close, 9.003)
    const funds = await loadSeries(panels[2].params.tab, panels[2].params.sel, '2026-11-20')
    assert.equal(funds.data.points[0].value, -1000000)
    assert.equal(funds.asOf, null)
    for (const sym of [panels[0].symbol, {code: '886042.TI', type: 'sector'}]) {
      const native = await loadMinute(sym)
      assert.equal(native.data.source, 'ths')
      assert.equal(native.data.preClose, daily.data.bars[0].close)
      assert.equal(native.asOf, '2026-11-20 15:00')
      assert.equal(native.data.showAvg, false)
      assert.equal(native.data.volumeUnit, 'unknown')
      assert.equal(native.data.points[0].volume, null)
    }
    await assert.rejects(loadMinute({code: 'sh600001'}), /来源超时/)
    assert.equal((await loadMinute({code: 'hk00700'})).data.source, 'tdx')
    assert.deepEqual(calls, ['sh510300', 'sz000001', 'BK1136', 'bj899050', 'sh000001', ['881121.TI', 'none'], ['flow', '881121.TI', '2026-11-20'],
      '881121.TI', '886042.TI', 'sh600001', 'hk00700'])
  } finally {
    if (previousWindow === undefined) delete globalThis.window
    else globalThis.window = previousWindow
    await server.close()
  }
})

test('真实分时回放继续使用同一入口，未收录的板块保留缺失', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  const previousWindow = globalThis.window
  try {
    delete globalThis.window
    const {setWorkbenchBackend} = await server.ssrLoadModule('/src/core/backend.ts')
    const {mockBackend} = await server.ssrLoadModule('/src/core/mockBackend.ts')
    const {replayMinuteBackend} = await server.ssrLoadModule('/src/pages/sampleMarketArchive/replay.ts')
    const {loadMinute} = await server.ssrLoadModule('/src/panels/minute/projection.ts')
    setWorkbenchBackend(replayMinuteBackend(mockBackend))
    const stock = await loadMinute({code: 'sz300308'})
    assert.equal(stock.data.source, 'tencent')
    assert.equal(stock.data.date, '2026-10-16')
    assert.equal(stock.fetchedAt, '2026-10-16 16:33:22')
    assert.equal(stock.data.points[0].volume, 5040)
    await assert.rejects(loadMinute({code: 'BK1136', type: 'sector'}), /没有取到 BK1136 的分时数据/)
    await assert.rejects(loadMinute({code: '881121.TI', type: 'sector'}), /没有取到 881121\.TI 的分时数据/)
  } finally {
    if (previousWindow !== undefined) globalThis.window = previousWindow
    await server.close()
  }
})
