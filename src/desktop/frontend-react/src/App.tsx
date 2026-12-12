import {useEffect} from 'react'
import {app} from './core/appState'
import {backend} from './core/backend'
import {subscribeDatasetSync} from './core/datasetSync'
import {subscribeDynamicBoardUpdates} from './panels/screener/store'
import {maximize} from './core/maximize'
import {useStore} from './core/store'
import {execute} from './core/commands'
import {showToast} from './core/toast'
import {resolveStockDblClickTarget} from './superchart/target'
import {CHART_LAYOUT_ID, ensureChartLayout} from './core/chartLayout'
import {AiSidebar} from './ai/AiSidebar'
import {Canvas} from './canvas/Canvas'
import {MaximizeHost} from './canvas/MaximizeHost'
import {PointGuide, StageHost} from './canvas/StageHost'
import {PanelLibrary} from './canvas/PanelLibrary'
import {LayoutCenter} from './canvas/LayoutCenter'
import {AiPage} from './pages/AiPage'
import {FupanPage} from './pages/FupanPage'
import {ScreenerPage} from './pages/ScreenerPage'
import {SettingsPage} from './pages/SettingsPage'
import {TodoPage} from './pages/TodoPage'
import {CommandPalette} from './shell/CommandPalette'
import {Nav} from './shell/Nav'
import {ALL_NAV} from './shell/navItems'
import {TopBar} from './shell/TopBar'
import {useDocumentTheme} from './shell/useDocumentTheme'
import {useHotkeys} from './shell/useHotkeys'
import {ConfirmDialog} from './shell/ConfirmDialog'
import {AcpPermissionDialog} from './shell/AcpPermissionDialog'
import {startAcpPermissionBridge} from './core/acpPermission'
import {ToastHost} from './shell/ToastHost'
import {useWindowChrome} from './shell/WindowChrome'
import {showsOutline} from './shell/chromeState'

// 外壳：导航 200 | 页面（顶栏 48 + 画布） | AI 侧栏 384。

/** 离开超级图表页时要回到的看盘布局（不进存档，只在本次会话内记住）。 */
let lastBoardLayout: string | null = null

export function App() {
  useHotkeys()
  useDocumentTheme()
  useEffect(() => {
    const onDatasetChanged = backend().onDatasetChanged
    if (onDatasetChanged) return subscribeDatasetSync(onDatasetChanged)
  }, [])
  useEffect(() => subscribeDynamicBoardUpdates(), [])
  // ACP 权限请求：卸载时把仍在等待的请求按「取消」回传，不留悬挂
  useEffect(() => startAcpPermissionBridge(backend()), [])
  // 任意面板双击证券（整行任意非交互格、证券名称按钮或连板芯片均可触发）：统一归一代码并打开「个股上下文」；
  // 跳转到「超级图表」改由各表格右键菜单「在超级图表中打开」触发，不再要求各面板各自写双击与补前缀。
  useEffect(() => {
    const onDoubleClick = (event: MouseEvent) => {
      const hit = resolveStockDblClickTarget(event.target)
      if (!hit) return
      event.preventDefault()
      event.stopPropagation()
      void execute('stock.openContext', hit).then(r => {
        if (!r.ok) showToast(r.error, {tone: 'error'})
      })
    }
    document.addEventListener('dblclick', onDoubleClick, true)
    return () => document.removeEventListener('dblclick', onDoubleClick, true)
  }, [])
  const page = useStore(app, s => s.page)
  // 超级图表页＝一张独立画布（R-WB-353）：进页切到保留布局 `chart`，离页切回原来的看盘布局。
  useEffect(() => {
    const s = app.get()
    if (page === 'review') {
      if (s.activeLayout !== CHART_LAYOUT_ID) lastBoardLayout = s.activeLayout
      ensureChartLayout()
      if (app.get().activeLayout !== CHART_LAYOUT_ID) app.set(st => ({...st, activeLayout: CHART_LAYOUT_ID}))
    } else if (s.activeLayout === CHART_LAYOUT_ID) {
      const fallback = lastBoardLayout && s.layouts.some(l => l.id === lastBoardLayout)
        ? lastBoardLayout
        : s.layouts.find(l => l.id !== CHART_LAYOUT_ID)?.id ?? s.activeLayout
      app.set(st => ({...st, activeLayout: fallback}))
    }
  }, [page])
  const maxId = useStore(maximize, s => s.panelId)
  // 自绘窗口（R-WB-175）：只有 Wails reactui 构建才有；浏览器预览里一切照旧
  const chrome = useWindowChrome()
  // 整窗放大时外壳与其它格都不能被键盘/读屏碰到；放大的那一格在 Canvas 里保持可用
  const blocked = !!maxId
  const outline = showsOutline(chrome.available, chrome.maximised)
  // 拖动区/描边/按钮都挂在这个标记上：没有 Wails 运行时就不挂，样式与手感都不变
  const shell = chrome.available ? {'data-wails-chrome': '', 'data-chrome-max': chrome.maximised ? '1' : '0'} : undefined

  return (
    <div className="flex h-screen min-w-0" {...shell}>
      {outline && <div className="chrome-outline" aria-hidden />}
      <ConfirmDialog />
      <AcpPermissionDialog />
      <ToastHost />
      <div className="contents" inert={blocked || undefined}><Nav /></div>
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="contents" inert={blocked || undefined}><TopBar chrome={chrome} /></div>
        {page === 'board' ? (
          <div className="flex min-h-0 flex-1">
            <div className="contents" inert={blocked || undefined}><PanelLibrary /></div>
            <Canvas />
            {/* 侧栏常驻（R-WB-194）：收起时是窄条，展开时是面板，都由 AiSidebar 自己画 */}
            <div className="contents" inert={blocked || undefined}><AiSidebar /></div>
          </div>
        ) : page === 'fupan' ? (
          <div className="flex min-h-0 flex-1">
            <div className="min-w-0 flex-1" inert={blocked || undefined}><FupanPage /></div>
          </div>
        ) : page === 'review' ? (
          <div className="flex min-h-0 flex-1">
            <div className="contents" inert={blocked || undefined}><PanelLibrary /></div>
            <Canvas />
          </div>
        ) : (
          <div className="flex min-h-0 flex-1">
            <div className="min-w-0 flex-1" inert={blocked || undefined}>
              {page === 'screener' ? <ScreenerPage /> : page === 'ai' ? <AiPage /> : page === 'settings' ? <SettingsPage /> : <TodoPage item={ALL_NAV.find(n => n.id === page)!} />}
            </div>
            <div className="contents" inert={blocked || undefined}><AiSidebar /></div>
          </div>
        )}
      </div>
      <MaximizeHost />
      <StageHost />
      <PointGuide />
      <CommandPalette />
      <LayoutCenter />
    </div>
  )
}
