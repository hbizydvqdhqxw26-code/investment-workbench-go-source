// 判断卡的纯展示规则（STAGE4）：题面中文名与阈值、状态/结论文案、对照条汇总行。
// 组件只做布局与绑定调用；规则放这里，node --experimental-strip-types 能直接测。

export const JUDGMENT_OUTCOME_LABEL: Record<string, string> = {
  hit: '成立',
  miss: '不成立',
  pending: '待定',
  unresolvable: '无法结算',
}

export const JUDGMENT_OUTCOME_CLASS: Record<string, string> = {
  hit: 'text-[var(--green)]',
  miss: 'text-[var(--red)]',
  pending: 'text-muted',
  unresolvable: 'text-[var(--red)]',
}

export const JUDGMENT_KIND_LABEL: Record<string, string> = {
  stock_close_change_pct_gt: '收盘涨跌幅 >',
  stock_close_change_pct_lt: '收盘涨跌幅 <',
  stock_close_price_ge: '收盘价 ≥',
  stock_close_price_le: '收盘价 ≤',
  sector_limit_up_count_ge: '板块涨停家数 ≥',
}

export function trimNum(v: number): string {
  return Number.isInteger(v) ? String(v) : v.toFixed(2).replace(/0+$/, '').replace(/\.$/, '')
}

/** 题面一行：固定题面的中文名 + 阈值 + 单位；认不出就原样给枚举值，不猜语义。 */
export function judgmentKindText(j: {propositionKind: string; threshold: number}): string {
  const label = JUDGMENT_KIND_LABEL[j.propositionKind]
  if (!label) return j.propositionKind
  const unit = j.propositionKind.startsWith('stock_close_price') ? ' 元'
    : j.propositionKind.startsWith('sector_') ? ' 家' : '%'
  return `${label} ${trimNum(j.threshold)}${unit}`
}

export function judgmentPText(p: number): string {
  return `p=${p.toFixed(2)}`
}

export function judgmentStatusText(status: string): string {
  return status === 'candidate' ? '候选（未入账）' : status === 'frozen' ? '已冻结' : '已丢弃'
}

export function judgmentStatusClass(status: string): string {
  return status === 'candidate' ? 'text-muted' : status === 'frozen' ? 'text-[var(--accent)]' : 'text-faint'
}

/** 对照条右侧的汇总：命中/未中/待定/无法结算，均值 Brier 只在有已判定卡片时出现。 */
export function judgmentReviewSummary(v: {hit: number; miss: number; pending: number; unresolvable: number; meanBrier: number | null}): string {
  const base = `成立 ${v.hit} / 不成立 ${v.miss} / 待定 ${v.pending} / 无法结算 ${v.unresolvable}`
  return v.meanBrier == null ? base : `${base} · 平均 Brier ${v.meanBrier.toFixed(3)}`
}

/** 结算对照行右侧：Brier 只给已判定的卡；待定/无法结算写 —，不拿 0 冒充。 */
export function judgmentBrierText(brier: number | null | undefined): string {
  return brier == null ? '—' : `Brier ${brier.toFixed(3)}`
}
