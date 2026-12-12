import assert from 'node:assert/strict'
import {stageAnchorId, stageDirectory, stageSegments} from './stageModel.ts'

// 运行：node --experimental-strip-types src/ai/stageModel.test.mjs
// 结构化阶段（R-WB-264）的纯规则：正文按 at 切段、目录跨消息收集、锚点 id 唯一。
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 1. 没有阶段：整段正文就是一段导语，界面行为与旧版一致
eq(stageSegments('涨停 42 家', undefined), [{stage: null, text: '涨停 42 家'}], '没有阶段时正文原样一段')
eq(stageSegments('', []), [{stage: null, text: ''}], '空正文 + 空阶段也是空导语一段')

// 2. 一处标记：at 之前的正文留在导语里，之后的正文跟在该阶段分隔线后面
const s1 = {seq: 1, title: '核对板块广度', at: 4}
eq(stageSegments('甲乙丙丁戊己', [s1]), [
  {stage: null, text: '甲乙丙丁'},
  {stage: s1, text: '戊己'},
], '按 at 切开：导语 + 阶段段')

// 3. 标记先到、正文后到：at=0 时导语为空，整段正文属于该阶段
eq(stageSegments('', [{seq: 1, title: '开始', at: 0}]), [
  {stage: null, text: ''},
  {stage: {seq: 1, title: '开始', at: 0}, text: ''},
], 'at=0：导语为空，阶段段为空（等待正文）')
eq(stageSegments('正文', [{seq: 1, title: '开始', at: 0}]), [
  {stage: null, text: ''},
  {stage: {seq: 1, title: '开始', at: 0}, text: '正文'},
], 'at=0：整段正文落在阶段里')

// 4. 多处标记：导语 + 每阶段一段，顺序与标记顺序一致
const a = {seq: 1, title: 'A', at: 2}
const b = {seq: 2, title: 'B', at: 5}
eq(stageSegments('0123456789', [a, b]), [
  {stage: null, text: '01'},
  {stage: a, text: '234'},
  {stage: b, text: '56789'},
], '两处标记切成三段')

// 5. 防御：at 越界、缺失、倒退都不越出本条消息，也不把正文丢给错误的阶段
eq(stageSegments('短文本', [{seq: 1, title: 'A', at: 99}]), [
  {stage: null, text: '短文本'},
  {stage: {seq: 1, title: 'A', at: 99}, text: ''},
], 'at 超过正文长度时夹到末尾')
eq(stageSegments('abcdef', [{seq: 1, title: 'A'}]), [
  {stage: null, text: ''},
  {stage: {seq: 1, title: 'A'}, text: 'abcdef'},
], 'at 缺失按上一处切点：整段正文归该阶段（不知道切点时不猜位置）')
eq(stageSegments('abcdef', [{seq: 1, title: 'A', at: 4}, {seq: 2, title: 'B', at: 2}]), [
  {stage: null, text: 'abcd'},
  {stage: {seq: 1, title: 'A', at: 4}, text: ''},
  {stage: {seq: 2, title: 'B', at: 2}, text: 'ef'},
], 'at 倒退按上一处切点，不重复切同一段正文')
eq(stageSegments('abcdef', [{seq: 1, title: 'A', at: NaN}, {seq: 2, title: 'B', at: Infinity}]), [
  {stage: null, text: ''},
  {stage: {seq: 1, title: 'A', at: NaN}, text: ''},
  {stage: {seq: 2, title: 'B', at: Infinity}, text: 'abcdef'},
], '非有限 at 按上一处切点处理')

// 6. 目录：跨消息按顺序收集；没有阶段的消息不出现
const messages = [
  {id: 's0', role: 'user', time: '09:00', text: '复盘', refs: []},
  {id: 's1', role: 'ai', time: '09:01', text: '……', refs: [], stages: [
    {seq: 1, title: '核对板块广度', summary: '先看涨停家数', at: 0},
    {seq: 2, title: '整理证据', at: 12},
  ]},
  {id: 's2', role: 'ai', time: '09:05', text: '……', refs: [], stages: [{seq: 3, title: '写入判断', at: 3}]},
  {id: 's3', role: 'ai', time: '09:09', text: '没有阶段的回复', refs: []},
]
eq(stageDirectory(messages), [
  {msgId: 's1', index: 0, seq: 1, title: '核对板块广度', summary: '先看涨停家数'},
  {msgId: 's1', index: 1, seq: 2, title: '整理证据'},
  {msgId: 's2', index: 0, seq: 3, title: '写入判断'},
], '目录按消息顺序与阶段顺序收集，summary 只在有时带上')
eq(stageDirectory([]), [], '空会话没有目录')
eq(stageDirectory(null), [], 'null 当没有消息，不报错')
eq(stageDirectory([{id: 'u', role: 'user', time: '09:00', text: '问', refs: [], stages: [{seq: 1, title: '用户不会有阶段'}]}]).length, 1,
  '目录只看消息上的 stages 字段（用户消息实际不带）')

// 7. 锚点 id：同一条消息的不同阶段互不相同，跨消息也不撞
ok(stageAnchorId('s1', 0) !== stageAnchorId('s1', 1), '同一消息的两个阶段锚点不同')
ok(stageAnchorId('s1', 0) !== stageAnchorId('s2', 0), '不同消息的锚点不同')
eq(stageAnchorId('m3', 4), 'stage-m3-4', '锚点 id 形状固定（测试与目录共用）')

console.log(`PASS stageModel: ${n} 条断言全部通过`)
