import assert from 'node:assert/strict'
import {
  CHAT_RETRY_BUSY_LABEL,
  CHAT_RETRY_LABEL,
  FEED_TIMEOUT_MS,
  RETRY_MAX,
  SNAPSHOT_BUILDING_TEXT,
  SNAPSHOT_TIMEOUT_MS,
  buildingError,
  canRetryTurn,
  chatRetryPlan,
  chatRetryText,
  isBuildingError,
  isRetryableError,
  pendingRetryMs,
  retryDelayMs,
  retryText,
  timeoutForFeed,
  timeoutText,
  withTimeout,
} from './retry.ts'

// 运行：node --experimental-strip-types src/core/retry.test.mjs
// 对应 WB-FEED-RETRY-FE 验收：退避 2s→4s→8s 封顶、上限 3 次、可重试判定、状态行文案（R-WB-123）。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}
function ok(cond, msg) {
  assert.ok(cond, msg)
  n++
}

// 1. 退避：2s → 4s → 8s，封顶 8s；越界/非数字退回第一档，不会算出 0 或负数
eq(RETRY_MAX, 3, '最多自动重试 3 次')
eq(retryDelayMs(1), 2000, '第 1 次重试等 2 秒')
eq(retryDelayMs(2), 4000, '第 2 次重试等 4 秒')
eq(retryDelayMs(3), 8000, '第 3 次重试等 8 秒')
eq(retryDelayMs(4), 8000, '超出上限也只到 8 秒（封顶）')
eq(retryDelayMs(10), 8000, '再大也封顶')
eq(retryDelayMs(0), 2000, '0 当第 1 次')
eq(retryDelayMs(-3), 2000, '负数当第 1 次')
eq(retryDelayMs(2.7), 4000, '小数向下取整')
eq(retryDelayMs(Number.NaN), 2000, 'NaN 退回第 1 次')
eq(retryDelayMs(Number.POSITIVE_INFINITY), 2000, 'Infinity 退回第 1 次')

// 2. 可重试判定：默认重试；只有抛错方显式打 retryable:false 才不重试
eq(isRetryableError(new Error('取数超时（15 秒）')), true, '超时默认重试')
eq(isRetryableError(new Error('Failed to fetch')), true, '网络类默认重试')
eq(isRetryableError('随便一个字符串错误'), true, '字符串错误也重试（边界只回字符串）')
eq(isRetryableError(null), true, 'null 不炸，按可重试处理')
eq(isRetryableError(Object.assign(new Error('标的代码不合法'), {retryable: false})), false, '显式标不可重试才不重试')

// 3. 倒计时取值：只有在等下一次重试时才有值
const waiting = {attempt: 1, max: 3, nextInMs: 2000, exhausted: false}
const running = {attempt: 1, max: 3, nextInMs: null, exhausted: false}
const done = {attempt: 3, max: 3, nextInMs: null, exhausted: true}
eq(pendingRetryMs(waiting), 2000, '等待中：给出计划间隔')
eq(pendingRetryMs(running), null, '正在重试：没有倒计时')
eq(pendingRetryMs(done), null, '已耗尽：没有倒计时')
eq(pendingRetryMs(null), null, '没有重试状态')
eq(pendingRetryMs(undefined), null, 'undefined 也安全')

// 4. 状态行文案：第几次 / 几秒后 / 进行中 / 已耗尽
eq(retryText(waiting), '第 1 次自动重试 · 2 秒后', '等待中：说第几次、几秒后')
eq(retryText(waiting, 1), '第 1 次自动重试 · 1 秒后', '倒计时优先用界面算出的秒数')
eq(retryText(waiting, 0), '第 1 次自动重试 · 0 秒后', '0 秒是合法剩余时间')
eq(retryText(waiting, null), '第 1 次自动重试 · 2 秒后', '没算出来退回计划值')
eq(retryText({...waiting, attempt: 3, nextInMs: 8000}), '第 3 次自动重试 · 8 秒后', '第 3 次文案')
eq(retryText(running), '第 1 次自动重试进行中…', '正在进行：不说秒数')
eq(retryText(done), '已自动重试 3 次，仍未成功', '耗尽：说明已试满')
eq(retryText({...done, max: 2}), '已自动重试 2 次，仍未成功', '耗尽文案跟着上限走')

// 5. 单次上限（R-WB-160）：缺省 15 秒，全市场快照类 60 秒，验收开关盖住两者
eq(FEED_TIMEOUT_MS, 15000, '缺省上限 15 秒')
eq(SNAPSHOT_TIMEOUT_MS, 60000, '快照类上限 60 秒')
eq(timeoutForFeed(), FEED_TIMEOUT_MS, '没给就是缺省 15 秒')
eq(timeoutForFeed(undefined, null), FEED_TIMEOUT_MS, '显式 null 也回缺省')
eq(timeoutForFeed(SNAPSHOT_TIMEOUT_MS), 60000, '快照类用自己的 60 秒')
eq(timeoutForFeed(SNAPSHOT_TIMEOUT_MS, 300), 300, '验收开关盖住单条上限')
eq(timeoutForFeed(undefined, 300), 300, '开关也管缺省那档')
eq(timeoutForFeed(0), FEED_TIMEOUT_MS, '非法值（0）回缺省，不变成无限等')
eq(timeoutForFeed(-1), FEED_TIMEOUT_MS, '负数回缺省')
eq(timeoutForFeed(Number.NaN), FEED_TIMEOUT_MS, 'NaN 回缺省')
eq(timeoutForFeed(5000, 0), 5000, '开关非法时不生效，仍用单条上限')
eq(timeoutText(15000), '取数超时（15 秒）', '缺省超时文案')
eq(timeoutText(60000), '取数超时（60 秒）', '快照类超时文案')

