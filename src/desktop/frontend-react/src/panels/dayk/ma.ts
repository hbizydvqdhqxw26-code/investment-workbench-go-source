// 均线口径（R-WB-066）：收盘价简单移动平均，与 Go wbKlineRows 的 ma() 同一规则——
// 不足 N 根为 null；从第 N 根起取最近 N 根收盘均值，按价格位数取整（round 由调用方按品种给）。
// 求和顺序也照 Go：增量滑窗（先加当前根，i>=n 时减 n 根前那一根），不是每窗重算。
// IEEE 加法不满足结合律，重算会在 .5 分位上与 Go 差 0.01（WB-PORT-13 对拍：ma10 约 4.7% 的值会差）。
// 单独成模块是为了让 Node --experimental-strip-types 能直接单测；不依赖 DOM/React/网络。

/** 返回与 closes 等长的均线序列；前 n-1 根为 null。n<=0 时全为 null。 */
export function maSeries(
  closes: readonly number[],
  n: number,
  round: (v: number) => number,
): (number | null)[] {
  const out: (number | null)[] = new Array(closes.length).fill(null)
  if (n <= 0) return out
  let sum = 0
  for (let i = 0; i < closes.length; i++) {
    sum += closes[i]
    if (i >= n) sum -= closes[i - n]
    if (i >= n - 1) out[i] = round(sum / n)
  }
  return out
}
