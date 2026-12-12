import {createStore} from './store'

// 模型发起写操作时的确认框：整窗只有一个，Modal 挂在 App 上。
// 与 commands.ts 的 setConfirmer 对接：返回 Promise，用户点「执行」或「取消」后结算。

export interface ConfirmRequest {
  title: string
  /** 参数的可读形式（JSON 文本） */
  params: string
  /** 为什么问：confirm 类，或没有 undo 的写命令 */
  reason: string
  /** 命令 id，便于用户对照操作记录 */
  id: string
}

export const confirmState = createStore<{open: boolean; req: ConfirmRequest | null}>({open: false, req: null})

let settle: ((ok: boolean) => void) | null = null

/** 给 commands.ts 的 Confirmer 用：打开确认框并等用户决定。 */
export function askConfirm(req: ConfirmRequest): Promise<boolean> {
  if (settle) {
    // 上一次还没结算就来了新的：旧的按拒绝处理，避免两个请求共用一次点击
    settle(false)
    settle = null
  }
  return new Promise<boolean>(resolve => {
    settle = resolve
    confirmState.set({open: true, req})
  })
}

export function answerConfirm(ok: boolean): void {
  const fn = settle
  settle = null
  confirmState.set({open: false, req: null})
  fn?.(ok)
}
