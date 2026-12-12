import {useCallback, useEffect, useState} from 'react'
import {Pencil, RefreshCw, ShieldCheck, Trash2} from 'lucide-react'
import {backend, type JudgmentCandidateWire, type JudgmentReviewWire, type JudgmentResultWire} from '../core/backend'
import type {ChatJudgment} from '../core/appState'
import {cn} from '../lib/cn'
import {num} from '../lib/format'
import {
  JUDGMENT_OUTCOME_CLASS,
  JUDGMENT_OUTCOME_LABEL,
  judgmentBrierText,
  judgmentKindText,
  judgmentPText,
  judgmentReviewSummary,
  judgmentStatusClass,
  judgmentStatusText,
} from './judgmentModel'

// 判断卡（STAGE4：WB-STAGE4-JUDGMENT-CARD-SETTLE-20261111-01）。
//
// 两条消费面：
//   - 侧栏消息流里的候选卡：模型调 wb_propose_judgment 时随 ai:chat 发来，只渲染；
//     用户点「确认冻结」才把候选写进冻结账本（Go 绑定），点「丢弃」作废——AI 不能自己入账。
//   - 复盘面板里的对照条：按日期读「昨日冻结判断 vs 今日程序结算」，成立/不成立/待定/无法结算
//     与 Brier 都是程序算的，界面只展示；待确认候选在这里也能确认或丢弃（刷新后卡片不丢）。

function errText(e: unknown): string {
  return String((e as Error)?.message ?? e)
}

