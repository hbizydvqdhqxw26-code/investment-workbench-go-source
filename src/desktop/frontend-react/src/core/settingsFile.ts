import type {ThemePref} from './appState'

// 设置存档的纯逻辑（无 store / 无 DOM）：解析、序列化、存档读写、防抖写入循环。
// 单测直接跑这个文件（node --experimental-strip-types），接线在 core/settings.ts。
// 对应卡：WB-PORT-SETTINGS-FE（R-WB-054 / R-WB-142）。

export const SETTINGS_KEY = 'wb-react.settings.v1'
export const BACKUP_SUFFIX = '.broken'
const VERSION = 1

/** 四项可持久化的设置：主题、涨跌色、密度、盘中刷新间隔。 */
export interface Settings {
  theme: ThemePref
  upDown: 'red-up' | 'green-up'
  density: 'standard' | 'compact'
  refreshMs: number
}

export const DEFAULT_SETTINGS: Settings = {theme: 'light', upDown: 'red-up', density: 'standard', refreshMs: 3000}

const THEMES: ThemePref[] = ['light', 'dark', 'system']
const REFRESH_MS = [3000, 5000, 10000]

export interface ParsedSettings {
  value: Settings
  /** 整份读不出来（JSON 坏 / 不是对象 / 版本不认识）：备份 `.broken` 后回默认 */
  broken: boolean
  /** 还没有档（第一次运行） */
  empty: boolean
  /** 档能读，但个别字段不合法，已按字段回默认；不备份，按合法值回写即可 */
  repaired: boolean
  /** 档里记的上次成功写入时刻 */
  savedAt: string | null
}

const isObj = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)

/** 读到的字符串 → 设置。纯函数：不碰存储、不改 store。 */
export function parseSettings(raw: string | null): ParsedSettings {
  const none = {value: {...DEFAULT_SETTINGS}, broken: false, empty: true, repaired: false, savedAt: null}
  if (raw == null || raw === '') return none
  const bad = {value: {...DEFAULT_SETTINGS}, broken: true, empty: false, repaired: false, savedAt: null}
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return bad
  }
  if (!isObj(data)) return bad
  if (data.v !== undefined && data.v !== VERSION) return bad
  let repaired = false
  const pick = <T,>(v: unknown, ok: (x: unknown) => boolean, d: T): T => {
    if (ok(v)) return v as T
    if (v !== undefined) repaired = true
    return d
  }
  const value: Settings = {
    theme: pick<ThemePref>(data.theme, v => THEMES.includes(v as ThemePref), DEFAULT_SETTINGS.theme),
    upDown: pick<'red-up' | 'green-up'>(data.upDown, v => v === 'red-up' || v === 'green-up', DEFAULT_SETTINGS.upDown),
    density: pick<'standard' | 'compact'>(data.density, v => v === 'standard' || v === 'compact', DEFAULT_SETTINGS.density),
    refreshMs: pick<number>(data.refreshMs, v => REFRESH_MS.includes(v as number), DEFAULT_SETTINGS.refreshMs),
  }
  return {value, broken: false, empty: false, repaired, savedAt: typeof data.savedAt === 'string' ? data.savedAt : null}
}

/** 设置 → 存档字符串。savedAt 由调用方给（只有写成功才用它）。 */
export function serializeSettings(s: Settings, savedAt: string): string {
  return JSON.stringify({v: VERSION, theme: s.theme, upDown: s.upDown, density: s.density, refreshMs: s.refreshMs, savedAt})
}

/** 存档里的主题初值：Go 的 GetConfig().darkTheme=true → dark，其余一律 light（不猜 system）。 */
export function themeFromGo(darkTheme: unknown): ThemePref {
  return darkTheme === true ? 'dark' : 'light'
}

export interface KeyValue {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
}

export interface DocRead {
  /** 原档字符串；读不出来是 null（并带 error） */
  raw: string | null
  /** getItem 本身抛错：不知道原档是什么，调用方必须停止自动写 */
  error: string | null
}

