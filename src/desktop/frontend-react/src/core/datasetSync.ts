import type {DatasetChanged} from './backend'
import {wakeActiveFeeds} from './feed.ts'
import {normalizeCode} from '../lib/contract.ts'

/** 盘中选股草案与自选动态板块的 feed key 前缀：全市场行情提交后由后端重跑筛选，前端不叠加报价。 */
export const LIVE_SCREENER_FEED_PREFIX = 'screener:live:'
export const DYNAMIC_BOARD_FEED_PREFIX = 'dynboard:'

const trendIndices = new Set(['sh000001', 'sz399001', 'sz399006', 'sh000688', 'bj899050', 'sz399106'])
const turnoverIndices = new Set(['sh000001', 'sz399106'])

export function matchesDatasetFeed(event: DatasetChanged, key: string): boolean {
  const subject = event.subject
  switch (event.dataset) {
    case 'board.rank':
      return (subject === 'industry' || subject === 'concept') && !!event.params && key === `board:${subject}:${event.params}`
    case 'board.funds':
      return (subject === 'industry' || subject === 'concept') && key.startsWith(`board:${subject}:`)
    case 'board.constituents': {
      if (!subject) return false
      const [projection, code] = key.split(':')
      return (projection === 'constituents' || projection === 'boardctx') && code?.toUpperCase() === subject
    }
    case 'pools.snapshot':
      return !subject && (key === 'pool:snapshot' || key.startsWith('ladder:') || key === 'prev-metrics' || key === 'sentiment-metrics' || key.startsWith('boardctx:'))
    case 'breadth.daily':
      return !subject && (key === 'breadth-history:10' || key === 'prev-metrics' || key === 'breadth-metrics')
    case 'quotes.market':
      return !subject && (key === 'breadth-overview' || key === 'prev-metrics' || key === 'breadth-metrics' || key.startsWith('rank:') ||
        key.startsWith(LIVE_SCREENER_FEED_PREFIX) || key.startsWith(DYNAMIC_BOARD_FEED_PREFIX))
    case 'index.daily':
      return !!subject && turnoverIndices.has(subject) && (key === 'prev-metrics' || key === 'markettemp-metrics')
    case 'minute.day': {
      if (!subject) return false
      const code = normalizeCode(subject) ?? subject
      if (key === `minute:${code}`) return true
      if (key.startsWith('sparks:') || key.startsWith('cons-sparks:')) {
        return key.slice(key.indexOf(':') + 1).split(',').some(raw => (normalizeCode(raw) ?? raw) === code)
      }
      if (key === 'breadth-overview') return turnoverIndices.has(code)
      return trendIndices.has(code) && (key === 'markettrend' || key === 'markettemp-metrics' || key === 'prev-metrics')
    }
    default:
      return false
  }
}

/** Deduplicate each dataset key independently because asynchronous commits may arrive out of order. */
export function subscribeDatasetSync(onDatasetChanged: NonNullable<import('./backend').Backend['onDatasetChanged']>): () => void {
  const versions = new Map<string, number>()
  const pending = new Map<string, DatasetChanged>()
  let timer: ReturnType<typeof setTimeout> | undefined
  const unsubscribe = onDatasetChanged(event => {
    if (!event?.dataset || !Number.isSafeInteger(event.version) || event.version <= 0) return
    const id = JSON.stringify([event.dataset, event.subject, event.date, event.params])
    if ((versions.get(id) ?? 0) >= event.version) return
    versions.set(id, event.version)
    pending.set(id, event)
    timer ??= setTimeout(() => {
      timer = undefined
      const events = [...pending.values()]
      pending.clear()
      wakeActiveFeeds(key => events.some(event => matchesDatasetFeed(event, key)))
    }, 0)
  })
  return () => {
    unsubscribe()
    clearTimeout(timer)
  }
}
