import test from 'node:test'
import assert from 'node:assert/strict'
import {createServer} from 'vite'

test('dayk Eastmoney secid delegates quote codes without changing board guards', async () => {
  const server = await createServer({configFile: false, server: {middlewareMode: true, hmr: false}, appType: 'custom'})
  try {
    const {emSecid} = await server.ssrLoadModule('/src/panels/dayk/projection.ts')
    assert.equal(emSecid({code: '600519.SH'}), '1.600519')
    assert.equal(emSecid({code: '920001'}), '0.920001')
    assert.equal(emSecid({code: '00700.HK'}), '128.00700')
    assert.equal(emSecid({code: 'usAAPL'}), '')
    assert.equal(emSecid({code: 'bk0475', type: 'sector'}), '90.BK0475')
    assert.equal(emSecid({code: '881101.TI', type: 'sector'}), '')
  } finally {
    await server.close()
  }
})
