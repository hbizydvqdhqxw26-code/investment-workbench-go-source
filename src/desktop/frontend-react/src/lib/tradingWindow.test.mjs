import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {clockSlotAtTime, fetchBackendPhase, isTradingPhase, localInTradingWindow, localTradingPhase, parseForcedTrading, phaseLabel, resolveTradingState} from './tradingWindow.ts'

// 运行：node --experimental-strip-types --test "src/**/*.test.mjs"
//
// 本地兜底由 contracts/vectors/trading_window.json 驱动：25 条逐条断言阶段与活动窗，
// 期望值全部来自样例本身（与 backend/data/trading_calendar.go 共用同一份文件），不另抄一份。

const vectors = JSON.parse(readFileSync(new URL('../../../../marketdata/contracts/vectors/trading_window.json', import.meta.url), 'utf8'))
const calendar = {closedDates: vectors.calendar_fixture.closed_dates}

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}

eq(vectors.cases.length, 25, '契约样例条数')
for (const c of vectors.cases) {
  const at = new Date(c.at)
  eq(localTradingPhase(at, calendar), c.phase, `${c.at} ${c.label}：阶段`)
  eq(localInTradingWindow(at, calendar), c.phase !== 'closed', `${c.at} ${c.label}：活动窗`)
}

// 钟点段落：与样例同一口径（分钟粒度、两端都含、秒不参与）
eq(clockSlotAtTime(9, 14), 'pre_market', '09:14 盘前')
eq(clockSlotAtTime(9, 15), 'pre_open', '09:15 集合竞价开始')
eq(clockSlotAtTime(9, 29), 'pre_open', '09:29 集合竞价中')
eq(clockSlotAtTime(9, 30), 'continuous', '09:30 连续竞价开始')
eq(clockSlotAtTime(11, 30), 'continuous', '11:30 上午收盘（含）')
eq(clockSlotAtTime(11, 31), 'lunch_break', '11:31 午休')
eq(clockSlotAtTime(12, 59), 'lunch_break', '12:59 午休')
eq(clockSlotAtTime(13, 0), 'continuous', '13:00 下午开盘（含）')
eq(clockSlotAtTime(15, 0), 'continuous', '15:00 收盘（含）')
eq(clockSlotAtTime(15, 1), 'after_close', '15:01 收盘后')

// 三态取值与文案
eq(phaseLabel('closed'), '休市', '休市文案')
eq(phaseLabel('pre_open'), '集合竞价', '集合竞价文案')
eq(phaseLabel('continuous'), '连续竞价', '连续竞价文案')
eq(isTradingPhase('pre_open'), true, 'pre_open 是合法阶段')
eq(isTradingPhase('open'), false, 'open 不是合法阶段')

// 后端绑定解析：有阶段用阶段；旧宿主只有布尔；都没有返回 null（调用方走本地兜底）
eq(await fetchBackendPhase({}), null, '没有绑定 → null')
eq(await fetchBackendPhase({TradingPhase: async () => 'pre_open'}), 'pre_open', '阶段绑定')
eq(await fetchBackendPhase({TradingPhase: async () => 'bogus'}), null, '认不出的阶段 → null')
eq(await fetchBackendPhase({IsTradingTime: async () => true}), 'continuous', '旧宿主布尔绑定（盘中）')
eq(await fetchBackendPhase({IsTradingTime: async () => false}), 'closed', '旧宿主布尔绑定（休市）')
eq(await fetchBackendPhase({TradingPhase: async () => { throw new Error('旧 exe 无绑定') }, IsTradingTime: async () => false}), 'closed', '阶段绑定失败时退回布尔')
eq(await fetchBackendPhase({IsTradingTime: async () => { throw new Error('桥失败') }}), null, '绑定失败 → null')

// 注入参数解析（?wb_trading=1/0 与页面里的 window.__wbTrading）
eq(parseForcedTrading('1'), true, '注入 1')
eq(parseForcedTrading('0'), false, '注入 0')
eq(parseForcedTrading(' TRUE '), true, '注入 true（大小写与空白）')
eq(parseForcedTrading('off'), false, '注入 off')
eq(parseForcedTrading(''), null, '空串不算注入')
eq(parseForcedTrading(null), null, '没有参数不算注入')

// 来源解析：注入 > 后端 > 本地
const tradingNow = new Date('2026-11-10T09:16:00+08:00')
const injectedOn = await resolveTradingState({forced: true, backend: {TradingPhase: async () => 'closed'}, now: tradingNow})
eq(injectedOn.phase, 'continuous', '注入 1 → 盘中')
eq(injectedOn.source, 'inject', '注入 1 的来源')
const injectedOff = await resolveTradingState({forced: false, backend: {TradingPhase: async () => 'continuous'}, now: tradingNow})
eq(injectedOff.phase, 'closed', '注入 0 → 休市')
eq(injectedOff.source, 'inject', '注入 0 的来源')
const backendState = await resolveTradingState({forced: null, backend: {TradingPhase: async () => 'pre_open'}, now: tradingNow})
eq(backendState.phase, 'pre_open', '后端阶段优先于本地')
eq(backendState.source, 'backend', '后端来源')
const localState = await resolveTradingState({forced: null, backend: {}, now: tradingNow, calendar})
eq(localState.phase, 'pre_open', '后端绑定缺失 → 本地兜底')
eq(localState.source, 'local', '本地兜底来源')

console.log(`PASS core.trading: ${n} 条断言全部通过`)
