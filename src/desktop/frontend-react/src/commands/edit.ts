import {z} from 'zod'
import {defineCommand, noteOp, opsMark, rollbackOpsAfter} from '../core/commands'
import {abortEdit, beginEdit, commitEdit, endTurn, openEdits, setEditAbortReporter} from '../core/edit'
import {showToast} from '../core/toast'

// 编辑事务的命令侧（WB-030 / WB-038）：界面把「一次结构性操作」包成 begin → 若干命令 → commit，
// 中途任一命令失败或用户取消就 abort，整份回到快照。命令名与参数就是契约：
//   edit.begin   {label?, source?} → {token, label, source, at, layoutId, opsMark}
//   edit.commit  {token}           → {token, label, layoutId}
//   edit.abort   {token}           → {token, label, layoutId, rolledBack: [seq…]}
//   edit.endTurn {turnId?}         → {turnId, aborted: [{token, label, source}…]}
//   edit.list    {}                → {edits: [{token, label, source, at, layoutId, opsMark, capMs, elapsedMs}…]}
// 三个写命令本身不进撤销栈（没有 undo）：事务是「怎么改」的边界，不是一次可撤的改动。
// 取消时把事务里已入栈的步骤标为已回滚，规则与原因见 core/edit.ts 顶部注释（② 撤销历史）。
//
// 没人收尾的事务（超时 / AI 轮次结束）由 core/edit.ts 自动取消，这里注册 reporter 补两件事：
// 把事务里的步骤标为已回滚（撤销栈归命令层管），以及在操作记录与侧栏写一句「已回到编辑前」。
// 侧栏「操作」页直接渲染 opsLog，失败记录的 error 会显示出来；另弹一条提示，不管侧栏停在哪一页都看得见。

const HOLD_TIP_MS = 8000

/** 上限写成人话：默认 10 分钟 →「10 分钟」；回放注入 3 秒 →「3 秒」。 */
function capText(ms: number): string {
  return ms >= 60000 ? `${Math.round(ms / 60000)} 分钟` : `${Math.max(1, Math.round(ms / 1000))} 秒`
}

setEditAbortReporter(({token, reason, capMs}) => {
  const msg = reason === 'timeout'
    ? `布局编辑超过 ${capText(capMs)}未完成，已回到编辑前`
    : 'AI 的布局编辑未完成，已回到编辑前'
  rollbackOpsAfter(token.opsMark)
  noteOp({
    source: token.source,
    id: reason === 'timeout' ? 'edit.timeout' : 'edit.turnEnd',
    title: msg,
    params: {token: token.token, label: token.label},
    undoable: false,
    ok: false,
    error: msg,
  })
  showToast(msg, {tone: 'warn', ms: HOLD_TIP_MS})
})

defineCommand({
  id: 'edit.begin',
  title: '开始一次布局编辑事务：先冻结当前布局（几何、容器 id/type/params、联动组与标的）为快照；此后任何一步失败或取消都能整份回到这里（自动保存会挂起，超过上限自动回到编辑前）',
  params: z.object({
    label: z.string().optional().describe('这次编辑做什么，写进操作记录，如「插入盘口」'),
    source: z.enum(['user', 'ai']).optional().describe('谁开的：用户为 user（缺省）；模型这一轮为 ai，轮次结束仍未提交就自动回到编辑前'),
  }),
  risk: 'edit',
  log: false,
  run({label, source}) {
    const t = beginEdit(label?.trim() || '编辑事务', opsMark(), source ?? 'user')
    return {token: t.token, label: t.label, source: t.source, at: t.at, layoutId: t.layoutId, opsMark: t.opsMark}
  },
})

defineCommand({
  id: 'edit.commit',
  title: '提交编辑事务：丢掉快照，保留这次的全部改动，并放行自动保存',
  params: z.object({token: z.string().min(1).describe('edit.begin 给的 token')}),
  risk: 'edit',
  log: false,
  run({token}) {
    const t = commitEdit(token)
    return {token: t.token, label: t.label, layoutId: t.layoutId}
  },
})

defineCommand({
  id: 'edit.abort',
  title: '取消编辑事务：整份回到开始前的快照（布局几何、容器、联动组、引用都还原），并放行自动保存',
  params: z.object({token: z.string().min(1).describe('edit.begin 给的 token')}),
  risk: 'edit',
  log: false,
  run({token}) {
    const t = abortEdit(token)
    // 事务里已入栈的步骤整批作废：它们存的是中途状态的前一份，不能留到取消之后再撤
    return {token: t.token, label: t.label, layoutId: t.layoutId, rolledBack: rollbackOpsAfter(t.opsMark)}
  },
})

/** 轮次结束（Go 事件 wb:turn 的 end，或开发钩子 window.__wbTurnEnd）：AI 这一轮没提交的事务整份回滚。
 *  内部收尾动作，不算用户/AI 的一次操作，所以不进记录（真正回滚的那一笔由 reporter 写）。
 *  以 source='user' 调用（见 ai/turnBridge 与 main.tsx），不走模型确认。 */
defineCommand({
  id: 'edit.endTurn',
  title: '一轮结束：把这一轮还没提交的 AI 布局编辑整份回到编辑前（用户自己开的事务不动，只受上限约束）',
  params: z.object({turnId: z.string().optional().describe('Go 事件给的轮次 id，只用于留痕')}),
  risk: 'edit',
  log: false,
  run({turnId}) {
    const aborted = endTurn()
    return {turnId: turnId ?? '', aborted: aborted.map(t => ({token: t.token, label: t.label, source: t.source}))}
  },
})

defineCommand({
  id: 'edit.list',
  title: '查看还没提交/取消的编辑事务：来源、开始时间、已挂时长与上限（正常情况下应当是空的）',
  params: z.object({}),
  risk: 'read',
  log: false,
  run: () => ({edits: openEdits()}),
})
