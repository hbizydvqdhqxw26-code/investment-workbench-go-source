import {useEffect, useMemo, useState} from 'react'
import {Check, ChevronDown, ChevronRight, ClipboardList, Copy, History, X} from 'lucide-react'
import {app} from '../core/appState'
import {useStore} from '../core/store'
import {showToast} from '../core/toast'
import {cn} from '../lib/cn'
import {dismissPlanRun, decidePlan, planDismissed, planGate} from './planGate'
import {
  lastPlanOfMessages, planDetailOf, remainingMs, selectedStepsOf, shortPlanPath, stateView, stepBucketsOf, stepProgressOf, stepStatusOf,
  type PlanDecision, type StepEntry,
} from './planGateModel'
import {StepStatusMark} from './stepView'

// 计划卡（R-WB-155 / WB-PLAN-GATE-FE / R-WB-197）：模型出计划后停在断点，用户在这里五选一。
//
// 版式借 Vercel AI Elements 的 Plan / Task / Queue 结构与 CopilotKit 的人在环写法（MIT / Apache-2.0，只借结构不引依赖）：
//   头部  —— 一行：计划标题 · 完成计数 · 状态 · 待批准倒计时；折叠后只剩这一行；
//   主体  —— 步骤表：每步一行，状态标记 + 序号 + 原文（与 plan[] 逐字一致）；
//            完成态按 Queue 分「已完成 / 未执行」两栏，执行中就地高亮当前一步；
//   底部  —— 操作条与主体分行：五选一闸门；「改后再批」的编辑框留在主体里；
//   脚注  —— 计划原文路径收成可展开、可复制的一行，不占主视线。
// 语义一条不改：闸门判定、勾选改稿、过期、取消、已决态都走 planGateModel 的既有函数。

