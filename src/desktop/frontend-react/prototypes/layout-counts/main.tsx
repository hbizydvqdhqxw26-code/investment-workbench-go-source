import {createRoot} from 'react-dom/client'
import './proto.css'
import {Prototype} from './Prototype'

// 独立入口：不经过 src/main.tsx，不注册 App 外壳、不启动自动存档/交易时钟。
// base.css 由 proto.css 先导入（同一份 Tailwind 上下文），真实组件因此与生产环境同一套字色与容器。
createRoot(document.getElementById('root')!).render(<Prototype />)
