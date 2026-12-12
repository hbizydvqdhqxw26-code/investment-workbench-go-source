import {useLayoutEffect, useRef, useState, type FormEvent} from 'react'
import {activeLayout, app, panelSymbol} from '../../core/appState'
import {backend, type HistoricalBarsQuery} from '../../core/backend'
import {execute} from '../../core/commands'
import {createStore} from '../../core/store'
import {shortError, priceDigits} from '../../lib/format'
import {historicalOnlineLimit, historicalPageDays, historicalQueryOf, readHistoricalView, type HistoricalView} from './historical'

type HistoricalSelection = {code: string; revision: number; view?: HistoricalView; query?: HistoricalBarsQuery; newer?: HistoricalSelection}
export const historicalByPanel = createStore<Record<string, HistoricalSelection | undefined>>({})
let revision = 0

export function selectHistorical(panelId: string, selection?: Omit<HistoricalSelection, 'revision'>) {
  historicalByPanel.set(s => {
    const next = {...s}
    if (selection) next[panelId] = {...selection, revision: ++revision}
    else delete next[panelId]
    return next
  })
}

function revealDayK(panelId: string) {
  requestAnimationFrame(() => {
    document.querySelector(`[data-wb-item="${CSS.escape(panelId)}"]`)?.scrollIntoView({block: 'nearest'})
  })
}

export async function showHistoricalReceipt(raw: string, resultRef?: string) {
  const view = readHistoricalView(raw, priceDigits, resultRef)
  const {code} = view.packet.params
  const state = app.get()
  const panel = activeLayout(state).items.map(item => state.panels[item.i]).find(p =>
    p?.type === 'dayk' && panelSymbol(p, state)?.code === code,
  )
  if (panel) {
    selectHistorical(panel.id, {code, view})
    revealDayK(panel.id)
    return panel.id
  }
  const added = await execute<{panelId: string}>('canvas.addPanel', {type: 'dayk', code})
  if (!added.ok) throw new Error(added.error)
  selectHistorical(added.result.panelId, {code, view})
  revealDayK(added.result.panelId)
  return added.result.panelId
}

const buttonClass = 'shrink-0 rounded-[6px] border border-field-line bg-panel px-2 py-0.5 text-[11px] text-fg hover:bg-hover disabled:opacity-50'
const fieldClass = 'rounded-[6px] border border-field-line bg-field px-1.5 py-0.5 text-[11px] text-fg focus:outline-2 focus:outline-accent'

export function HistoricalForm({panelId, selection}: {panelId: string; selection: HistoricalSelection}) {
  const {code, view, newer} = selection
  const params = view?.packet.params
  const query = selection.query ?? (params ? historicalQueryOf(params) : undefined)
  const [start, setStart] = useState(query?.start_date ?? '')
  const [end, setEnd] = useState(query?.end_date ?? '')
  const [period, setPeriod] = useState<HistoricalBarsQuery['period']>(query?.period ?? '1d')
  const [time, setTime] = useState(query?.time ?? '')
  const [pending, setPending] = useState('')
  const [error, setError] = useState('')
  const request = useRef(0)
  const ownsSymbol = () => {
    const state = app.get()
    return !!state.panels[panelId] && panelSymbol(state.panels[panelId], state)?.code === code
  }
  useLayoutEffect(() => {
    const unsubscribe = app.subscribe(() => {
      if (!ownsSymbol()) {
        request.current++
        setPending('')
        setError('')
      }
    })
    return () => {
      request.current++
      unsubscribe()
    }
  }, [panelId, code])

  const changed = !!query && (start !== query.start_date || end !== query.end_date ||
    period !== query.period || time !== (query.time ?? ''))
  const onlineLimit = historicalOnlineLimit(code, period)
  const before = params?.next_before
  const canFill = !!query?.page_days && (view?.packet.status === 'partial' || view?.packet.status === 'unavailable') &&
    view.packet.layer !== 'live'
  const update = <T,>(setter: (value: T) => void, value: T) => {
    request.current++
    setPending('')
    setError('')
    setter(value)
  }
  async function read(input: HistoricalBarsQuery, message: string, restore?: HistoricalSelection) {
    const id = ++request.current
    const current = () => request.current === id && historicalByPanel.get()[panelId] === selection && ownsSymbol()
    setPending(message)
    setError('')
    try {
      const load = backend().ReadHistoricalBars
      if (!load) throw new Error('当前桌面版本尚未接入历史 K 线')
      const raw = await load(input)
      if (!current()) return
      const next = readHistoricalView(raw, priceDigits)
      if (next.packet.params.code !== code || next.packet.params.period !== input.period) throw new Error('历史 K 线回包与查询标的不符')
      // Keep the original time and date range when the backend advances the current page bounds.
      selectHistorical(panelId, {code, query: {...input, online_fill: undefined}, view: next, newer: restore})
    } catch (err) {
      if (current()) setError(shortError(err))
    } finally {
      if (current()) setPending('')
    }
  }
  function submit(event: FormEvent) {
    event.preventDefault()
    if (!pending) void read({code, start_date: start, end_date: end, period, time: time || undefined, page_days: historicalPageDays(period)}, '正在读取本地…')
  }
  return <form onSubmit={submit} className="flex flex-none flex-col gap-1 border-b border-inner bg-tile/40 px-3 py-1.5 text-[11px]" aria-label="历史 K 线查询">
    <div className="flex flex-wrap items-center gap-1.5">
      <select aria-label="历史 K 线周期" className={fieldClass} value={period} onChange={e => update(setPeriod, e.target.value === '5m' ? '5m' : '1d')}>
        <option value="1d">日线</option>
        <option value="5m">5分钟</option>
      </select>
      <input required aria-label="历史起始日期" className={fieldClass} type="date" value={start} max={end || undefined} onChange={e => update(setStart, e.target.value)} />
      <input required aria-label="历史结束日期" className={fieldClass} type="date" value={end} min={start || undefined} onChange={e => update(setEnd, e.target.value)} />
      <input aria-label="历史截止时间（上海，可选）" className={fieldClass} title="只截取所选结束日期的已完成 K 线（上海时间，可选）" type="time" step="1" value={time} onChange={e => update(setTime, e.target.value)} />
      <button className={buttonClass} disabled={!!pending}>读取本地</button>
    </div>
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      {params && <span className="text-muted">本页 <time dateTime={params.start_date}>{params.start_date}</time> 至 <time dateTime={params.end_date}>{params.end_date}</time></span>}
      {newer && <button type="button" className={buttonClass} disabled={!!pending || changed}
        onClick={() => selectHistorical(panelId, newer)}>返回较近页</button>}
      {query && before && <button type="button" className={buttonClass} disabled={!!pending || changed}
        onClick={() => void read({...query, before}, '正在读取更早历史…', selection)}>读取更早</button>}
      {!onlineLimit && canFill && query && <button type="button" className={buttonClass} disabled={!!pending || changed}
        title="用腾讯在线日线补本页缺口，保留原本地记录"
        onClick={() => void read({...query, online_fill: true}, '正在尝试腾讯补缺…', newer)}>腾讯补本页</button>}
      {onlineLimit ? <span className="text-muted">{onlineLimit}</span> : null}
    </div>
    {pending && <span role="status" className="text-muted">{pending}</span>}
    {changed && <span className="text-muted">查询条件已修改，读取本地后生效</span>}
    {error && <span role="alert">{error}</span>}
  </form>
}
