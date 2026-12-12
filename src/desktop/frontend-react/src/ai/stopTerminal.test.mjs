import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {terminalOf} from './stopTerminal.ts'

// WB-AI-STOP-CANCEL-TERMINAL-GO-20261112-01（R-WB-260）：停止是显式动作。
// 运行：node --experimental-strip-types src/ai/stopTerminal.test.mjs
//
// chatClient.ts 在 node 下不能直接导入（它 import 无扩展名的 ../core/*），
// 所以终态分派的「顺序」在这里按同一条状态机走一遍（应用终态事件 → 清 currentId/stopping），
// 接线本身在 chatClient.ts 源码上钉住：错误分支必须先问 terminalOf 再翻译错误原文。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }
const ok = (v, msg) => { assert.ok(v, msg); n += 1 }

// 1. 单事件：三类终态 × 是否按了停止
eq(terminalOf('error', 'm1', 'm1', null), 'error', '没按停止的真实错误仍收成 error（队列暂停）')
eq(terminalOf('error', 'm1', 'm1', 'm1'), 'cancelled', '按了停止的同一轮收到 error → 已停止')
eq(terminalOf('cancelled', 'm1', 'm1', 'm1'), 'cancelled', '取消事件照常收成已停止')
eq(terminalOf('cancelled', 'm1', 'm1', null), 'cancelled', '没有按停止也会收到 cancelled（父 ctx 取消）')
eq(terminalOf('done', 'm1', 'm1', 'm1'), 'done', '停止前答案已跑完 → done')
eq(terminalOf('error', 'm1', 'm1', 'm2'), 'error', 'stopping 记的是别的轮次时不折叠')
eq(terminalOf('error', 'm1', null, 'm1'), null, '孤儿事件（currentId 已清）丢弃')
eq(terminalOf('cancelled', 'm0', 'm1', null), null, '非当前轮的事件丢弃')

// 2. 顺序：与 chatClient 一样，终态到达后清 currentId、清本轮 stopping
const run = (stopping, events) => {
  const state = {currentId: 'm1', stopping, terminals: []}
  for (const [kind, id] of events) {
    const t = terminalOf(kind, id, state.currentId, state.stopping)
    if (t === null) continue
    state.currentId = null
    if (state.stopping === id) state.stopping = null
    state.terminals.push(t)
  }
  return state.terminals
}

// 批次门失败项 3 的原始顺序：错误帧先到、cancelled 后到。折叠后只有「已停止」，不再有失败终态。
eq(run('m1', [['error', 'm1'], ['cancelled', 'm1']]), ['cancelled'], '错误帧先到、cancelled 后到 → 只有已停止')
// 没按停止的真实错误：failure 先落定，随后的 cancelled 因 currentId 已清被丢弃——终态仍是失败。
eq(run(null, [['error', 'm1'], ['cancelled', 'm1']]), ['error'], '真实错误先到 → 失败，后到的 cancelled 不覆盖')
// Go 修好后的正常取消顺序：先 cancelled；其后即使再漏进错误帧也丢。
eq(run('m1', [['cancelled', 'm1'], ['error', 'm1']]), ['cancelled'], '先 cancelled 后 error → 已停止')
eq(run(null, [['cancelled', 'm1']]), ['cancelled'], '取消事件单独到达 → 已停止')
eq(run('m1', [['done', 'm1']]), ['done'], '停止与完成同时到达 → 完成')
eq(run(null, [['error', 'm2']]), [], '别的轮次的错误不结束本轮')

// 3. 队列语义：只有 error 终态会暂停队列；折叠后的已停止必须走续发那条路
const clientSrc = readFileSync(new URL('./chatClient.ts', import.meta.url), 'utf8')
ok(/if \(status === 'error'\) pauseSendQueue\('上一轮失败'\)/.test(clientSrc), 'finishTurn：error 暂停队列')
ok(/else void drainSendQueue\(\)/.test(clientSrc), 'finishTurn：其余终态（含已停止）续发排队')

// 4. 接线：错误分支先过 terminalOf，再翻译错误原文
ok(clientSrc.includes("import {terminalOf} from './stopTerminal'"), 'chatClient 引入终态分派')
const foldAt = clientSrc.indexOf("terminalOf('error', e.id, currentId, stopping) === 'cancelled'")
const translateAt = clientSrc.indexOf('chatErrorText(e.error)')
ok(foldAt > 0, '错误分支先问 terminalOf')
ok(foldAt < translateAt, '折叠发生在翻译错误原文之前（原始英文不进气泡）')
const fold = clientSrc.slice(foldAt, translateAt)
ok(/currentId = null/.test(fold) && /stopping = null/.test(fold), '折叠后清 currentId 与 stopping')
ok(/finishTurn\(e\.id, 'cancelled'\)/.test(fold), '折叠后按已停止收尾')
ok(/case 'done':[\s\S]*?if \(stopping === e\.id\) stopping = null/.test(clientSrc), 'done 清本轮 stopping')
ok(/case 'cancelled':[\s\S]*?if \(stopping === e\.id\) stopping = null/.test(clientSrc), 'cancelled 清本轮 stopping')
ok(/stopping = id/.test(clientSrc), 'stopping 只由 stopChat 置位')

console.log(`stopTerminal: ${n} 项通过`)
