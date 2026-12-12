/** 自选与选股器的空表提示；只消费调用方的加载状态，不推断数据状态。 */
export function watchlistEmptyMessage(dynamicBoardId: string, name: string, loading: boolean, hasWatchlistRows: boolean): string {
  if (dynamicBoardId) {
    return loading ? `正在计算动态板块「${name}」…` : `动态板块「${name}」当前命中 0 只标的`
  }
  return hasWatchlistRows
    ? '这个分组还没有股票。右键行「加入分组」，或在上方搜索后加入本组。'
    : '还没有自选。在上方搜索代码或名称，点「+自选」加入。'
}

export function screenerEmptyMessage(loading: boolean, bottleneckLabel?: string): string {
  if (loading) return '正在筛选，请稍候…'
  return bottleneckLabel ? `0 命中 · 瓶颈条件：${bottleneckLabel}` : '当前条件下命中 0 只标的'
}

export function screenerPendingSummary(loading: boolean, hasResult: boolean): string | null {
  return loading && !hasResult ? '筛选中…' : null
}
