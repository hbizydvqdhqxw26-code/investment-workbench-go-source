import {z} from 'zod'
import {app} from '../core/appState'
import {defineCommand} from '../core/commands'
import {fupanState, selectDay, setView} from '../core/fupanState'

// 「复盘」页视图与日期切换命令：主区为 ACP 通用会话，每日报告与实况轴仅保留只读查看；
// 原工作流运行 / 局部重跑 / 拉分支 / 固化 / 切节点引擎命令已按 P5 口径撤下。

const goFupan = () => { if (app.get().page !== 'fupan') app.set(s => ({...s, page: 'fupan'})) }

defineCommand({
  id: 'fupan.setView',
  title: '切换复盘页视图：session 通用会话（默认）/ report 每日报告只读查看',
  params: z.object({view: z.enum(['session', 'report'])}),
  view: true,
  log: false,
  risk: 'edit',
  run({view}) {
    goFupan()
    const prev = fupanState.get().view
    setView(view)
    return {prev}
  },
})

defineCommand({
  id: 'fupan.selectDay',
  title: '复盘页每日报告与实况轴切到某个交易日（YYYY-MM-DD，只读查看）',
  params: z.object({day: z.string().regex(/^\d{4}-\d{2}-\d{2}$/)}),
  view: true,
  log: false,
  risk: 'edit',
  async run({day}) {
    goFupan()
    await selectDay(day)
    return {day}
  },
})
