import {useEffect, useState} from 'react'
import {Activity, ChevronsLeft, History, ListChecks, MessageSquare, MoveHorizontal, PanelRightClose, Sparkles, Trash} from 'lucide-react'
import type {AiConfigView} from '../core/backend'
import {app, type AiTab} from '../core/appState'
import {execute, opsLog} from '../core/commands'
import {useStore} from '../core/store'
import {aiConnHealth, aiConfigs, loadAiConfigs} from './aiConfigs'
import {blurCanvasSelection} from './canvasFocus'
import {guideStateOf, type GuideState} from './guideModel'
import {ChatPane} from './ChatPane'
import {Composer} from './Composer'
import {EngineSwitch} from './EngineSwitch'
import {MonitorPane} from './MonitorPane'
import {PlanGateCard} from './PlanGateCard'
import {OpsPane} from './OpsPane'
import {SessionList} from './SessionList'
import {ensureSessionsLoaded} from './session'

// AI 侧栏（R-WB-194 现象 3/4/5）：常驻侧边。收起只剩窄条，展开常驻右侧，宽度窄档 384 / 宽档 560。
// 对话是主体；「会话」是侧栏里的次级列表（展开成抽屉），不是并列入口。
// 点侧栏任意位置＝焦点进侧栏，撤掉画布上的容器选中强调：同一时刻只有一处强调色。

const TABS: {id: AiTab; label: string; Icon: typeof MessageSquare}[] = [
  {id: 'chat', label: '对话', Icon: MessageSquare},
  {id: 'mon', label: '监控', Icon: Activity},
  {id: 'ops', label: '操作', Icon: ListChecks},
]

/** 焦点进侧栏：画布上容器选中的强调撤掉（选中本身记的是「最近点过谁」，这里只撤视觉强调）。 */
function blurCanvas(): void {
  blurCanvasSelection()
}

/** 侧栏实际在用的连接：用户指定的优先，否则第一条（与 aiConfigs.activeAiConfigId 同口径，这里就地算，便于和列表同一次渲染）。 */
function activeOf(list: AiConfigView[], pick: number | null): AiConfigView | null {
  const id = pick != null && list.some(c => c.id === pick) ? pick : list[0]?.id ?? null
  return list.find(c => c.id === id) ?? null
}

const DOT: Record<GuideState, {cls: string; title: string}> = {
  none: {cls: 'bg-faint', title: '还没有模型连接：到「AI 接入」配一条'},
  untested: {cls: 'bg-warn', title: '连接已存好，还没跑通一轮：先去「AI 接入」测试连接'},
  ready: {cls: 'bg-live', title: '连接可用：最近一轮跑完了'},
}

