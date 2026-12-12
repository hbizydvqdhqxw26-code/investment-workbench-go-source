/**
 * 前端依赖边界（R-WB-227）：谁可以引用谁，用 dependency-cruiser 表达，
 * 不自己写 import 解析器（AGENTS.md：复杂开发优先借用成熟开源）。
 *
 * 分层自下而上：
 *   lib        纯工具（格式化 / 样式合并 / 表格列），不认任何应用层
 *   ui         通用控件（ScrollArea），只认 lib
 *   views      通用画法（计量条、双极条、分段条……），只认 lib；面板、画布、AI 都可以用
 *   core       状态、后端绑定、领域模型
 *   commands   命令登记表——唯一允许「往上接」的接线层（把面板命令登记进来）
 *   canvas     画布与容器
 *   panels     业务面板
 *   ai         AI 侧栏与对话
 *   shell      应用外壳（顶栏 / 导航 / 命令面板）
 *   pages      整页（AI 接入、设置）
 *   App.tsx    顶层装配
 *
 * 只登记反方向引用——那种「改下层要连带改上层」的越层；同层互相引用不设限。
 * 2026-11-11 首次登记 2 条存量越层引用（lib→core、core→panels）；当天两条都改为下移：
 * 零依赖的钟点模块由 core/tradingWindow.ts 移到 lib/tradingWindow.ts，
 * 快照就绪判定由 panels/breadth/model.ts 移到 core/overviewModel.ts，清单归零。
 * 之后仍用 baseline + shrink-only 守住：只减不增，再出现越层引用时检查直接报错。
 */
module.exports = {
  forbidden: [
    {
      name: 'lib-is-leaf',
      comment: 'lib 是纯工具层：只依赖第三方与自身，不引任何应用层（含 ui）。',
      severity: 'error',
      from: {path: '^src/lib/'},
      to: {path: '^src/(core|commands|canvas|panels|ai|shell|pages|ui|views)/'},
    },
    {
      name: 'ui-stays-generic',
      comment: 'ui 是通用控件：只认 lib，不认识业务状态与页面。',
      severity: 'error',
      from: {path: '^src/ui/'},
      to: {path: '^src/(core|commands|canvas|panels|ai|shell|pages|views)/'},
    },
    {
      name: 'views-stay-generic',
      comment: 'views 是通用画法：只认 lib，不认识业务状态、面板与页面；数据由调用方传入。',
      severity: 'error',
      from: {path: '^src/views/'},
      to: {path: '^src/(core|commands|canvas|panels|ai|shell|pages|ui)/'},
    },
    {
      name: 'core-below-ui',
      comment: 'core 是状态与模型层，不引界面层与命令登记表；界面只从 core 读事实。',
      severity: 'error',
      from: {path: '^src/core/'},
      to: {path: '^src/(commands|canvas|panels|ai|shell|pages)/'},
    },
    {
      name: 'ai-below-shell',
      comment: 'ai 侧栏只认 core / lib / ui，不引面板、画布、外壳与命令登记表。',
      severity: 'error',
      from: {path: '^src/ai/'},
      to: {path: '^src/(commands|canvas|panels|shell|pages)/'},
    },
    {
      name: 'panels-not-ai-shell',
      comment: '业务面板不认识 AI 侧栏、应用外壳与整页；需要通用能力就下沉到 core / lib / ui。',
      severity: 'error',
      from: {path: '^src/panels/'},
      to: {path: '^src/(ai|shell|pages)/'},
    },
    {
      name: 'canvas-not-ai-panels',
      comment: '画布与容器不认识 AI 侧栏、业务面板的模型、外壳与整页。',
      severity: 'error',
      from: {path: '^src/canvas/'},
      to: {path: '^src/(ai|panels|shell|pages)/'},
    },
    {
      name: 'shell-not-panels-pages',
      comment: '应用外壳不认识具体面板与整页。',
      severity: 'error',
      from: {path: '^src/shell/'},
      to: {path: '^src/(panels|pages)/'},
    },
    {
      name: 'commands-not-shell-pages',
      comment: 'commands 是接线层（可以接上层的面板 / 画布 / ai），但不认识外壳与整页。',
      severity: 'error',
      from: {path: '^src/commands/'},
      to: {path: '^src/(shell|pages)/'},
    },
    {
      name: 'floating-ui-single-facade',
      comment: 'Floating UI 由 FloatingSurface 统一接入。',
      severity: 'error',
      from: {path: '^src/', pathNot: '^src/ui/FloatingSurface\\.tsx$'},
      to: {path: '^node_modules/@floating-ui/'},
    },
    {
      name: 'echarts-single-facade',
      comment: 'ECharts 由 EChartsHost 统一接入。',
      severity: 'error',
      from: {path: '^src/', pathNot: '^src/views/EChartsHost\\.tsx$'},
      to: {path: '^node_modules/echarts(?:/|$)'},
    },
    {
      name: 'rgl-single-facade',
      comment: 'react-grid-layout 由画布宿主与布局计算入口统一接入。',
      severity: 'error',
      from: {path: '^src/', pathNot: '^src/(canvas/(Canvas|StageHost)\\.tsx|core/layoutAuto\\.ts)$'},
      to: {path: '^node_modules/react-grid-layout(?:/|$)'},
    },
  ],
  options: {
    // 保留指向第三方包的直接依赖边，包括包内的 dist/ 入口。
    doNotFollow: {path: '(^|/)node_modules/'},
    exclude: {path: '^(?!node_modules/)((dist|tmp)/|.*/(dist|tmp)/)'},
    tsPreCompilationDeps: true,
    enhancedResolveOptions: {
      exportsFields: ['exports'],
      conditionNames: ['import', 'require', 'node', 'default'],
    },
    reporterOptions: {
      text: {highlightFocused: true},
    },
  },
}