// 6. 桥挂住：永不返回的取数也要在上限到点时落成错误，不许永久转圈
const started = Date.now()
let timedOut = null
try {
  await withTimeout(new Promise(() => {}), 30)
} catch (e) {
  timedOut = e.message
}
eq(timedOut, '取数超时（0.03 秒）', '永不返回的取数在 30 毫秒后报超时')
ok(Date.now() - started < 1000, '超时是按上限到点触发，不是等对方返回')
eq(await withTimeout(Promise.resolve('数据'), 1000), '数据', '正常返回的值原样透出')
let rejected = null
try {
  await withTimeout(Promise.reject(new Error('源挂了')), 1000)
} catch (e) {
  rejected = e.message
}
eq(rejected, '源挂了', '取数自己失败时原错误透出，不被超时文案盖掉')

// 7. 「正在建」不是失败：可识别、不被当成不可重试、文案与超时分开
eq(SNAPSHOT_BUILDING_TEXT, '正在建全市场快照，首次约 30 秒', '加载态文案原文')
const building = buildingError()
eq(isBuildingError(building), true, 'buildingError 造出来的错认得出')
eq(building.message, SNAPSHOT_BUILDING_TEXT, '默认文案就是加载态那句')
eq(buildingError('自定义在建说明').message, '自定义在建说明', '可传自己的说法')
eq(isRetryableError(building), true, '在建筑不算「不可重试」，只是不走失败那条路')
eq(isBuildingError(new Error('取数超时（15 秒）')), false, '普通超时不是在建')
eq(isBuildingError(Object.assign(new Error('x'), {retryable: false})), false, '不可重试的错误不是在建')
eq(isBuildingError(null), false, 'null 安全')
eq(isBuildingError('正在建全市场快照'), false, '字符串不当成在建（只有我们的标记才算）')

// 8. 对话一轮失败后的手动重发（R-WB-225）：只有失败的那一轮能点，且同一时刻只能跑一轮
eq(CHAT_RETRY_LABEL, '重试这一轮', '按钮常态文案')
eq(CHAT_RETRY_BUSY_LABEL, '重试中…', '进行中同一按钮的文案')
eq(canRetryTurn({status: 'error'}, false), true, '失败的最后一轮可重发')
eq(canRetryTurn({status: 'error'}, true), false, '已有别的轮在流式：不可点（一次只跑一轮）')
eq(canRetryTurn({status: 'streaming'}, false), false, '正在流式的不可点')
eq(canRetryTurn({status: 'done'}, false), false, '成功的不给重试')
eq(canRetryTurn({status: 'cancelled'}, false), false, '用户自己停的走「重新提问」，不叫重试')
eq(canRetryTurn(null, false), false, '没有消息时安全返回 false')
eq(chatRetryText(1), '重试中（第 1 次）', '重试中的气泡头文案带次数')
eq(chatRetryText(3), '重试中（第 3 次）', '次数照实写')
eq(chatRetryText(undefined), '', '没重试过时不写这句（交给「生成中」）')
eq(chatRetryText(0), '', '0 次等于没重试')

// 9. 重发什么（chatRetryPlan）：界面与发送共用这一份，判据 E 的「按钮可点就一定发得出去」靠它
// 之前 Router 复跑发现的缺陷：批准计划后的续跑没有用户新话（只插 AI 气泡），界面给了按钮、
// 发送那边却因为「前面不是用户消息」直接 return false——点了没反应。这里把两种情形都钉住。
const U = (id, text, refs = []) => ({id, role: 'user', text, refs})
const A = (id, status = 'done', extra = {}) => ({id, role: 'ai', text: status === 'error' ? '发送失败：超时' : '答', refs: [], status, ...extra})

const userList = [U('u1', '第一问'), A('a1'), U('u2', '第二问', [{key: 'w2'}]), A('a2', 'error', {mode: 'auto'})]
const p1 = chatRetryPlan(userList, 'a2')
eq(p1.text, '第二问', '用户轮：重发的是那句提问')
eq(p1.refs, [{key: 'w2'}], '用户轮：引用快照原样带上（取的是那句提问带的）')
eq(p1.history.map(m => m.id), ['u1', 'a1'], '用户轮：history 取到那句提问之前（提问由 startChat 拼在末尾）')

const resumeList = [U('u1', '第一问'), A('a1'), A('a2', 'error', {resume: true, mode: 'plan'})]
eq(chatRetryPlan(resumeList, 'a2'), null, '旧计划续跑只作历史保留')

eq(chatRetryPlan([U('u1', '问'), A('a1', 'error'), U('u2', '再问'), A('a2')], 'a1'), null, '中途失败的那一轮不给重发（后面已有新对话）')
eq(chatRetryPlan([U('u1', '问'), A('a0'), A('a1', 'error')], 'a1'), null, '前面是 AI 又不是续跑：没有可重发的原话')
eq(chatRetryPlan([U('u1', '问'), A('a1', 'streaming')], 'a1'), null, '还在流式的不叫失败')
eq(chatRetryPlan([U('u1', '问'), A('a1', 'done')], 'a1'), null, '成功的不给重试')
eq(chatRetryPlan([U('u1', '问'), A('a1', 'error'), A('a2', 'streaming')], 'a1'), null, '别的轮在跑时不给重发')
eq(chatRetryPlan([U('u1', '问')], 'a1'), null, '找不到这条消息时安全返回 null')

console.log(`PASS core.retry: ${n} 条断言全部通过`)