export function AiSidebar() {
  const aiOpen = useStore(app, s => s.aiOpen)
  const width = useStore(app, s => s.aiWidth)
  const tab = useStore(app, s => s.aiTab)
  const ops = useStore(opsLog, s => s.length)
  const cfgList = useStore(aiConfigs, s => s.list)
  const cfgPick = useStore(app, s => s.aiConfigId)
  const health = useStore(aiConnHealth, s => s)
  const [sessionsOpen, setSessionsOpen] = useState(false)

  // 会话列表按需读一次；后端没有会话库时列表自己会写「只在内存」
  useEffect(() => { ensureSessionsLoaded() }, [])
  useEffect(() => { void loadAiConfigs() }, [])
  // 侧栏展开（点按钮 / Ctrl+J）也算焦点进侧栏：撤掉画布强调
  useEffect(() => { if (aiOpen) blurCanvas() }, [aiOpen])

  const active = activeOf(cfgList, cfgPick)
  const connState = guideStateOf({
    configs: cfgList.length,
    activeId: active?.id ?? null,
    health,
    activeModel: active?.modelName ?? '',
  })
  const dot = DOT[connState]

  if (!aiOpen) {
    // 收起：只剩窄条，图标就是入口；点任意一枚即展开（页签图标顺带切到那一页）
    return (
      <aside
        aria-label="AI 助手（已收起）"
        data-ai-rail="1"
        className="my-2 mr-2 flex w-[46px] flex-none flex-col items-center gap-1 rounded-panel border border-line bg-panel py-2 shadow-panel"
      >
        <button
          type="button"
          className="ib"
          aria-label="展开 AI 助手"
          title="展开 AI 助手（Ctrl+J）"
          onClick={() => execute('ai.toggleSidebar', {open: true})}
        >
          <Sparkles size={16} className="text-accent" />
        </button>
        <span className="my-1 h-px w-5 bg-line" aria-hidden />
        {TABS.map(({id, label, Icon}) => (
          <button
            key={id}
            type="button"
            className="ib"
            aria-label={label}
            title={`${label}（展开侧栏）`}
            onClick={() => execute('ai.setTab', {tab: id})}
          >
            <Icon size={15} />
          </button>
        ))}
        <span className="flex-1" />
        <i className={`size-1.5 rounded-full ${dot.cls}`} title={dot.title} data-conn-state={connState} />
        <button
          type="button"
          className="ib"
          aria-label="展开 AI 助手"
          title="展开（Ctrl+J）"
          onClick={() => execute('ai.toggleSidebar', {open: true})}
        >
          <ChevronsLeft size={15} />
        </button>
      </aside>
    )
  }

  return (
    <aside
      aria-label="AI 助手"
      data-ai-sidebar="1"
      data-ai-width={width}
      onPointerDown={blurCanvas}
      className={`my-2 mr-2 flex ${width === 'wide' ? 'w-[560px]' : 'w-[384px]'} min-w-0 flex-none flex-col overflow-hidden rounded-panel border border-line bg-panel shadow-panel`}
    >
      <div className="flex h-11 flex-none items-center gap-1.5 border-b border-inner pr-2 pl-3.5">
        <span className="mr-0.5 flex items-center gap-1.5 text-[13px] font-semibold whitespace-nowrap">
          <Sparkles size={15} className="text-accent" />AI 助手
          <i className={`size-1.5 rounded-full ${dot.cls}`} title={dot.title} data-conn-state={connState} />
        </span>
        <div className="seg" role="tablist">
          {TABS.map(t => (
            <button key={t.id} type="button" role="tab" aria-selected={tab === t.id} onClick={() => execute('ai.setTab', {tab: t.id})}>
              {t.label}
              {t.id === 'ops' && ops > 0 && <span className="num ml-1 inline-grid h-[15px] min-w-[15px] place-items-center rounded-full bg-link-bg px-1 text-[10px] font-semibold text-link">{ops}</span>}
            </button>
          ))}
        </div>
        <span className="flex-1" />
        <button
          type="button"
          className="ib"
          aria-label={width === 'wide' ? '收窄到窄档' : '加宽到宽档'}
          title={width === 'wide' ? '收窄到 384' : '加宽到 560（长表格与代码块看得全）'}
          data-ai-width-toggle={width}
          onClick={() => execute('ai.setWidth', {width: width === 'wide' ? 'normal' : 'wide'})}
        >
          <MoveHorizontal size={14} />
        </button>
        {tab === 'chat' && (
          <button
            type="button"
            className="ib"
            aria-label="会话"
            aria-pressed={sessionsOpen}
            title={sessionsOpen ? '收起会话列表' : '会话（挑一段以前的对话）'}
            onClick={() => setSessionsOpen(v => !v)}
          >
            <History size={14} className={sessionsOpen ? 'text-accent' : undefined} />
          </button>
        )}
        {tab === 'chat' && !sessionsOpen && (
          <button type="button" className="ib" aria-label="清空对话" title="清空对话（可撤销）" onClick={() => execute('ai.clearChat', {})}><Trash size={14} /></button>
        )}
        <button
          type="button"
          className="ib"
          aria-label="收起 AI 助手"
          title="收起成窄条（Ctrl+J）"
          onClick={() => execute('ai.toggleSidebar', {open: false})}
        >
          <PanelRightClose size={14} />
        </button>
      </div>
      {tab === 'chat' && (
        <div className="flex flex-none items-center justify-between gap-2 border-b border-inner px-3.5 py-1.5">
          <span className="shrink-0 text-[11.5px] text-muted">对话引擎</span>
          <EngineSwitch />
        </div>
      )}
      {tab === 'chat' && sessionsOpen && (
        <div className="flex h-[38%] max-h-[340px] min-h-[180px] min-w-0 flex-none flex-col border-b border-inner" data-sessions-slot>
          <SessionList onClose={() => setSessionsOpen(false)} />
        </div>
      )}
      {tab === 'chat' && <><ChatPane /><PlanGateCard /><Composer /></>}
      {tab === 'mon' && <MonitorPane />}
      {tab === 'ops' && <OpsPane />}
    </aside>
  )
}
