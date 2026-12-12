import type {BlockSpec} from '../../core/tier'

// 短线情绪的内容块清单（规范 v2.1 §7.2，R-WB-070）：核心数 / 连环两块（连板结构+昨日晋级）/
// 三小块（封板质量+首封时段+涨停行业）/ 页脚。窄到什么程度退成什么形态由 core/tier 的 fitBlocks 判，
// 组件只按形态决定怎么画，不在视图里散写 w < 520 这类阈值。
//
// 高度「自定」，按各块实际内容的行数算出来（行高 19–21px + 段首 + 内距）：
//  - heat：指标带一行 65（标签 11 + 大字 20 + 昨值 10.5 + 分位行 13 + 间距；窄格按 84px 列宽自动折行、面板内滚动）
//    + 封板率条 5 + 间距 + 说明行 17 + 上下内距 16 ≈ 109（2026-11-14 加分位行，单格实测 57 → 70，+13）；
//    minW 取组件最小宽 200：再窄面板本身就不给放了，指标带必须留住（五格会自动折行）；
//  - pair / grid3：标题 17 + 内容 3–6 行（19–21px）+ 内距 ≈ 100–230；
//  - foot：一行 24（PanelFoot 的 h-7）。

// lean：高度只够旧版三行时不画分位行，核心数照样留住（矮格只留核心数的约定不变）
export const HEAT_BLOCK: BlockSpec = {id: 'heat', minW: 200, minH: 109, variants: [{id: 'lean', minW: 200, minH: 96}]}
export const PAIR_BLOCK: BlockSpec = {
  id: 'pair',
  minW: 300,
  minH: 100,
  // 窄了改成上下叠（两块各自整宽），比并排硬挤好读
  variants: [{id: 'stack', minW: 200, minH: 180}],
}
export const GRID_BLOCK: BlockSpec = {
  id: 'grid3',
  minW: 320,
  minH: 110,
  // 先两块并排（行业占整行），再一块一行
  variants: [
    {id: 'two', minW: 220, minH: 160},
    {id: 'one', minW: 140, minH: 230},
  ],
}
export const FOOT_BLOCK: BlockSpec = {id: 'foot', minW: 200, minH: 24}

export const BLOCKS: readonly BlockSpec[] = [HEAT_BLOCK, PAIR_BLOCK, GRID_BLOCK, FOOT_BLOCK]

/** 页脚让在内容之后：只有「窄到只剩核心数」时才允许省掉页脚，保证小格里至少还能读到三数。 */
export const MIN_CONTENT_H = HEAT_BLOCK.minH

/** 涨停、炸板今天 vs 昨日同期（盘中 5 分钟留存）：余量块，只在其余块都画下之后还有空余时出。
 *  标题行 16 + 图 52 + 时间轴 14 + 内距，取 96（浏览器实测见 SentimentView）。 */
export const PULSE_BLOCK: BlockSpec = {id: 'pulse', minW: 260, minH: 96}

/** 昨日 N 板晋级到今天 N+1 板的比例，挂到「N+1 板」那一行上（连板结构与晋级小表合看）。 */
export function promotionByBoard(promo: readonly {prevBoard: number; rate: number | null}[]): Map<number, number | null> {
  return new Map(promo.map(p => [p.prevBoard + 1, p.rate]))
}

/** 涨停行业前 n 名占涨停总数的比例（主线集中度）；总数为 0 或未知返回 null。 */
export function topShare(items: readonly {count: number}[] | null, total: number | null, n = 3): number | null {
  if (!items || total == null || total <= 0) return null
  return (items.slice(0, n).reduce((s, x) => s + x.count, 0) / total) * 100
}


/** 昨涨停样本的原有跌幅计数；用于事实读数，不能据此命名市场阶段。 */
export function yesterdayDeclineCounts(
  yzt: readonly {code: string; changePct: number | null}[],
  dt: readonly {code: string}[],
  yztErrored: boolean,
  dtErrored: boolean,
): {drop5: number | null; limitOrDrop98: number | null} | null {
  if (yztErrored || !yzt.length) return null
  const dtSet = new Set(dt.map(r => r.code.slice(-6)))
  let drop5 = 0
  let limitOrDrop98 = 0
  for (const r of yzt) {
    if (r.changePct != null && r.changePct <= -5) drop5++
    if (dtSet.has(r.code.slice(-6)) || (r.changePct != null && r.changePct <= -9.8)) limitOrDrop98++
  }
  const pctComplete = yzt.every(r => r.changePct != null && Number.isFinite(r.changePct))
  return {drop5: pctComplete ? drop5 : null, limitOrDrop98: pctComplete && !dtErrored ? limitOrDrop98 : null}
}
