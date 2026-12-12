import {backend, type HistoricalSnapshotQuery} from '../core/backend'

export async function queryHistoricalSnapshot(params: Record<string, string>, signal: AbortSignal): Promise<unknown> {
  signal.throwIfAborted()
  const api = backend()
  if (api.kind === 'wails') {
    if (!api.ReadHistoricalSnapshot) throw new Error('当前桌面尚未包含历史快照读取接口，请使用更新后的候选版本。')
    const input: HistoricalSnapshotQuery = {...params, action: params.action?.replaceAll('-', '_'), limit: 25,
      transition: params.transition ? params.transition.split(',') : undefined}
    const raw = await api.ReadHistoricalSnapshot(input)
    signal.throwIfAborted()
    return JSON.parse(raw)
  }
  if (!import.meta.env.DEV) throw new Error('请在桌面端读取历史快照。')
  const response = await fetch('/__research/historical-snapshot?' + new URLSearchParams(params), {signal})
  if (!(response.headers.get('content-type') || '').includes('application/json')) throw new Error('此预览未连接历史取数服务。')
  const data = await response.json()
  if (!response.ok) throw new Error(data.error || '查询失败')
  return data
}
