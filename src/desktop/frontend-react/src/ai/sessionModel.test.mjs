import assert from 'node:assert/strict'
import {
  TIMELINE_V,
  defaultTitle,
  fromWireMessage,
  fromWireMessages,
  listTitle,
  localStamp,
  msText,
  newSessionId,
  persistAction,
  sessionFileName,
  sessionOpenChanges,
  shortSessionId,
  statusText,
  toWireMessage,
  toWireMessages,
  turnSessionId,
  undoEmptiedRow,
} from './sessionModel.ts'
import {planBadgeOf, stepStatusOf} from './planGateModel.ts'
import {finishToolTrace} from './stepTrace.ts'

// 运行：node --experimental-strip-types src/ai/sessionModel.test.mjs
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 1. 一段对话一个 id：同连接连续发不变；换连接要另起；还没有会话时返回空串（由调用方 mint）
eq(turnSessionId('chatabc1', null, 3), 'chatabc1', '第一句沿用当前会话 id')
eq(turnSessionId('chatabc1', {id: 'chatabc1', config: 3}, 3), 'chatabc1', '同话题连发，id 不变')
eq(turnSessionId('chatabc1', {id: 'chatabc1', config: 3}, 4), '', '换了模型连接要另起会话')
eq(turnSessionId('', null, 3), '', '还没有会话 id 时返回空串')

// 2. 新会话 id 与旧的不同（时间戳 + 序号，同一毫秒内也不重复）
const a = newSessionId(1731100000000, 1)
const b = newSessionId(1731100000000, 2)
const c = newSessionId(1731100001000, 1)
ok(a !== b, '同一毫秒内序号不同 → id 不同')
ok(a !== c, '不同毫秒 → id 不同')
ok(/^chat[0-9a-z]+$/.test(a), 'id 只由字母数字组成（raw 文件名不用转义）')

// 3. raw 文件名规则与 Go 的 chatRawFileName 一致：前 12 个安全字符 + 整串 sha256 前 6 位
eq(shortSessionId('chatabc123xyz'), 'chatabc123xy', '短 id 取前 12 个字符')
eq(shortSessionId('a/b:c d'), 'abcd', '非安全字符被跳过')
eq(sessionFileName('chatabc123xyz', '0123456789abcdef'), 'sidebar_chatabc123xy_012345.md', '文件名 sidebar_<短id>_<sha6>.md')
ok(!sessionFileName('chat1', 'ffeeddccbbaa').includes(' '), '文件名里不留空白')
eq(shortSessionId('中文会话', 'abcdef0123456789'), 'abcdef012345', '一个安全字符都没有时用 sha256 前 12 位')

// 3b. 时间戳统一为上海时区（不随本机时区漂移）
const d = new Date('2026-11-09T08:05:07+08:00')
eq(localStamp(d), '2026-11-09 08:05:07', '时间戳统一为上海时区，秒补零')
eq(localStamp(new Date('2026-01-01T00:00:00+08:00')), '2026-01-01 00:00:00', '凌晨补零')
eq(localStamp(new Date('2026-11-26T10:05:29-05:00')), '2026-11-26 23:05:29', '美东时间换算为上海时间')

// 4. 默认标题：压成一行、取前 18 个字；用户当时问什么就留什么
eq(defaultTitle('  宁德时代   今天为什么放量？  '), '宁德时代 今天为什么放量？', '空白压成一个空格')
eq(defaultTitle('一'.repeat(30)), '一'.repeat(18), '超过 18 个字截断')
eq(defaultTitle('看下自选'), '看下自选', '短标题原样')
eq(defaultTitle('   '), '', '只有空白就是没有标题，不编')
eq(defaultTitle('一'.repeat(30), 12), '一'.repeat(12), '长度可传（卡面 12–20 字）')

