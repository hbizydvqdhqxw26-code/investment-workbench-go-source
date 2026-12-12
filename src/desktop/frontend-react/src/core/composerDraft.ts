import {createStore} from './store'

/** 组件提问与对话撤销共用的输入框草稿通道；不自动发给模型。 */
export const composerTake = createStore<{text: string; seq: number} | null>(null)
let takeSeq = 0

/** 把一段文字放进输入框（取回编辑、撤销把原话还给你）；引用标签由调用方直接写 composerRefs。 */
export function sendToComposer(text: string): void {
  takeSeq += 1
  composerTake.set({text, seq: takeSeq})
}
