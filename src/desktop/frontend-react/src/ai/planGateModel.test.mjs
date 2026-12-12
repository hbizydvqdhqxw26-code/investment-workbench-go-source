import assert from 'node:assert/strict'
import {
  AI_MODES, applyEvent, applyEventToCard, cardOfEvent, cardOfRecord, decisionPayload, eventForSession, isState,
  parseStatusResult, planBadgeOf, planDetailOf, remainingMs, selectedStepsOf, shortPlanPath, stateView, stepBucketsOf,
  stepProgressOf, stepStatusOf, stepsOf,
} from './planGateModel.ts'

// 运行：node --experimental-strip-types src/ai/planGateModel.test.mjs
// 计划批准闸的纯逻辑（WB-PLAN-GATE-FE）：事件 → 卡片（按 runId 丢旧事件、不串卡）、
// 五种决定的载荷、PlanGateStatus 各种打包形状、状态文案。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}
function ok(v, msg) {
  assert.ok(v, msg)
  n++
}
function throws(fn, re, msg) {
  assert.throws(fn, re, msg)
  n++
}

const PLAN = ['取当日涨跌与涨停家数', '取行业板块前 10', '写复盘结论']

function ev(over = {}) {
  return {
    id: 'run-1', type: 'plan', sessionId: 's1', runId: 'run-1', state: 'pending',
    plan: [...PLAN], approvedSteps: [], planPath: 'agent-plans/s1/run-1.md',
    checkpointId: 'cp-1', expiresAt: '2026-11-09T19:30:00+08:00', ...over,
  }
}

// 1. 事件形状：缺 runId / 缺步骤都不成卡片（不出空壳）
eq(cardOfEvent(null), null, 'null 事件')
eq(cardOfEvent({...ev(), runId: '', id: ''}), null, '没有 runId 不出卡')
eq(cardOfEvent({...ev(), plan: []}), null, '没有步骤不出卡')
eq(cardOfEvent({...ev(), plan: ['', '  ']}), null, '全是空白的步骤也不出卡')
{
  const c = cardOfEvent(ev())
  eq(c.runId, 'run-1', 'runId 取自 runId')
  eq(c.plan.length, 3, '三步')
  eq(c.plan[0], PLAN[0], '步骤原文逐字保留')
  eq(c.state, 'pending', '默认待批准')
  eq(c.sessionId, 's1', '会话')
  eq(cardOfEvent({...ev(), sessionId: undefined}).sessionId, '', '没有 sessionId 给空串（不猜）')
  eq(cardOfEvent({...ev(), state: 'weird'}).state, 'pending', '不认识的状态不猜成已完成，按待批准')
}

// 2. 步骤原样：保留首尾空格与前导符号，只丢非字符串和空白行
eq(stepsOf([' 1. 有前导空格 ', '', 3, null, 'x']).length, 2, '只认非空字符串')
eq(stepsOf([' 1. 有前导空格 '])[0], ' 1. 有前导空格 ', '内容不改（trim 只用于判空）')
eq(stepsOf('nope').length, 0, '不是数组给空')

// 3. 事件落地：plan 换卡；plan_state 只认同一 runId；没有卡时 plan_state 丢掉
{
  const c1 = applyEvent(null, ev())
  ok(c1, 'plan 出新卡')
  const c2 = applyEvent(c1, ev({type: 'plan_state', state: 'approved', approvedSteps: [PLAN[0], PLAN[1]]}))
  eq(c2.state, 'approved', '同一 run 的状态事件生效')
  eq(c2.approvedSteps.length, 2, '带回来的批准步骤')
  eq(c2.plan.length, 3, '步骤不变')
  const stale = applyEvent(c2, ev({id: 'run-old', runId: 'run-old', type: 'plan_state', state: 'rejected'}))
  eq(stale, c2, '别的 run 的迟到状态事件丢掉（不串卡）')
  const fresh = applyEvent(c2, ev({id: 'run-2', runId: 'run-2', type: 'plan', plan: ['新一步']}))
  eq(fresh.runId, 'run-2', '新 run 的 plan 换成新卡')
  eq(fresh.state, 'pending', '新卡从待批准开始，不带旧状态')
  eq(applyEvent(null, ev({type: 'plan_state', state: 'approved'})), null, '没见过的 run 的状态事件不出卡（等 PlanGateStatus）')
  eq(applyEvent(c1, {...ev(), type: 'nonsense'}), c1, '不认识的 type 不动卡')
}

