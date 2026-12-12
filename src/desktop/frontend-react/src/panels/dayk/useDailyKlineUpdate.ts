import {useEffect} from 'react'
import {backend} from '../../core/backend'
import {refreshActiveFeed} from '../../core/feed'
import {normalizeCode} from '../../lib/contract'
import type {AdjustResult, Period} from './period'

const active = new Map<string, {code: string; klt: Period; adjust: AdjustResult; users: number}>()
let unsubscribe: (() => void) | undefined

export function useOnlineKlineUpdate(code: string | null, klt: Period, adjust: AdjustResult, feedKey: string | null): void {
  useEffect(() => {
    if (!code || !feedKey) return
    const be = backend()
    if (!be.onDailyKlineUpdate) return
    const entry = active.get(feedKey) ?? {code, klt, adjust, users: 0}
    entry.users++
    active.set(feedKey, entry)
    unsubscribe ??= be.onDailyKlineUpdate(event => {
      const all = event?.code === '*' && event.adjust === ''
      const updatedCode = normalizeCode(event?.code)
      const updatedPeriod = event?.klt ?? '101'
      for (const [key, watch] of active) {
        if (all || (watch.code === updatedCode && watch.klt === updatedPeriod && watch.adjust === event.adjust)) refreshActiveFeed(key)
      }
    })
    return () => {
      entry.users--
      if (entry.users === 0) active.delete(feedKey)
      if (active.size !== 0) return
      unsubscribe?.()
      unsubscribe = undefined
    }
  }, [code, klt, adjust, feedKey])
}
