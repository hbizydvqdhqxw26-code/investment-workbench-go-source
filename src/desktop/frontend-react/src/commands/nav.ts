import {z} from 'zod'
import {app, type PageId} from '../core/appState'
import {defineCommand} from '../core/commands'

const PAGES = ['board', 'fupan', 'review', 'screener', 'market', 'map', 'backtest', 'store', 'ai', 'settings'] as const satisfies readonly PageId[]

defineCommand({
  id: 'nav.go',
  title: '切换页面：board 看盘画布、fupan 复盘（ACP 通用会话 + 每日报告只读）、review 超级图表、screener 选股筛选器、market 市场行情、map 产业地图、backtest 回测、store 组件市场、ai AI 接入、settings 设置',
  params: z.object({page: z.enum(PAGES)}),
  view: true,
  risk: 'edit',
  run({page}) {
    const prev = app.get().page
    app.set(s => ({...s, page}))
    return {prev}
  },
  undo({prev}) { app.set(s => ({...s, page: prev})) },
})

defineCommand({
  id: 'nav.toggle',
  title: '展开或收起左侧导航（收起后只留图标）',
  params: z.object({mini: z.boolean().optional()}),
  view: true,
  risk: 'edit',
  run({mini}) {
    const prev = app.get().navMini
    app.set(s => ({...s, navMini: mini ?? !s.navMini}))
    return {prev}
  },
  undo({prev}) { app.set(s => ({...s, navMini: prev})) },
})

defineCommand({
  id: 'layout.switch',
  title: '切换画布布局（顶栏页签），并回到看盘画布',
  params: z.object({layout: z.string().describe('布局 id：live 盘中、review 复盘、short 短线')}),
  view: true,
  // 纯界面动作默认不进操作页（R-WB-023）；切布局会换整个看板，留一条中文记录，但不占撤销栈
  log: true,
  risk: 'edit',
  run({layout}) {
    const s = app.get()
    if (!s.layouts.some(l => l.id === layout)) throw new Error(`没有布局 ${layout}`)
    const prev = {layout: s.activeLayout, page: s.page}
    app.set(x => ({...x, activeLayout: layout, page: 'board'}))
    return prev
  },
  describe({layout}) {
    const l = app.get().layouts.find(x => x.id === layout)
    return `切换到布局「${l?.title ?? layout}」`
  },
  // 已经在看这套布局、又在看盘页：什么都没变，不记（run 返回的是改之前的 {layout, page}）
  changed({layout}, r: {layout: string; page: string}) {
    return !(r.layout === layout && r.page === 'board')
  },
  undo(prev) { app.set(s => ({...s, activeLayout: prev.layout, page: prev.page})) },
})

defineCommand({
  id: 'ai.toggleSidebar',
  title: '展开或收起 AI 侧栏（Ctrl+J）',
  params: z.object({open: z.boolean().optional()}),
  view: true,
  risk: 'edit',
  run({open}) {
    const prev = app.get().aiOpen
    app.set(s => ({...s, aiOpen: open ?? !s.aiOpen}))
    return {prev}
  },
  undo({prev}) { app.set(s => ({...s, aiOpen: prev})) },
})
