import {useRef, useState} from 'react'
import {SlidersHorizontal} from 'lucide-react'
import type {PanelInstance} from '../../core/appState'
import {execute} from '../../core/commands'
import {cn} from '../../lib/cn'
import {FloatingSurface} from '../../ui/FloatingSurface'
import {MAIN_INDICATORS, SUB_INDICATORS, selectionOf, type MainIndicator, type SubIndicator} from './indicators'
import {DayKPanSwitch} from './PanSwitch'

// 日K 容器头的指标开关（FR-05）：主图叠加（MA/BOLL，可都不选）与副图（VOL/MACD/KDJ/无）。
// 选择存容器参数 params.indicators（随布局存档），点按钮走 chart.setIndicators 命令——
// 模型与按钮同一条路，改动进操作记录、可撤销；数值仍由投影层算一次，这里只切「画哪些」。
// 菜单由 FloatingSurface 挂到 body 并托管避让，窄容器或贴近画布边缘时也不会被裁掉。

const MAIN_LABEL: Record<MainIndicator, string> = {MA: '均线 MA', BOLL: '布林 BOLL'}
const SUB_LABEL: Record<SubIndicator, string> = {VOL: '成交量', MACD: 'MACD', KDJ: 'KDJ'}

export function DayKIndicatorSwitch({panel}: {panel: PanelInstance}) {
  const sel = selectionOf(panel.params?.indicators)
  const [open, setOpen] = useState(false)
  const btn = useRef<HTMLButtonElement>(null)

  const mainText = sel.main.length ? sel.main.join('+') : '无叠加'
  const subText = sel.sub ? SUB_LABEL[sel.sub] : '无副图'
  const toggleMain = (m: MainIndicator, on: boolean) => {
    const next = on ? [...sel.main, m] : sel.main.filter(x => x !== m)
    void execute('chart.setIndicators', {panelId: panel.id, main: next}, 'user')
  }
  const setSub = (s: SubIndicator | null) => {
    void execute('chart.setIndicators', {panelId: panel.id, sub: s}, 'user')
    setOpen(false)
  }

  return (
    <div className="relative flex-none">
      <button
        ref={btn}
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={`指标：主图 ${mainText}，副图 ${subText}`}
        title={`指标：主图 ${mainText}，副图 ${subText}`}
        onClick={() => setOpen(o => !o)}
        className={cn('grid h-[26px] w-[26px] place-items-center rounded-[7px]', open ? 'bg-hover text-fg' : 'text-muted hover:bg-hover hover:text-fg')}
      >
        <SlidersHorizontal size={14} />
      </button>
      <FloatingSurface
        open={open}
        onClose={() => setOpen(false)}
        anchorRef={btn}
        placement="bottom-end"
        offsetPx={4}
        role="menu"
        ariaLabel="指标"
        className="w-[184px] rounded-panel border border-line bg-float p-1 shadow-float"
      >
        <p className="px-2 pt-1 pb-0.5 text-[10.5px] text-faint">主图叠加</p>
        {MAIN_INDICATORS.map(m => (
          <button
            key={m}
            type="button"
            role="menuitemcheckbox"
            aria-checked={sel.main.includes(m)}
            onClick={() => toggleMain(m, !sel.main.includes(m))}
            className="flex w-full items-center gap-2 rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover"
          >
            <span className={cn('grid size-3.5 place-items-center rounded-[3px] border', sel.main.includes(m) ? 'border-accent bg-accent text-white' : 'border-field-line')}>
              {sel.main.includes(m) ? '✓' : ''}
            </span>
            <span className="min-w-0 flex-1 truncate">{MAIN_LABEL[m]}</span>
          </button>
        ))}
        <div className="my-1 h-px bg-line" />
        <p className="px-2 pt-1 pb-0.5 text-[10.5px] text-faint">副图</p>
        {SUB_INDICATORS.map(s => (
          <button
            key={s}
            type="button"
            role="menuitemradio"
            aria-checked={sel.sub === s}
            onClick={() => setSub(s)}
            className="flex w-full items-center gap-2 rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover aria-checked:font-medium"
          >
            <span className="min-w-0 flex-1 truncate">{SUB_LABEL[s]}</span>
            {sel.sub === s && <span className="text-faint">·</span>}
          </button>
        ))}
        <button
          type="button"
          role="menuitemradio"
          aria-checked={sel.sub === null}
          onClick={() => setSub(null)}
          className="flex w-full items-center gap-2 rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover aria-checked:font-medium"
        >
          <span className="min-w-0 flex-1 truncate">无副图</span>
          {sel.sub === null && <span className="text-faint">·</span>}
        </button>
      </FloatingSurface>
    </div>
  )
}

/** 日K 容器头的一组开关：拖动平移 / 框选切换（指标统一收口进图内「+ 指标 / 模板」栏，避免双入口重复）。 */
export function DayKHeaderTools({panel}: {panel: PanelInstance}) {
  return <DayKPanSwitch panel={panel} />
}