// 5. 界面消息 → 库 → 界面：内容 / 推理 / 工具 / 耗时 / 引用 都不丢
const msg = {
  id: 'm1',
  role: 'ai',
  time: '08:12',
  sentAt: '2026-11-09T08:12:03.000Z',
  text: '涨停 42 家，最高 6 板。',
  reasoning: '先看池子快照，再对涨停家数。',
  refs: [{key: 'p1', title: '涨停池', asOf: '15:00:00', asOfDate: '2026-11-08', fetchedAt: '15:01:02', snapshot: {rows: [1, 2]}}],
  status: 'done',
  fetches: [
    {name: 'wb_pool_snapshot', status: 'ok', asOf: '2026-11-08', ms: 412},
    {name: 'wb_market_overview', status: 'empty'},
  ],
  timing: {startedAt: '2026-11-09T08:12:03.000Z', firstTokenMs: 820, totalMs: 5240},
}
const wire = toWireMessage(msg)
eq(wire.role, 'assistant', 'AI 消息写成 assistant')
eq(wire.content, msg.text, '正文原样')
eq(wire.reasoning, msg.reasoning, '思维链一起存（卡面判据 4）')
eq(wire.time, '2026-11-09T08:12:03.000Z', '存完整时间，不只是 HH:MM')
eq(wire.toolCalls.length, 2, '工具明细逐条存')
eq(wire.toolCalls[0].ms, 412, '每个工具的耗时留着')
eq(wire.timeline.v, TIMELINE_V, 'timeline 带版本号')
eq(wire.timeline.timing.totalMs, 5240, '整轮耗时进 timeline')

const back = fromWireMessage(wire, 3)
eq(back.id, 's3', '载入 id 由序号生成（同一份数据每次一样）')
eq(back.role, 'ai', '角色还原')
eq(back.text, msg.text, '正文还原')
eq(back.reasoning, msg.reasoning, '思维链还原')
eq(back.time, '08:12', '界面只显示 HH:MM')
eq(back.fetches?.length, 2, '工具明细还原')
eq(back.fetches?.[0].ms, 412, '工具耗时还原')
eq(back.fetches?.[1].ms, undefined, '没给耗时就是 undefined，不当 0')
eq(back.timing?.firstTokenMs, 820, '首字耗时还原')
eq(back.timing?.totalMs, 5240, '整轮耗时还原')
eq(back.refs.length, 1, '引用数量还原')
eq(back.refs[0].title, '涨停池', '引用标题还原')
eq(back.refs[0].snapshotMissing, true, '快照没随会话存，界面照实说')
eq(back.refs[0].snapshot, null, '不拿空快照冒充发送时的快照')

// 6. 用户消息：没有推理与工具，也不写空的 timeline
const userMsg = {id: 'm0', role: 'user', time: '08:12', sentAt: '2026-11-09T08:12:00.000Z', text: '今天涨停几家？', refs: []}
const user = toWireMessage(userMsg)
eq(user.role, 'user', '用户消息写成 user')
eq(user.reasoning, undefined, '没有推理就不写这个键')
eq(user.toolCalls, undefined, '没有工具就不写')
eq(user.timeline, undefined, '没有引用也没有耗时就不写 timeline')
eq(fromWireMessage(user, 0).refs, [], '没有引用时是空数组，不是 undefined')

// 7. 读不懂的东西不解释：界面 HH:MM 不补日期；旧写方的 timeline 不当成本应用的格式
const noDate = toWireMessage({id: 'x', role: 'user', time: '08:12', text: '问', refs: []})
eq(noDate.time, undefined, '只有 HH:MM 时不硬拼日期')
const foreign = fromWireMessage({role: 'assistant', content: '旧侧栏的回复', timeline: [{type: 'text', text: '块'}]}, 0)
eq(foreign.timing, undefined, '旧格式 timeline 不猜耗时')
eq(foreign.refs, [], '旧格式 timeline 不猜引用')
const broken = fromWireMessage({role: 'assistant', content: '坏 json', toolCalls: '{不是数组'}, 0)
eq(broken.fetches, undefined, '工具字段坏掉时不给空数组充数')

