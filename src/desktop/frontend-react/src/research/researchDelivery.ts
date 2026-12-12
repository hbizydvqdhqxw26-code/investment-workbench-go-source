import {historicalComparison} from './historicalResults.ts'
import type {ResultDocument} from './resultModel.ts'

export interface ResearchDelivery {
  id: string
  document: ResultDocument
  query: Record<string, string> | null
}
export interface ToolDeliveryEvent {id: string; type: string; name?: string; status?: string; callId?: string; result?: string}

// 第一包只投影已完成适配的历史比较包。其他工具继续沿现有工具轨迹展示。
export function researchDelivery(event: ToolDeliveryEvent): ResearchDelivery | null {
  if (event.type !== 'tool' || event.name !== 'historical_snapshot' || event.status === 'running' || !event.result) return null
  try {
    const packet = JSON.parse(event.result)
    if (packet.projection !== 'market_snapshot.compare') return null
    const document = historicalComparison(packet)
    const before = packet.data?.earlier_snapshot?.as_of, after = packet.data?.later_snapshot?.as_of
    const query = typeof before === 'string' && typeof after === 'string' ? {
      date: before.slice(0, 10), to_date: after.slice(0, 10), time: before.slice(11),
      comparison_mode: packet.params?.comparison_mode === 'snapshot_pair' ? 'snapshot_pair' : 'adjacent',
    } : null
    return {id: event.id + ':' + (event.callId || ''), document, query}
  } catch { return null }
}
