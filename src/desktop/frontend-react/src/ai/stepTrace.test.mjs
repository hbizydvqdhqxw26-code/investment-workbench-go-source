import assert from 'node:assert/strict'
import {MAX_STEPS, agentHeadline, appendStep, ingestTrace, planStepsInTurn, stepFromEvent, stepLineOf, stripStepMarks, toolFetchOf, toolTraceOf, upsertFetch} from './stepTrace.ts'
import {fromWireMessage, toWireMessage} from './sessionModel.ts'

// 运行：node --experimental-strip-types src/ai/stepTrace.test.mjs
// R-WB-190 环节 4：step 事件与 reasoning 里的 [STEP] 行 → 一行实时状态。
// turnBridge.ts 的 handleStepEvent / handleReasoningStep 就是「取这行 → 写进消息」，
// 取行的纯逻辑全在这里（turnBridge 带运行时 import，node 单测直接 import 不到）。

// 1. step 事件：认 delta，也认 text；空串/缺字段不算状态
assert.equal(stepFromEvent({delta: '执行第 2 步：取涨跌家数'}), '执行第 2 步：取涨跌家数')
assert.equal(stepFromEvent({text: '委派子代理 research-readonly'}), '委派子代理 research-readonly', '旧后端发 text 也认')
assert.equal(stepFromEvent({delta: '  ', text: '兜底用 text'}), '兜底用 text', 'delta 是空白时看 text')
assert.equal(stepFromEvent({delta: '  执行第 3 步  '}), '执行第 3 步', '去掉首尾空白')
assert.equal(stepFromEvent({delta: ''}), null, '空串不是状态')
assert.equal(stepFromEvent({}), null, '没有字段不是状态')
assert.equal(stepFromEvent(null), null)
assert.equal(stepFromEvent(undefined), null)

// 2. reasoning 里的 [STEP] 行：取最新一条，去掉前缀
const reasoning = [
  '先看看画布上有什么。',
  '[STEP] 执行第 1 步：取大盘温度',
  '取到了，指数上涨。',
  '[STEP] 执行第 2 步：取涨跌家数',
].join('\n')
assert.equal(stepLineOf(reasoning), '执行第 2 步：取涨跌家数', '取最新一条 [STEP] 行并去前缀')
assert.equal(stepLineOf('没有标记的推理'), null, '没有 [STEP] 不编状态')
assert.equal(stepLineOf('[STEP]   '), null, '只有标记没有内容是空')
assert.equal(stepLineOf(''), null)
assert.equal(stepLineOf(null), null)
assert.equal(stepLineOf('[step]小写也认'), '小写也认', '大小写不敏感')
assert.equal(stepLineOf('  [STEP]   前面有空格  '), '前面有空格', '行首空白不影响')

// 3. 展示文本剥掉 [STEP] 前缀，内容保留
assert.equal(stripStepMarks('[STEP] 执行第 1 步\n普通推理'), '执行第 1 步\n普通推理')
assert.equal(stripStepMarks('[STEP]a\n[step]b'), 'a\nb', '逐行去前缀，大小写都去')
assert.equal(stripStepMarks('没有标记'), '没有标记', '没有标记原样返回')
assert.equal(stripStepMarks(null), '', '空值给空串')

// 4. 轨迹去重追加：同一行不重复记；超过上限丢最旧的
assert.deepEqual(appendStep(undefined, '第 1 步'), ['第 1 步'], '第一次追加')
assert.deepEqual(appendStep(['第 1 步'], '第 1 步'), ['第 1 步'], '同一行不重复')
assert.deepEqual(appendStep(['第 1 步'], ' 第 2 步 '), ['第 1 步', '第 2 步'], '新行去空白后追加')
assert.deepEqual(appendStep(['第 1 步'], ''), ['第 1 步'], '空行不追加')
let many = []
for (let i = 1; i <= MAX_STEPS + 5; i++) many = appendStep(many, `第 ${i} 步`)
assert.equal(many.length, MAX_STEPS, '轨迹有上限')
assert.equal(many[many.length - 1], `第 ${MAX_STEPS + 5} 步`, '留最新的')
assert.equal(many.includes('第 1 步'), false, '丢最旧的')

// 5. 工具事件的身份：字段原样带上，耗时 0 当没测到，不写成 0
const f = toolFetchOf({type: 'tool', name: ' wb_quotes ', status: 'ok', asOf: '2026-11-11 10:00:00', ms: 120, callId: 'c1', agentCallId: 'root', parent: ''})
assert.deepEqual(f, {name: 'wb_quotes', status: 'ok', asOf: '2026-11-11 10:00:00', ms: 120, callId: 'c1', agentCallId: 'root'}, '身份字段带上，空 parent 不写')
assert.equal(toolFetchOf({type: 'tool', name: '', status: 'ok'}), null, '没有工具名不是工具事件')
assert.equal(toolFetchOf({type: 'tool', name: 'wb_quotes', ms: 0}).ms, undefined, '耗时 0 当没测到')

