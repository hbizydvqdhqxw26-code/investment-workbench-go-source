import test from 'node:test'
import assert from 'node:assert/strict'
import {createServer} from 'vite'

test('mock watchlist batch input follows the shared C02 code contract', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  try {
    const {mockBackend} = await server.ssrLoadModule('/src/core/mockBackend.ts')
    const result = await mockBackend.BatchAddToWatchlistGroup({codes: ['900901']})
    assert.deepEqual(result.newlyFollowed, ['sh900901'])
  } finally {
    await server.close()
  }
})
