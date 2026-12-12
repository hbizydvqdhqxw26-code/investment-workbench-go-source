import {createStore} from '../core/store'
import {researchDelivery, type ResearchDelivery, type ToolDeliveryEvent} from './researchDelivery'

// 当前结果区的最近一次工具交付；不另建会话库，也不保存原始行情副本。
export const researchResults = createStore<ResearchDelivery | null>(null)
export function receiveResearchTool(event: ToolDeliveryEvent): void {
  const next = researchDelivery(event)
  if (next) researchResults.set(next)
}