export function PlanGateCard() {
  const st = useStore(planGate, s => s)
  const messages = useStore(app, s => s.messages)
  // 勾选按步骤下标存（R-WB-200）：两步文案一样也互不影响；提交时再映射回原文
  const [selected, setSelected] = useState<number[]>([])
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [open, setOpen] = useState(true)
  const [now, setNow] = useState(() => Date.now())

  // 历史计划卡（R-WB-284 D3b）从会话记录恢复。
  // 用户当场收起过的 runId 不再自己冒出来。历史卡只读——旧 run 已经不能在这里再批。
  const restored = useMemo(() => {
    const c = lastPlanOfMessages(messages, planDismissed)
    if (!c) return null
    const host = messages.find(m => m.plan?.runId === c.runId)
    return {card: c, at: host?.time ?? ''}
  }, [messages])
  const historical = !st.card && !!restored
  const card = st.card ?? restored?.card ?? null
  const view = card ? stateView(card.state) : null

  // 换了一张卡：勾选与草稿都回到这张卡上（不把上一张的选择带过来）
  useEffect(() => {
    setSelected([])
    setEditing(false)
    setDraft(card ? card.plan.join('\n') : '')
    setOpen(true)
  }, [card?.runId])

  // 待批准才需要倒计时；其余状态不跑定时器（历史卡没有真实等待，倒计时只会误导）
  useEffect(() => {
    if (!card || card.state !== 'pending' || historical) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [card?.runId, card?.state, historical])

  const left = useMemo(() => (card && !historical ? remainingMs(card.expiresAt, now) : null), [card, now, historical])

  if (!card || !view) return null

  const busy = st.busy
  const canDecide = view.actionable && !busy && !historical
  const progress = stepProgressOf(card)
  // 已决定但还没跑完（批准 / 执行中）：按步态单列推进；完成态换 Queue 两栏（R-WB-197）
  const showProgress = card.state === 'approved' || card.state === 'executing'
  const queue = card.state === 'completed' ? stepBucketsOf(card) : null
  const dirty = editing && draft.split('\n').map(s => s.trim()).filter(Boolean).join('\n') !== card.plan.join('\n')

  const toggle = (index: number) => {
    setSelected(cur => (cur.includes(index) ? cur.filter(x => x !== index) : [...cur, index]))
  }
  const allPicked = selected.length === card.plan.length && card.plan.length > 0
  const act = (d: PlanDecision) => {
    void decidePlan(d, {
      selected: selectedStepsOf(card, selected),
      edited: editing ? draft.split('\n') : undefined,
    })
  }

  return (
    <section
      aria-label="计划待批准"
      className="mx-2.5 mb-2 flex flex-none flex-col overflow-hidden rounded-panel border border-field-line bg-panel"
      data-plan-run={card.runId}
      data-plan-state={card.state}
      data-plan-steps={card.plan.length}
      data-plan-historical={historical ? '1' : undefined}
    >
      {/* 头部：一行说清「几步、走到哪、什么状态」，折叠后只留这一行 */}
      <div className="flex items-center gap-1.5 border-b border-line-soft px-2.5 py-1.5">
        <ClipboardList size={13} className={cn(view.tone === 'pending' ? 'text-accent' : 'text-faint')} />
        <span className="text-[12px] font-semibold whitespace-nowrap text-fg">计划</span>
        <span
          className="num flex-none rounded bg-hover px-1 text-[10.5px] text-muted"
          title={progress.done == null ? `共 ${progress.total} 步（还没有执行进度）` : `已执行 ${progress.done} 步 / 共 ${progress.total} 步`}
          data-plan-progress={progress.done == null ? '' : `${progress.done}/${progress.total}`}
        >
          {progress.done == null ? `${progress.total} 步` : `${progress.done}/${progress.total}`}
        </span>
        <span
          className={cn(
            'rounded px-1 text-[10.5px] whitespace-nowrap',
            view.tone === 'pending' ? 'bg-link-bg text-link'
              : view.tone === 'ok' ? 'bg-hover text-up'
                : view.tone === 'bad' ? 'bg-hover text-down'
                  : 'bg-hover text-muted',
          )}
          data-plan-badge={card.state}
        >
          {view.label}
        </span>
        {historical && (
          <span
            className="flex items-center gap-0.5 rounded bg-hover px-1 text-[10.5px] whitespace-nowrap text-faint"
            title="这一轮的计划卡来自会话库：步骤与最终状态都按当时保存的样子恢复"
            data-plan-history-at={restored?.at || ''}
          >
            <History size={10} />
            历史{restored?.at ? ` ${restored.at}` : ''}
          </span>
        )}
        {card.state === 'pending' && left != null && (
          <span className="num text-[10.5px] whitespace-nowrap text-faint" title="等待上限（Go 的 expiresAt）：超过就不收批准了">
            剩 {Math.floor(left / 60000)}:{String(Math.floor((left % 60000) / 1000)).padStart(2, '0')}
          </span>
        )}
        <span className="flex-1" />
        <button
          type="button"
          className="ib h-[20px] w-[20px]"
          aria-label={open ? '收起计划' : '展开计划'}
          title={open ? '收起（只留这一行）' : '展开步骤'}
          onClick={() => setOpen(v => !v)}
        >
          {open ? <ChevronDown size={12} className="text-faint" /> : <ChevronRight size={12} className="text-faint" />}
        </button>
        <button
          type="button"
          className="ib h-[20px] w-[20px]"
          aria-label="收起这张计划卡"
          title={view.actionable ? '先收起（计划还在，回来还能批）' : '收起这张卡'}
          onClick={() => dismissPlanRun(card.runId)}
        >
          <X size={12} />
        </button>
      </div>

      {open && (
        <>
          {historical && (
            <p className="px-2.5 pt-1.5 pb-1 text-[11.5px] leading-relaxed text-faint" data-plan-history-note="1">
              这是这一轮计划当时的最终状态（步骤、勾选态与终态徽章都按会话库恢复），不能在这里再批。
            </p>
          )}
          {card.state !== 'pending' && (
            <p className="px-2.5 pt-1.5 pb-1 text-[11.5px] leading-relaxed text-muted" data-plan-detail>
              {planDetailOf(card)}
              {card.note ? <span className="text-faint"> · {card.note}</span> : null}
            </p>
          )}

          {/* 主体：待批准是勾选表；执行中/已批准是按步态的单列；完成态是「已完成 / 未执行」两栏 */}
          {queue ? (
            <div className="flex flex-wrap gap-x-3 gap-y-1.5 px-2.5 py-1.5" data-plan-queue>
              <StepQueue title="已完成" rows={queue.done} empty="没有已执行的步骤" tone="done" />
              <StepQueue title="未执行" rows={queue.undone} empty="没有未执行的步骤" tone="muted" />
            </div>
          ) : (
            <>
              {card.state === 'pending' && !historical && (
                <div className="flex items-center gap-1.5 px-2.5 pt-1.5 pb-0.5 text-[10.5px] text-faint">
                  <span>勾选要执行的步骤；一步不勾就只能选其它决定</span>
                  <span className="flex-1" />
                  <button
                    type="button"
                    className="flex-none whitespace-nowrap text-link disabled:text-faint"
                    disabled={!canDecide}
                    onClick={() => setSelected(allPicked ? [] : card.plan.map((_, i) => i))}
                    data-plan-select-all={allPicked ? '0' : '1'}
                  >
                    {allPicked ? '全不选' : '全选'}
                  </button>
                </div>
              )}
              <ol className="flex max-h-[220px] flex-col gap-1 overflow-auto px-2.5 py-1.5" data-plan-list>
                {card.plan.map((step, i) => {
                  const stp = showProgress ? stepStatusOf(card, i + 1) : null
                  return (
                    <li
                      key={`${i}-${step}`}
                      data-step-state={stp ?? undefined}
                      className={cn(
                        'flex items-start gap-1.5 text-[12px] leading-[1.55]',
                        stp === 'current' && '-mx-1 rounded-ctl bg-hover px-1 py-0.5',
                      )}
                    >
                      {stp ? (
                        <span className="mt-[3px]">
                          <StepStatusMark status={stp} />
                        </span>
                      ) : (
                        <input
                          type="checkbox"
                          className="mt-[2px] flex-none"
                          aria-label={`批准第 ${i + 1} 步`}
                          checked={selected.includes(i)}
                          disabled={!canDecide || card.state !== 'pending'}
                          onChange={() => toggle(i)}
                        />
                      )}
                      <span className="num w-4 flex-none text-right text-[11px] text-faint">{i + 1}.</span>
                      <span className={cn(
                        'min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]',
                        stp === 'skipped' ? 'text-faint line-through' : stp === 'done' ? 'text-muted' : stp === 'current' ? 'font-medium text-fg' : 'text-fg',
                      )}>{step}</span>
                    </li>
                  )
                })}
              </ol>
            </>
          )}

          {editing && canDecide && (
            <div className="flex flex-col gap-1 px-2.5 pt-1 pb-1.5">
              <span className="text-[10.5px] text-faint">改后再批：一行一步，交上去的是改后的完整计划</span>
              <textarea
                className="field h-[92px] w-full resize-none py-1 font-mono text-[11.5px] leading-[1.5]"
                aria-label="改后的计划"
                value={draft}
                onChange={e => setDraft(e.target.value)}
              />
            </div>
          )}

          {/* 操作条：与主体分行；已决态与历史卡不再摆一排灰按钮冒充「还能批」 */}
          {view.actionable && !historical && (
            <div className="flex flex-wrap items-center gap-1 border-t border-line-soft px-2.5 py-1.5" data-plan-actions>
              <button type="button" className="btn h-[24px] px-2 text-[11.5px] btn-pri" disabled={!canDecide} onClick={() => act('execute_all')}>
                继续执行
              </button>
              <button
                type="button"
                className="btn h-[24px] px-2 text-[11.5px]"
                disabled={!canDecide || selected.length === 0}
                title="只执行勾选的步骤（原文回传）"
                onClick={() => act('approve_steps')}
              >
                批准所选{selected.length ? ` (${selected.length})` : ''}
              </button>
              {editing ? (
                <button
                  type="button"
                  className="btn h-[24px] px-2 text-[11.5px]"
                  disabled={!canDecide || !dirty}
                  title={dirty ? '按改后的计划执行' : '还没有改动'}
                  onClick={() => act('edit')}
                >
                  按改后的执行
                </button>
              ) : (
                <button type="button" className="btn h-[24px] px-2 text-[11.5px]" disabled={!canDecide} onClick={() => setEditing(true)}>
                  改后再批
                </button>
              )}
              <span className="flex-1" />
              <button type="button" className="btn h-[24px] px-2 text-[11.5px]" disabled={!canDecide} title="零执行" onClick={() => act('reject')}>
                拒绝
              </button>
              <button type="button" className="btn h-[24px] px-2 text-[11.5px]" disabled={!canDecide} title="取消挂起（checkpoint 保留到过期）" onClick={() => act('stop')}>
                停止
              </button>
            </div>
          )}

          {st.error && <p className="px-2.5 pb-1.5 text-[11px] text-[var(--red)]" role="alert">{st.error}</p>}

          {/* 计划原文：次要入口，点开才占地方；路径可复制 */}
          {card.planPath && (
            <details className="border-t border-line-soft px-2.5 py-1 text-[10.5px] text-faint" data-plan-path>
              <summary className="cursor-default">计划原文</summary>
              <div className="mt-1 flex min-w-0 items-center gap-1.5">
                <span className="num min-w-0 flex-1 truncate" title={card.planPath}>{shortPlanPath(card.planPath)}</span>
                <button
                  type="button"
                  className="ib h-[18px] w-[18px] flex-none"
                  aria-label="复制计划原文路径"
                  title={`复制完整路径：${card.planPath}`}
                  onClick={() => {
                    const write = navigator.clipboard?.writeText(card.planPath)
                    if (!write) { showToast(card.planPath, {tone: 'warn'}); return }
                    void write.then(() => showToast('已复制计划原文路径'), () => showToast(card.planPath, {tone: 'warn'}))
                  }}
                >
                  <Copy size={11} />
                </button>
              </div>
            </details>
          )}
        </>
      )}
    </section>
  )
}

/** 完成态的一栏（Queue 式）：标题 + 条数 + 步骤原文；两栏在窄侧栏里自动上下排，不横向挤。 */
function StepQueue({title, rows, empty, tone}: {title: string; rows: StepEntry[]; empty: string; tone: 'done' | 'muted'}) {
  return (
    <div className="min-w-[132px] flex-1" data-plan-queue-col={tone === 'done' ? 'done' : 'undone'}>
      <p className="mb-1 flex items-center gap-1 text-[10.5px] text-faint">
        {tone === 'done' && <Check size={11} className="text-up" strokeWidth={3} />}
        <span>{title}</span>
        <span className="num">{rows.length}</span>
      </p>
      {rows.length === 0 ? (
        <p className="text-[11px] text-faint">{empty}</p>
      ) : (
        <ol className="flex flex-col gap-0.5">
          {rows.map(r => (
            <li key={r.no} className="flex min-w-0 items-start gap-1 text-[11.5px] leading-[1.5]">
              <span className="num w-3 flex-none text-right text-[10.5px] text-faint">{r.no}</span>
              <span className={cn('min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]', tone === 'done' ? 'text-muted' : 'text-fg')}>{r.text}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  )
}
