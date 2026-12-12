import assert from 'node:assert/strict'
import {fileURLToPath} from 'node:url'
import {createServer} from 'vite'

const root = fileURLToPath(new URL('../..', import.meta.url))
const server = await createServer({root, appType: 'custom', logLevel: 'silent', server: {middlewareMode: true, hmr: false}})
try {
  const {countTone} = await server.ssrLoadModule('/src/panels/breadth/BreadthView.tsx')
  const {heatTone} = await server.ssrLoadModule('/src/panels/sentiment/SentimentView.tsx')
  assert.equal(countTone({id: 'flat_count'}), 'text-muted', '平盘家数使用常态色')
  assert.equal(heatTone('dt_count'), 'text-muted', '跌停数使用常态色')
  assert.equal(countTone({id: 'up_count'}), 'text-fg', '上涨家数大字主读数归主墨（方向色留给变化量）')
  assert.equal(countTone({id: 'down_count'}), 'text-fg', '下跌家数大字主读数归主墨（方向色留给变化量）')
  assert.equal(heatTone('zt_count'), 'text-fg', '涨停数大字主读数归主墨（变化量载方向色）')
  assert.equal(heatTone('max_board'), 'text-fg', '最高板大字主读数归主墨（变化量载方向色）')
  assert.equal(heatTone('zb_count'), 'text-muted', '炸板继续使用常态色')
  console.log('PASS TradingView headline-vs-delta separation: big KPI counts stay neutral ink')
} finally {
  await server.close()
}
