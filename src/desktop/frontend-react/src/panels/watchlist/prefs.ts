// 自选面板的本地偏好：列宽、排序、分组栏开合、当前表头与预设。旧 key 是
// gs-workbench.watchlist.v1；新版沿用 wb-watchlist.prefs.v1，旧数据缺 cols/preset 时回落默认表头。
// 模块级单例：同一组件在画布格子和放大浮层里各有一份实例，偏好必须共享。
import {createStore} from '../../core/store'
import {COL_MAP, COLUMNS, DEFAULT_KEYS, sortKeyAfterCols} from './columns'
import {
  defaultPrefs as basePrefs, readPrefs, type CustomPreset, type WatchPrefs,
} from './prefsModel'

export type {CustomPreset, WatchPrefs} from './prefsModel'

const KEY = 'wb-watchlist.prefs.v1'

const opts = () => ({
  knownKeys: COLUMNS.map(c => c.key),
  fallbackKeys: [...DEFAULT_KEYS],
})

export function defaultPrefs(): WatchPrefs {
  return basePrefs(opts().fallbackKeys)
}

function load(): WatchPrefs {
  try {
    return readPrefs(localStorage.getItem(KEY), opts())
  } catch {
    // 隐私模式/禁用存储时 localStorage 本身可能抛
    return defaultPrefs()
  }
}

function save(p: WatchPrefs): void {
  try {
    localStorage.setItem(KEY, JSON.stringify(p))
  } catch {
    // 存不上不影响使用
  }
}

export const watchPrefs = createStore<WatchPrefs>(load())

export function patchPrefs(patch: Partial<WatchPrefs>): void {
  const next = {...watchPrefs.get(), ...patch}
  watchPrefs.set(next)
  save(next)
}

export function setColumns(cols: string[], preset: string): void {
  const valid = [...new Set(cols.filter(k => !!COL_MAP[k]))]
  const cur = watchPrefs.get()
  patchPrefs({
    cols: valid,
    preset,
    sortKey: sortKeyAfterCols(valid, cur.sortKey),
  })
}

/** 存一套「我的预设」并切到它；返回落盘的预设（重名自动加序号，id 供命令撤销时精确摘掉）。 */
export function saveCustomPreset(name: string, cols: string[]): CustomPreset {
  const cur = watchPrefs.get()
  const base = name.trim() || '未命名预设'
  let label = base
  let n = 1
  while (cur.customPresets.some(p => p.name === label)) {
    n += 1
    label = `${base} ${n}`
  }
  const id = `user:${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`
  const preset: CustomPreset = {
    id,
    name: label,
    cols: [...new Set(cols.filter(k => !!COL_MAP[k]))],
  }
  patchPrefs({customPresets: [...cur.customPresets, preset], preset: id})
  return preset
}

export function setWidth(key: string, width: number): void {
  const cur = watchPrefs.get()
  patchPrefs({widths: {...cur.widths, [key]: width}})
}

export function resetWidth(key: string): void {
  const cur = watchPrefs.get()
  const widths = {...cur.widths}
  delete widths[key]
  patchPrefs({widths})
}
