import {useEffect, useLayoutEffect, useRef, useState} from 'react'
import {AlertTriangle, FilePlus, Moon, Search, Sparkles, SquarePlus, Sun, X} from 'lucide-react'
import {app, type LayoutDef} from '../core/appState'
import {boardLayouts} from '../core/chartLayout'
import {backend} from '../core/backend'
import {execute, undo} from '../core/commands'
import {INDEX_CODES, type StripRow, overviewStale, stripRows, useOverview} from '../core/overview'
import {saveNow, saveState} from '../core/persist'
import {saveSettingsNow, settingsSaveState} from '../core/settings'
import {showToast} from '../core/toast'
import {useStore} from '../core/store'
import {cn} from '../lib/cn'
import {blurCanvasSelection} from '../ai/canvasFocus'
import {clock, dirClass, fmtPct, fmtPrice} from '../lib/format'
import {addBlank} from '../canvas/fill'
import {openLayoutCenter} from '../canvas/LayoutCenter'
import {IDLE_ARM, inApproachBand, inXBand, nextArm, rearmOnSwitch, xClickAction, type ArmState} from './tabX'
import {WindowButtons, type WinChrome} from './WindowChrome'
import {isDragTarget} from './chromeState'
import {FloatingSurface} from '../ui/FloatingSurface'

// 顶栏 48：布局页签 · 指数 · 搜索（Ctrl+K）· 状态 · 主题 · AI。

const STRIP_GAP = 2
/** 「+N」夹片的宽度估计：只用来预留位置，宁可多留一像素也别让它被裁掉 */
const CHIP_W = 40

function IndexItem({x, on, note}: {x: StripRow; on?: boolean; note?: string}) {
  return (
    <span
      data-idx
      title={note}
      className={cn('flex items-baseline gap-1.5 rounded-[7px] px-2.5 py-1 whitespace-nowrap', on && 'bg-panel shadow-seg')}
    >
      <span className="text-muted">{x.name}</span>
      <span className="num font-medium">{fmtPrice(x.price)}</span>
      <span className={cn('num', dirClass(x.pct))}>{fmtPct(x.pct)}</span>
    </span>
  )
}

/** 指数条：数据来自全市场快照那一份共享投影（core/overview.ts，R-WB-161），不另发请求。
 *  放不下时收起成「+N」并点开查看，不靠 overflow 静默裁掉
 *（规范 §7.1 缩容不丢项；1366 宽时北证50 曾被整项裁掉且毫无提示）。
 * 量宽用一份屏外的同款副本：可见行只渲染放得下的几项，靠它量不到被收起项的宽度。 */