// 7b. 结构化阶段（R-WB-264）：随 timeline 存回；读回顺序/序号/标题/说明/at 不变
const stages = [
  {seq: 1, title: '核对板块广度', summary: '先看涨停家数', at: 2},
  {seq: 2, title: '整理证据', at: 6},
]
const stagedWire = toWireMessage({id: 'x', role: 'ai', time: '09:00', text: '0123456789', refs: [], stages})
eq(stagedWire.timeline.stages.length, 2, '阶段进 timeline')
const stagedBack = fromWireMessage(stagedWire, 0)
eq(stagedBack.stages, stages, '阶段原样读回（顺序/序号/标题/说明/at）')
const onlyStages = toWireMessage({id: 'x', role: 'ai', time: '09:00', text: '正文', refs: [], stages: [{seq: 1, title: 'A', at: 0}]})
ok(onlyStages.timeline, '只有阶段也写 timeline（没有引用与耗时的回复同样要能恢复分隔线）')
const badStages = fromWireMessage({
  role: 'assistant', content: 'x',
  timeline: {v: TIMELINE_V, stages: [{seq: '一', title: 'A'}, {seq: 1, title: '  '}, {seq: 2, title: 'B', summary: '  ', at: '3'}]},
}, 0)
eq(badStages.stages, [{seq: 2, title: 'B'}], '坏条目跳过：seq 非数字、标题空、at/说明非字符串都不当成有效阶段')
eq(fromWireMessage({role: 'assistant', content: 'x', timeline: {v: TIMELINE_V, stages: []}}, 0).stages, undefined, '空阶段列表不造空数组')

// 7c. 历史计划卡（R-WB-284 D3b）：带 4 步状态的卡随会话落库，读回后标题、4 步状态与终态徽章逐字段一致
const planCard = {
  sessionId: 'chat1',
  runId: 'run-4step',
  state: 'completed',
  plan: ['核对涨停家数', '对照炸板率', '看板块资金流', '给出复盘结论'],
  approvedSteps: ['核对涨停家数', '对照炸板率', '给出复盘结论'],
  completedSteps: [1, 2, 4],
  note: '用户逐条批准',
  planPath: 'D:/data/agent-plans/chat1/run-4step.md',
  checkpointId: 'ck-1',
  expiresAt: '2026-11-11T20:00:00+08:00',
}
const planSession = [
  {id: 'u1', role: 'user', time: '10:00', text: '帮我复盘今天的涨停结构', refs: []},
  {id: 'a1', role: 'ai', time: '10:02', text: '……', refs: [], status: 'done', model: 'deepseek-chat', mode: 'plan', plan: planCard},
]
const planTitleBefore = defaultTitle(planSession[0].text)
const planWire = toWireMessages(planSession)
eq(planWire[1].timeline.plan, planCard, '计划卡整张进 timeline（步骤原文、批准子集与完成序号都在）')
eq(planWire[1].modelName, 'deepseek-chat', '这一轮的模型名随消息落库')
eq(planWire[1].timeline.mode, 'plan', '这一轮的发送模式随 timeline 落库（身份行切回后仍写「计划」）')
const planBack = fromWireMessages(planWire)
eq(planBack.length, 2, '条数不变')
eq(defaultTitle(planBack[0].text), planTitleBefore, '会话标题（首条提问派生）往返一致')
eq(planBack[1].plan, planCard, '计划卡逐字段读回（4 步、批准子集、完成序号、原文路径）')
eq(planBack[1].model, 'deepseek-chat', '模型名读回')
eq(planBack[1].mode, 'plan', '发送模式读回（D6 身份行历史消息也写代理模式）')
eq(planBack[1].plan.plan.map((_, i) => stepStatusOf(planBack[1].plan, i + 1)),
  planCard.plan.map((_, i) => stepStatusOf(planCard, i + 1)), '4 步状态逐项一致')
eq(planBack[1].plan.plan.map((_, i) => stepStatusOf(planBack[1].plan, i + 1)),
  ['done', 'done', 'skipped', 'done'], '按完成序号与批准子集还原步态（第 3 步未批准＝已跳过）')
eq(planBadgeOf(planBack[1].plan), planBadgeOf(planCard), '终态徽章逐字段一致')
eq(planBadgeOf(planCard).text, '已完成 · 3/4', '徽章按实际执行的步数报，不拿计划总数冒充')