/** 侧栏消息流里的候选判断卡。确认/丢弃/微调都走 Go 绑定；没有绑定就明说本次运行没这接口。 */
export function JudgmentCard({j}: {j: ChatJudgment}) {
  const [card, setCard] = useState<ChatJudgment>(j)
  const [status, setStatus] = useState(j.status || 'candidate')
  const [recordId, setRecordId] = useState(j.frozenRecordId ?? '')
  const [busy, setBusy] = useState<'freeze' | 'discard' | 'save' | null>(null)
  const [note, setNote] = useState('')
  // 冻结前微调：draft 只在编辑态存在，保存成功后写回 card；候选语义不变（改完仍是候选）。
  const [draft, setDraft] = useState<ChatJudgment | null>(null)

  const freeze = useCallback(async () => {
    const bind = backend().FreezeJudgmentCard
    if (!bind) {
      setNote('当前运行没有判决卡接口（本次未更新），不能冻结。')
      return
    }
    setBusy('freeze')
    setNote('')
    try {
      const rec = await bind(j.candidateId)
      setStatus('frozen')
      setRecordId(rec?.recordId ?? '')
      setNote(`已冻结入账${rec?.recordId ? `：${rec.recordId}` : ''}`)
    } catch (e) {
      setNote(`冻结失败：${errText(e)}`)
    } finally {
      setBusy(null)
    }
  }, [j.candidateId])

  const discard = useCallback(async () => {
    const bind = backend().DiscardJudgmentCard
    if (!bind) {
      setNote('当前运行没有判断卡接口（本次未更新），不能丢弃。')
      return
    }
    setBusy('discard')
    setNote('')
    try {
      await bind(j.candidateId)
      setStatus('discarded')
      setNote('已丢弃：不进账本、不参与统计')
    } catch (e) {
      setNote(`丢弃失败：${errText(e)}`)
    } finally {
      setBusy(null)
    }
  }, [j.candidateId])

  const saveEdit = useCallback(async () => {
    if (!draft) return
    const bind = backend().UpdateJudgmentCard
    if (!bind) {
      setNote('当前运行没有判断卡微调接口（本次未更新），不能保存。')
      return
    }
    setBusy('save')
    setNote('')
    try {
      const v = await bind({
        candidateId: card.candidateId,
        target: card.target,
        targetName: draft.targetName,
        thesis: draft.thesis,
        invalidation: draft.invalidation,
        propositionKind: card.propositionKind,
        proposition: draft.proposition,
        threshold: draft.threshold,
        p: draft.p,
        evidenceRefs: card.evidenceRefs,
      })
      if (v) {
        setCard(c => ({
          ...c,
          target: v.target, targetName: v.targetName,
          thesis: v.thesis, invalidation: v.invalidation,
          propositionKind: v.propositionKind, proposition: v.proposition,
          threshold: v.threshold, p: v.p,
          asOf: v.asOf, settleDate: v.settleDate,
          evidenceRefs: v.evidenceRefs, status: v.status,
        }))
        setStatus(v.status)
      }
      setDraft(null)
      setNote('已保存微调：仍是候选，确认后才入账')
    } catch (e) {
      setNote(`保存失败：${errText(e)}`)
    } finally {
      setBusy(null)
    }
  }, [card, draft])

  const statusText = judgmentStatusText(status)
  const statusClass = judgmentStatusClass(status)
  const shown = draft ?? card
  const editing = draft != null

  return (
    <div
      className="anim-rise flex min-w-0 flex-col gap-1.5 rounded-panel border border-line bg-panel px-2.5 py-2"
      data-judgment-card={card.candidateId}
      data-judgment-status={status}
      data-judgment-editing={editing ? '1' : undefined}
    >
      <div className="flex min-w-0 items-center gap-1.5 text-[11px]">
        <span className="flex-none font-medium text-fg">判断卡</span>
        {editing ? (
          <input
            className="field h-[22px] min-w-0 flex-1 px-1.5 text-[11.5px]"
            aria-label="标的名称"
            value={shown.targetName ?? ''}
            placeholder="人读名称（选填）"
            onChange={e => setDraft(d => (d ? {...d, targetName: e.target.value} : d))}
          />
        ) : (
          <span className="min-w-0 truncate text-muted" title={shown.targetName ? `${shown.targetName}（${shown.target}）` : shown.target}>
            {shown.targetName ? `${shown.targetName}（${shown.target}）` : shown.target}
          </span>
        )}
        <span className="num flex-none text-faint">{judgmentPText(shown.p)}</span>
        <span className="min-w-0 flex-1" />
        <span className={cn('flex-none', statusClass)}>{statusText}</span>
      </div>
      {editing ? (
        <div className="flex min-w-0 flex-col gap-1" data-judgment-edit>
          <label className="flex flex-col gap-0.5 text-[11px] text-faint">
            题面原文（程序按题面类型与阈值结算）
            <textarea
              className="field min-h-[34px] resize-none px-1.5 py-1 text-[12px] text-fg"
              aria-label="题面原文"
              value={shown.proposition}
              onChange={e => setDraft(d => (d ? {...d, proposition: e.target.value} : d))}
            />
          </label>
          <div className="flex items-center gap-1.5 text-[11px] text-faint">
            <span>题面类型 <span className="text-muted">{judgmentKindText({propositionKind: card.propositionKind, threshold: shown.threshold})}</span></span>
            <span className="flex-1" />
            <label className="flex items-center gap-1">
              阈值
              <input
                type="number"
                step="any"
                className="field num h-[22px] w-[72px] px-1.5 text-[11.5px]"
                aria-label="阈值"
                value={String(shown.threshold)}
                onChange={e => setDraft(d => (d ? {...d, threshold: num(e.target.value) ?? Number(e.target.value)} : d))}
              />
            </label>
            <label className="flex items-center gap-1">
              p
              <input
                type="number"
                min="0"
                max="1"
                step="0.01"
                className="field num h-[22px] w-[64px] px-1.5 text-[11.5px]"
                aria-label="主观概率 p"
                value={String(shown.p)}
                onChange={e => setDraft(d => (d ? {...d, p: num(e.target.value) ?? Number(e.target.value)} : d))}
              />
            </label>
          </div>
          <label className="flex flex-col gap-0.5 text-[11px] text-faint">
            核心假设
            <textarea
              className="field min-h-[30px] resize-none px-1.5 py-1 text-[11.5px] text-muted"
              aria-label="核心假设"
              value={shown.thesis}
              onChange={e => setDraft(d => (d ? {...d, thesis: e.target.value} : d))}
            />
          </label>
          <label className="flex flex-col gap-0.5 text-[11px] text-faint">
            证伪条件
            <textarea
              className="field min-h-[30px] resize-none px-1.5 py-1 text-[11.5px] text-muted"
              aria-label="证伪条件"
              value={shown.invalidation}
              onChange={e => setDraft(d => (d ? {...d, invalidation: e.target.value} : d))}
            />
          </label>
        </div>
      ) : (
        <>
          <div className="text-[12px] leading-relaxed">
            <span className="text-faint">题面</span>{' '}
            <span className="text-fg">{shown.proposition}</span>{' '}
            <span className="num text-faint">{judgmentKindText(shown)}</span>
          </div>
          <div className="text-[11.5px] leading-relaxed text-muted">
            <span className="text-faint">核心假设</span> {shown.thesis}
          </div>
          <div className="text-[11.5px] leading-relaxed text-muted">
            <span className="text-faint">证伪条件</span> {shown.invalidation}
          </div>
        </>
      )}
      <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-faint">
        <span>结算日 <span className="num text-muted">{shown.settleDate}</span></span>
        <span>· 生成于 <span className="num text-muted">{shown.asOf}</span></span>
        {!!shown.evidenceRefs?.length && <span>· 证据 {shown.evidenceRefs.length} 条</span>}
        {recordId && <span>· 账本号 <span className="num text-muted">{recordId}</span></span>}
        <span className="flex-1" />
        {status === 'candidate' && !editing && (
          <>
            <button
              type="button"
              className="btn h-[24px] px-2 text-[11.5px]"
              disabled={busy != null}
              onClick={() => void freeze()}
              title="用户确认后把这张候选卡冻结进账本；冻结后不能再改，只能追加更正"
            >
              <ShieldCheck size={12} className="mr-1 inline" />
              {busy === 'freeze' ? '冻结中…' : '确认冻结入账'}
            </button>
            <button
              type="button"
              className="btn h-[24px] px-2 text-[11.5px]"
              disabled={busy != null}
              onClick={() => { setNote(''); setDraft({...card}) }}
              title="确认前先改题面、阈值、概率或假设；改完仍是候选"
            >
              <Pencil size={12} className="mr-1 inline" />
              微调
            </button>
            <button
              type="button"
              className="btn h-[24px] px-2 text-[11.5px] text-faint"
              disabled={busy != null}
              onClick={() => void discard()}
              title="丢弃这张候选卡：不进账本、不参与命中统计"
            >
              <Trash2 size={12} className="mr-1 inline" />
              {busy === 'discard' ? '丢弃中…' : '丢弃'}
            </button>
          </>
        )}
        {editing && (
          <>
            <button
              type="button"
              className="btn h-[24px] px-2 text-[11.5px]"
              disabled={busy != null}
              onClick={() => void saveEdit()}
              title="保存微调；仍是候选，确认后才入账"
            >
              {busy === 'save' ? '保存中…' : '保存微调'}
            </button>
            <button
              type="button"
              className="btn h-[24px] px-2 text-[11.5px] text-faint"
              disabled={busy != null}
              onClick={() => { setDraft(null); setNote('') }}
            >
              取消
            </button>
          </>
        )}
      </div>
      {note && <div className="text-[11px] text-faint" data-judgment-note>{note}</div>}
    </div>
  )
}