function IndexStrip() {
  const feed = useOverview()
  // 五项固定、顺序固定；点位取不到就是 null，界面写 —（未知 ≠ 0，也不拿别的数顶）
  const rows = stripRows(feed.data)
  const stale = overviewStale(feed)
  const lastAt = (feed.fetchedAt ?? '').slice(-8)
  const note = stale
    ? `这份数不是本轮的：上次取数 ${lastAt || '未记录'}${feed.error ? `（${feed.error}）` : ''}`
    : feed.quality === 'error' && !feed.data
      ? `还没取到指数：${feed.error ?? '原因未知'}`
      : undefined
  const box = useRef<HTMLDivElement>(null)
  const probe = useRef<HTMLDivElement>(null)
  const moreRef = useRef<HTMLButtonElement>(null)
  const [fit, setFit] = useState(rows.length)
  const [open, setOpen] = useState(false)
  // 数值变化会改变每一项的宽度（点位位数、涨跌幅符号都会变），所以量宽要跟着刷新，
  // 不然「+N」的收展停在旧宽度上。签名只含会变宽的数字字段，名字不变就不重排。
  const sig = rows.map(r => `${r.price}|${r.pct}`).join(',')
  const measureRef = useRef<() => void>(() => {})

  useLayoutEffect(() => {
    const el = box.current
    const ruler = probe.current
    if (!el || !ruler) return
    const measure = () => {
      const widths = [...ruler.querySelectorAll<HTMLElement>('[data-idx]')].map(k => k.offsetWidth)
      if (widths.length !== INDEX_CODES.length || widths.some(w => w <= 0)) return
      const avail = el.clientWidth
      const prefix = [0]
      for (let i = 0; i < INDEX_CODES.length; i++) prefix.push(prefix[i] + (i ? STRIP_GAP : 0) + widths[i])
      let n = 0
      for (let i = 1; i <= INDEX_CODES.length; i++) {
        if (prefix[i] + (i < INDEX_CODES.length ? STRIP_GAP + CHIP_W : 0) > avail) break
        n = i
      }
      setFit(Math.max(1, n))
    }
    measureRef.current = measure
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    const raf = requestAnimationFrame(measure)
    document.fonts.ready.then(measure).catch(() => {})
    return () => { ro.disconnect(); cancelAnimationFrame(raf) }
  }, [])

  // 数值到了（或换了）之后按新宽度再量一次：首屏是「—」，真值更宽
  useLayoutEffect(() => { measureRef.current() }, [sig])

  const hidden = rows.slice(fit)

  return (
    <div className="relative flex min-w-0 flex-1 items-center gap-1.5" data-idx-menu data-idx-stale={stale ? '1' : '0'}>
      {/* 屏外同款副本：只用来量每项的固有宽度（可见行只渲染放得下的几项） */}
      <div ref={probe} aria-hidden="true" className="pointer-events-none invisible absolute top-0 flex gap-0.5" style={{left: -9999}}>
        {rows.map(x => <IndexItem key={x.code} x={x} note={note} />)}
      </div>
      <div ref={box} className="flex min-w-0 flex-1 items-center gap-0.5 overflow-hidden" aria-label="指数">
        {rows.slice(0, fit).map((x, i) => <IndexItem key={x.code} x={x} on={i === 0} note={note} />)}
        {hidden.length > 0 && (
          <button
            ref={moreRef}
            type="button"
            onClick={() => setOpen(o => !o)}
            aria-expanded={open}
            aria-label={`还有 ${hidden.length} 个指数没有显示，点开查看`}
            title={`还有 ${hidden.length} 个：${hidden.map(x => x.name).join('、')}`}
            className="num flex-none self-center rounded border border-line-soft px-1.5 text-[10.5px] leading-[17px] text-faint hover:border-line hover:text-fg"
          >
            +{hidden.length}
          </button>
        )}
      </div>
      {/* 不是本轮的数才挂这一枚不抢眼的时点：数值照旧显示，但不装作实时 */}
      {stale && (
        <span
          className="num flex-none self-center rounded border border-line-soft px-1.5 text-[10.5px] leading-[17px] text-faint"
          title={note}
          data-idx-stale-chip
        >
          上次 {lastAt || '—'}
        </span>
      )}
      <FloatingSurface
        open={open && hidden.length > 0}
        onClose={() => setOpen(false)}
        anchorRef={moreRef}
        placement="bottom-start"
        offsetPx={4}
        role="dialog"
        ariaLabel="放不下的指数"
        className="w-[240px] rounded-panel border border-line bg-float p-2 shadow-float"
      >
        <p className="px-1 pb-1 text-[11px] text-faint">顶栏放不下的 {hidden.length} 个{stale ? `（上次取数 ${lastAt || '未记录'}）` : ''}</p>
        {hidden.map(x => (
          <div key={x.code} className="flex items-baseline gap-1.5 rounded-ctl px-1 py-1 text-[11.5px]">
            <span className="text-muted">{x.name}</span>
            <span className="num ml-auto font-medium">{fmtPrice(x.price)}</span>
            <span className={cn('num w-12 text-right', dirClass(x.pct))}>{fmtPct(x.pct)}</span>
          </div>
        ))}
      </FloatingSurface>
    </div>
  )
}