// 认不出的状态 / 没有步骤：不当计划卡显示（不拿「待批准」冒充未知终态）
eq(fromWireMessage({role: 'assistant', content: 'x', timeline: {v: TIMELINE_V, plan: {runId: 'r', state: 'weird', plan: ['a']}}}, 0).plan,
  undefined, '状态枚举认不出就不恢复')
eq(fromWireMessage({role: 'assistant', content: 'x', timeline: {v: TIMELINE_V, plan: {runId: 'r', state: 'completed', plan: []}}}, 0).plan,
  undefined, '没有步骤不成卡')
eq(fromWireMessage({role: 'assistant', content: 'x', timeline: {v: TIMELINE_V, plan: {runId: '', state: 'completed', plan: ['a']}}}, 0).plan,
  undefined, '没有 runId 不成卡')

// 发送模式（R-WB-284 D6）：只有模式也要写 timeline；不是字符串就不当模式（不编）
const modeOnly = toWireMessage({id: 'x', role: 'ai', time: '09:00', text: '正文', refs: [], mode: 'fast'})
eq(modeOnly.timeline?.mode, 'fast', '只有发送模式也写 timeline')
eq(fromWireMessage(modeOnly, 0).mode, 'fast', '模式单独读回')
eq(fromWireMessage({role: 'assistant', content: 'x', timeline: {v: TIMELINE_V, mode: 3}}, 0).mode, undefined, '模式不是字符串就不恢复')

// 工具失败原因随会话落库（R-WB-284 D2：历史消息展开时仍能看到为什么失败）
const errWire = toWireMessage({id: 'x', role: 'ai', time: '09:00', text: 'x', refs: [], fetches: [{name: 'wb_kline', status: 'error', error: '网络断开', ms: 120}]})
eq(fromWireMessage(errWire, 0).fetches[0].error, '网络断开', '失败原因读回')
eq(toWireMessage({id: 'x', role: 'ai', time: '09:00', text: 'x', refs: [], fetches: [{name: 'wb_kline', status: 'ok'}]}).toolCalls[0].error,
  undefined, '成功的调用不写空的失败原因')

// 8. 整份换算：顺序与条数不变
const list = fromWireMessages(toWireMessages([msg, userMsg]))
eq(list.length, 2, '条数不变')
eq(list.map(m => m.role), ['ai', 'user'], '顺序与角色不变')
eq(fromWireMessages(null), [], 'null 当没有消息，不是报错')
eq(toWireMessages([]), [], '空列表原样')

// 9. 耗时与状态说人话：取不到写「未记录」，不拿 0 顶
eq(msText(412), '412ms', '小于 1 秒用毫秒')
eq(msText(5240), '5.2s', '小于 10 秒留一位小数')
eq(msText(45200), '45s', '超过 10 秒取整')
eq(msText(null), '未记录', 'null 写未记录')
eq(msText(undefined), '未记录', 'undefined 写未记录')
eq(msText(-5), '未记录', '负数不是合法耗时')
for (const status of ['error', 'cancelled']) {
  const trace = {
    fetches: [
      {name: 'board_members', status: 'running'},
      {name: 'market_state', status: 'partial', asOf: '2026-11-13 15:00:00'},
    ],
  }
  const saved = toWireMessage({
    id: 'failed', role: 'ai', time: '', text: '保留这一轮的内容', refs: [], status,
    ...finishToolTrace(trace, status),
  })
  const reopened = fromWireMessage(saved, 0)
  eq(reopened.status, status, '重开会话后保留停止或错误状态')
  eq(reopened.fetches[0].status, status === 'cancelled' ? 'cancelled' : 'incomplete')
  assert.deepEqual(reopened.fetches[1], trace.fetches[1], '保留已收到的部分数据状态和时点')
}

eq(statusText('done'), '完成')
eq(statusText('error'), '失败')
eq(statusText('cancelled'), '已停止')
eq(statusText('streaming'), '进行中')

// 10. 列表标题：空标题回退到 id，长标题截断
eq(listTitle('今天涨停几家', 'chat1'), '今天涨停几家', '短标题原样')
eq(listTitle('长'.repeat(30), 'chat1'), '长'.repeat(18) + '…', '长标题截到 18 个字')
eq(listTitle('', 'chatabc123xyz'), '未命名（chatabc123xy）', '没有标题时用短 id，不写「无标题」')