// 4. 会话匹配：事件与当前会话都有 id 才比较；没有一边就不拦
eq(eventForSession(ev(), 's1'), true, '同一会话')
eq(eventForSession(ev(), 's2'), false, '别的会话不串进来')
eq(eventForSession(ev({sessionId: ''}), 's2'), true, '事件没带会话 id 时不作判断')
eq(eventForSession(ev(), null), true, '当前还没有会话时不拦')

// 5. 五种决定的载荷
{
  const card = cardOfEvent(ev({state: 'pending', approvedSteps: []}))
  eq(JSON.stringify(decisionPayload(card, 'execute_all')), JSON.stringify({runID: 'run-1', decision: 'execute_all', steps: [], note: ''}), '整体执行不带步骤')
  eq(decisionPayload(card, 'reject').steps.length, 0, '拒绝零步骤（零执行）')
  eq(decisionPayload(card, 'stop').steps.length, 0, '停止不带步骤')

  const picked = decisionPayload(card, 'approve_steps', {selected: [PLAN[2], PLAN[0], '不存在的步骤']})
  eq(picked.steps.length, 2, '只认来自 plan[] 的原文')
  eq(picked.steps[0], PLAN[0], '按计划顺序（不按勾选顺序）')
  eq(picked.steps[1], PLAN[2], '第二步是勾选的第三行')
  throws(() => decisionPayload(card, 'approve_steps', {selected: []}), /至少要勾选一步/, '一步没勾报错')
  throws(() => decisionPayload(card, 'approve_steps', {selected: ['伪造的步骤']}), /至少要勾选一步/, '伪造步骤不算数')

  const edited = decisionPayload(card, 'edit', {edited: ['  第一步改过  ', '', '  第二步改过', '第四步新增']})
  eq(edited.steps.length, 3, '改后计划丢空行')
  eq(edited.steps[0], '第一步改过', '改后的行去首尾空白')
  eq(edited.steps[2], '第四步新增', '允许新增步骤（改后的完整计划）')
  throws(() => decisionPayload(card, 'edit', {edited: ['', '  ']}), /不能为空/, '改后计划为空报错')

  eq(decisionPayload(card, 'reject', {note: '  不批  '}).note, '不批', 'note 去首尾空白')
}

// 6. PlanGateStatus 的几种打包形状（Go 是 (record, bool)）
{
  const rec = cardOfRecord({sessionId: 's1', runId: 'run-1', plan: PLAN, state: 'pending', approvedSteps: [], planPath: 'p', checkpointId: 'cp', expiresAt: 'x'})
  ok(rec, 'record 能转卡')
  eq(parseStatusResult([{sessionId: 's1', runId: 'run-1', plan: PLAN, state: 'pending'}, true]).runId, 'run-1', '[record, true]')
  eq(parseStatusResult([{sessionId: 's1', runId: 'run-1', plan: PLAN, state: 'pending'}, false]), null, '[record, false] 当没有')
  eq(parseStatusResult({record: {sessionId: 's1', runId: 'run-1', plan: PLAN, state: 'approved'}, found: true}).state, 'approved', '{record, found:true}')
  eq(parseStatusResult({record: {sessionId: 's1', runId: 'run-1', plan: PLAN, state: 'approved'}, found: false}), null, '{record, found:false}')
  eq(parseStatusResult({sessionId: 's1', runId: 'run-1', plan: PLAN, state: 'pending'}).runId, 'run-1', '裸 record')
  eq(parseStatusResult({0: {sessionId: 's1', runId: 'run-1', plan: PLAN, state: 'pending'}, 1: true}).runId, 'run-1', '{0, 1} 打包')
  eq(parseStatusResult({0: {sessionId: 's1', runId: 'run-1', plan: PLAN}, 1: false}), null, '{0, 1:false}')
  eq(parseStatusResult(null), null, 'null')
  eq(parseStatusResult({sessionId: 's1', runId: '', plan: PLAN}), null, '没有 runId 的记录不算')
}

