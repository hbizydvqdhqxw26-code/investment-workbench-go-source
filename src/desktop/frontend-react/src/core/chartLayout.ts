import {app, blankLinks, GRID, type GridItem, type LayoutDef, type PanelInstance} from './appState'

// 超级图表页＝一张独立画布（R-WB-353）：图表本身是画布组件，下面留白由用户按需加组件。
// 这套布局用保留 id `chart`，不进入看盘画布的页签列表；离开图表页时切回原来的看盘布局。

export const CHART_LAYOUT_ID = 'chart'
const CHART_PANEL_ID = 'chart-superchart'

/** 确保图表布局存在；已存在时只补齐缺失的图表格，不改用户已有排布。 */
export function ensureChartLayout(): void {
  const s = app.get()
  if (s.layouts.some(l => l.id === CHART_LAYOUT_ID)) return
  // 图表占上面约三分之二，下面留空位给用户按需加组件（R-WB-353）
  const item: GridItem = {i: CHART_PANEL_ID, x: 0, y: 0, w: GRID.cols, h: 16}
  const panel: PanelInstance = {id: CHART_PANEL_ID, type: 'superchart'}
  const layout: LayoutDef = {
    id: CHART_LAYOUT_ID,
    title: '超级图表',
    links: s.layouts.find(l => l.id === s.activeLayout)?.links ?? blankLinks(),
    items: [item],
  }
  app.set(st => ({...st, layouts: [...st.layouts, layout], panels: {...st.panels, [CHART_PANEL_ID]: panel}}))
}

/** 看盘页签里不该出现图表布局。 */
export function boardLayouts<T extends {id: string}>(layouts: readonly T[]): T[] {
  return layouts.filter(l => l.id !== CHART_LAYOUT_ID)
}
