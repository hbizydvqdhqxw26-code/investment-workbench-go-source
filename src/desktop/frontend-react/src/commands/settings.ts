import {z} from 'zod'
import {app, type AppState} from '../core/appState'
import {defineCommand} from '../core/commands'
import {setActiveAiConfigId} from '../ai/aiConfigs'

// 设置项的修改也是命令（规范 v3 §6），模型同样能调用。MVP 不持久化。

function setting<K extends keyof AppState>(id: string, title: string, key: K, schema: z.ZodType<AppState[K]>, describe?: (v: AppState[K]) => string) {
  defineCommand({
    id,
    title,
    params: z.object({value: schema}),
    risk: 'edit',
    describe: describe ? ({value}: {value: AppState[K]}) => describe(value) : undefined,
    // 点了同一个值不记一条（R-WB-023：没有实际变化的调用不该占操作页）
    changed: ({value}: {value: AppState[K]}, r: {prev: AppState[K]}) => r.prev !== value,
    run({value}) {
      const prev = app.get()[key]
      app.set(s => ({...s, [key]: value}))
      return {prev}
    },
    undo({prev}) { app.set(s => ({...s, [key]: prev})) },
  })
}

setting('settings.setTheme', '切换主题：light 浅色、dark 深色、system 跟随系统', 'theme', z.enum(['light', 'dark', 'system']), v => `主题换成${{light: '浅色', dark: '深色', system: '跟随系统'}[v]}`)
setting('settings.setUpDown', '涨跌颜色：red-up 红涨绿跌（国内习惯）、green-up 绿涨红跌', 'upDown', z.enum(['red-up', 'green-up']), v => `涨跌颜色换成${{'red-up': '红涨绿跌', 'green-up': '绿涨红跌'}[v]}`)
setting('settings.setDensity', '界面密度：standard 标准（行高 29）、compact 紧凑（行高 26）', 'density', z.enum(['standard', 'compact']), v => `界面密度换成${{standard: '标准', compact: '紧凑'}[v]}`)
setting('settings.setRefresh', '盘中刷新间隔（毫秒）', 'refreshMs', z.union([z.literal(3000), z.literal(5000), z.literal(10000)]), v => `刷新间隔改成 ${v / 1000} 秒`)

defineCommand({
  id: 'settings.setAiConfig',
  title: '侧栏默认使用的模型连接（id 为 0 表示用第一条已保存的连接）',
  params: z.object({id: z.number().int().min(0)}),
  risk: 'edit',
  describe: () => '更换 AI 默认模型连接',
  changed(_p: unknown, r: {prev: number | null}) { return app.get().aiConfigId !== r.prev },
  run({id}) {
    const prev = app.get().aiConfigId
    // 默认连接的选择跟着 localStorage 走（R-WB-200 缺陷 5）：重开/刷新后仍是这一条
    setActiveAiConfigId(id)
    return {prev}
  },
  undo({prev}) {
    setActiveAiConfigId(prev)
  },
})
