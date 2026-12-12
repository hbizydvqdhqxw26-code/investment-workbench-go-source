import {useEffect} from 'react'
import {useStore} from '../core/store'
import {answerConfirm, confirmState} from '../core/confirm'
import {cn} from '../lib/cn'

// 模型请求写操作时的确认框（整窗一个）。Esc = 取消，回车 = 确认。
// 默认焦点在「取消」上：确认是不可撤销操作的默认答案，按错键不该改数据。

export function ConfirmDialog() {
  const {open, req} = useStore(confirmState, s => s)

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); answerConfirm(false) }
      if (e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); answerConfirm(true) }
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [open])

  if (!open || !req) return null

  return (
    <div className="fixed inset-0 z-(--z-modal-stacked) grid place-items-center bg-black/25 px-6" role="dialog" aria-modal="true" aria-label="确认操作">
      <div className="w-full max-w-[460px] overflow-hidden rounded-panel border border-line bg-float shadow-float">
        <div className="flex items-center gap-2 border-b border-line-soft px-4 py-3">
          <span className="grid size-5 place-items-center rounded-full bg-row-on text-[11px] font-semibold text-accent">!</span>
          <b className="text-[13px] font-semibold text-fg">AI 请求执行一项写操作</b>
        </div>
        <div className="flex flex-col gap-2 px-4 py-3 text-[12.5px] leading-relaxed text-muted">
          <p className="text-fg">{req.title}</p>
          <pre className="max-h-[140px] overflow-auto rounded-ctl bg-tile px-2 py-1.5 text-[11.5px] whitespace-pre-wrap break-all">{req.params}</pre>
          <p className="text-[11.5px] text-faint">{req.reason}</p>
        </div>
        <div className="flex items-center justify-end gap-2 border-t border-line-soft px-4 py-2.5">
          <span className="mr-auto text-[11px] text-faint num">{req.id}</span>
          <button type="button" className={cn('btn')} onClick={() => answerConfirm(false)} autoFocus>取消</button>
          <button type="button" className="btn btn-pri" onClick={() => answerConfirm(true)}>执行</button>
        </div>
      </div>
    </div>
  )
}