// 7. 状态文案：只有 pending 还能批；过期要明确说不能再批
for (const s of ['approved', 'rejected', 'canceled', 'expired']) {
  const v = stateView(s)
  eq(v.actionable, false, `${s} 不再可批`)
  ok(v.detail.length > 0, `${s} 有说明`)
}
eq(stateView('pending').actionable, true, '待批准可批')
eq(stateView('rejected').label, '已拒绝', '拒绝的标签')
ok(stateView('expired').detail.includes('不能再批'), '过期说明写清楚不能再批')
eq(stateView('nonsense').label, '待批准', '不认识的状态按待批准（不猜成已完成）')
eq(isState('pending'), true, 'isState 认 pending')
eq(isState('done'), false, 'isState 不认别的')

// 8. 倒计时：解不出或已过不给数字
eq(remainingMs('2026-11-09T19:30:00+08:00', Date.parse('2026-11-09T19:00:00+08:00')), 30 * 60000, '剩余 30 分钟')
eq(remainingMs('2026-11-09T19:30:00+08:00', Date.parse('2026-11-09T19:31:00+08:00')), null, '过期后不再倒计时')
eq(remainingMs('', 0), null, '空时点')
eq(remainingMs('not-a-date', 0), null, '解不出')

// 9. 计划原文路径相对化（R-WB-189）：卡片上只露 agent-plans/...，完整路径进 title
eq(
  shortPlanPath('D:\\workspace\\investment-system\\runtime\\verification\\workbench\\instance\\data\\agent-plans\\sample-chat\\sample-plan.md'),
  'agent-plans/sample-chat/sample-plan.md',
  'Windows 绝对路径截成 agent-plans 相对路径',
)
eq(shortPlanPath('/home/u/.local/share/guanlan/data/agent-plans/s1/run-1.md'), 'agent-plans/s1/run-1.md', '正斜杠绝对路径同样截取')
eq(shortPlanPath('agent-plans/s1/run-1.md'), 'agent-plans/s1/run-1.md', '本来就是相对路径：原样')
eq(shortPlanPath('data/plans/s1/run-1.md'), 'data/plans/s1/run-1.md', '没有 agent-plans 段：不编短名，原样给')
eq(shortPlanPath(''), '', '空路径给空串')
eq(shortPlanPath('C:\\a\\agent-plans\\s1\\agent-plans\\run.md'), 'agent-plans/run.md', '多处出现时取最后一段（子串不误截）')

// 10. 批准后的文案：不再说「下一轮对话」，因为界面自己会立刻续跑
ok(stateView('approved').detail.includes('正在从断点执行'), '已批准写「正在从断点执行计划」')

// 11. 四模式与第 6 参（R-WB-189）：契约由 Router 定，逐值钉死，改错一个就红
eq(AI_MODES.map(m => m.id).join(','), 'auto,fast,plan,deep', '历史发送模式仍可显示')

// 12. 执行期进度（R-WB-190 环节 5）：状态事件只带进度也要原位更新，不清 steps
{
  const base = applyEvent(null, ev())
  const run = applyEvent(base, ev({type: 'plan_state', state: 'executing', currentStep: 2, completedSteps: [1]}))
  eq(run.state, 'executing', '执行中有独立状态')
  eq(run.plan.length, 3, '状态事件没带 plan[] 也不清步骤')
  eq(run.plan[0], PLAN[0], '步骤原文逐字保留')
  eq(run.currentStep, 2, '记住当前第几步（1-based）')
  eq(JSON.stringify(run.completedSteps), '[1]', '记住已完成步骤')

  const done = applyEvent(run, ev({type: 'plan_state', state: 'completed', completedSteps: [1, 2, 3]}))
  eq(done.state, 'completed', '完成有独立状态')
  eq(done.plan.length, 3, '完成事件同样不清步骤')
  eq(done.completedSteps.length, 3, '完成时三步都打勾')
  eq(done.currentStep, undefined, '完成后不再指认「当前步」')

  eq(applyEvent(run, ev({id: 'other', runId: 'other', type: 'plan_state', state: 'completed'})), run, '别的 run 的进度事件不串卡')
  eq(applyEvent(null, ev({type: 'plan_state', state: 'executing', currentStep: 1})), null, '没有卡时不凭进度造卡')

  // 事件里带 progress 的首张卡也认（plan 事件就可能带 currentStep）
  const fresh = cardOfEvent(ev({state: 'executing', currentStep: 1, completedSteps: []}))
  eq(fresh.currentStep, 1, 'plan 事件也带回 currentStep')
  eq(fresh.completedSteps, undefined, '空数组与「没给」同义')

  // 非法进度值不编：0 / 负 / 小数 / 非数字都当没给
  const junk = applyEvent(base, ev({type: 'plan_state', state: 'executing', currentStep: 0, completedSteps: [-1, 1.5, 'x']}))
  eq(junk.currentStep, undefined, '0 不是合法步号')
  eq(junk.completedSteps, undefined, '非法序号全部丢掉')

  // 单步状态与头部徽章
  const exec = applyEvent(base, ev({type: 'plan_state', state: 'executing', currentStep: 2, completedSteps: [1]}))
  eq(stepStatusOf(exec, 1), 'done', '第 1 步已完成')
  eq(stepStatusOf(exec, 2), 'current', '第 2 步执行中')
  eq(stepStatusOf(exec, 3), 'todo', '第 3 步待执行')
  eq(planBadgeOf(exec).text, '执行中 · 2/3', '执行中徽章带 k/N')
  const fin = applyEvent(exec, ev({type: 'plan_state', state: 'completed', completedSteps: [1, 2, 3]}))
  eq(planBadgeOf(fin).text, '已完成 · 3/3', '完成徽章带 N/N')
  eq(planBadgeOf(base).text, '待批准', '未执行时用状态标签')
  eq(applyEventToCard(base, ev({type: 'plan_state', state: 'executing', currentStep: 1})).state, 'executing', 'applyEventToCard 是同一函数')
  ok(stateView('completed').detail.includes('全部步骤已执行完毕'), '完成文案在状态视图里')
}

