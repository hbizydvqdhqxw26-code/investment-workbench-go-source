import {execute} from '../core/commands'
import {pointer} from '../core/uiState'

// 焦点进 AI 侧栏时撤掉画布上的容器选中强调（R-WB-194 现象 5）：同一时刻只有一处强调色。
// 选中本身记的是「最近点过谁」，这里只清视觉强调，不改任何业务状态。

export function blurCanvasSelection(): void {
  if (pointer.get().selectedPanel) void execute('panel.select', {panelId: null})
}
