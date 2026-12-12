import {useEffect} from 'react'
import {app} from '../core/appState'
import {execute, undo} from '../core/commands'
import {showToast} from '../core/toast'
import {overlay} from '../commands/ui'

// 快捷键（规范 v3 §7）：Ctrl+J AI 侧栏，Ctrl+K 命令面板，Ctrl+Z 撤销，Ctrl+数字切换布局。都经命令执行。

/** 光标在输入框里时把 Ctrl+Z 留给输入框自己的撤销（v2.1 §12：输入框优先用自己的按键）。 */
const editing = (t: EventTarget | null) =>
  t instanceof HTMLElement && !!t.closest('input, textarea, [contenteditable="true"]')

export function useHotkeys() {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // 一键报问题（工具收拢 T7）：Ctrl+Alt+R 把这一屏能取证的东西打包（命令 ui.reportIssue）
      if ((e.ctrlKey || e.metaKey) && e.altKey && e.key.toLowerCase() === 'r') {
        e.preventDefault()
        void execute('ui.reportIssue', {})
        return
      }
      if (!(e.ctrlKey || e.metaKey) || e.altKey) return
      const k = e.key.toLowerCase()
      if (k === 'z' && !e.shiftKey) {
        if (editing(e.target)) return
        e.preventDefault()
        // 撤销就是撤销最近一条可撤销的操作；没有可撤的不出声，失败才说原因（v2.1 §11.2）
        void undo().then(r => {
          if (!r.ok && r.error !== '没有可撤销的操作') showToast(r.error, {tone: 'error'})
        })
      } else if (k === 'k') { e.preventDefault(); void execute('ui.openPalette', {open: !overlay.get().palette}) }
      else if (k === 'j') { e.preventDefault(); void execute('ai.toggleSidebar', {}) }
      else if (/^[1-9]$/.test(k)) {
        const l = app.get().layouts[Number(k) - 1]
        if (l) { e.preventDefault(); void execute('layout.switch', {layout: l.id}) }
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])
}
