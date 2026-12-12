import {useEffect, useRef, useState} from 'react'
import {ArrowLeft, AtSign, BookOpen, ChevronRight, FileText, FolderOpen, Plug, RefreshCw, Search, X} from 'lucide-react'
import {backend, type AgentCapabilities, type AgentMCPInspection} from '../core/backend'

type View = 'home' | 'skills' | 'mcp' | 'instructions'
type Probe = {status: 'checking' | 'ready' | 'error'; result?: AgentMCPInspection; error?: string}
const titles = {home: '添加上下文与能力', skills: '技能', mcp: 'MCP 工具', instructions: '工作指令'}
const unavailable = '当前运行版本未提供这些入口，请使用已接入能力的新桌面版本。'
const errorText = (error: unknown) => String((error as Error)?.message ?? error)
const fileName = (path: string) => path.split(/[\\/]/).pop() || path

export function ComposerMenu({onClose, onReferences, onSkill}: {
  onClose: () => void
  onReferences: () => void
  onSkill: (name: string) => void
}) {
  const [view, setView] = useState<View>('home')
  const [data, setData] = useState<AgentCapabilities | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')
  const [notice, setNotice] = useState('')
  const [opening, setOpening] = useState(false)
  const [probes, setProbes] = useState<Record<string, Probe>>({})
  const element = useRef<HTMLDivElement>(null)
  const version = useRef(0)

  async function reload() {
    const run = ++version.current
    setLoading(true); setError(''); setNotice(''); setProbes({})
    try {
      const get = backend().GetAgentCapabilities
      if (!get) throw new Error(unavailable)
      const actual = await get()
      if (version.current === run) { setData(actual); setError(actual.error ?? '') }
    } catch (error) {
      if (version.current === run) { setData(null); setError(errorText(error)) }
    } finally {
      if (version.current === run) setLoading(false)
    }
  }
  useEffect(() => { void reload(); return () => { version.current++ } }, [])
  useEffect(() => {
    setQuery(''); setNotice('')
    const target = element.current?.querySelector<HTMLElement>('input, [data-menu-item], button')
    target?.focus()
  }, [view])

  async function openResource(kind: 'config' | 'skills' | 'instruction', index = -1) {
    setOpening(true); setNotice('')
    try {
      const open = backend().OpenAgentResource
      if (!open) throw new Error(unavailable)
      await open(kind, index)
      setNotice(kind === 'skills' ? '已打开技能目录。放入技能包后点击刷新。' : '已打开文件。保存修改后点击刷新，下轮对话读取。')
    } catch (error) { setNotice(errorText(error)) }
    finally { setOpening(false) }
  }

  async function inspect(name: string) {
    const run = version.current
    setProbes(p => ({...p, [name]: {status: 'checking'}}))
    try {
      const inspect = backend().InspectAgentMCP
      if (!inspect) throw new Error(unavailable)
      const result = await inspect(name)
      if (run === version.current) setProbes(p => ({...p, [name]: {status: 'ready', result}}))
    } catch (error) {
      if (run === version.current) setProbes(p => ({...p, [name]: {status: 'error', error: errorText(error)}}))
    }
  }

  const rows = [
    {label: '关注项', description: '添加行情主题或标的', Icon: AtSign, action: onReferences},
    {label: '技能', description: '选用可复用的方法与流程', Icon: BookOpen, count: data?.skills.length, action: () => setView('skills')},
    {
      label: 'MCP 工具', description: '内置行情工具与外部连接', Icon: Plug,
      count: (data?.builtinTools?.length ?? 0) + (data?.mcpServers.length ?? 0), action: () => setView('mcp'),
    },
    {label: '工作指令', description: '查看基础提示词与指令文件', Icon: FileText, action: () => setView('instructions')},
  ]
  const skills = (data?.skills ?? []).filter(skill => `${skill.name} ${skill.description}`.toLowerCase().includes(query.toLowerCase()))
  const builtinTools = data?.builtinTools ?? []

  return (
    <div ref={element} role="dialog" aria-label={titles[view]} data-composer-menu={view}
      className="absolute right-2.5 bottom-full left-2.5 z-30 mb-1.5 flex max-h-[min(430px,60vh)] flex-col overflow-hidden rounded-panel bg-float text-fg shadow-float"
      onKeyDown={event => {
        if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); onClose(); return }
        if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
        const buttons = [...(element.current?.querySelectorAll<HTMLButtonElement>('[data-menu-item]:not(:disabled)') ?? [])]
        if (!buttons.length) return
        event.preventDefault()
        const current = buttons.indexOf(document.activeElement as HTMLButtonElement)
        const next = current < 0 ? (event.key === 'ArrowDown' ? 0 : buttons.length - 1)
          : (current + (event.key === 'ArrowDown' ? 1 : -1) + buttons.length) % buttons.length
        buttons[next].focus()
      }}>
      {view !== 'home' && <div className="flex h-10 flex-none items-center gap-1 border-b border-inner px-2">
        <button type="button" className="ib" aria-label="返回添加菜单" onClick={() => setView('home')}><ArrowLeft size={15} /></button>
        <span className="flex-1 font-medium">{titles[view]}</span>
        <button type="button" className="ib disabled:opacity-40" aria-label="刷新能力列表" disabled={loading} onClick={() => void reload()}><RefreshCw size={14} /></button>
        <button type="button" className="ib" aria-label="关闭添加菜单" onClick={onClose}><X size={14} /></button>
      </div>}
      <div className="min-h-0 overflow-auto p-1.5">
        {view === 'home' ? rows.map(({label, description, Icon, count, action}) => (
          <button key={label} type="button" data-menu-item className="flex min-h-12 w-full items-center gap-2.5 rounded-ctl px-2 py-2 text-left hover:bg-hover focus-visible:bg-hover" onClick={action}>
            <Icon size={16} className="flex-none text-muted" />
            <span className="min-w-0 flex-1"><span className="block font-medium">{label}</span><span className="block text-[11px] leading-snug text-muted">{description}</span></span>
            {count != null && <span className="num text-[11px] text-muted">{count}</span>}
            <ChevronRight size={14} className="flex-none text-muted" />
          </button>
        )) : <>
          {loading && <p role="status" className="px-2 py-4 text-muted">正在读取本机配置…</p>}
          {error && <div role="alert" className="px-2 py-3 text-[12px] leading-relaxed break-words text-warn">{error}<button type="button" className="ml-2 underline underline-offset-2" onClick={() => void reload()}>重试</button></div>}
          {!loading && data && view === 'skills' && <>
            <label className="mb-1 flex h-9 items-center gap-2 rounded-ctl border border-field-line px-2">
              <Search size={14} className="flex-none text-muted" />
              <input value={query} onChange={e => setQuery(e.target.value)} aria-label="搜索技能" placeholder="搜索技能名称或用途" className="min-w-0 flex-1 bg-transparent text-[12px] outline-none placeholder:text-faint" />
            </label>
            {skills.map(skill => <button key={skill.name} type="button" data-menu-item onClick={() => onSkill(skill.name)} className="flex w-full items-start gap-2 rounded-ctl px-2 py-2.5 text-left hover:bg-hover focus-visible:bg-hover">
              <BookOpen size={15} className="mt-0.5 flex-none text-muted" />
              <span className="min-w-0 flex-1"><span className="block font-medium break-words">{skill.name}</span><span className="mt-0.5 block text-[11px] leading-relaxed break-words text-muted">{skill.description}</span></span>
              <span className="flex-none text-[11px] text-muted">选用</span>
            </button>)}
            {skills.length === 0 && <p className="px-2 py-4 text-[12px] leading-relaxed text-muted">{query ? '没有匹配的技能。' : '还没有安装技能。把包含 SKILL.md 的技能包放入技能目录，刷新后即可选用。'}</p>}
          </>}
          {!loading && data && view === 'mcp' && <>
            <p className="px-2 pt-1 pb-2 text-[11px] leading-relaxed text-muted">
              内置行情工具 · {builtinTools.length} 个。模型每轮都能直接调用，不读 ai-agent.json，也不需要在窗口里检查连接。
            </p>
            {builtinTools.length > 0 && (
              <div className="border-b border-inner pb-2">
                {builtinTools.map(tool => <details key={tool.name} className="px-2 py-1 text-[11px]">
                  <summary className="cursor-pointer break-all font-medium">{tool.name}</summary>
                  <p className="mt-1 leading-relaxed break-words text-muted">{tool.description}</p>
                </details>)}
              </div>
            )}
            {data.builtinTools == null && <p className="px-2 pb-2 text-[11px] leading-relaxed text-warn">当前运行版本没有回报内置工具清单，请更新程序。</p>}
            <p className="px-2 pt-2 pb-1 text-[11px] text-muted">外部服务 · 配置中的 ai-agent.json mcpServers；检查会连接服务并获取可用工具</p>
            {data.mcpServers.map(server => {
              const probe = probes[server.name]
              return <div key={server.name} className="border-b border-inner px-2 py-2.5 last:border-0">
                <div className="flex items-center gap-2">
                  <Plug size={15} className="flex-none text-muted" />
                  <span className="min-w-0 flex-1 break-words font-medium">{server.name}</span>
                  <span className="text-[11px] text-muted">{server.transport}</span>
                  <button type="button" data-menu-item className="btn h-7 px-2 text-[11px]" disabled={probe?.status === 'checking'} onClick={() => void inspect(server.name)}>{probe?.status === 'checking' ? '检查中…' : '检查'}</button>
                </div>
                {!probe && <p className="mt-1 text-[11px] text-muted">已配置，尚未检查</p>}
                {probe?.status === 'error' && <p role="alert" className="mt-1 text-[11px] leading-relaxed break-words text-warn">检查失败：{probe.error}</p>}
                {probe?.status === 'ready' && probe.result && <details className="mt-1 text-[11px]" open>
                  <summary className="text-muted" title={probe.result.checkedAt}>本次检查可用 · {probe.result.tools.length} 个工具</summary>
                  <ul className="mt-2 space-y-2">{probe.result.tools.map(tool => <li key={tool.name}><span className="block break-all font-medium">{tool.name}</span><span className="block leading-relaxed break-words text-muted">{tool.description}</span></li>)}</ul>
                </details>}
              </div>
            })}
            {data.mcpServers.length === 0 && <p className="px-2 py-3 text-[12px] leading-relaxed text-muted">尚未配置外部 MCP；上面的内置工具照常可用。打开配置可添加外部服务。</p>}
          </>}
          {!loading && data && view === 'instructions' && <>
            <details className="px-2 py-2 text-[12px]"><summary className="font-medium">基础提示词</summary><p className="mt-2 whitespace-pre-wrap text-[11px] leading-relaxed text-muted">{data.baseInstruction}</p></details>
            <p className="px-2 pt-2 pb-1 text-[11px] text-muted">指令文件 · 每轮对话读取</p>
            {data.instructions.map((file, index) => <button key={file.path} type="button" data-menu-item disabled={opening} title={file.path} onClick={() => void openResource('instruction', index)} className="flex w-full items-start gap-2 rounded-ctl px-2 py-2 text-left hover:bg-hover disabled:opacity-40">
              <FileText size={15} className="mt-0.5 flex-none text-muted" />
              <span className="min-w-0 flex-1"><span className="block font-medium">{fileName(file.path)}</span><span className="block truncate text-[11px] text-muted">{file.path}</span></span>
              <span className="flex-none text-[11px] text-muted">{file.exists ? '打开' : '未找到'}</span>
            </button>)}
            {data.instructions.length === 0 && <p className="px-2 py-2 text-[12px] leading-relaxed text-muted">当前配置未启用指令文件，可打开配置添加。</p>}
          </>}
        </>}
      </div>
      {view !== 'home' && data && <div className="flex-none border-t border-inner px-3 py-2">
        {notice && <p role="status" className="mb-2 text-[11px] leading-relaxed break-words text-muted">{notice}</p>}
        <div className="flex flex-wrap items-center justify-between gap-2">
          {view === 'skills' && <button type="button" data-menu-item disabled={opening} className="btn flex items-center gap-1.5" onClick={() => void openResource('skills')}><FolderOpen size={14} />打开技能目录</button>}
          {view === 'mcp' && <button type="button" data-menu-item disabled={opening} className="btn" onClick={() => void openResource('config')}>打开 MCP 配置</button>}
          {view === 'instructions' && <button type="button" data-menu-item disabled={opening} className="btn" onClick={() => void openResource('config')}>打开指令配置</button>}
          {view === 'skills' && <span className="text-[11px] text-muted">{data.enableShell ? '脚本执行已开启' : '脚本执行未开启'}</span>}
        </div>
      </div>}
    </div>
  )
}