// 11. 切会话是否算实际变化（R-WB-023）：拿切换前的 current 比，目标即当前时不记
ok(sessionOpenChanges(null, 'chatabc1'), '从「还没有会话」切到某个会话算变化')
ok(sessionOpenChanges('chatabc1', 'chatabc2'), '切到另一个会话算变化')
eq(sessionOpenChanges('chatabc1', 'chatabc1'), false, '再切当前会话不算变化')

// 12. 撤销到空（R-WB-260）：库里那一行跟着走，整实例重启后不复活；清空对话/删消息不是撤销，旧会话留在历史里
eq(undoEmptiedRow(true, 'chatA'), 'chatA', '撤销撤空：库里那一行要删')
eq(undoEmptiedRow(false, 'chatA'), null, '清空对话/删消息不是撤销：旧会话留在历史里')
eq(undoEmptiedRow(true, null), null, '还没有会话 id 就没有行可删')
eq(persistAction(0, 'chatA'), 'delete', '撤到空落库＝删掉那一行')
eq(persistAction(0, null), 'skip', '新建后从未发过消息：不写空行')
eq(persistAction(2, null), 'write', '有消息照常写')

// 边界 1：撤到空后再发新消息 —— 旧行已删，新的一句写进新会话，不把旧会话写回来
{
  const book = new Map([
    ['chatA', [{role: 'user', content: '第一问'}, {role: 'assistant', content: '答'}]],
    ['chatB', []],
  ])
  const emptied = undoEmptiedRow(true, 'chatA')
  const first = persistAction(0, emptied)
  eq(first, 'delete', '单轮会话撤到空：落库动作是删行')
  if (first === 'delete') book.delete(emptied)
  eq(book.has('chatA'), false, '库里那一行已删（重开读到的是 0 条，不是被撤掉的那一轮）')
  const second = persistAction(2, null)
  eq(second, 'write', '撤到空后再发一句：照常写新会话')
  if (second === 'write') book.set('chatB', [{role: 'user', content: '换一种问法'}, {role: 'assistant', content: '答'}])
  eq(book.has('chatA'), false, '新的一句不会把旧会话写回来')
  eq(fromWireMessages(book.get('chatA') ?? null).length, 0, '按旧 id 读回仍是 0 条')
  eq(fromWireMessages(book.get('chatB')).length, 2, '新会话 2 条（1 轮）')
}

// 边界 2：撤到空后切换会话再切回 —— 切走时不会误删目标会话，切回读到 0 条
{
  const book = new Map([
    ['chatA', [{role: 'user', content: '第一问'}, {role: 'assistant', content: '答'}]],
    ['chatB', [{role: 'user', content: '另一段'}, {role: 'assistant', content: '答'}]],
  ])
  book.delete(undoEmptiedRow(true, 'chatA'))
  const leaving = persistAction(0, null)
  eq(leaving, 'skip', '从撤空后的新会话切走：空会话不写、也不删别的行')
  eq(book.has('chatB'), true, '目标会话的行还在')
  eq(fromWireMessages(book.get('chatA') ?? null).length, 0, '切回旧会话：读回 0 条（撤销的那一轮不复活）')
}

// 边界 3：多轮撤销回归 —— 2→1 不经过「有→空」，照常写、不删行
{
  const book = new Map([
    ['chatA', [
      {role: 'user', content: '第一问'}, {role: 'assistant', content: '答一'},
      {role: 'user', content: '第二问'}, {role: 'assistant', content: '答二'},
    ]],
  ])
  const act = persistAction(2, null)
  eq(act, 'write', '多轮撤销后还有一轮：照常写，不删行')
  if (act === 'write') book.set('chatA', book.get('chatA').slice(0, 2))
  eq(fromWireMessages(book.get('chatA')).length, 2, '库同步成 1 轮（2 条）')
  eq(fromWireMessages(book.get('chatA')).map(m => m.role), ['user', 'ai'], '撤掉的是最后一轮')
}

console.log(`PASS sessionModel: ${n} 条断言全部通过`)