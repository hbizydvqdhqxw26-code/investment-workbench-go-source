// 自选偏好的纯归一逻辑：旧版只有 widths/sortKey/sortDir/sidebar，新版增加
// cols/preset/customPresets。这里不碰 localStorage，便于单测旧数据兼容。

export interface CustomPreset {
  id: string
  name: string
  cols: string[]
}

export interface WatchPrefs {
  /** 列宽（按字段 key 保存；被关掉的列也保留原宽） */
  widths: Record<string, number>
  /** 排序字段；空串＝保持自选原始顺序（Sort asc，Go 的 GetFollowList 口径） */
  sortKey: string
  /** 1＝升序，-1＝降序（复盘版同） */
  sortDir: 1 | -1
  sidebar: boolean
  /** 当前表头（字段 key，按显示顺序）；至少一列（load 时归一） */
  cols: string[]
  /** 当前预设：'p0'＝默认（工作台），'user:…'＝我的预设，''＝自定义 */
  preset: string
  /** 我的预设；只存当前可用列 */
  customPresets: CustomPreset[]
}

export interface PrefsOptions {
  /** 当前字段库的 key；当前 cols 里的未知列丢弃，预设里的未知列保留到应用时再过滤 */
  knownKeys: string[]
  /** cols 缺失、为空或全不可用时回落默认表头 */
  fallbackKeys: string[]
}

function cleanKeys(value: unknown, known: Set<string>): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const k of Array.isArray(value) ? value : []) {
    if (typeof k !== 'string' || !known.has(k) || seen.has(k)) continue
    seen.add(k)
    out.push(k)
  }
  return out
}

function cleanPresetKeys(value: unknown): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of Array.isArray(value) ? value : []) {
    if (typeof raw !== 'string') continue
    const k = raw.trim()
    if (!k || seen.has(k)) continue
    seen.add(k)
    out.push(k)
  }
  return out
}

function cleanPresets(value: unknown): CustomPreset[] {
  const out: CustomPreset[] = []
  const ids = new Set<string>()
  for (const item of Array.isArray(value) ? value : []) {
    if (!item || typeof item !== 'object') continue
    const p = item as Record<string, unknown>
    const id = typeof p.id === 'string' ? p.id.trim() : ''
    const name = typeof p.name === 'string' ? p.name.trim() : ''
    // 预设里的列可以在当前字段库里不存在（以后接上的列/旧版本列）：
    // 保留原 key，应用时由 applyPresetCols 过滤并报「另 N 列待接入」。
    const cols = cleanPresetKeys(p.cols)
    if (!id || !name || cols.length === 0 || ids.has(id)) continue
    ids.add(id)
    out.push({id, name, cols})
  }
  return out
}

function cleanWidths(value: unknown, known: Set<string>): Record<string, number> {
  const out: Record<string, number> = {}
  if (!value || typeof value !== 'object' || Array.isArray(value)) return out
  for (const [k, v] of Object.entries(value)) {
    if (!known.has(k) || typeof v !== 'number' || !Number.isFinite(v) || v <= 0) continue
    out[k] = Math.round(v)
  }
  return out
}

export function normalizePrefs(saved: unknown, opts: PrefsOptions): WatchPrefs {
  const s = saved && typeof saved === 'object' && !Array.isArray(saved)
    ? saved as Record<string, unknown>
    : {}
  const known = new Set(opts.knownKeys)
  const fallback = cleanKeys(opts.fallbackKeys, known)
  const normalized = cleanKeys(s.cols, known)
  const cols = normalized.length > 0 ? normalized : fallback

  const customPresets = cleanPresets(s.customPresets)
  const preset = s.preset === 'p0'
    ? 'p0'
    : typeof s.preset === 'string' && customPresets.some(p => p.id === s.preset)
      ? s.preset
      : ''

  return {
    widths: cleanWidths(s.widths, known),
    sortKey: typeof s.sortKey === 'string' && cols.includes(s.sortKey) ? s.sortKey : '',
    sortDir: s.sortDir === -1 ? -1 : 1,
    sidebar: s.sidebar !== false,
    cols,
    preset,
    customPresets,
  }
}

export function defaultPrefs(fallbackKeys: string[]): WatchPrefs {
  return {
    widths: {},
    sortKey: '',
    sortDir: 1,
    sidebar: true,
    cols: [...fallbackKeys],
    preset: '',
    customPresets: [],
  }
}

export function readPrefs(raw: string | null, opts: PrefsOptions): WatchPrefs {
  if (!raw) return defaultPrefs(opts.fallbackKeys)
  try {
    return normalizePrefs(JSON.parse(raw), opts)
  } catch {
    return defaultPrefs(opts.fallbackKeys)
  }
}
