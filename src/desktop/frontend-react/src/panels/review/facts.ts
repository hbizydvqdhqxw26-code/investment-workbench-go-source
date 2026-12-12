import {num} from '../../lib/contract.ts'
import {parseReviewContext, type ReviewContext} from '../../core/reviewContext.ts'
export {parseReviewContext}
const obj = (v: unknown): Record<string, any> => v && typeof v === 'object' && !Array.isArray(v) ? v as Record<string, any> : {}
export function reviewFacts(context: ReviewContext) {
  const pool = obj(context.packets.pool_snapshot), history = obj(context.packets.historical_snapshot)
  const current = obj(obj(pool.data).current_state)
  const counts = pool.status === 'unavailable' ? {} : obj(current.counts)
  const metrics = history.status === 'unavailable' ? {} : obj(obj(history.data).metrics)
  const breadth = obj(obj(metrics.advance_decline_flat_counts).value)
  const bins = obj(obj(metrics.return_bin_counts).value)
  const coverage = obj(obj(metrics.advance_decline_flat_counts).coverage)
  return {
    counts: [['zt','涨停'],['zb','炸板'],['dt','跌停'],['yzt','昨日涨停']].map(([key,label]) => ({label,value:num(counts[key])})),
    sealRate: num(counts.seal_rate),
    ladder: (Array.isArray(current.ladder) ? current.ladder : []).map((x: any) => ({label: String(x.boards) + '板',value:num(x.count)})),
    breadth: [['up','上涨'],['flat','平盘'],['down','下跌']].map(([key,label]) => ({label,value:num(breadth[key])})),
    bins: [['le_neg7','≤-7%'],['neg7_neg5','-7～-5%'],['neg5_neg3','-5～-3%'],['neg3_0','-3～0%'],['flat','平盘'],['0_3','0～3%'],['3_5','3～5%'],['5_7','5～7%'],['ge7','≥7%']].map(([key,label])=>({label,value:num(bins[key])})),
    median: num(obj(metrics.median_return_pct).value),
    amount: num(obj(metrics.covered_amount_yuan).value),
    covered: num(coverage.covered_symbols), missing: num(coverage.missing_symbols),
    sources: [{label:'四池归档',packet:pool},{label:'历史市场样本',packet:history}].map(({label,packet}) => ({
      label, asOf: typeof packet.as_of === 'string' ? packet.as_of : null,
      provider: typeof packet.provider === 'string' ? packet.provider : null,
      notes: [packet.note, ...Object.values(obj(packet.errors))].filter((x): x is string => typeof x === 'string' && !!x),
    })),
  }
}
