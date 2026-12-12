import {StrictMode} from 'react'
import {createRoot} from 'react-dom/client'
import '../styles/base.css'
// 先注册全部真实组件，再注册命令，保证 PanelFrame 与联动/菜单命令与正式工作台完全同源
import '../panels'
import '../panels/klineTemplate'
import '../commands'
import {setConfirmer} from '../core/commands'
import {askConfirm} from '../core/confirm'
import {hydrateSettings, startAutoSaveSettings} from '../core/settings'
import {startTradingClock} from '../core/trading'
import {ComponentWorkbenchPage} from './ComponentWorkbenchPage'

setConfirmer((cmd, params) => askConfirm({
  id: cmd.id,
  title: cmd.title,
  params: JSON.stringify(params ?? {}, null, 2),
  reason: '操作确认',
}))

hydrateSettings('wb-react.component-workbench.settings.v1')
startAutoSaveSettings()
startTradingClock()

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ComponentWorkbenchPage />
  </StrictMode>,
)