export interface DocWrite {
  ok: boolean
  savedAt: string | null
  error: string | null
}

/** 设置存档的读写：只管字节，不懂 store。 */
export function createSettingsDoc(storage: () => KeyValue, key = SETTINGS_KEY) {
  const backupKey = `${key}${BACKUP_SUFFIX}`
  return {
    key,
    backupKey,
    read(): DocRead {
      try {
        return {raw: storage().getItem(key), error: null}
      } catch (e) {
        return {raw: null, error: String((e as Error)?.message ?? e)}
      }
    },
    /** 原档备份；写不成就返回 false（调用方据此不覆盖原档） */
    backup(raw: string): boolean {
      try {
        storage().setItem(backupKey, raw)
        return true
      } catch {
        return false
      }
    },
    write(value: Settings, savedAt: string): DocWrite {
      try {
        storage().setItem(key, serializeSettings(value, savedAt))
        return {ok: true, savedAt, error: null}
      } catch (e) {
        return {ok: false, savedAt: null, error: String((e as Error)?.message ?? e) }
      }
    },
  }
}

export interface SaveLoopState {
  status: 'idle' | 'dirty' | 'saved' | 'error'
  savedAt: string | null
  error: string | null
}

/**
 * 防抖写入循环（与布局存档同节拍）：改动只排一次 600ms 后的写；写失败保留内存改动，
 * 过 5 秒再试，期间再改只是把重试压后。`write()` 返回新的状态。
 */
export function createSaveLoop(opts: {
  write: () => DocWrite
  debounceMs?: number
  retryMs?: number
  onState: (state: SaveLoopState) => void
  now?: () => string
}) {
  const debounceMs = opts.debounceMs ?? 600
  const retryMs = opts.retryMs ?? 5000
  const now = opts.now ?? (() => new Date().toISOString())
  let state: SaveLoopState = {status: 'idle', savedAt: null, error: null}
  let timer: ReturnType<typeof setTimeout> | null = null
  let retry: ReturnType<typeof setTimeout> | null = null
  let dirty = false
  /** 读不出原档：不知道原档是什么，本次一律不写 */
  let blocked: string | null = null

  const publish = (next: Partial<SaveLoopState>) => {
    state = {...state, ...next}
    opts.onState(state)
  }

  function write(): boolean {
    if (blocked) {
      publish({status: 'error', error: `读不到设置存档：${blocked}；为避免覆盖原档，本次不保存`})
      return false
    }
    const savedAt = now()
    const r = opts.write()
    if (!r.ok) {
      publish({status: 'error', error: r.error})
      return false
    }
    dirty = false
    publish({status: 'saved', savedAt, error: null})
    return true
  }

  function schedule(delay = debounceMs): void {
    if (timer) clearTimeout(timer)
    timer = setTimeout(() => {
      timer = null
      if (!write() && !retry) retry = setTimeout(() => { retry = null; if (dirty) schedule(0) }, retryMs)
    }, delay)
  }

  return {
    get state() { return state },
    markDirty(): void {
      dirty = true
      publish({status: 'dirty', error: null})
      if (!retry) schedule()
    },
    /** 顶栏「重试保存」：立刻写一次 */
    writeNow(): boolean {
      if (timer) { clearTimeout(timer); timer = null }
      if (retry) { clearTimeout(retry); retry = null }
      return write()
    },
    /** 写完内存里的最新值就停下（关窗 / 切后台） */
    flush(): boolean {
      if (!timer && !dirty) return true
      if (timer) { clearTimeout(timer); timer = null }
      return write()
    },
    /** 读档失败后由调用方告知：本次不写 */
    block(reason: string): void { blocked = reason },
    setSaved(savedAt: string | null, error: string | null = null): void {
      publish({status: error ? 'error' : 'saved', savedAt, error})
    },
    stop(): void {
      if (timer) clearTimeout(timer)
      if (retry) clearTimeout(retry)
      timer = null
      retry = null
    },
  }
}
