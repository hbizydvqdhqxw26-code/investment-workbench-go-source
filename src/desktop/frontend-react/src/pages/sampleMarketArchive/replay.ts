import type {Backend, BKCode, GlobalIndexTrendResult} from '../../core/backend'
import type {MinuteSparksWire} from '../../core/minuteSparksWire'
import fixture from './minute-2026-10-16.json'

export const minuteArchive = {
  date: fixture.date,
  capturedAt: fixture.capturedAt,
  stock: fixture.stock,
}

const stockMinutes: MinuteSparksWire = fixture.stockMinutes
const boardMinutes: Readonly<Record<string, GlobalIndexTrendResult>> = fixture.boardMinutes
const concepts: BKCode[] = fixture.boardDirectory.concepts

/** 回放对接和桌面相同的行情接口，未收录的分时保持缺失。 */
export function replayMinuteBackend(base: Backend): Backend {
  return {
    ...base,
    minuteArchive,
    GetGlobalIndexTrend: async secid => boardMinutes[secid.toUpperCase()] ?? null,
    GetTdxMinuteTimeData: async () => null,
    GetMinuteSparks: async codes => {
      const requested = new Set(codes.map(code => code.toLowerCase()))
      const items = (stockMinutes.items ?? []).filter(item => requested.delete(item.code.toLowerCase()))
        .map(item => ({...item, provider: item.provider ?? '腾讯'}))
      const missing = Object.fromEntries([...requested].map(code => [code, '本批归档未收录该证券分时']))
      if (!items.length && requested.size) throw new Error('本批归档未收录所选证券分时')
      return {items, errors: missing, fetched_at: stockMinutes.fetched_at}
    },
    GetAllBKCodes: async () => [],
    GetAllConceptCodes: async () => concepts,
  }
}