function ResultRow({r}: {r: JudgmentResultWire}) {
  const s = r.settlement
  const outcome = s?.outcome ?? 'pending'
  return (
    <div className="flex min-w-0 items-baseline gap-1.5 py-0.5 text-[11.5px] leading-relaxed" data-judgment-result={r.record.recordId}>
      <span className={cn('w-[52px] flex-none', JUDGMENT_OUTCOME_CLASS[outcome] ?? 'text-muted')}>{JUDGMENT_OUTCOME_LABEL[outcome] ?? outcome}</span>
      <span className="num w-[46px] flex-none text-faint">{judgmentPText(r.record.p)}</span>
      <span className="min-w-0 flex-1 truncate text-muted" title={r.record.proposition}>
        {r.record.targetName ? `${r.record.targetName}（${r.record.target}）` : r.record.target} · {r.record.proposition}
      </span>
      <span className="num flex-none text-faint">{judgmentBrierText(s?.brier)}</span>
    </div>
  )
}

/** 复盘面板里的「昨日冻结判断 vs 今日结算」对照条。日期跟着复盘面板的日期选择走。 */
export function JudgmentReviewStrip({date}: {date: string}) {
  const [view, setView] = useState<JudgmentReviewWire | null>(null)
  const [pendingCandidates, setPendingCandidates] = useState<JudgmentCandidateWire[]>([])
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const [tick, setTick] = useState(0)

  useEffect(() => {
    let live = true
    const load = async () => {
      const getReview = backend().GetJudgmentReview
      if (!getReview) {
        if (live) setErr('当前运行没有判断对照接口（GetJudgmentReview），本次未更新。')
        return
      }
      setBusy(true)
      setErr('')
      try {
        const v = await getReview(date)
        const list = await backend().ListJudgmentCards?.('', 'candidate')
        if (!live) return
        setView(v)
        setPendingCandidates(list ?? [])
      } catch (e) {
        if (live) setErr(`判断对照没读成：${errText(e)}`)
      } finally {
        if (live) setBusy(false)
      }
    }
    void load()
    return () => { live = false }
  }, [date, tick])

  const act = async (candidateId: string, action: 'freeze' | 'discard') => {
    const bind = action === 'freeze' ? backend().FreezeJudgmentCard : backend().DiscardJudgmentCard
    if (!bind) {
      setErr('当前运行没有判断卡接口（本次未更新）。')
      return
    }
    setBusy(true)
    try {
      if (action === 'freeze') await backend().FreezeJudgmentCard!(candidateId)
      else await backend().DiscardJudgmentCard!(candidateId)
      setTick(t => t + 1)
    } catch (e) {
      setErr(`${action === 'freeze' ? '冻结' : '丢弃'}失败：${errText(e)}`)
    } finally {
      setBusy(false)
    }
  }

  const total = view?.total ?? 0
  const hasAny = total > 0 || pendingCandidates.length > 0
  return (
    <section className="mb-2 rounded-panel border border-line bg-panel px-2 py-1.5" data-judgment-review={date} data-judgment-total={total}>
      <div className="flex items-center gap-1.5 text-[11px]">
        <span className="font-medium text-fg">昨日冻结判断 vs 今日结算</span>
        <span className="num text-faint">{date}</span>
        {view && (
          <span className="text-faint">{judgmentReviewSummary(view)}</span>
        )}
        <span className="flex-1" />
        <button type="button" className="flex items-center gap-1 text-[11px] text-faint hover:text-fg" disabled={busy} onClick={() => setTick(t => t + 1)} title="重新结算并读取">
          <RefreshCw size={11} />刷新
        </button>
      </div>
      {err && <div className="text-[11px] text-[var(--red)]">{err}</div>}
      {!err && !hasAny && <div className="text-[11px] text-faint">{view ? '这一天没有冻结判断，也没有待确认候选。' : '正在读取判断对照…'}</div>}
      {view?.results.map(r => <ResultRow key={r.record.recordId} r={r} />)}
      {pendingCandidates.length > 0 && (
        <div className="mt-1 border-t border-inner pt-1" data-judgment-pending={pendingCandidates.length}>
          <div className="text-[11px] text-faint">待确认候选（{pendingCandidates.length}）</div>
          {pendingCandidates.map(c => (
            <div key={c.candidateId} className="flex min-w-0 items-baseline gap-1.5 py-0.5 text-[11.5px]" data-judgment-candidate={c.candidateId}>
              <span className="min-w-0 flex-1 truncate text-muted" title={`${c.proposition}｜证伪：${c.invalidation}`}>
                {c.targetName ? `${c.targetName}（${c.target}）` : c.target} · {c.proposition}
              </span>
              <span className="num flex-none text-faint">{judgmentPText(c.p)}</span>
              <span className="num flex-none text-faint">结算 {c.settleDate}</span>
              <button type="button" className="btn h-[20px] px-1.5 text-[11px]" disabled={busy} onClick={() => void act(c.candidateId, 'freeze')} title="确认冻结入账">冻结</button>
              <button type="button" className="btn h-[20px] px-1.5 text-[11px] text-faint" disabled={busy} onClick={() => void act(c.candidateId, 'discard')} title="丢弃，不进账本">丢弃</button>
            </div>
          ))}
        </div>
      )}
    </section>
  )
}
