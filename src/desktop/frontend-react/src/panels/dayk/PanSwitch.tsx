import {BoxSelect} from 'lucide-react'
import type {PanelInstance} from '../../core/appState'
import {execute} from '../../core/commands'
import {createStore, useStore} from '../../core/store'
import {cn} from '../../lib/cn'

// 日K 容器头的「框选」开关（R-WB-057，用户 2026-11-17 改口径）：
// 默认拖动即平移（价格区、量能区都可以拖）；点这个按钮进入框选，价格区拖动框选区间，
// 量能区按住仍可平移；再点一次回到拖动平移。
// 按容器 id 记，属界面状态、不入存档：开关是当下手感，不是数据口径。
// 点按钮走 chart.setPan 命令（FR-09）：模型与按钮同一条路，开关也能进批量与撤销。

export const daykPan = createStore<Record<string, boolean>>({})

/** 是否处于拖动平移：没点过（缺省）就是平移；只有显式关掉（false）才是框选。
 *  手势仲裁与按钮读数都用它，避免「缺省值」在两个地方各写一份。 */
export function daykPanning(panelId: string): boolean {
  return daykPan.get()[panelId] !== false
}

export function DayKPanSwitch({panel}: {panel: PanelInstance}) {
  const panning = useStore(daykPan, s => s[panel.id] !== false)
  const brush = !panning
  return (
    <button
      type="button"
      aria-pressed={brush}
      aria-label={`框选：${brush ? '开' : '关'}`}
      title={
        brush
          ? '框选：开 —— 价格区拖动框选区间，量能区按住仍可平移；再点一次回到拖动平移'
          : '框选：关 —— 按住拖动平移窗口（价格区、量能区都可以）；点一下开始框选区间'
      }
      onClick={() => execute('chart.setPan', {panelId: panel.id, on: brush}, 'user')}
      className={cn(
        'grid h-[26px] w-[26px] place-items-center rounded-[7px] transition-colors',
        brush ? 'bg-accent text-white hover:bg-accent/85' : 'text-muted hover:bg-hover hover:text-fg',
      )}
    >
      <BoxSelect size={14} />
    </button>
  )
}
