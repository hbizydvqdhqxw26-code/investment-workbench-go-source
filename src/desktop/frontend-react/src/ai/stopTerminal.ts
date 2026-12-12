// 「停止」是用户的显式动作（R-WB-260）：一轮的终态怎么收，只看这一处。
//
// chatClient 的 done / error / cancelled 都过 terminalOf：
//   - 不是当前轮的迟到事件 → null，丢弃（切会话后旧事件不能串到新会话）；
//   - 用户按了停止的那一轮收到 error → 折成 cancelled：气泡是「已停止」，不露原始错误，
//     排队的那条照常续发；取消后仍漏进错误帧的路径（panic 兜底、其它线的错误帧）因此
//     不会把停止渲染成失败。代价是这一帧的原因只留在 Go 日志，不进气泡；
//   - 没按停止的真实错误 → 仍是 error：气泡渲染失败、队列暂停等用户处理；
//   - done 不受停止影响：答案真的跑完了就按完成收。

export type ChatTerminal = 'done' | 'error' | 'cancelled'

export function terminalOf(
  kind: ChatTerminal,
  eventId: string,
  currentId: string | null,
  stopping: string | null,
): ChatTerminal | null {
  if (!currentId || eventId !== currentId) return null
  if (kind === 'error' && stopping === eventId) return 'cancelled'
  return kind
}