// 13. 逐条批准的完成态（R-WB-190 补正）：徽章与结语按实际执行的步数报，不虚报「全部」
{
  const base = applyEvent(null, ev())

  // 整体执行：三步都完成了，文案与旧版一致
  const all = applyEvent(base, ev({type: 'plan_state', state: 'completed', completedSteps: [1, 2, 3]}))
  eq(planBadgeOf(all).text, '已完成 · 3/3', '整体执行完成：done/N')
  ok(planDetailOf(all).includes('全部步骤已执行完毕'), '整体执行完成：说全部')

  // 子集执行：Go 按卡上原计划编号推 [1,3]，第 2 步没批准、没执行
  const subset = applyEvent(base, ev({type: 'plan_state', state: 'completed', completedSteps: [1, 3]}))
  eq(planBadgeOf(subset).text, '已完成 · 2/3', '子集完成：徽章报实际执行的 2/3')
  eq(planDetailOf(subset), '✓ 已执行的 2 步已完成（1 步未执行）', '子集完成：结语写明未执行的步数')
  eq(planDetailOf(subset).includes('全部'), false, '子集完成：不说「全部」')
  eq(stepStatusOf(subset, 2), 'todo', '状态事件没带 approvedSteps 时沿用 ○（没有批准子集记录就不判跳过）')

  // 越界序号不虚增；后端没发进度（旧 Go）沿用整卡口径，不拿 0 冒充
  const outOfRange = applyEvent(base, ev({type: 'plan_state', state: 'completed', completedSteps: [1, 3, 9]}))
  eq(planBadgeOf(outOfRange).text, '已完成 · 2/3', '落在 1..total 之外的序号不计数')
  const noProgress = applyEvent(base, ev({type: 'plan_state', state: 'completed'}))
  eq(planBadgeOf(noProgress).text, '已完成 · 3/3', '没给 completedSteps：按整卡完成报')
  ok(planDetailOf(noProgress).includes('全部步骤已执行完毕'), '没给 completedSteps：结语按整卡完成')

  // 非完成态仍用 STATE_VIEW 的固定文案
  eq(planDetailOf(base), stateView('pending').detail, '待批准用固定文案')
  eq(planDetailOf(applyEvent(base, ev({type: 'plan_state', state: 'executing', currentStep: 2, completedSteps: [1]}))), stateView('executing').detail, '执行中用固定文案')
}

