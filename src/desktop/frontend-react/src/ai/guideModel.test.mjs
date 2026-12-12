// 对话空态引导的三档状态与文案（R-WB-194 现象 3）。
import assert from 'node:assert/strict'
import {guideOf, guideStateOf} from './guideModel.ts'

const base = {configs: 0, activeId: null, health: {}, activeModel: ''}

// 1. 一条连接都没有：卡在第 1 步，且这一步带跳到 AI 接入
const none = guideOf(base)
assert.equal(none.state, 'none')
assert.equal(none.primary, 0)
assert.equal(none.steps[0].jump, 'ai')
assert.equal(none.steps.length, 3)

// 2. 有连接、还没跑通：也是第 1 步，文案指向「测试连接」
const untested = guideOf({configs: 1, activeId: 7, health: {}, activeModel: 'deepseek-chat'})
assert.equal(guideStateOf({configs: 1, activeId: 7, health: {}, activeModel: 'x'}), 'untested')
assert.equal(untested.primary, 0)
assert.equal(untested.steps[0].jump, 'ai')
assert.ok(untested.steps[0].text.includes('测试连接'))

// 3. 连接有、模型名空：说清缺的是模型名，不是笼统「没测通」
const noModel = guideOf({configs: 1, activeId: 7, health: {}, activeModel: '  '})
assert.equal(noModel.state, 'untested')
assert.ok(noModel.steps[0].text.includes('模型名'))
assert.ok(noModel.title.includes('模型名'))

// 4. 最近一轮跑完过（ok）：不再高亮任何一步
const ready = guideOf({configs: 2, activeId: 7, health: {7: 'ok'}, activeModel: 'deepseek-chat'})
assert.equal(ready.state, 'ready')
assert.equal(ready.primary, null)

// 5. 失败过一轮（fail）不算通：仍是 untested
assert.equal(guideStateOf({configs: 1, activeId: 7, health: {7: 'fail'}, activeModel: 'x'}), 'untested')

// 6. 健康记录只认当前在用的那条连接：别的连接通不代表这条通
assert.equal(guideStateOf({configs: 2, activeId: 8, health: {7: 'ok'}, activeModel: 'x'}), 'untested')

// 7. 三档都没有「点会话开始」这种把次级列表当入口的说法
for (const v of [none, untested, ready]) {
  for (const s of v.steps) assert.ok(!s.text.includes('点会话开始'), s.text)
}

console.log('PASS guideModel: 7 组断言全部通过')
