import {z} from 'zod'
import {defineCommand, opsLog, undo} from '../core/commands'

// 操作记录与撤销（契约 §8 最后一条：每条命令进记录，有 undo 的可一键撤销）。
// 界面上的入口在侧栏「操作」，这里是同一份记录的命令侧：模型回看用 history.list，
// 回退用 history.undo。撤销本身不进记录、也没有 undo，所以模型调它必先经用户确认。

const MAX_LIST = 100
const DEFAULT_LIST = 20

function view(limit: number) {
  const all = opsLog.get()
  const open = all.filter(o => o.undoable && !o.undone)
  return {
    total: all.length,
    /** 下一步能撤的是哪条；没有就是 null */
    nextUndo: open.length ? open[open.length - 1].seq : null,
    ops: all.slice(-limit).reverse().map(o => ({
      seq: o.seq,
      time: o.time,
      source: o.source,
      id: o.id,
      title: o.title,
      /** 用户看得懂的那句（与操作页同一份，R-WB-023）；id/params 只作诊断 */
      text: o.text ?? o.title,
      params: o.params,
      ok: o.ok,
      error: o.error ?? null,
      undoable: o.undoable && !o.undone,
      undone: !!o.undone,
      /** 被一次编辑事务取消时整份作废（与逐条撤销分开：这里没执行它的 undo） */
      rolledBack: !!o.rolledBack,
    })),
  }
}

defineCommand({
  id: 'history.list',
  title: '查看操作记录：谁做的、什么命令、参数、成没成、还能不能撤销（新的在上）',
  params: z.object({limit: z.number().int().min(1).max(MAX_LIST).optional().describe(`要几条，默认 ${DEFAULT_LIST}`)}),
  risk: 'read',
  log: false,
  run: ({limit}) => view(limit ?? DEFAULT_LIST),
})

defineCommand({
  id: 'history.undo',
  title: '撤销最近一步操作；给 seq 撤销指定那条。撤销按顺序，后面还有可撤销操作时会拒绝',
  params: z.object({seq: z.number().int().optional().describe('history.list 里的 seq；不给就是最近一步')}),
  risk: 'edit',
  // 撤销不新增记录、也不进撤销栈（R-WB-023）：只把原条目标「已撤」。界面按钮与模型走同一条路。
  log: false,
  async run({seq}) {
    const r = await undo(seq)
    if (!r.ok) throw new Error(r.error)
    return r.result
  },
})
