import test from 'node:test'
import assert from 'node:assert/strict'
import {createServer} from 'vite'

test('superchart catalog search uses the shared quote-code contract', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  const previousWindow = globalThis.window
  try {
    globalThis.window = {go: {main: {App: {
      async GetStockList(query) {
        assert.equal(query, '跨市场')
        return [
          {ts_code: '00700.HK', symbol: '00700', name: '腾讯控股'},
          {ts_code: 'AAPL.US', symbol: 'AAPL', name: 'Apple'},
          {ts_code: '920001', symbol: '920001', name: '北交样本'},
        ]
      },
    }}}}
    const {searchSuperchartSymbols} = await server.ssrLoadModule('/src/panels/superchartShowroom/marketSearch.ts')
    const rows = await searchSuperchartSymbols('跨市场')
    assert.deepEqual(rows.map(row => row.code), ['hk00700', 'gb_aapl', 'bj920001'])
  } finally {
    if (previousWindow === undefined) delete globalThis.window
    else globalThis.window = previousWindow
    await server.close()
  }
})
