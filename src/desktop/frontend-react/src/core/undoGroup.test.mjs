import assert from 'node:assert/strict'
import {pickUndo} from './undoGroup.ts'

// 运行：node --experimental-strip-types src/core/undoGroup.test.mjs
// 契约 T06 第 5 条：批量命令整批一次撤销；stopOnError 留下的半批只撤真的落下去的那几条。

let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

const entry = (seq, group, undoable = true, undone = false) => ({seq, group, undoable, undone})

// 1. 没分组：与以前一样，撤最后一条
eq(pickUndo([entry(1, undefined), entry(2, undefined)]), {ok: true, seqs: [2]}, '未分组只撤最后一条')

// 2. 一次批量（3 条同组）：撤一次就把整组交回去，从后往前
eq(pickUndo([entry(1, undefined), entry(2, 'b1'), entry(3, 'b1'), entry(4, 'b1')]), {ok: true, seqs: [2, 3, 4]}, '整批一次撤销')
eq(pickUndo([entry(2, 'b1'), entry(3, 'b1'), entry(4, 'b1')], 2), {ok: true, seqs: [2, 3, 4]}, '指定组内任一条，撤的都是整组')

// 3. 两批：后一批还在时不许跳过它撤前一批
eq(
  pickUndo([entry(1, 'b1'), entry(2, 'b1'), entry(3, 'b2')], 1),
  {ok: false, error: '撤销要按顺序：这条之后还有 1 条可撤销的操作，先撤后面的'},
  '后面还有别的批次就先撤后面',
)

// 4. stopOnError 的半批：只有真正记录过的成员进清单（失败那条没存 undo），已撤过的不重复撤
eq(pickUndo([entry(1, 'b1'), entry(2, 'b1'), entry(3, 'b1', false), entry(4, 'b1', true, true)]), {ok: true, seqs: [1, 2]}, '半批只撤落下去的那几条')

// 5. 反例与边界
eq(pickUndo([]), {ok: false, error: '没有可撤销的操作'}, '空栈')
eq(pickUndo([entry(1, 'b1', true, true)]), {ok: false, error: '没有可撤销的操作'}, '全撤完等于没有可撤销的操作')
eq(pickUndo([entry(1, 'b1')], 9), {ok: false, error: '没有第 9 条记录'}, '指定不存在的记录')
eq(pickUndo([entry(1, 'b1', false)]), {ok: false, error: '没有可撤销的操作'}, '不可撤销的记录不进清单')

console.log(`PASS core.undoGroup: ${n} 条断言全部通过`)