// 14. R-WB-200 缺陷 3：勾选按步骤下标（同名步骤互不影响）+ 未批准的步骤标「已跳过」
{
  const dup = cardOfEvent(ev({plan: ['取行情', '取行情', '写结论']}))
  eq(dup.plan.length, 3, '同名步骤各自成一条')
  // 只勾第二个（下标 1）：按文本去重会把文案相同的第一个也一起勾上/消掉
  eq(JSON.stringify(selectedStepsOf(dup, [1])), JSON.stringify(['取行情']), '按下标只取被勾的那一步')
  eq(selectedStepsOf(dup, [1]).length, 1, '同名两步只勾一条时，选中的也只有一条（旧的按文本去重会两条一起勾）')
  eq(JSON.stringify(selectedStepsOf(dup, [2, 0])), JSON.stringify(['取行情', '写结论']), '按下标取两步仍按计划顺序')
  eq(JSON.stringify(selectedStepsOf(dup, [9])), '[]', '越界下标丢掉')

  const base = cardOfEvent(ev())
  // Go 批准子集后回的记录带 approvedSteps（卡片按原文比对）
  const subset = applyEvent(base, ev({type: 'plan_state', state: 'executing', approvedSteps: [PLAN[0], PLAN[2]], currentStep: 1}))
  eq(stepStatusOf(subset, 1), 'current', '批准的第 1 步执行中')
  eq(stepStatusOf(subset, 2), 'skipped', '没批准的第 2 步是「已跳过」，不是「待执行」')
  eq(stepStatusOf(subset, 3), 'todo', '批准了但还没轮到的第 3 步仍是待执行')

  const done = applyEvent(subset, ev({type: 'plan_state', state: 'completed', approvedSteps: [PLAN[0], PLAN[2]], completedSteps: [1, 3]}))
  eq(stepStatusOf(done, 1), 'done', '子集完成：执行过的第 1 步打勾')
  eq(stepStatusOf(done, 2), 'skipped', '子集完成：没批准的第 2 步保持已跳过')
  eq(stepStatusOf(done, 3), 'done', '子集完成：执行过的第 3 步打勾')

  // 整体执行没有批准子集记录：不产生「跳过」
  const all = applyEvent(base, ev({type: 'plan_state', state: 'executing', currentStep: 2, completedSteps: [1]}))
  eq(stepStatusOf(all, 3), 'todo', '整体执行时未到的步骤仍是待执行')
}

// 15. R-WB-197 版式用的读数：头部 k/N 与完成态「已完成 / 未执行」两栏
{
  const base = cardOfEvent(ev())
  eq(JSON.stringify(stepProgressOf(base)), JSON.stringify({done: null, total: 3}), '没给进度时 done 是 null（未知≠0）')

  const run = applyEvent(base, ev({type: 'plan_state', state: 'executing', currentStep: 3, completedSteps: [1, 2]}))
  eq(JSON.stringify(stepProgressOf(run)), JSON.stringify({done: 2, total: 3}), '执行中头部报 2/3')
  const out = applyEvent(run, ev({type: 'plan_state', state: 'executing', completedSteps: [1, 9]}))
  eq(stepProgressOf(out).done, 1, '越界序号不虚增')

  const fin = applyEvent(base, ev({type: 'plan_state', state: 'completed', completedSteps: [1, 3]}))
  const q = stepBucketsOf(fin)
  eq(JSON.stringify(q.done.map(x => x.no)), '[1,3]', '完成两栏：已执行保持原序号')
  eq(JSON.stringify(q.undone.map(x => x.no)), '[2]', '完成两栏：未执行也保持原序号')
  eq(q.done[0].text, PLAN[0], '两栏里的步骤原文逐字一致')
  eq(q.undone[0].text, PLAN[1], '未执行那一栏给的是原计划第 2 步')

  // 旧后端不报进度：按批准子集分，不把「没报进度」写成「一步没执行」
  const subset = cardOfRecord({sessionId: 's1', runId: 'r', state: 'completed', plan: PLAN, approvedSteps: [PLAN[0], PLAN[2]]})
  const qs = stepBucketsOf(subset)
  eq(qs.done.length, 2, '没有 completedSteps：按批准子集算已执行')
  eq(JSON.stringify(qs.undone.map(x => x.no)), '[2]', '子集外的那一步落到未执行')

  const all = cardOfRecord({sessionId: 's1', runId: 'r', state: 'completed', plan: PLAN})
  const qa = stepBucketsOf(all)
  eq(qa.done.length, 3, '既没进度也没批准子集：按整份计划完成算')
  eq(qa.undone.length, 0, '没有未执行的步骤')
}

console.log(`ai/planGateModel: ${n} 条断言通过`)
