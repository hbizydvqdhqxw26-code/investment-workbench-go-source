import {useState} from 'react'
import {PanelStatusBar} from '../../canvas/PanelStates'
import {InlineCitation} from '../../ui/HoverCard'
import {SelectMenu} from '../../ui/SelectMenu'
import {ToolbarButton} from '../../ui/Toolbar'
import {previewState, StateMatrix} from './StateMatrix'

const BUTTON_VARIANTS = ['quiet', 'subtle', 'outline'] as const
const BUTTON_LABELS = {
  quiet: 'quiet（默认无框）',
  subtle: 'subtle（淡槽）',
  outline: 'outline（描边）',
} as const

const MENU_OPTIONS = [
  {value: 'change_pct', label: '按涨幅'},
  {value: 'amount', label: '按成交额'},
  {value: 'main_net', label: '按主力净额'},
] as const

const CITATION_TONES = [
  {tone: 'muted', label: '东财 · 15:00', desc: '页脚常态依据'},
  {tone: 'subtle', label: '全市场快照', desc: '中性标签'},
  {tone: 'accent', label: '已引用 · 分时', desc: '强调与链接'},
  {tone: 'warn', label: '部分缺失', desc: '缺页或超时'},
  {tone: 'up', label: '4板', desc: '涨停/强势微标'},
  {tone: 'down', label: '跌停', desc: '跌停微标'},
] as const

export function ShowcasePrimitives() {
  const [sortVal, setSortVal] = useState('change_pct')

  return (
    <div className="flex flex-col gap-5">
      <section id="primitives-matrix" aria-labelledby="primitives-matrix-h" className="rounded-panel bg-panel p-4 sm:p-5">
        <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
          <h2 id="primitives-matrix-h" className="text-[14px] font-semibold">免交互钉死状态矩阵（StateMatrix）</h2>
          <span className="text-[11.5px] text-muted">状态名仅在列头标注，悬停 / 聚焦 / 按下 / 禁用无需操作即可同屏验收</span>
        </div>

        <StateMatrix
          rows={BUTTON_VARIANTS}
          rowLabels={BUTTON_LABELS}
          render={(variant, state) => (
            <ToolbarButton variant={variant} {...previewState(state)}>
              按题材归组
            </ToolbarButton>
          )}
        />

        <div className="mt-4 border-t border-row-line pt-4">
          <div className="mb-2 text-[12px] font-medium text-muted">下拉选择菜单与微胶囊（SelectMenu · InlineCitation）</div>
          <div className="flex flex-wrap items-center gap-2.5">
            <SelectMenu ariaLabel="样例排序菜单-淡槽" variant="subtle" value={sortVal} options={MENU_OPTIONS} onChange={setSortVal} />
            <SelectMenu ariaLabel="样例排序菜单-无框" variant="quiet" value={sortVal} options={MENU_OPTIONS} onChange={setSortVal} />
            <SelectMenu ariaLabel="样例排序菜单-描边" variant="outline" value={sortVal} options={MENU_OPTIONS} onChange={setSortVal} />
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            {CITATION_TONES.map(item => (
              <InlineCitation
                key={item.tone}
                tone={item.tone}
                size={item.tone === 'up' || item.tone === 'down' ? 'xs' : 'sm'}
                label={item.label}
                heading={item.desc}
                facts={[
                  {label: '语义角色', value: item.tone},
                  {label: '基准日期', value: '2026-11-06 15:00'},
                ]}
              />
            ))}
          </div>
        </div>

        <div className="mt-4 border-t border-row-line pt-4">
          <div className="mb-2 text-[12px] font-medium text-muted">文档流状态横条（PanelStatusBar 五态）</div>
          <div className="flex flex-col gap-2">
            <PanelStatusBar tone="stale" asOf="2026-11-06 15:00" className="mx-0 my-0">
              本次未更新：行情源超时（保留旧图旧表，突出旧数据时点）
            </PanelStatusBar>
            <PanelStatusBar tone="partial" className="mx-0 my-0">
              已取 42 / 源共 56 只（第 2 页超时，已取数据照常可读）
            </PanelStatusBar>
            <PanelStatusBar tone="empty" className="mx-0 my-0">
              源正常返回，确认命中 0 家（中性灰底，不使用警示色）
            </PanelStatusBar>
            <PanelStatusBar tone="error" className="mx-0 my-0">
              炸板池首次未取到（无缓存错误，与真实 0 家严格分开）
            </PanelStatusBar>
            <PanelStatusBar tone="info" className="mx-0 my-0">
              当前为开发态 2026-11-06 归档回放，不写入正式用户配置
            </PanelStatusBar>
          </div>
        </div>
      </section>
    </div>
  )
}
