import {createRoot} from 'react-dom/client'
import '../styles/base.css'
import '../panels'
import '../commands'
import {app} from '../core/appState'
import {App} from '../App'
// 复用真实 App/命令/组件，不加载、回写用户桌面布局；只有研究入口使用真实 CLI。
app.set(s => ({...s, page: 'review', navMini: true}))
createRoot(document.getElementById('root')!).render(<App/>)