// 6. 同一 callId 只占一行：后来的 ok 原位更新；不同 agentCallId 的同名调用分开算
let rows = upsertFetch(undefined, {name: 'wb_quotes', status: 'running', callId: 'c1', agentCallId: 'root'})
rows = upsertFetch(rows, {name: 'wb_quotes', status: 'ok', callId: 'c1', agentCallId: 'root', ms: 80, asOf: '2026-11-11 10:00:00'})
assert.equal(rows.length, 1, '同 callId 不刷第二行')
assert.deepEqual(rows[0], {name: 'wb_quotes', status: 'ok', ms: 80, asOf: '2026-11-11 10:00:00', callId: 'c1', agentCallId: 'root'}, '状态/耗时/时点取后来的值')
rows = upsertFetch(rows, {name: 'wb_quotes', status: 'running', callId: 'c1', agentCallId: 'root'})
assert.equal(rows[0].status, 'ok', '迟到的 running 不把 ok 盖回 running')
assert.equal(rows[0].ms, 80, '空耗时不清掉已测到的耗时')
rows = upsertFetch(rows, {name: 'wb_quotes', status: 'ok', callId: 'c1', agentCallId: 'task-A'})
assert.equal(rows.length, 2, '同 callId 不同 agentCallId 是另一行')
const legacy = upsertFetch([{name: 'wb_kline', status: 'ok'}], {name: 'wb_kline', status: 'ok'})
assert.equal(legacy.length, 2, '旧事件没有 callId：保持追加行为')

// 7. 主代理 + 2 个并行同名子代理：子代理各自成块、工具计数不混进主代理平铺行
const ev = (type, extra = {}) => ({type, ...extra})
let state = {}
// 主代理自己的工具：running → ok 合成一行
state = ingestTrace(state, ev('tool', {name: 'wb_market_overview', status: 'running', callId: 'm-1', agentCallId: 'root-run'}), 1000)
state = ingestTrace(state, ev('tool', {name: 'wb_market_overview', status: 'ok', asOf: '2026-11-11 10:00:00', ms: 60, callId: 'm-1', agentCallId: 'root-run'}), 1060)
// 两次委派：task 调用的 callId 就是子代理块的键，参数里带目标
state = ingestTrace(state, ev('tool', {name: 'task', status: 'running', callId: 'task-A', agentCallId: 'root-run', args: JSON.stringify({subagent_type: 'research-readonly', description: '查A'})}), 1100)
state = ingestTrace(state, ev('tool', {name: 'task', status: 'running', callId: 'task-B', agentCallId: 'root-run', args: JSON.stringify({subagent_type: 'research-readonly', description: '查B'})}), 1100)
// 子代理 A：阶段 + 同一 callId 的 running/ok + 回执
state = ingestTrace(state, ev('agent_step', {agent: 'research-readonly', agentCallId: 'task-A', parent: 'root-run', delta: '正在执行'}), 1200)
state = ingestTrace(state, ev('tool', {name: 'wb_quotes', status: 'running', callId: 'child-quote', agent: 'research-readonly', agentCallId: 'task-A', parent: 'root-run'}), 1250)
state = ingestTrace(state, ev('tool', {name: 'wb_quotes', status: 'ok', ms: 40, callId: 'child-quote', agent: 'research-readonly', agentCallId: 'task-A', parent: 'root-run'}), 1290)
state = ingestTrace(state, ev('agent_result', {agent: 'research-readonly', agentCallId: 'task-A', parent: 'root-run', text: 'A 的结论'}), 1800)
// 子代理 B：故意用同一个 callId（同名并行子代理的极端情况）
state = ingestTrace(state, ev('agent_step', {agent: 'research-readonly', agentCallId: 'task-B', parent: 'root-run', delta: '正在执行'}), 1210)
state = ingestTrace(state, ev('tool', {name: 'wb_quotes', status: 'running', callId: 'child-quote', agent: 'research-readonly', agentCallId: 'task-B', parent: 'root-run'}), 1260)
state = ingestTrace(state, ev('tool', {name: 'wb_quotes', status: 'ok', ms: 55, callId: 'child-quote', agent: 'research-readonly', agentCallId: 'task-B', parent: 'root-run'}), 1315)
state = ingestTrace(state, ev('agent_result', {agent: 'research-readonly', agentCallId: 'task-B', parent: 'root-run', text: 'B 的结论'}), 1900)

