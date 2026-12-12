import {Copy, Minus, Square, X} from 'lucide-react'
import {useEffect, useRef, useState} from 'react'
import {
  applyResizeFlags,
  chromeStateJson,
  geomOf,
  parseChromeState,
  sameGeom,
  type ChromeState,
  type Geom,
} from './chromeState'

// 自绘窗口的运行时（R-WB-175 / WB-WINDOW-CHROME，约定见 job CONTRACT.md）：
// 只在 Wails reactui 构建里生效——浏览器预览没有 window.runtime，按钮不画、顶栏不挂拖动区、不画描边。
// 拖动/缩放/贴靠全交给 Wails（HTCAPTION/HTxxx），这里只做三件事：
//   1. 顶栏右侧三枚窗口按钮；
//   2. 最大化时关掉 Wails 的边框缩放热区（它只在全屏处理这条，最大化时没关）；
//   3. 正常态每 800ms 记一次几何（Wails 没有窗口移动事件），进出最大化时立即写一次。

/** 几何轮询间隔；Wails 没有 move 事件，只能问（CONTRACT §4 定的 800ms） */
const POLL_MS = 800
/** resize 事件的去抖：拖动窗口时 resize 会连发，等它停一下再问「到底是不是最大化了」 */
const RESIZE_DEBOUNCE_MS = 150

export interface WinChrome {
  /** 有没有 Wails 窗口运行时（浏览器预览为 false） */
  available: boolean
  maximised: boolean
}

declare global {
  interface Window {
    /** Wails 注入的运行时开关（官方约定：enableResize 管边框缩放热区，resizeEdge 是当前正在缩的那条边） */
    wails?: {flags?: {enableResize?: boolean; resizeEdge?: string; defaultCursor?: string | null}}
    /** 验收用（WB-WINDOW-CHROME）：本页读到的 Go 状态与最近一次写回的内容 */
    __wbWindowChrome?: {state: ChromeState | null; saved: ChromeState | null; at: string | null}
  }
}

function runtime() {
  return typeof window === 'undefined' ? undefined : window.runtime
}

export function chromeAvailable(): boolean {
  return typeof runtime()?.WindowIsMaximised === 'function'
}