export function TopBar({chrome}: {chrome: WinChrome}) {
  const layouts = useStore(app, s => s.layouts)
  const active = useStore(app, s => s.activeLayout)
  const page = useStore(app, s => s.page)
  const theme = useStore(app, s => s.theme)
  const aiOpen = useStore(app, s => s.aiOpen)
  const save = useStore(saveState, s => s)
  const saveSet = useStore(settingsSaveState, s => s)
  // 布局与设置两条存档各自报错：任何一条写不进去都出「重试保存」，点一下两条一起重试
  const write = save.status === 'error' ? save : saveSet.status === 'error' ? saveSet : null
  const now = useClock()
  const dark = theme === 'dark' || (theme === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)

  // 双击顶栏空白切换最大化（CONTRACT §8）：Wails 的 dragTest 对 detail !== 1 直接返回，
  // 无边框窗口又走 JS 模拟拖动、没有 WM_NCHITTEST→HTCAPTION，系统那条「双击标题栏」根本不存在，
  // 所以只能自己接。判据与 dragTest 同一口径：**目标元素自己**的 --wails-draggable 是 drag 才算空白处；
  // 页签（双击重命名）、按钮、搜索框都是 no-drag，不受影响。
  const onBarDoubleClick = (e: {target: EventTarget | null}) => {
    if (!chrome.available) return
    const el = e.target
    if (!el || !(el instanceof Element)) return
    if (!isDragTarget(getComputedStyle(el).getPropertyValue('--wails-draggable'))) return
    void window.runtime?.WindowToggleMaximise?.()
  }

  return (
    <header
      data-win-bar={chrome.available ? '' : undefined}
      onDoubleClick={chrome.available ? onBarDoubleClick : undefined}
      className={cn('relative flex h-12 flex-none items-center gap-3.5 bg-bg pl-3.5', chrome.available ? 'pr-[138px]' : 'pr-2')}
    >
      {/* 布局页签与画布操作只属于看盘画布；超级图表、选股等整页不显示这一组，避免混入另一套任务语境 */}
      {page === 'board' && <div className="flex items-center gap-1">
        {/* 图表页的保留布局不出现在看盘页签里（R-WB-353） */}
        <LayoutTabs layouts={boardLayouts(layouts)} active={active} />
        {/* 两个「＋」含义不同，图标也要能分开（WB-005）：
            方框加号 = 往画布加一个空白容器（卡 1：只建容器，组件从左侧库放进容器）；
            文件加号 = 新开一套布局页签。 */}
        <button
          type="button"
          className="ib disabled:cursor-not-allowed disabled:opacity-40"
          aria-label="添加容器"
          title="添加容器：按「布局不变 + 最小调整」放一个新的空白容器（排不下时画布向下长，可滚）"
          onClick={() => void addBlank()}
        >
          <SquarePlus size={15} />
        </button>
        <button type="button" className="btn !h-[26px]" title="当前布局、预制布局与自定义布局" onClick={() => openLayoutCenter('custom')}>
          布局中心
        </button>
        {/* 组件库折叠入口不放在顶栏（R-WB-024）：它就在组件库自己的标题行右侧，
            收起后原位置留窄轨的展开按钮，顶栏不重复。 */}
      </div>}
      <IndexStrip />
      <div className="flex items-center gap-2">
        <button type="button" onClick={() => execute('ui.openPalette', {open: true})} className="flex h-[30px] w-[230px] items-center gap-2 rounded-[9px] border border-field-line bg-field pr-1.5 pl-2.5 text-faint max-[1500px]:w-[150px]">
          <Search size={14} /><span className="flex-1 truncate text-left">搜索命令</span><kbd className="kbd">Ctrl K</kbd>
        </button>
        {/* 保存状态只在写失败时出声（复盘版 v2.1 §6.1）：成功不打扰，也不常驻显示时间。
            悬停可看到失败原因与上一次真正写成的时刻；点一下立即重试，成功这条就消失。 */}
        {write && (
          <button
            type="button"
            onClick={() => { saveNow(); saveSettingsNow() }}
            className="flex h-[26px] items-center gap-1 rounded-[8px] bg-warn-bg px-2 text-[11.5px] whitespace-nowrap text-warn hover:bg-warn-bg/70"
            title={[write.error ?? '写入失败', write.savedAt ? `上次保存于 ${new Date(write.savedAt).toLocaleString('zh-CN', {hour12: false})}` : '还没有成功写入过'].join(' · ')}
          >
            <AlertTriangle size={12} />重试保存
          </button>
        )}
        <span className="flex items-center gap-1.5 px-1 whitespace-nowrap text-muted" title={backend().kind === 'mock' ? '浏览器里没有 Wails 运行时，使用确定性 mock 数据' : '观澜后端'}>
          <i className={cn('size-1.5 rounded-full', backend().kind === 'mock' ? 'bg-faint' : 'bg-live shadow-[0_0_0_3px_rgba(18,128,79,.14)]')} />
          {backend().kind === 'mock' ? 'Mock' : '实时'} <b className="num font-medium text-fg">{now}</b>
        </span>
        <button type="button" className="ib" aria-label="切换主题" title="切换主题" onClick={() => execute('settings.setTheme', {value: dark ? 'light' : 'dark'})}>
          {dark ? <Sun size={15} /> : <Moon size={15} />}
        </button>
        <button
          type="button"
          aria-pressed={aiOpen}
          title={aiOpen ? '收起 AI 侧栏（Ctrl+J）' : '展开 AI 侧栏（Ctrl+J）'}
          // 侧栏开着时这里不再用强调色（R-WB-194 现象 5）：同一时刻只有一处强调，强调留给侧栏里的内容
          onClick={() => { blurCanvasSelection(); void execute('ai.toggleSidebar', {}) }}
          className={cn('inline-flex h-[30px] items-center gap-1.5 rounded-[9px] px-2.5 font-medium text-muted hover:bg-hover hover:text-fg', aiOpen && 'bg-hover text-fg')}
        >
          <Sparkles size={15} />AI
        </button>
        {/* 自绘窗口的三枚按钮：紧贴窗口右上角，46×32（R-WB-175） */}
        {chrome.available && <WindowButtons maximised={chrome.maximised} />}
      </div>
    </header>
  )
}

