import assert from 'node:assert/strict'
import {test} from 'node:test'
import {boardRelationship, showBoardRelationship} from './relationship.ts'
import {projectBoardRank} from './rankPacket.ts'

test('BoardView defaults to details for Eastmoney funds fallback and restores relationship on recovery', () => {
  const packet = projectBoardRank({
    status: 'partial',
    provider: '东财',
    rows: [{code: 'BK1', name: '板块', main_net: 42}],
  })
  assert.equal(packet.data.status, 'partial')
  assert.deepEqual(packet.data.rows.map(({changePct, mainPct, mainNet}) => [changePct, mainPct, mainNet]), [[null, null, 42]])
  assert.equal(showBoardRelationship(undefined, packet.data.rows), false)
  assert.equal(showBoardRelationship(undefined, [{changePct: 0, mainPct: null}, {changePct: null, mainPct: 0}]), false)
  assert.equal(showBoardRelationship('relationship', packet.data.rows), true)
  assert.equal(showBoardRelationship('relation', packet.data.rows), true)

  const recovered = projectBoardRank({
    status: 'ok',
    rows: [{code: 'BK1', name: '板块', change_pct: 0, main_pct: 0}],
  })
  assert.equal(showBoardRelationship(undefined, recovered.data.rows), true)
  assert.equal(showBoardRelationship('table', recovered.data.rows), false)
  assert.equal(showBoardRelationship(undefined, []), true)
})
import {changeDistribution} from '../../views/distribution.ts'
test('relationship keeps zero, omits unknown coordinates, and never invents breadth', () => {
  const rows = [
    {code:'zero',name:'零',quote:{changePct:0,mainPct:0,upCount:0,downCount:0}},
    {code:'mixed',name:'混合',quote:{changePct:-2,mainPct:3,upCount:1,downCount:3}},
    {code:'unknown',name:'缺数量',quote:{changePct:2,mainPct:-3,upCount:null,downCount:3}},
    {code:'missing',name:'缺坐标',quote:{changePct:null,mainPct:2}},
    {code:'directory',name:'目录',quote:null},
    {code:'invalid',name:'无效',quote:{changePct:NaN,mainPct:2}},
  ]
  const r = boardRelationship(rows)
  assert.equal(r.omitted,3)
  assert.deepEqual(r.points.map(p => [p.id,p.x,p.y,p.count,p.share]), [
    ['zero',0,0,0,null], ['mixed',-2,3,4,0.25], ['unknown',2,-3,null,null]])
  assert.deepEqual(boardRelationship(rows.slice(1,2)).points.map(p=>p.id),['mixed'])
})
test('distribution conserves known members at interval edges and excludes unknowns', () => {
  const r = changeDistribution([-8,-7,-3,-0.1,0,0.1,3,7,8,null,NaN,Infinity])
  assert.deepEqual(r.bins,[1,1,2,1,2,1,1])
  assert.equal(r.known,9)
  assert.equal(r.missing,3)
  assert.equal(r.median,0)
  assert.equal(r.up+r.down+r.flat,r.known)
  assert.equal(changeDistribution([2,4]).median,3)
  assert.deepEqual(changeDistribution([null]).bins,[0,0,0,0,0,0,0])
  assert.equal(changeDistribution([null]).median,null)
})