export function useWindowChrome(): WinChrome {
  const [maximised, setMaximised] = useState(false)
  // 最近一次正常态几何：最大化期间不更新，所以「从最大化还原」写回的正是最大化之前那份
  const normal = useRef<Geom | null>(null)
  // 已经写回磁盘的那一份：只在真的变了才写
  const saved = useRef<Geom | null>(null)
  const maxRef = useRef(false)

  useEffect(() => {
    const rt = runtime()
    const isMax = rt?.WindowIsMaximised
    const getPos = rt?.WindowGetPosition
    const getSize = rt?.WindowGetSize
    if (!isMax || !getPos || !getSize) return

    let alive = true
    let timer: ReturnType<typeof setInterval> | undefined
    let debounce: ReturnType<typeof setTimeout> | undefined

    const readGeom = async (): Promise<Geom | null> => {
      try {
        const [p, s] = await Promise.all([getPos(), getSize()])
        return geomOf(p, s)
      } catch {
        return null
      }
    }

    const persist = async (state: ChromeState) => {
      const app = window.go?.main?.App
      window.__wbWindowChrome = {...(window.__wbWindowChrome ?? {state: null, saved: null, at: null}), saved: state, at: new Date().toISOString()}
      if (!app?.SaveWindowChromeState) return
      try {
        await app.SaveWindowChromeState(chromeStateJson(state))
      } catch {
        // 写不进去不影响用窗口；下次几何变化会再试
      }
    }

    // 最大化时把边框缩放热区关掉，还原时打开（Wails 只在全屏处理这条）。
    // 光关 enableResize 不够：mousedown 先看 flags.resizeEdge（不看 enableResize），而它只有 Wails 自己的
    // mousemove 会清——那条路在 enableResize=false 时直接 return。所以必须自己清，见 chromeState.applyResizeFlags。
    // 光标也要收回来：刚最大化时指针可能正停在边线上，Wails 已经把它改成 resize。
    const setResize = (on: boolean) => {
      const flags = window.wails?.flags
      if (!flags) return
      applyResizeFlags(flags, on)
      if (!on) document.documentElement.style.cursor = flags.defaultCursor ?? ''
    }

    const applyMaximised = async (m: boolean) => {
      if (!alive || m === maxRef.current) return
      maxRef.current = m
      setMaximised(m)
      setResize(!m)
      if (m) {
        // 进最大化：normal 保持上一次正常态。没有底子就**不写**——此刻窗口已经是工作区尺寸，
        // 读出来存下去就是把最大化尺寸当成还原几何（首启无记录 + 800ms 内最大化会走到这里）。
        if (!normal.current) return
        saved.current = normal.current
        await persist({version: 1, max: true, normal: normal.current})
        return
      }
      // 离开最大化：窗口刚落回 restore 几何，读出来就是它
      const g = await readGeom()
      if (!alive || !g) return
      normal.current = g
      saved.current = g
      await persist({version: 1, max: false, normal: g})
    }

    const tick = async () => {
      if (!alive) return
      let m: boolean
      try {
        m = await isMax()
      } catch {
        return
      }
      if (!alive) return
      if (m !== maxRef.current) {
        await applyMaximised(m)
        return
      }
      if (m) return // 最大化期间的几何是工作区尺寸，不能当成 normal 写回去
      const g = await readGeom()
      if (!alive || !g) return
      normal.current = g
      if (sameGeom(g, saved.current)) return
      saved.current = g
      await persist({version: 1, max: false, normal: g})
    }

    const onResize = () => {
      if (debounce) clearTimeout(debounce)
      debounce = setTimeout(() => void tick(), RESIZE_DEBOUNCE_MS)
    }

    void (async () => {
      // 首屏读一次 Go 的状态：只做诊断，不自己改窗口几何（几何由 Go 在建窗、显示前应用）
      try {
        const raw = await window.go?.main?.App?.GetWindowChromeState?.()
        const st = parseChromeState(raw ?? null)
        if (st) {
          normal.current = st.normal
          saved.current = st.normal
        }
        window.__wbWindowChrome = {state: st, saved: null, at: null}
      } catch {
        // 老 exe 没有这条绑定：照常跑，只是没有初始几何
      }
      if (!alive) return
      let m = false
      try {
        m = await isMax()
      } catch {
        // 读不到就按正常态处理
      }
      if (!alive) return
      // 正常态挂载：一律按当前窗口几何重取一次底。
      // **不能靠「有没有存档」来判断**——Go 的 GetWindowChromeState 在状态文件不存在时返回的是
      // 默认 JSON（0,0,1412×834），parseChromeState 认它，normal 因此永远非空，「无存档」这条路走不到
      // （主 Worker 2026-11-09 18:2x 真机实测：reload 后 0.04s 内最大化，状态被写成 {max:true, normal:{0,0,1412,834}}）。
      // 正常态下 Go 在显示前已把窗口摆到存档位置，实时几何就等于存档几何，读它不丢信息；
      // 最大化启动时不读——那时读到的是工作区尺寸，存下去就是错的还原几何。
      if (!m) {
        const g = await readGeom()
        if (!alive) return
        if (g) {
          normal.current = g
          saved.current = g
        }
      }
      if (!alive) return
      maxRef.current = m
      setMaximised(m)
      setResize(!m)
      timer = setInterval(() => void tick(), POLL_MS)
    })()

    window.addEventListener('resize', onResize)
    return () => {
      alive = false
      if (timer) clearInterval(timer)
      if (debounce) clearTimeout(debounce)
      window.removeEventListener('resize', onResize)
    }
  }, [])

  return {available: chromeAvailable(), maximised}
}

/** 顶栏最右的三枚窗口按钮：46×32，紧贴窗口右上角。最大化时中间那枚换成「还原」。
 *  绝对定位在顶栏右上角：顶栏内容在窄窗口里会横向溢出，按钮要是跟着排就会被挤出屏幕——
 *  窗口控制必须永远贴在角上（顶栏用 pr-[138px] 给它们让位）。 */
export function WindowButtons({maximised}: {maximised: boolean}) {
  const rt = runtime()
  if (!rt?.WindowMinimise || !rt.WindowToggleMaximise || !rt.Quit) return null
  return (
    <div className="absolute top-0 right-0 flex h-12 flex-none items-start" data-win-btns>
      <button type="button" className="win-btn" aria-label="最小化" title="最小化" onClick={() => void rt.WindowMinimise!()}>
        <Minus size={14} strokeWidth={1.6} />
      </button>
      <button
        type="button"
        className="win-btn"
        aria-label={maximised ? '还原' : '最大化'}
        title={maximised ? '还原' : '最大化'}
        onClick={() => void rt.WindowToggleMaximise!()}
      >
        {maximised ? <Copy size={12} strokeWidth={1.6} /> : <Square size={11} strokeWidth={1.6} />}
      </button>
      <button type="button" className="win-btn win-close" aria-label="关闭" title="关闭" onClick={() => void rt.Quit!()}>
        <X size={14} strokeWidth={1.6} />
      </button>
    </div>
  )
}
