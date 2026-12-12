import assert from 'node:assert/strict'
import {mergePanelParams} from './panelParams.ts'

// 运行：node --experimental-strip-types src/commands/panelParams.test.mjs
// panel.setParams 按浅合并落盘：模型只传 {groupId:3} 时不能把容器原有的 symbol 抹掉；
// 显式传 null 才删键。命令模块用的是无扩展名相对导入（Node 解析不到 core/appState），
// 这里测它调用的纯函数。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

// 1. Router 指定的用例：先 symbol，再 groupId，symbol 必须还在
let params = mergePanelParams(undefined, {symbol: '600519'})
params = mergePanelParams(params, {groupId: 3})
eq(params, {symbol: '600519', groupId: 3}, '两次 setParams 浅合并')

// 2. 旧调用方（自己 spread）行为不变
eq(mergePanelParams({symbol: '600519', groupId: 2}, {groupId: 2}), {symbol: '600519', groupId: 2}, '重复写同一个值')

// 3. 显式 null 删键；其他键保留
eq(mergePanelParams({symbol: '600519', groupId: 3}, {symbol: null}), {groupId: 3}, 'null 删键')
eq(mergePanelParams({symbol: '600519'}, {symbol: null, groupId: 4}), {groupId: 4}, '删键与写入同一批')

// 4. 不改原对象（命令层可以拿 prev 做对照）
const prev = {group: 1}
const next = mergePanelParams(prev, {group: 2, extra: true})
eq(prev, {group: 1}, 'prev 未被修改')
eq(next, {group: 2, extra: true}, '返回新对象')

// 5. 空 patch 不丢已有参数
eq(mergePanelParams({a: 1}, {}), {a: 1}, '空 patch 原样保留')

// 6. 值是 false / 0 / 空串时不能当成删除
eq(mergePanelParams({a: 1}, {a: false, b: 0, c: ''}), {a: false, b: 0, c: ''}, 'false/0/空串照常写入')

// 7. `__proto__` 不改原型（zod 会丢这个键；纯函数被直接调用时自己兜住）
const polluted = mergePanelParams({}, JSON.parse('{"__proto__":{"x":1}}'))
eq(polluted, {}, '__proto__ 被跳过')
eq(Object.getPrototypeOf(polluted), Object.prototype, '原型未被改')

console.log(`PASS commands.panelParams: ${n} 条断言全部通过`)
