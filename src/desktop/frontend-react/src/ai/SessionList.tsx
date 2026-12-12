import {useState} from 'react'
import {ChevronsUp, Pin, PinOff, Plus, RefreshCw, Trash} from 'lucide-react'
import {execute, undo} from '../core/commands'
import {useStore} from '../core/store'
import {showToast} from '../core/toast'
import {cn} from '../lib/cn'
import {ScrollArea} from '../ui/ScrollArea'
import {aiSessions, listTime, refreshSessions} from './session'
import {listTitle, shortSessionId} from './sessionModel'

// 会话列表（R-WB-153 / R-WB-194）：侧栏里的次级列表——挑一段以前的对话。
// 行上给人看的是标题、最近时间与短 id；完整 id 收在行悬停与列表底部默认收起的「完整会话 id」里（R-WB-237），
// 正常界面不摆完整 id。行内三个动作都走命令（规范 v3 §2），删除带撤销。
// 刚点「新会话」还没说话时，列表顶部先占一行草稿，说第一句后转正式（见 ai/session.ts 的 draft）。

export function SessionList({onClose}: {onClose?: () => void}) {
  const state = useStore(aiSessions, s => s)
  const [editing, setEditing] = useState<string | null>(null)
  const [draft, setDraft] = useState('')

  const rows = state.list
  const current = state.current

  async function open(id: string) {
    const r = await execute('ai.session.open', {id})
    if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
    // 切过去了就收起列表回对话区（R-WB-200 缺陷 1）：停在列表上会让人以为点击没生效
    onClose?.()
  }

  async function newSession() {
    const r = await execute('ai.session.new', {})
    if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
    onClose?.()
  }

  async function remove(id: string, title: string) {
    const r = await execute('ai.session.delete', {id})
    if (!r.ok) { showToast(r.error, {tone: 'error'}); return }
    showToast(`已删除会话「${listTitle(title, id)}」`, {
      action: {label: '撤销', run: () => { void undo(r.seq) }},
    })
  }

  async function pin(id: string, pinned: boolean) {
    const r = await execute('ai.session.pin', {id, pinned})
    if (!r.ok) showToast(r.error, {tone: 'error'})
  }

  async function commitRename(id: string) {
    const title = draft.trim()
    setEditing(null)
    const r = await execute('ai.session.rename', {id, title})
    if (!r.ok) showToast(r.error, {tone: 'error'})
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col" data-sessions-drawer>
      <div className="flex h-9 flex-none items-center gap-1.5 border-b border-inner px-2.5">
        <span className="text-[12px] font-medium">会话</span>
        <span className="num text-[11px] text-faint">{rows.length ? `${rows.length} 个` : ''}</span>
        <span className="flex-1" />
        <button
          type="button"
          className="chip inline-flex items-center gap-1"
          title="新开一个会话（当前会话留在列表里）"
          onClick={() => void newSession()}
        >
          <Plus size={12} />新会话
        </button>
        <button type="button" className="ib" aria-label="刷新会话列表" title="重新读取会话列表" onClick={() => void refreshSessions()}>
          <RefreshCw size={13} />
        </button>
        {onClose && (
          <button type="button" className="ib" aria-label="收起会话列表" title="收起来，回到对话" onClick={onClose}>
            <ChevronsUp size={13} />
          </button>
        )}
      </div>

      {state.store === 'memory' && (
        <p className="flex-none border-b border-inner bg-tile px-2.5 py-1.5 text-[11px] leading-[1.5] text-warn">
          当前运行没有会话库（浏览器预览 / 旧宿主没有这几条绑定）：列表只在本页内存里，刷新或关掉就没了。
        </p>
      )}
      {state.listStatus === 'error' && (
        <p className="flex-none border-b border-inner bg-tile px-2.5 py-1.5 text-[11px] leading-[1.5] text-[var(--red)]">
          读不到会话列表：{state.listError}
        </p>
      )}

      {rows.length === 0 && !state.draft ? (
        <div className="flex flex-1 items-center justify-center px-6 text-center text-[11.5px] leading-relaxed text-faint">
          {state.listStatus === 'loading' ? '正在读会话…' : '还没有存下来的会话。说一句话，这一轮就会存进会话库。'}
        </div>
      ) : (
        <ScrollArea className="min-h-0 flex-1 px-1 py-1">
          {state.draft && current && (
            // 草稿行（R-WB-194 现象 4）：点「新会话」立刻出现，还没落库；说第一句后这条消失、换成正式行
            <div
              data-session-draft="1"
              data-session-id={current}
              className="mb-0.5 flex items-start gap-1 rounded-ctl bg-row-on px-1.5 py-1.5"
            >
              <button type="button" className="min-w-0 flex-1 text-left" title="还没发出第一句；发一句就转成正式会话" onClick={() => onClose?.()}>
                <span className="flex items-center gap-1">
                  <span className="truncate text-[12px] font-medium text-fg">新会话（未命名）</span>
                  <span className="flex-none rounded-full bg-link-bg px-1.5 text-[10px] leading-[16px] text-link">草稿</span>
                </span>
                <span className="num mt-0.5 block truncate text-[10.5px] text-faint" title={`完整 id：${current}`}>还没发第一句</span>
              </button>
            </div>
          )}
          {rows.map(m => {
            const active = m.sessionId === current
            return (
              <div
                key={m.sessionId}
                data-session-id={m.sessionId}
                data-session-active={active ? '1' : '0'}
                className={cn('group flex items-start gap-1 rounded-ctl px-1.5 py-1.5 hover:bg-hover', active && 'bg-row-on')}
              >
                <button type="button" className="min-w-0 flex-1 text-left" onClick={() => void open(m.sessionId)} title={m.title || m.sessionId}>
                  <span className="flex items-center gap-1">
                    {m.pinned && <Pin size={11} className="flex-none text-accent" />}
                    <span className={cn('truncate text-[12px]', active ? 'font-medium text-fg' : 'text-fg')}>{listTitle(m.title, m.sessionId)}</span>
                  </span>
                  {/* 第二行只给「什么时候说过话」：id 是排障字段（R-WB-237），悬停才出现 */}
                  <span className="num mt-0.5 block truncate text-[10.5px] text-faint" title={`完整 id：${m.sessionId}`}>{listTime(m.updatedAt)}</span>
                </button>
                {editing === m.sessionId ? (
                  <span className="flex flex-none items-center gap-1">
                    <input
                      autoFocus
                      className="field h-[24px] w-[120px] px-1.5 text-[11.5px]"
                      value={draft}
                      aria-label="会话标题"
                      onChange={e => setDraft(e.target.value)}
                      onKeyDown={e => {
                        if (e.key === 'Enter') void commitRename(m.sessionId)
                        if (e.key === 'Escape') setEditing(null)
                      }}
                      onBlur={() => setEditing(null)}
                    />
                  </span>
                ) : (
                  <span className="flex flex-none items-center">
                    <button
                      type="button"
                      className="ib"
                      aria-label="改名"
                      title="改会话标题"
                      onClick={() => { setEditing(m.sessionId); setDraft(m.title) }}
                    >
                      <span className="text-[11px]">改</span>
                    </button>
                    <button
                      type="button"
                      className="ib"
                      aria-label={m.pinned ? '取消置顶' : '置顶'}
                      title={m.pinned ? '取消置顶' : '置顶（排在列表最前）'}
                      onClick={() => void pin(m.sessionId, !m.pinned)}
                    >
                      {m.pinned ? <PinOff size={12} /> : <Pin size={12} />}
                    </button>
                    <button
                      type="button"
                      className="ib hover:text-[var(--red)]"
                      aria-label="删除会话"
                      title="删除会话（可撤销）"
                      onClick={() => void remove(m.sessionId, m.title)}
                    >
                      <Trash size={12} />
                    </button>
                  </span>
                )}
              </div>
            )
          })}
        </ScrollArea>
      )}

      <div className="flex-none border-t border-inner px-2.5 py-1.5 text-[10.5px] leading-[1.5] text-faint">
        <p>
          {current
            ? state.draft
              ? <>草稿会话 <span className="num">{shortSessionId(current)}</span>（没发第一句就切走，这行会丢弃）</>
              : <>当前会话 <span className="num">{shortSessionId(current)}</span></>
            : '还没有开始对话'}
        </p>
        {/* 排障要完整 id 时展开这一行（R-WB-237）；默认收起，正常截图里看不到长串 id */}
        {current && !state.draft && (
          <details data-session-diag="1">
            <summary className="cursor-default">完整会话 id（排障用）</summary>
            <span className="num block break-all">{current}</span>
          </details>
        )}
      </div>
    </div>
  )
}