/** 布局页签：点切换；双击/右键重命名；右键还有复制、删除；拖动换位（顺序随存档持久化）；
 *  删除 X 只在「当前选中的页签」上出现：鼠标停在该页签范围或键盘焦点进入时才显示（R-WB-119/120/121）。 */
function LayoutTabs({layouts, active}: {layouts: LayoutDef[]; active: string}) {
  const [menu, setMenu] = useState<{id: string; x: number; y: number} | null>(null)
  const [rename, setRename] = useState<{id: string; value: string} | null>(null)
  // 删除整套布局会连容器安排一起删，先问一句（复盘版 Workbench.vue:404-418 的 dialog.warning）；
  // 删完再留一条带「撤销」的提示，两道都留着
  const [confirmDel, setConfirmDel] = useState<LayoutDef | null>(null)
  // 拖动换位：dragId 是被拖的页签，dropAt 是当前落点（高亮用）
  const [dragId, setDragId] = useState<string | null>(null)
  const [dropAt, setDropAt] = useState<number | null>(null)
  // 删除 X 的可点条件（WB-TABS-X-DBLCLICK-FE）：指针从带外移进来才可点；
  // 按下页签就把 X 收起，第二击因此穿透到页签、由 dblclick 走重命名。
  // 判定只看指针位置变化，不看时间——不给 X 的单击加等待窗口。
  const arm = useRef<ArmState>(IDLE_ARM)
  const [xArmed, setXArmed] = useState(false)
  // 指针最后所在的横坐标（离开页签时清空）与各页签槽位，用于换页签时按**新**几何重算 inBand。
  // 只记位置、不记时间：判定仍然只看「指针怎么变」，不给 X 的单击加等待窗口。
  const pointerX = useRef<number | null>(null)
  const slotEls = useRef(new Map<string, HTMLDivElement>())
  const armStep = (event: 'move' | 'down' | 'leave', inBand: boolean) => {
    arm.current = nextArm(arm.current, event, inBand)
    setXArmed(arm.current.armed)
  }
  const bandAt = (e: {clientX: number; currentTarget: HTMLElement}) => {
    pointerX.current = e.clientX
    return inXBand(e.clientX, e.currentTarget.getBoundingClientRect().right)
  }
  // 移动时按「接近带」判（命中带 + 8px）：选中页签会让带子右移，105→107 必然经过 106，
  // 中间那一个像素不该算成「离开带外再移进来」（WB-TABS-X 第 4 轮）。
  const approachAt = (e: {clientX: number; currentTarget: HTMLElement}) => {
    pointerX.current = e.clientX
    return inApproachBand(e.clientX, e.currentTarget.getBoundingClientRect().right)
  }
  // 换到别的页签时 X 是新出现的，先一律不可点；但指针若本来就在带内（选中它的那一下按下
  // 已经把 X 收起了），必须记住，否则两击之间 1~4px 手抖会被当成「从带外移进来」重新武装 X。
  // 首个页签选中后右缘外扩、带子右移，所以除了保留按下时的 inBand，还要按新几何再算一次——
  // 两者任一成立都算在带内（详见 tabX.rearmOnSwitch 的头注释）。
  useLayoutEffect(() => {
    const el = slotEls.current.get(active)
    arm.current = rearmOnSwitch(arm.current, pointerX.current, el?.getBoundingClientRect().right ?? null)
    setXArmed(false)
  }, [active])

  const dropOn = (to: number) => {
    const id = dragId
    setDragId(null)
    setDropAt(null)
    if (!id || layouts[to]?.id === id) return
    void execute('layout.reorder', {id, to})
  }

  const target = menu ? layouts.find(l => l.id === menu.id) : null

  return (
    <div className="flex items-center gap-0.5">
      <div className="seg" role="tablist" aria-label="布局">
        {layouts.map((l, i) => {
          const on = l.id === active
          const land = dragId !== null && dragId !== l.id && dropAt === i
          return (
            <div
              key={l.id}
              className="seg-slot group"
              ref={el => { if (el) slotEls.current.set(l.id, el); else slotEls.current.delete(l.id) }}
              onDragOver={e => { if (!dragId) return; e.preventDefault(); e.dataTransfer.dropEffect = 'move'; if (dropAt !== i) setDropAt(i) }}
              onDrop={e => { e.preventDefault(); dropOn(i) }}
              onPointerMove={e => armStep('move', approachAt(e))}
              // 落在 X 上的按下不动它：不然 pointerdown 就把 X 改成不可点，mouseup 的落点变了，click 会丢
              onPointerDown={e => { if ((e.target as HTMLElement).closest('[data-wb-x]')) return; armStep('down', bandAt(e)) }}
              onPointerLeave={() => { pointerX.current = null; armStep('leave', false) }}
              // 双击改名挂在**槽位**上：双击的第二击可能落在 X 上（X 与页签按钮是兄弟），
              // 事件不会冒到按钮；挂在槽位后，落在页签或 X 上的 dblclick 都能到重命名。
              onDoubleClick={() => setRename({id: l.id, value: l.title})}
            >
              <button
                type="button"
                role="tab"
                aria-selected={on}
                draggable
                title={`Ctrl+${i + 1}${l.savedAt ? `；保存于 ${new Date(l.savedAt).toLocaleString('zh-CN', {hour12: false})}` : ''}（双击改名，拖动换位）`}
                className={cn('max-w-[160px]', land && 'shadow-[inset_2px_0_0_var(--accent)]')}
                onClick={() => { if (!on) execute('layout.switch', {layout: l.id}) }}
                onContextMenu={e => { e.preventDefault(); setMenu({id: l.id, x: e.clientX, y: e.clientY}) }}
                onDragStart={e => { e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', l.id); setDragId(l.id) }}
                onDragEnd={() => { setDragId(null); setDropAt(null) }}
                onDragLeave={() => { if (dropAt === i) setDropAt(null) }}
              >
                {/*
                  固定宽度（R-WB-140）：宽度只由文字 + 左右留白决定，选中态不再加内边距，
                  所以未选中 / 选中 / 悬停出 X 三态的 width、left、right 完全相等，切页签零位移。
                  长名字按 max-w 截断成省略号，宽度同样不随状态变。
                */}
                <span className="block truncate">{l.title}</span>
              </button>
              {/* 删除 X：只挂在选中页签上，悬停该页签或焦点进入时才显示；点它走与右键「删除该布局」同一条路径 */}
              {on && (
                <button
                  type="button"
                  data-wb-x
                  aria-label={`删除布局「${l.title}」`}
                  title={layouts.length <= 1 ? '至少保留一套布局' : '删除该布局'}
                  disabled={layouts.length <= 1}
                  onClick={e => {
                    // 双击的第二击（detail>1）不弹删除，也不拦事件：这一次属于双击手势，
                    // dblclick 落到槽位上走重命名（WB-TABS-X 第 4 轮）。
                    if (xClickAction(e.detail, arm.current) !== 'delete') return
                    e.stopPropagation()
                    setConfirmDel(l)
                  }}
                  className={cn(
                    'absolute top-1/2 right-[3px] grid size-[14px] -translate-y-1/2 place-items-center rounded-[4px] text-faint transition-opacity duration-100',
                    // 显示照旧跟着悬停/焦点；**可点**另由 xArmed 决定（见 ./tabX.ts）
                    'opacity-0 hover:bg-hover hover:text-fg',
                    xArmed ? 'pointer-events-auto' : 'pointer-events-none',
                    'group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100',
                    'disabled:cursor-not-allowed disabled:hover:bg-transparent disabled:hover:text-faint',
                  )}
                >
                  <X size={11} />
                </button>
              )}
            </div>
          )
        })}
      </div>
      <button type="button" className="ib !h-[22px] !w-[20px]" aria-label="新建布局" title="新建空白布局" onClick={() => execute('layout.new', {})}>
        <FilePlus size={13} />
      </button>
      {menu && target && (
        <FloatingSurface
          open={true}
          onClose={() => setMenu(null)}
          anchorPoint={{x: menu.x, y: menu.y}}
          placement="bottom-start"
          offsetPx={4}
          role="menu"
          ariaLabel={`布局「${target.title}」`}
          className="w-[168px] rounded-panel border border-line bg-float p-1 shadow-float"
        >
          <button type="button" role="menuitem" className="flex w-full items-center rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover"
            onClick={() => { setRename({id: target.id, value: target.title}); setMenu(null) }}>重命名</button>
          <button type="button" role="menuitem" className="flex w-full items-center rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover"
            onClick={() => { void execute('layout.duplicate', {id: target.id}); setMenu(null) }}>另存为副本</button>
          <button type="button" role="menuitem" disabled={layouts.length <= 1} title={layouts.length <= 1 ? '至少保留一套布局' : ''}
            className="w-full rounded-ctl px-2 py-1.5 text-left text-[12px] hover:bg-hover disabled:opacity-40"
            onClick={() => { setConfirmDel(target); setMenu(null) }}>删除该布局</button>
        </FloatingSurface>
      )}
      {rename && <RenameDialog state={rename} onClose={() => setRename(null)} />}
      {confirmDel && (
        <div className="fixed inset-0 z-(--z-modal) grid place-items-center bg-black/25 px-6" role="dialog" aria-modal="true" aria-label="删除布局"
          onPointerDown={() => setConfirmDel(null)}>
          <div className="w-full max-w-[380px] rounded-panel border border-line bg-float p-4 shadow-float" onPointerDown={e => e.stopPropagation()}
            onKeyDown={e => { if (e.key === 'Escape') setConfirmDel(null) }}>
            <p className="text-[13px] font-medium text-fg">确定删除「{confirmDel.title}」？</p>
            <p className="pt-1 text-[12px] text-muted">该布局里的组件安排会一起删除；删除后 5 秒内可以撤销。</p>
            <div className="flex justify-end gap-2 pt-4">
              <button type="button" className="btn" autoFocus onClick={() => setConfirmDel(null)}>取消</button>
              <button type="button" className="btn btn-pri" onClick={() => { void deleteLayout(confirmDel); setConfirmDel(null) }}>删除</button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

/** 删掉一套布局：命令照常记进操作记录，界面上再给一条 5 秒的「撤销」。 */
async function deleteLayout(l: LayoutDef) {
  const r = await execute('layout.remove', {id: l.id})
  if (!r.ok) {
    showToast(r.error, {tone: 'error'})
    return
  }
  showToast(`已删除布局「${l.title}」`, {
    action: {
      label: '撤销',
      run: () => {
        void undo(r.seq).then(u => {
          if (!u.ok) showToast(u.error, {tone: 'error'})
        })
      },
    },
  })
}

function RenameDialog({state, onClose}: {state: {id: string; value: string}; onClose: () => void}) {
  const [value, setValue] = useState(state.value)
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => { ref.current?.focus(); ref.current?.select() }, [])
  const submit = () => {
    const t = value.trim()
    if (t && t !== state.value) void execute('layout.rename', {id: state.id, title: t})
    onClose()
  }
  return (
    <div className="fixed inset-0 z-(--z-modal) grid place-items-center bg-black/25" onPointerDown={onClose}>
      <form
        role="dialog"
        aria-label="重命名布局"
        className="w-[320px] rounded-panel border border-line bg-float p-4 shadow-float"
        onPointerDown={e => e.stopPropagation()}
        onSubmit={e => { e.preventDefault(); submit() }}
        onKeyDown={e => { if (e.key === 'Escape') onClose() }}
      >
        <label className="block pb-2 text-[12px] text-muted" htmlFor="wb-layout-name">布局名称</label>
        <input id="wb-layout-name" ref={ref} value={value} onChange={e => setValue(e.target.value)} className="field w-full" />
        <div className="flex justify-end gap-2 pt-3">
          <button type="button" className="btn" onClick={onClose}>取消</button>
          <button type="submit" className="btn btn-pri" disabled={!value.trim()}>确定</button>
        </div>
      </form>
    </div>
  )
}

function useClock(): string {
  const [t, setT] = useState(clock())
  useEffect(() => {
    const id = setInterval(() => setT(clock()), 1000)
    return () => clearInterval(id)
  }, [])
  return t
}
