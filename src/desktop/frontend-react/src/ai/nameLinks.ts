import {createStore} from '../core/store'
import {bkDict} from '../core/boardCatalog.ts'
import {setSectorLinkTable} from './nameLinkModel.ts'

// 正文指数/板块名联动的装配（R-WB-284 D5）：板块名录复用工作台唯一的 bkDict（R-WB-204：
// GetAllBKCodes + GetAllConceptCodes 合成 name→BK，一处实现、进程缓存），装进 nameLinkModel 的词表。
// 指数名表由 overviewModel 直接派生，这里不碰。
// 词表装好后 nameLinkTick 加一，已渲染的消息会重画（首屏时刻表还没到，正文先按纯文本显示）。

/** 词表版本：MarkdownWidgets 订阅它，板块名录晚到也能把已经显示的消息补上可点名字。 */
export const nameLinkTick = createStore<number>(0)

let loading: Promise<void> | null = null

/** 拉一次板块字典并装上；失败就保持空表（指数名仍然可点），下次调用再试。 */
export function ensureNameLinks(): Promise<void> {
  if (loading) return loading
  loading = bkDict()
    .then(dict => {
      setSectorLinkTable(dict)
      nameLinkTick.set(n => n + 1)
    })
    .catch(() => {
      // 字典取不到（旧宿主 / 后端未就绪）：不装板块名，不拦正文
    })
    .finally(() => { loading = null })
  return loading
}
