import {useEffect} from 'react'
import {app} from '../core/appState'
import {useStore} from '../core/store'

// 主题、涨跌色、密度落到 <html> 的 data-* 属性上，CSS 变量随之切换（styles/theme.css）。

export function useDocumentTheme() {
  const theme = useStore(app, s => s.theme)
  const upDown = useStore(app, s => s.upDown)
  const density = useStore(app, s => s.density)

  useEffect(() => {
    const mq = matchMedia('(prefers-color-scheme: dark)')
    const apply = () => {
      document.documentElement.dataset.theme = theme === 'system' ? (mq.matches ? 'dark' : 'light') : theme
    }
    apply()
    if (theme !== 'system') return
    mq.addEventListener('change', apply)
    return () => mq.removeEventListener('change', apply)
  }, [theme])

  useEffect(() => {
    document.documentElement.dataset.updown = upDown
    document.documentElement.dataset.density = density
  }, [upDown, density])
}
