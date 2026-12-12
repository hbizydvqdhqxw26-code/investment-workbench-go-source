import assert from 'node:assert/strict'
import {firstPacketPending, markSnapshotBatch} from './snapshotBatch.ts'

// 运行：node --experimental-strip-types src/core/snapshotBatch.test.mjs
// 契约 T06 第 4 条：读回一次拿全；首包未到的格标「取数中」，真报错/真为空的格不许被标成取数中。

let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

const packet = over => ({
  source: 'live',
  projection: 'p',
  params: {code: 'sh600519'},
  as_of: null,
  fetched_at: null,
  status: 'unavailable',
  errors: {},
  note: null,
  data: null,
  ...over,
})

// 1. 首包未到：没数据、没报错、入参已解析
ok(firstPacketPending(packet({})), '没数据没报错、入参已解析 = 取数中')

// 2. 不算取数中：已取到、真报错、空白容器（入参为空）、未在取数
ok(!firstPacketPending(packet({data: {bars: []}, status: 'ok'})), '已取到（哪怕是空数组）不是取数中')
ok(!firstPacketPending(packet({errors: {kline: '超时'}, status: 'unavailable'})), '报错的不是取数中')
ok(!firstPacketPending(packet({params: {}})), '入参为空的（空白容器/解析不出标的）不是取数中')

// 3. 批量：每格一项，取数中的格 status 仍是 unavailable、note 写「取数中」，原本的说明留在 packet 里
const inputs = [
  {id: 'p1', type: 'dayk', packet: packet({note: '源没给出交易日，as_of 留空'})},
  {id: 'p2', type: 'minute', packet: packet({data: {bars: []}, status: 'ok', fetched_at: '2026-11-10 09:30'})},
  {id: 'p3', type: 'orderbook', packet: packet({errors: {ob: '超时'}, note: '取数失败'})},
]
const b = markSnapshotBatch(inputs)
eq(b.pending, ['p1'], '只有首包未到的格在 pending 里')
eq(b.panels.map(p => [p.id, p.status, p.note]), [
  ['p1', 'unavailable', '取数中'],
  ['p2', 'ok', null],
  ['p3', 'unavailable', '取数失败'],
], '每格的状态与说明')
eq(b.panels[0].packet.note, '源没给出交易日，as_of 留空', '组件原本的说明不丢，留在 packet.note')

// 4. 等过 waitMs 还没回来：说明写等值，不假装已经回来
const late = markSnapshotBatch(inputs, {waitedMs: 3000})
eq(late.panels[0].note, '取数中（等 3000ms 仍未回来）', '等满仍没回来时写清等值')
eq(late.pending, ['p1'], '等过之后 pending 照旧')

// 5. 空清单不报错
eq(markSnapshotBatch([]), {panels: [], pending: []}, '空清单')

console.log(`PASS core.snapshotBatch: ${n} 条断言全部通过`)
