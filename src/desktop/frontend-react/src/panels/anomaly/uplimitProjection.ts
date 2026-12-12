import {backend} from '../../core/backend'
import {peekFeed, useFeed, type FeedState} from '../../core/feed'
import {QUERY_TIMEOUT_MS} from '../../core/retry'
import {pollMs} from '../../core/trading'
import {parseUplimit, type UpData, type UplimitHotIn} from './uplimitModel'

// 涨停梯队投影（迁移序 16）：一条取数 GetUplimitHot(YYYY-MM-DD, 20)，四视图都从这一份切。
// 第三方回包在 Go 侧缓存 60 秒，所以盘中 60 秒、盘后 600 秒；换日期就是换一份。
// 不做池子取数线：涨停高度 / 炸板股的家数来自这份回包的 ban_info / stocks / plate_stocks_zb，
// 与涨停池不是同一个接口，同刻对比时按各自接口的口径说明（回执里写了这条）。

/** 取多少个热门板块（与复盘版一致：20）。这个数决定 plate_stocks 覆盖多少板块，
 *  也决定「有家数、没明细」的缺口有多大——调大是打磨候选，没卡不擅自改。 */
export const UP_PLATE_LIMIT = 20

export function upKey(date: string): string {
  return `uplimit:${date}`
}

export async function loadUplimit(date: string): Promise<{data: UpData; asOf: string | null}> {
  const res = await backend().GetUplimitHot(date, UP_PLATE_LIMIT)
  const parsed = parseUplimit(res as UplimitHotIn | null)
  // 失败（回包 code≠20000 / 没 data / 调用抛错）都抛给 feed：保留上一份并标「本次未更新」
  if (!parsed.data) throw new Error(parsed.reason ?? '涨停梯队本次未更新')
  // 空日（非交易日）不是失败：数据是「这一天确实没有」，界面写清楚，不用上一份顶替
  return {data: parsed.data, asOf: date || null}
}

export function useUplimit(date: string): FeedState<UpData> {
  return useFeed<UpData>(upKey(date), () => loadUplimit(date), () => pollMs(60000, 600000), QUERY_TIMEOUT_MS)
}

export const peekUplimit = (date: string) => peekFeed<UpData>(upKey(date))

// 面板参数里的日期（YYYY-MM-DD）；没给就是今天（复盘版打开时也是今天，非交易日由数据自己说明）。
// 解析与兜底只在 lib/format.dateParam 一处，面板侧直接调用它，不另设别名。
