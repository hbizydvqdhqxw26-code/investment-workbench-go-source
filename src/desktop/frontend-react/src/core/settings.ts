import {app} from './appState'
import {createStore} from './store'
import {showToast} from './toast'
import {
  DEFAULT_SETTINGS, SETTINGS_KEY, createSaveLoop, createSettingsDoc, parseSettings, themeFromGo,
  type DocWrite, type SaveLoopState, type Settings,
} from './settingsFile'

// 设置持久化（R-WB-054 / R-WB-142）：布局存档那套做法照搬——600ms 防抖、写失败保留内存并重试、
// 坏档备份成 `<key>.broken` 再回默认、savedAt 只在写成功后更新。读档/写档的纯逻辑在 settingsFile.ts。
//
// 边界：只写前端 localStorage，**不写 Go 的 SettingConfig**——那份 stock.db 与复盘版共用
// （backend/data/settings_api.go 的 Settings.DarkTheme），改它会动用户在用的原版设置。
// 首次安装只读一次 `GetConfig().darkTheme` 当主题初值，此后不回写 Go。

export {DEFAULT_SETTINGS, SETTINGS_KEY, parseSettings, serializeSettings, themeFromGo} from './settingsFile'
export type {Settings} from './settingsFile'

export const settingsSaveState = createStore<SaveLoopState>({status: 'idle', savedAt: null, error: null})

let doc = createSettingsDoc(() => localStorage)
/** 坏档还没备份成功：备份成功前不写新档，免得把原档盖掉。 */
let pendingBackup: string | null = null

function currentSettings(): Settings {
  const s = app.get()
  return {theme: s.theme, upDown: s.upDown, density: s.density, refreshMs: s.refreshMs}
}

function applySettings(v: Settings): void {
  app.set(s => ({...s, theme: v.theme, upDown: v.upDown, density: v.density, refreshMs: v.refreshMs}))
}

function writeOnce(): DocWrite {
  if (pendingBackup) {
    if (!doc.backup(pendingBackup)) {
      return {ok: false, savedAt: null, error: '原设置还没备份成功，备份成功前不覆盖原档'}
    }
    pendingBackup = null
  }
  return doc.write(currentSettings(), new Date().toISOString())
}

const loop = createSaveLoop({
  write: writeOnce,
  // 写失败的原因来自 DOMException（quota 之类），前面补一句「设置保存失败」再给顶栏/设置页用
  onState: s => settingsSaveState.set(
    s.status === 'error' && s.error && !s.error.startsWith('设置') ? {...s, error: `设置保存失败：${s.error}`} : s,
  ),
})

/** 首次安装只读一次 Go 的 `GetConfig().darkTheme` 当主题初值，之后不回写 Go。
 *  直接读 Wails 注入的绑定（只读、有守卫）：core/backend.ts 此刻有别的写在途，
 *  按「同一时刻只有一个写者」不插队；`backend()` 补上 GetConfig 之后可改成统一入口。 */
async function readGoDarkTheme(): Promise<unknown> {
  const a = typeof window !== 'undefined'
    ? (window as unknown as {go?: {main?: {App?: {GetConfig?: () => Promise<{darkTheme?: unknown} | null>}}}}).go?.main?.App
    : undefined
  if (typeof a?.GetConfig !== 'function') return undefined
  try {
    const cfg = await a.GetConfig()
    return cfg?.darkTheme
  } catch {
    return undefined
  }
}

/** 读出上次的设置并灌进 store。没有档时先按默认值渲染，再读一次 Go 的 darkTheme 当主题初值。 */
export function hydrateSettings(storageKey = SETTINGS_KEY): void {
  if (typeof localStorage === 'undefined') return
  doc = createSettingsDoc(() => localStorage, storageKey)
  const r = doc.read()
  if (r.error) {
    loop.block(r.error)
    showToast(`读不到设置存档（${r.error}），为免覆盖原档，本次不自动保存`, {tone: 'error', ms: 8000})
    return
  }
  const parsed = parseSettings(r.raw)
  applySettings(parsed.value)
  if (parsed.broken) {
    const why = '设置存档读不出来（格式不对），已回默认'
    if (r.raw != null && doc.backup(r.raw)) {
      loop.writeNow()
      settingsSaveState.set({status: 'saved', savedAt: settingsSaveState.get().savedAt, error: `${why}；原数据已备份到 ${doc.backupKey}`})
      showToast(`${why}；原数据已备份到 ${doc.backupKey}`, {tone: 'warn', ms: 8000})
    } else {
      pendingBackup = r.raw
      settingsSaveState.set({status: 'error', savedAt: null, error: `${why}；原数据还没备份成功，备份成功前不覆盖原档`})
      showToast(`${why}；原数据备份失败，备份成功前不覆盖原档`, {tone: 'error', ms: 8000})
    }
    return
  }
  if (parsed.repaired) loop.markDirty()
  if (parsed.empty) {
    if (storageKey !== SETTINGS_KEY) return
    // 第一次安装：只读一次 Go 的 darkTheme 当主题初值（不写回 Go），读完落一次盘
    let alive = true
    Promise.resolve()
      .then(readGoDarkTheme)
      .then(darkTheme => {
        if (!alive) return
        const theme = themeFromGo(darkTheme)
        if (theme === 'dark' && app.get().theme === DEFAULT_SETTINGS.theme) applySettings({...currentSettings(), theme})
      })
      .catch(() => {})
      .finally(() => {
        // 首次读档落一次盘（初值之外没有别的改动，这一次写就是「已保存」的起点）
        if (alive) loop.writeNow()
      })
    return
  }
  loop.setSaved(parsed.savedAt)
}

let started = false

/** 订阅 app 的四项设置：任一变化就标 dirty 并排一次 600ms 防抖写入。 */
export function startAutoSaveSettings(): void {
  if (started) return
  started = true
  let last = currentSettings()
  app.subscribe(() => {
    const s = currentSettings()
    if (s.theme === last.theme && s.upDown === last.upDown && s.density === last.density && s.refreshMs === last.refreshMs) return
    last = s
    loop.markDirty()
  })
  if (typeof window !== 'undefined') {
    window.addEventListener('beforeunload', () => { loop.flush() })
    document.addEventListener('visibilitychange', () => { if (document.hidden) loop.flush() })
  }
}

/** 立刻重试写入（顶栏「重试保存」）。 */
export function saveSettingsNow(): boolean {
  return loop.writeNow()
}
