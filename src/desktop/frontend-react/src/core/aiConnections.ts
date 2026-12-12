import {app} from './appState'
import {backend, type AiConfigView} from './backend'
import {createStore} from './store'

// 已保存的模型连接。Key 只到掩码这一层：明文在 Go 后端，前端拿不到。
// 与面板行情一样属于「从后端取回来的数据」，不是用户动作，所以不进命令记录；
// 但「设为侧栏默认」改的是应用状态，走 settings.setAiConfig 命令。

export interface AiConfigsState {
  list: AiConfigView[]
  loaded: boolean
  loading: boolean
  error: string | null
}

export const aiConfigs = createStore<AiConfigsState>({list: [], loaded: false, loading: false, error: null})

// 侧栏默认连接（R-WB-200 缺陷 5）：用户点「设为默认」的选择存 localStorage，重开/刷新后还在。
const PICK_KEY = 'wb.activeAiConfigId'

function storageOf(): Storage | null {
  try { return typeof localStorage === 'undefined' ? null : localStorage } catch { return null }
}

/** 改默认连接：内存与 localStorage 一起写（id 为空表示回退第一条，同时清掉存档）。 */
export function setActiveAiConfigId(id: number | null): void {
  const next = id != null && id > 0 ? id : null
  app.set(s => ({...s, aiConfigId: next}))
  const st = storageOf()
  if (!st) return
  try {
    if (next == null) st.removeItem(PICK_KEY)
    else st.setItem(PICK_KEY, String(next))
  } catch {
    // 隐私模式/配额满：本次选择照用，只是重开不复原
  }
}

/** 读完连接列表后恢复上次的默认连接：还在列表里就用它；已被删掉就清存档、回退第一条。 */
function restoreActiveAiConfigId(list: AiConfigView[]): void {
  if (app.get().aiConfigId != null) return       // 本次已经选过（先于列表读完点的）：以用户这次为准
  const st = storageOf()
  if (!st) return
  let raw: string | null = null
  try { raw = st.getItem(PICK_KEY) } catch { return }
  if (raw == null) return
  const id = Number(raw)
  if (!Number.isInteger(id) || id <= 0) {
    try { st.removeItem(PICK_KEY) } catch { /* 坏存档直接丢 */ }
    return
  }
  if (list.some(c => c.id === id)) setActiveAiConfigId(id)
  else {
    try { st.removeItem(PICK_KEY) } catch { /* 删掉的连接不恢复，回退第一条 */ }
  }
}

let loadingConfigs: Promise<void> | null = null
export async function loadAiConfigs(force = false): Promise<void> {
  if (loadingConfigs) return loadingConfigs
  const current = aiConfigs.get()
  if (current.loaded && !force) return
  aiConfigs.set({...current, loading: true, error: null})
  loadingConfigs = (async () => {
    try {
      const list = await backend().GetAiConfigsMasked()
      aiConfigs.set({list: list ?? [], loaded: true, loading: false, error: null})
      restoreActiveAiConfigId(list ?? [])
    } catch (e) {
      aiConfigs.set({...aiConfigs.get(), loading: false, loaded: false, error: String((e as Error)?.message ?? e)})
    } finally { loadingConfigs = null }
  })()
  return loadingConfigs
}

/** 侧栏实际使用的连接：用户指定的优先，否则第一条。 */
export function activeAiConfigId(): number | null {
  const pick = app.get().aiConfigId
  const list = aiConfigs.get().list
  if (pick != null && list.some(c => c.id === pick)) return pick
  return list[0]?.id ?? null
}

export function activeAiConfig(): AiConfigView | null {
  const id = activeAiConfigId()
  return aiConfigs.get().list.find(c => c.id === id) ?? null
}
