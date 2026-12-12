import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {join} from 'node:path'
import {researchDelivery} from './researchDelivery.ts'

test('未完成、非法包及其他工具不覆盖结果区', () => {
  const base = {id:'turn',type:'tool',name:'historical_snapshot',status:'running',result:'{}'}
  assert.equal(researchDelivery(base), null)
  assert.equal(researchDelivery({...base,status:'ok',result:'bad'}), null)
  assert.equal(researchDelivery({...base,status:'ok',name:'market_state'}), null)
})
test('真实工具交付无需正文或 done 事件，保留两端快照与查询模式', {skip: !process.env.RESEARCH_ACCEPTANCE_DIR}, () => {
  const result = readFileSync(join(process.env.RESEARCH_ACCEPTANCE_DIR, 'compare-0405.json'),'utf8').replace(/^\uFEFF/,'')
  const delivery = researchDelivery({id:'still-streaming',callId:'one',type:'tool',name:'historical_snapshot',status:'ok',result})
  assert.ok(delivery)
  assert.equal(delivery.query.date,'2026-11-04')
  assert.equal(delivery.query.to_date,'2026-11-05')
  assert.equal(delivery.query.time,'15:00:00')
  assert.equal(delivery.query.comparison_mode,'adjacent')
  assert.equal(delivery.document.blocks[0].rows[1].after,252)
  assert.equal(delivery.id,'still-streaming:one')
})
