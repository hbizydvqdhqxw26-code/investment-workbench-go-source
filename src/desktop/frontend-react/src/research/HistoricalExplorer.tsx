import {useEffect, useRef, useState} from 'react'
import {ResultView} from './ResultView'
import {historicalComparison, historicalMembers, memberPage, snapshotCoverage} from './historicalResults'
import type {ResultDocument} from './resultModel'

import {queryHistoricalSnapshot as query} from './snapshotClient'
import type {ResearchDelivery} from './researchDelivery'
export function HistoricalExplorer({incoming, onAsk}: {incoming?: ResearchDelivery | null; onAsk?: (text: string) => void}) {
  const [snapshots, setSnapshots] = useState<{date: string; time: string; status: string}[]>([])
  const [before, setBefore] = useState(''), [after, setAfter] = useState('')
  const [doc, setDoc] = useState<ResultDocument | null>(null)
  const [members, setMembers] = useState<ResultDocument | null>(null)
  const [page, setPage] = useState<ReturnType<typeof memberPage.parse> | null>(null)
  const [transition, setTransition] = useState('')
  const [busy, setBusy] = useState(false), [memberBusy, setMemberBusy] = useState(false)
  const [error, setError] = useState(''), [memberError, setMemberError] = useState('')
  const [activeQuery, setActiveQuery] = useState<Record<string, string> | null>(null)
  const request = useRef<AbortController | null>(null)
  const memberRequest = useRef<AbortController | null>(null)
  useEffect(() => {
    const controller = new AbortController()
    query({action: 'coverage'}, controller.signal).then(raw => {
      const available = snapshotCoverage.parse(raw).data.current_state.snapshots
        .filter(s => s.status === 'file_present').sort((a, b) => (a.date + a.time).localeCompare(b.date + b.time))
      setSnapshots(available)
      const key = (s: typeof available[number]) => s.date + ' ' + s.time
      if (available.length > 1) {setBefore(current => current || key(available.at(-2)!)); setAfter(current => current || key(available.at(-1)!))}
      else setError('已登记快照不足两份，暂时不能比较。')
    }).catch(e => {if (!controller.signal.aborted) setError(String(e.message))})
    return () => {controller.abort(); request.current?.abort(); memberRequest.current?.abort()}
  }, [])
  useEffect(() => {
    if (!incoming) return
    request.current?.abort(); memberRequest.current?.abort()
    setBusy(false); setMemberBusy(false); setError(''); setMemberError('')
    setDoc(incoming.document); setMembers(null); setPage(null); setTransition('')
    const q = incoming.query
    setActiveQuery(incoming.document.status === 'unavailable' ? null : q)
    if (q) {setBefore(q.date + ' ' + q.time); setAfter(q.to_date + ' ' + q.time)}
  }, [incoming])
  async function compare() {
    request.current?.abort(); memberRequest.current?.abort()
    const controller = new AbortController(); request.current = controller
    setBusy(true); setError(''); setDoc(null); setMembers(null); setPage(null); setMemberError(''); setMemberBusy(false); setActiveQuery(null)
    const [date, time] = before.split(' '), [toDate, toTime] = after.split(' ')
    try {
      if (!date || !toDate || date >= toDate) throw new Error('对比日期必须晚于起始日期。')
      if (time !== toTime) throw new Error('请选择相同时间的两份快照。')
      const params = {date, time, to_date: toDate, comparison_mode: 'snapshot_pair'}
      const result = historicalComparison(await query({...params, action: 'compare'}, controller.signal))
      if (controller.signal.aborted) return
      setDoc(result)
      if (result.status !== 'unavailable') setActiveQuery(params)
      setTransition('')
    } catch (e) {if (!controller.signal.aborted) setError(String((e as Error).message))}
    finally {if (!controller.signal.aborted) setBusy(false)}
  }
  async function readMembers(filter: string, cursor = '') {
    if (!activeQuery) return
    memberRequest.current?.abort()
    const controller = new AbortController(); memberRequest.current = controller
    setMemberBusy(true); setMemberError(''); setMembers(null); setPage(null)
    try {
      const raw = await query({...activeQuery, action: 'compare-members', transition: filter, cursor}, controller.signal)
      const next = historicalMembers(raw)
      if (controller.signal.aborted) return
      setMembers(next)
      if (next.status !== 'unavailable') setPage(memberPage.parse(raw))
    } catch (e) {if (!controller.signal.aborted) setMemberError(String((e as Error).message))}
    finally {if (!controller.signal.aborted) setMemberBusy(false)}
  }
  return <div className="p-4 sm:p-6" data-research-explorer>
    <div className="mx-auto max-w-[1080px] space-y-5">
      <header>
        <h1 className="mt-2 text-[24px] font-semibold">看清两天之间的变化</h1>
        <p className="mt-2 text-muted">先看两天的行情变化，再展开成员或请 AI 解读。比较的是两日状态，不是区间累计收益。</p>
      </header>
      <form className="flex flex-wrap items-end gap-3" onSubmit={e => {e.preventDefault(); void compare()}}>
        <label className="flex flex-col gap-1">起始日期
          <select aria-label="起始日期" className="field" value={before} onChange={e => setBefore(e.target.value)} disabled={busy}>
            {snapshots.map(s => <option key={s.date + s.time} value={s.date + ' ' + s.time}>{s.date} {s.time}</option>)}
          </select></label>
        <label className="flex flex-col gap-1">对比日期
          <select aria-label="对比日期" className="field" value={after} onChange={e => setAfter(e.target.value)} disabled={busy}>
            {snapshots.map(s => <option key={s.date + s.time} value={s.date + ' ' + s.time}>{s.date} {s.time}</option>)}
          </select></label>
        <button className="btn btn-pri" disabled={busy || !before || !after || before === after}>{busy ? '读取真实样本…' : '比较这两天'}</button>
        <span className="text-[11px] text-muted">日期与时刻均为 Asia/Shanghai</span>
      </form>
      {error && <p role="alert" className="rounded-ctl border border-line bg-panel p-4">{error}</p>}
      {doc && <div className="space-y-3">
        {onAsk && doc.status !== 'unavailable' && <div className="flex flex-wrap justify-end gap-2">
          <button className="btn" onClick={() => onAsk('请比较 ' + doc.beforeLabel + ' 与 ' + doc.afterLabel + ' 两份市场快照，解读状态变化及依据。')}>把这组日期带入对话</button>
        </div>}
        <ResultView document={doc}/>
      </div>}
      {activeQuery && <section className="space-y-3">
        <div className="flex flex-wrap gap-3 items-center">
          <h2 className="font-semibold">继续看哪些成员</h2>
          <select className="field" aria-label="成员范围" value={transition} disabled={memberBusy} onChange={e => {
            setTransition(e.target.value); void readMembers(e.target.value)
          }}>
            <option value="">全部共同及单日样本</option>
            <option value="down,up">由跌转涨</option><option value="up,down">由涨转跌</option>
            <option value="up,up">两日均上涨</option><option value="unknown,up">起始日未知、对比日上涨</option>
          </select>
          <button className="btn" disabled={memberBusy} onClick={() => void readMembers(transition)}>
            {memberBusy ? '读取成员…' : '查看成员第一页'}
          </button>
          {page && <span className="text-muted">本页 {page.returned_rows} / 匹配 {page.total_rows} 只</span>}
          {page?.has_more && <button className="btn" disabled={memberBusy} onClick={() => void readMembers(transition, page.next_cursor!)}>下一页</button>}
        </div>
        {memberError && <p role="alert">{memberError}</p>}
        {members && <ResultView document={members}/>}
      </section>}
    </div>
  </div>
}
