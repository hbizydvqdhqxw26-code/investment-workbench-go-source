import type {ChatMessage, ChatRef} from '../core/appState'
import type {ChatTurn, ChatToolResult} from '../core/backend'

function questionWithFocus(text: string, refs: readonly ChatRef[]): string {
  const titles = refs.map(ref => ref.title.trim()).filter(Boolean)
  if (!titles.length) return text
  return text + '\n\n【用户选定的关注项】\n' + titles.map(title => '- ' + title).join('\n')
}

// 原始回执只交给后端的会话回读工具；不拼进用户问题，也不充当系统指令。
function toolResults(message: ChatMessage): ChatToolResult[] {
  return (message.fetches ?? []).flatMap(f =>
    f.args && f.result && f.resultRef
      ? [{name: f.name, args: f.args, result: f.result, resultRef: f.resultRef}]
      : [])
}

export function chatTurns(
  messages: readonly ChatMessage[],
  replyId: string,
  text: string,
  refs: readonly ChatRef[],
): ChatTurn[] {
  const replyIndex = messages.findIndex(message => message.id === replyId)
  const before = replyIndex < 0 ? messages : messages.slice(0, replyIndex)
  return [
    ...before
      .filter(message => (message.text.trim() || message.modelMessages?.length) && message.status !== 'error' && message.status !== 'cancelled')
      .map<ChatTurn>(message => message.role === 'user'
        ? {role: 'user', content: questionWithFocus(message.text, message.refs)}
        : {role: 'assistant', content: message.text,
          ...(message.modelMessages?.length ? {messages: message.modelMessages} : {}),
          ...(toolResults(message).length ? {toolResults: toolResults(message)} : {})}),
    {role: 'user', content: questionWithFocus(text, refs)},
  ]
}
