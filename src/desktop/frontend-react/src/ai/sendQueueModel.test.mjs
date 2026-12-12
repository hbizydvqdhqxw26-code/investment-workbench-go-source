import assert from 'node:assert/strict'
import {queueLineLabel, queuePush, queueRemove, SEND_QUEUE_MAX, undoKeepOf} from './sendQueueModel.ts'

// 运行：node --experimental-strip-types src/ai/sendQueueModel.test.mjs
// 生成中的浅队列（R-WB-260）纯规则：上限、取走一条、撤销要保留到第几轮。
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

const item = (id) => ({id, text: `问 ${id}`, refs: [], at: '10:00:00'})

// 1. 入队与上限：到 5 条后明确报错，队列不动（不悄悄丢最老的）
let list = []
for (let i = 1; i <= SEND_QUEUE_MAX; i++) {
  const r = queuePush(list, item(`q${i}`))
  ok(r.ok, `第 ${i} 条应能入队`)
  list = r.list
}
eq(list.map(x => x.id), ['q1', 'q2', 'q3', 'q4', 'q5'], '按入队顺序排列')
const full = queuePush(list, item('q6'))
ok(!full.ok && full.error.includes('最多 5 条'), '满了要给原因')
eq(list.length, 5, '满了队列不变')
eq(queuePush([], item('a'), 1).ok, true, '上限可按参数给')
ok(!queuePush([item('a')], item('b'), 1).ok, '自定义上限同样拦')

// 2. 取走一条：按 id；不在队列里时原样返回
const rm = queueRemove(list, 'q3')
eq(rm.removed?.id, 'q3', '取走的是指定那条')
eq(rm.list.map(x => x.id), ['q1', 'q2', 'q4', 'q5'], '其余保持顺序')
const miss = queueRemove(rm.list, 'q3')
eq(miss.removed, null, '再取同一条已经没有')
eq(miss.list, rm.list, '未知 id 不改变队列')

// 3. 撤销保留轮数：最后一条用户消息 + 它之前有几条 AI 消息
eq(undoKeepOf([{role: 'user'}, {role: 'ai'}]), {index: 0, keep: 0}, '只有一轮：撤到第 0 轮')
eq(undoKeepOf([{role: 'user'}, {role: 'ai'}, {role: 'user'}, {role: 'ai'}]), {index: 2, keep: 1}, '两轮：保留第一轮')
// 批准计划后的续跑只带 AI 气泡：同一条用户消息后面可以有两轮（计划 + 续跑）
eq(undoKeepOf([{role: 'user'}, {role: 'ai'}, {role: 'ai'}]), {index: 0, keep: 0}, '续跑算同一问后面的轮次')
eq(undoKeepOf([{role: 'user'}, {role: 'ai'}, {role: 'ai'}, {role: 'user'}, {role: 'ai'}]), {index: 3, keep: 2}, '续跑计进保留轮数')
eq(undoKeepOf([{role: 'ai'}]), null, '没有用户消息时没有可撤销的一轮')
eq(undoKeepOf([{role: 'user'}]), null, '最后一条提问还没有回复时不撤')
eq(undoKeepOf([{role: 'user'}, {role: 'ai'}, {role: 'user'}]), null, '最后一条提问没有回复时不撤')

// 4. 队列行文案
ok(queueLineLabel(false).includes('结束后按顺序发送'), '等待出队文案')
ok(queueLineLabel(true).includes('已暂停'), '暂停文案')

console.log(`sendQueueModel: ${n} 项通过`)
