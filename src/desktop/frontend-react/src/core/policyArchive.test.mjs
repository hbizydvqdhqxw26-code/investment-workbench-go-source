import test from 'node:test'
import assert from 'node:assert/strict'
import {policyQuery, policyPacket, policyQuestion, policyLink} from './policyArchive.ts'
import {marketDateParam} from '../lib/format.ts'

test('跨本机日期边界仍按上海日期查询，用户所选历史日期不改写', () => {
  const now = new Date('2026-11-13T23:15:00-05:00')
  assert.equal(marketDateParam(undefined, now), '2026-11-14')
  assert.equal(marketDateParam('2026-11-03', now), '2026-11-03')
  const q = policyQuery({}, now)
  assert.equal(q.start_date, '2026-11-01')
  assert.equal(q.end_date, '2026-11-14')
  assert.equal(policyQuery({policyKeyword:'储能_%',policySource:'国家发展和改革委员会',policyCursor:'x'},now).keyword,'储能_%')
})
test('政策真实空与不可用分开；不接受其他能力回包', () => {
  const empty = {projection:'policy_news_archive',status:'empty',data:{process:[],current_state:{total_matches:0}}}
  assert.equal(policyPacket(JSON.stringify(empty)).data.current_state.total_matches,0)
  assert.equal(policyPacket(JSON.stringify({...empty,status:'unavailable',data:null})).data,null)
  assert.throws(()=>policyPacket(JSON.stringify({...empty,projection:'market_state'})))
  assert.throws(()=>policyPacket(JSON.stringify({...empty,data:null})))
})
test('问题携带归档身份与材料边界，原文链接只接受网页协议', () => {
  const row={id:7,date:'2026-11-13',source:'国务院',title:'政策标题',url:'https://www.gov.cn/',fetched_at:'2026-11-14 10:00:00'}
  assert.match(policyQuestion(row),/2026-11-13，国务院/)
  assert.match(policyQuestion(row),/不能据此声称已经读过正文/)
  assert.equal(policyLink(row.url),row.url)
  assert.equal(policyLink('javascript:alert(1)'),null)
})
