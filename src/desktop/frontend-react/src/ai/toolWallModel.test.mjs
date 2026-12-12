import assert from 'node:assert/strict'
import {failureReasonOf, isToolFailure, toolGroupLabel, toolStatusText, toolWallOf, toolWallSummary} from './toolWallModel.ts'

// 运行：node --experimental-strip-types src/ai/toolWallModel.test.mjs
// 卡面验收 1（WB-AI-DISPLAY-POLISH-FE-20261111-01）：12 次成功 wb_run_command + 2 次失败
// wb_run_command + 3 次 wb_commands → 合并成功项 ×12、×3，失败 2 条独立，展开后总数 17 不丢账。

const line = (name, status, extra = {}) => ({name, status, from: 'event', ...extra})

// 夹具：12 成功 + 2 失败交错（失败夹在成功中间，验证不会被 ×12 吞掉），另有 3 次 wb_commands
const lines = []
for (let i = 0; i < 12; i++) {
  lines.push(line('wb_run_command', 'ok', {ms: 700 + i, asOf: '2026-11-11 10:0' + (i % 10) + ':00'}))
  if (i === 4 || i === 9) lines.push(line('wb_run_command', 'error', {ms: 300, error: i === 4 ? '浏览器命令超时' : '目标容器不存在'}))
}
for (let i = 0; i < 3; i++) lines.push(line('wb_commands', 'ok', {ms: 40 + i}))

const wall = toolWallOf(lines)

assert.equal(wall.total, 17, '合并前后总数一致：12 + 2 + 3 = 17')
assert.equal(wall.groups.length, 2, '成功项只剩两组：执行命令、工作台命令清单')
assert.deepEqual(wall.groups.map(g => [g.name, g.label, g.count]), [
  ['wb_run_command', '执行命令', 12],
  ['wb_commands', '工作台命令清单', 3],
], '同名成功调用合并成 ×12 与 ×3，中文名走 toolLabels')
assert.equal(wall.groups[0].items.length, 12, '×12 的组里逐条留着 12 次调用（展开可看耗时）')
assert.ok(wall.groups[0].items.every(t => t.ms != null), '每次调用都留着耗时字段')
assert.equal(wall.failures.length, 2, '两次失败独立成项，没被 ×12 淹没')
assert.deepEqual(wall.failures.map(f => f.status), ['error', 'error'])
assert.equal(failureReasonOf(wall.failures[0]), '浏览器命令超时', '失败原因用 Go 带的 error 原文')
assert.equal(failureReasonOf(wall.failures[1]), '目标容器不存在')

// 摘要横条：成功组合并写 ×N，失败组单独一句
const summary = toolWallSummary(wall)
assert.ok(summary.includes('执行命令 ×12'), summary)
assert.ok(summary.includes('工作台命令清单 ×3'), summary)
assert.ok(summary.includes('执行命令（失败）'), summary)

// 失败判定：denied 算；truncated / empty / running / 空串不算；没见过的状态按失败（未知 ≠ 成功）
assert.equal(isToolFailure(line('x', 'denied')), true, 'denied 是被拒，单独单列')
assert.equal(isToolFailure(line('x', 'truncated')), false, 'truncated 是结果截断，不是失败')
assert.equal(isToolFailure(line('x', 'empty')), false, 'empty 是取到空，不是失败')
assert.equal(isToolFailure(line('x', 'running')), false, 'running 是还没结束，不是失败')
assert.equal(isToolFailure(line('x', 'weird_new_status')), true, '没见过的状态不当成功')
assert.equal(isToolFailure(line('x', '')), false, '旧步骤行的空状态不算失败')
assert.equal(isToolFailure(null), false)

// 只有失败时：没有成功组，横条仍把失败原因说清
const onlyFail = toolWallOf([line('wb_kline', 'unavailable'), line('wb_kline', 'error', {error: '网络断开'})])
assert.equal(onlyFail.groups.length, 0)
assert.equal(onlyFail.failures.length, 2, '同名失败也不合并')
assert.equal(onlyFail.total, 2)
assert.equal(failureReasonOf(onlyFail.failures[0]), 'unavailable', '没有 error 原文时写状态，不编原因')

const dataStatuses = ['partial', 'stale', 'cancelled', 'incomplete', 'unavailable']
const dataWall = toolWallOf(dataStatuses.map(status => line('board_members', status)))
assert.deepEqual(dataWall.failures.map(entry => entry.status), ['unavailable'])
assert.equal(dataWall.groups[0].count, 4)
assert.equal(toolGroupLabel(dataWall.groups[0]), '板块成分股 ×4（已返回部分数据、已返回旧数据、已停止、未完成）')
assert.equal(toolStatusText('unavailable'), '未取到数据')

// 空输入：不造组
assert.deepEqual(toolWallOf([]), {groups: [], failures: [], total: 0})
assert.deepEqual(toolWallOf(null), {groups: [], failures: [], total: 0})

console.log('PASS toolWallModel: 同名成功合并 ×12/×3、失败 2 条独立、总数 17、失败判定与原因口径')
