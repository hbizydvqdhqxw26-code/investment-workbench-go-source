import {app} from '../core/appState'
import {backend, type AiConfigInput, type AiConfigView, type AiConfigTest, type AiModelInfo} from '../core/backend'
import {createStore} from '../core/store'
import {formFromView} from './aiConfigForm'

import {loadAiConfigs, setActiveAiConfigId, activeAiConfig} from '../core/aiConnections'
export {aiConfigs, loadAiConfigs, setActiveAiConfigId, activeAiConfig, activeAiConfigId} from '../core/aiConnections'
export type {AiConfigsState} from '../core/aiConnections'

export async function saveAiConfig(input: AiConfigInput): Promise<AiConfigView> {
  const saved = await backend().SaveAiConfig(input)
  await loadAiConfigs(true)
  return saved
}

export async function deleteAiConfig(id: number): Promise<void> {
  await backend().DeleteAiConfig(id)
  await loadAiConfigs(true)
  // 删掉的正是默认连接：内存与存档一起清（R-WB-200 缺陷 5 的持久化不能留下指向已删项的 id）
  if (app.get().aiConfigId === id) setActiveAiConfigId(null)
}

export async function testAiConfig(input: AiConfigInput): Promise<AiConfigTest> {
  return backend().TestAiConfig(input)
}

/** 探测模型上限：只回给调用方，由表单填入、用户保存；这里不写库。 */
export async function fetchAiModelInfo(input: {baseUrl: string; apiKey?: string; modelName: string}): Promise<AiModelInfo> {
  const fn = backend().FetchAiModelInfo
  if (typeof fn !== 'function') throw new Error('当前宿主没有探测绑定（旧 exe 或浏览器预览），请手填。')
  const info = await fn(input.baseUrl.trim(), (input.apiKey ?? '').trim(), input.modelName.trim(), '')
  if (!info) throw new Error('探测没有发出：接口地址或模型名为空。')
  return info
}

/** 把侧栏当前连接的模型名换成给定的那个并保存（R-WB-194 的 400 一键修正）。
 *  只改模型名：其余字段按已存配置带回，Key 传空串＝Go 侧沿用已存那把。 */
export async function switchActiveAiModel(modelName: string): Promise<AiConfigView> {
  const cur = activeAiConfig()
  if (!cur) throw new Error('还没有可用的模型连接，先到「AI 接入」加一条')
  const name = String(modelName ?? '').trim()
  if (!name) throw new Error('要换的模型名是空的')
  return saveAiConfig({...formFromView(cur), modelName: name, apiKey: ''})
}

/** 本次进入应用后每条连接最近一轮的结果（R-WB-194 现象 3 的三档引导）：
 *  'ok' = 整轮跑完了，'fail' = 这一轮报错。只在内存里，不写库——它是「这次跑过没有」。 */
export const aiConnHealth = createStore<Record<number, 'ok' | 'fail'>>({})

export function noteConnHealth(id: number | null, ok: boolean): void {
  if (id == null) return
  const next: 'ok' | 'fail' = ok ? 'ok' : 'fail'
  const cur = aiConnHealth.get()
  if (cur[id] === next) return
  aiConnHealth.set({...cur, [id]: next})
}
