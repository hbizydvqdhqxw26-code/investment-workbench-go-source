// 五档量单位归一：数据商只决定「原始值是什么单位」，页面与包都只认「手」。
// 腾讯（沪深港）原始申报已经是手；新浪（美股/北交所等）原始申报是股。
// 数据商未知时返回 null：宁可不显示，也不拿错单位去猜。

export const PROVIDER_TENCENT = '腾讯'
export const PROVIDER_SINA = '新浪'

/** 五档单档申报 → 手；raw 为 null/未知，或数据商不认识时返回 null。 */
export function levelVolumeToHands(raw: number | null, provider: string): number | null {
  if (raw == null) return null
  if (provider === PROVIDER_TENCENT) return raw
  if (provider === PROVIDER_SINA) return raw / 100
  return null
}

/** 成交股数 → 手（与 Go WatchQuote.Volume 的 volumeShares/100 同一算法）。 */
export function volumeSharesToHands(v: number | null): number | null {
  return v == null ? null : v / 100
}
