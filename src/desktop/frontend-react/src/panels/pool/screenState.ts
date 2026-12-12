import type {PacketStatus} from '../../core/panels'
import type {ScreenResultWire} from '../../core/poolScreen.ts'
import {SNAPSHOT_TIMEOUT_MS, withTimeout} from '../../core/retry.ts'
import {createStore} from '../../core/store.ts'
import {normalizeAsOf} from '../../lib/contract.ts'
import {shortError} from '../../lib/format.ts'

interface PoolScreenEntry {
  preset: string
  result: ScreenResultWire | null
  error: string | null
  errors: Record<string, string>
  loading: boolean
}

export const poolScreenState = createStore<Record<string, PoolScreenEntry>>({})
const pending = new Map<string, {entry: PoolScreenEntry; result: Promise<ScreenResultWire>}>()

export function peekPoolScreen(panelId: string, preset: string): PoolScreenEntry | null {
  const entry = poolScreenState.get()[panelId]
  return entry?.preset === preset ? entry : null
}

export function clearPoolScreen(panelId: string): void {
  poolScreenState.set(state => {
    if (!(panelId in state)) return state
    const next = {...state}
    delete next[panelId]
    return next
  })
}

export function loadPoolScreen(
  panelId: string,
  preset: string,
  fetchScreen: () => Promise<ScreenResultWire>,
  refresh = false,
): Promise<ScreenResultWire> {
  const current = peekPoolScreen(panelId, preset)
  const inflight = pending.get(panelId)
  if (inflight && inflight.entry === current) return inflight.result
  if (!refresh && current?.error) return Promise.reject(new Error(current.error))
  if (!refresh && current?.result) return Promise.resolve(current.result)

  const entry: PoolScreenEntry = {
    preset, result: current?.result ?? null, error: current?.error ?? null,
    errors: current?.errors ?? {}, loading: true,
  }
  const finish = (patch: Partial<PoolScreenEntry>) => {
    poolScreenState.set(state => state[panelId] === entry
      ? {...state, [panelId]: {...entry, ...patch, loading: false}}
      : state)
  }
  const result = withTimeout(Promise.resolve().then(fetchScreen), SNAPSHOT_TIMEOUT_MS)
    .then(answer => {
      if (answer.status === 'unavailable') {
        finish({error: answer.reason || '筛选所需的数据未取到', errors: answer.errors ?? {}})
      } else {
        finish({result: answer, error: null, errors: answer.errors ?? {}})
      }
      return answer
    }, error => {
      finish({error: shortError(error, 240), errors: {}})
      throw error
    })
    .finally(() => {
      if (pending.get(panelId)?.entry === entry) pending.delete(panelId)
    })
  pending.set(panelId, {entry, result})
  poolScreenState.set(state => ({...state, [panelId]: entry}))
  return result
}

export function poolScreenStatus(entry: PoolScreenEntry | null): PacketStatus {
  if (!entry?.result) return 'unavailable'
  if (entry.error) return 'stale'
  if (entry.result.status === 'partial' || Object.keys(entry.errors).length) return 'partial'
  return entry.result.status === 'empty' ? 'empty' : 'ok'
}

export function poolScreenDate(result: ScreenResultWire | null): string | null {
  return normalizeAsOf(result?.as_of) ?? normalizeAsOf(result?.date)
}
