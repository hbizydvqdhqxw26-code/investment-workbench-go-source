import {backend} from './backend'
import {createStore} from './store'

// 「复盘」页面状态：主区默认 ACP 通用会话，另保留已有每日报告 / 实况轴的只读查看。
// 原工作流画布与运行入口已撤下；后端工作流与历史每日报告 / 实况轴数据原样保留。

export type FupanView = 'session' | 'report'

export interface FupanState {
  view: FupanView
  day: string
  doc: string | null
  docError: string | null
}

export const fupanState = createStore<FupanState>({
  view: 'session',
  day: '',
  doc: null,
  docError: null,
})

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e))

export async function loadReviewDoc(day: string): Promise<void> {
  const get = backend().GetDailyReviewDoc
  if (!get) {
    fupanState.set(s => (s.day === day ? {...s, doc: null, docError: '当前运行环境不支持读取每日复盘报告'} : s))
    return
  }
  try {
    const doc = await get(day)
    fupanState.set(s => (s.day === day ? {...s, doc, docError: null} : s))
  } catch (e) {
    fupanState.set(s => (s.day === day ? {...s, doc: null, docError: errText(e)} : s))
  }
}

export async function selectDay(day: string): Promise<void> {
  fupanState.set(s => ({...s, day, doc: null, docError: null}))
  await loadReviewDoc(day)
}

export function setView(view: FupanView): void {
  fupanState.set(s => ({...s, view}))
}
