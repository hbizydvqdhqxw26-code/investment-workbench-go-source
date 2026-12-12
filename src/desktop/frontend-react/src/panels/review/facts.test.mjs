import test from 'node:test'
import assert from 'node:assert/strict'
import {reviewFacts,parseReviewContext} from './facts.ts'
const context = {kind:'daily',date:'2026-11-13',evidenceDate:'2026-11-13',asOf:'2026-11-13',digest:'known',notes:[],packets:{
  pool_snapshot:{status:'partial',as_of:'2026-11-13',data:{current_state:{counts:{zt:37,zb:0,dt:null,seal_rate:100},ladder:[{boards:1,count:30}]}}},
  historical_snapshot:{status:'unavailable',errors:{date:'该日没有冻结快照'},data:null},
}}
test('真实零与未知分开，归档缺失不回退最新行情',()=>{
  const f=reviewFacts(context)
  assert.deepEqual(f.counts.map(x=>x.value),[37,0,null,null])
  assert.ok(f.breadth.every(x=>x.value===null))
  assert.ok(f.bins.every(x=>x.value===null))
  assert.equal(f.sources[1].notes[0],'该日没有冻结快照')
  assert.equal(f.sealRate,100)
})
test('存储读回必须匹配报告日期和类型',()=>{
  assert.deepEqual(parseReviewContext(JSON.stringify(context),'daily','2026-11-13'),context)
  assert.equal(parseReviewContext(JSON.stringify(context),'daily','2026-11-12'),null)
  assert.equal(parseReviewContext(JSON.stringify(context),'strategy','2026-11-13'),null)
  assert.equal(parseReviewContext('broken','daily','2026-11-13'),null)
})
test('历史样本取后端既有统计，不重算口径',()=>{
  const p=structuredClone(context)
  p.packets.historical_snapshot={status:'partial',data:{metrics:{
    advance_decline_flat_counts:{value:{up:4525,down:771,flat:126},coverage:{covered_symbols:5422,missing_symbols:149}},
    median_return_pct:{value:1.845},covered_amount_yuan:{value:2051893001956},return_bin_counts:{value:{le_neg7:31,flat:126,ge7:650}}
  }}}
  const f=reviewFacts(p)
  assert.deepEqual(f.breadth.map(x=>x.value),[4525,126,771])
  assert.equal(f.median,1.845)
  assert.equal(f.amount,2051893001956)
  assert.equal(f.missing,149)
  assert.equal(f.bins.at(-1).value,650)
})
