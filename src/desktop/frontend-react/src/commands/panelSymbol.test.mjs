import assert from 'node:assert/strict'
import {panelWithSymbol} from './panelSymbol.ts'

// 运行：node --experimental-strip-types src/commands/panelSymbol.test.mjs
// panel.setSymbol 重建容器时不能丢 params（WB-PORT-03 卡外）：
// 旧实现用 {id,type,link,symbol} 重建，模型对自选执行 setSymbol 会把 groupId 清掉。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

const base = {id: 'w1', type: 'watchlist', params: {groupId: 3}, link: '1'}

// 1. Router 指定用例：带 params 的容器 setSymbol 后 params 仍在
const fixed = panelWithSymbol(base, 'sh600519', '贵州茅台')
eq(fixed.params, {groupId: 3}, '固定标的保留 params')
eq(fixed.link, 'none', '固定标的退出联动组')
eq(fixed.symbol, {code: 'sh600519', name: '贵州茅台'}, '写入固定标的')
eq(fixed.id, 'w1', 'id 不变')
eq(fixed.type, 'watchlist', 'type 不变')

// 2. 恢复联动：params 仍在，残留 symbol 清掉
const back = panelWithSymbol(fixed, null)
eq(back.params, {groupId: 3}, '恢复联动保留 params')
eq(back.link, '1', '恢复跟随联动组 1')
eq('symbol' in back, false, '恢复联动不保留固定标的')

// 3. 不改原对象
eq(base, {id: 'w1', type: 'watchlist', params: {groupId: 3}, link: '1'}, '原对象未被修改')
eq('symbol' in base, false, '原对象没被写上 symbol')

// 4. 没有 params 的容器也不凭空造
const bare = panelWithSymbol({id: 'p9', type: 'dayk'}, 'sz300750')
eq('params' in bare, false, '无 params 不凭空出现')
eq(bare.symbol.code, 'sz300750', '固定标的 code 写入')
eq(bare.symbol.name, undefined, 'name 可缺省')

// 5. 其余字段原样保留（防以后加字段又被重建丢掉）
const extra = panelWithSymbol({id: 'x', type: 'dayk', params: {a: 1}, note: 'keep'}, null)
eq(extra.note, 'keep', '未知字段也保留')
eq(extra.params, {a: 1}, 'params 原样保留')

console.log(`PASS commands.panelSymbol: ${n} 条断言全部通过`)