assert.equal(state.fetches.length, 3, '主代理平铺行只有自己的：概览 1 + 两次委派')
assert.deepEqual(state.fetches.map(x => x.name), ['wb_market_overview', 'task', 'task'], '子代理的工具不进主代理平铺行')
assert.equal(state.fetches[0].status, 'ok', '主代理同 callId 合成一行')
assert.equal(state.agents.length, 2, '两个并行同名子代理各自成块')
const [a, b] = state.agents
assert.equal(a.agentCallId, 'task-A')
assert.equal(b.agentCallId, 'task-B')
assert.equal(a.goal, '查A', '块头目标取 task 参数里的 description')
assert.equal(b.goal, '查B')
assert.equal(a.agent, 'research-readonly')
assert.equal(a.parent, 'root-run')
assert.equal(a.fetches.length, 1, 'A 的块里只有自己的工具调用')
assert.equal(b.fetches.length, 1, 'B 的块里只有自己的工具调用')
assert.equal(a.fetches[0].callId, 'child-quote')
assert.equal(b.fetches[0].callId, 'child-quote', '同名子代理故意用同一个 callId')
assert.equal(a.fetches[0].ms, 40)
assert.equal(b.fetches[0].ms, 55, '两个块的耗时各算各的')
assert.equal(a.status, 'done')
assert.equal(a.result, 'A 的结论')
assert.equal(b.result, 'B 的结论')
assert.equal(a.ms, 700, '块耗时 = 首次见到到回执')
assert.equal(b.ms, 800)
const headA = agentHeadline(a)
assert.match(headA, /research-readonly/)
assert.match(headA, /查A/)
assert.match(headA, /1 个工具/, '块头写工具数')
assert.match(headA, /完成/)
assert.match(headA, /700ms/, '块头写耗时')

// 不认识的类型原样返回（turnBridge 据此跳过 patch）
const same = ingestTrace(state, ev('delta', {text: '正文增量'}))
assert.equal(same, state, '非轨迹事件返回同一个对象')

// 8. 历史重放：库里的 agents/toolCalls 逐字段读回来与实时的一致
const msg = {id: 'm1', role: 'ai', time: '10:00', text: '答复', refs: [], status: 'done', fetches: state.fetches, agents: state.agents}
const wire = toWireMessage(msg)
assert.ok(wire.toolCalls && wire.timeline?.agents, '工具与子代理块都写进库')
const back = fromWireMessage(wire, 0)
assert.deepEqual(back.fetches, state.fetches, '工具行逐字段一致')
assert.deepEqual(back.agents, state.agents, '子代理块逐字段一致（含身份、目标、耗时、块内工具）')

// 9. 一轮的工具口径（R-WB-249）：结构化事件优先；没有事件时从步骤行认调用/返回，
//    同轮的两处显示都取这一份，不会一处说「调用过」另一处说「没有工具调用」。
assert.deepEqual(toolTraceOf(null), [], '没有数据就没有工具行')
assert.deepEqual(toolTraceOf({steps: ['执行步骤 1','整理上下文']}), [], '不是工具行就不算工具')

const fromEvent = toolTraceOf({
  fetches: [{name: 'wb_quotes', status: 'ok', asOf: '2026-11-11 10:05:00', ms: 128}],
  steps: ['🔧 调用工具：GetHolidayInfo({})'],
})
assert.equal(fromEvent.length, 1)
assert.equal(fromEvent[0].name, 'wb_quotes', '有结构化事件时以事件为准，不再拿步骤行重复计数')
assert.equal(fromEvent[0].from, 'event')
assert.equal(fromEvent[0].asOf, '2026-11-11 10:05:00', '事件行的时点带过来')
assert.equal(fromEvent[0].ms, 128)

const fromSteps = toolTraceOf({steps: [
  '🎯 规划模式启动，正在分析问题并制定执行计划',
  '🔧 调用工具：IsTradingDay({})',
  '🔧 调用工具：GetHolidayInfo({"date":"2026-11-11"})',
  '✅ IsTradingDay 返回结果（12字）',
  '🔧 调用工具：IsTradingDay({})',
]})
assert.deepEqual(fromSteps.map(x => x.name), ['IsTradingDay', 'GetHolidayInfo'], '同名同参的重复调用并成一行')
assert.equal(fromSteps[0].status, 'ok', '返回行把同名调用标成已返回')
assert.equal(fromSteps[1].status, '', '没有返回行的调用不编状态')
assert.ok(fromSteps.every(x => x.from === 'step'))

const onlyReturn = toolTraceOf({steps: ['✅ GetStockMinuteData 返回结果（300字）']})
assert.deepEqual(onlyReturn, [{name: 'GetStockMinuteData', status: 'ok', from: 'step'}], '只有返回没有调用也要留证据')

const twoCalls = toolTraceOf({steps: ['🔧 调用工具：GetHolidayInfo({"d":"1"})', '🔧 调用工具：GetHolidayInfo({"d":"2"})']})
assert.equal(twoCalls.length, 2, '参数不同的两次调用各占一行')

// 10. 计划轮识别：认得 Go 的「已生成 N 步执行计划」，正文和步骤行都看；认不出不编
assert.equal(planStepsInTurn({text: '📋 已生成 5 步执行计划，请在计划卡确认。'}), 5)
assert.equal(planStepsInTurn({steps: ['📋 已生成 3 步执行计划，请在下方计划卡确认后自动执行。']}), 3, '计划行在步骤轨迹里也认')
assert.equal(planStepsInTurn({text: '普通回答，没有计划'}), null, '没有计划行不编步数')
assert.equal(planStepsInTurn({text: '已生成 0 步执行计划'}), null, '0 步不算计划')
assert.equal(planStepsInTurn(null), null)

console.log('PASS stepTrace: step 事件、[STEP] 提取、剥前缀、轨迹去重、同 callId 合并与子代理分块、工具行同源、计划轮识别，全部通过')
