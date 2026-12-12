import {useEffect} from 'react'
import {app} from '../core/appState'
import {useStore} from '../core/store'
import {acpPermissionState, answerPermission, resolvePermissionDisplay} from '../core/acpPermission'

// ACP Agent 的权限确认层（整窗一个，队首优先）。默认焦点在「拒绝」；
// Esc / 点遮罩 / 关闭按钮 = 拒绝；只有点「允许本次」才回传 allow_once。超时由 core/acpPermission 按拒绝回传。

const KIND_LABEL: Record<string, string> = {
  allow_once: '允许本次',
  allow_always: '总是允许（不提供）',
  reject_once: '拒绝本次',
  reject_always: '总是拒绝',
}

export function AcpPermissionDialog() {
  const queue = useStore(acpPermissionState, s => s.queue)
  const messages = useStore(app, s => s.messages)
  const req = queue[0]
  const reqId = req?.requestId

  useEffect(() => {
    if (!reqId) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); answerPermission('dismiss', reqId) }
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [reqId])

  if (!req) return null
  const canAllow = req.options.some(o => o.kind === 'allow_once')
  const {title, args} = resolvePermissionDisplay(req, messages)

  return (
    <div
      className="fixed inset-0 z-(--z-modal-stacked) grid place-items-center bg-black/25 px-4"
      role="presentation"
      onPointerDown={e => { if (e.target === e.currentTarget) answerPermission('dismiss', req.requestId) }}
    >
      <div role="alertdialog" aria-modal="true" aria-label="ACP 权限请求" className="w-full max-w-[460px] min-w-0 overflow-hidden rounded-panel border border-line bg-float shadow-float">
        <div className="flex min-w-0 items-center gap-2 border-b border-line-soft px-4 py-3">
          <span className="grid size-5 shrink-0 place-items-center rounded-full bg-warn-bg text-[11px] font-semibold text-warn">!</span>
          <b className="min-w-0 truncate text-[13px] font-semibold text-fg">外部 Agent 请求一项权限</b>
          {queue.length > 1 && <span className="ml-auto shrink-0 text-[11px] text-faint num">还有 {queue.length - 1} 条</span>}
        </div>
        <div className="flex min-w-0 flex-col gap-2 px-4 py-3 text-[12.5px] leading-relaxed text-muted">
          <p className="break-all text-fg">{title || '（Agent 未给出操作说明）'}</p>
          {args && args !== '{}' && (
            <pre className="max-h-28 overflow-auto rounded-ctl bg-tile px-2 py-1.5 text-[11px] leading-snug whitespace-pre-wrap break-all text-muted">
              {args}
            </pre>
          )}
          <ul className="flex flex-col gap-1 text-[11.5px]">
            {req.options.map(o => (
              <li key={o.id} className="flex min-w-0 items-center gap-2">
                <span className="min-w-0 truncate">{o.name || o.id}</span>
                <span className="ml-auto shrink-0 text-faint">{KIND_LABEL[o.kind] ?? o.kind}</span>
              </li>
            ))}
          </ul>
          <p className="text-[11.5px] text-faint">关闭、Esc 或超时都按「拒绝」回传；本窗不提供「总是允许」。会话 {req.uiId}</p>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2 border-t border-line-soft px-4 py-2.5">
          <button type="button" className="btn mr-auto" onClick={() => answerPermission('cancel', req.requestId)}>取消本轮</button>
          <button type="button" className="btn" autoFocus onClick={() => answerPermission('reject', req.requestId)}>拒绝</button>
          <button type="button" className="btn btn-pri" disabled={!canAllow} onClick={() => answerPermission('allow', req.requestId)}>允许本次</button>
        </div>
      </div>
    </div>
  )
}
