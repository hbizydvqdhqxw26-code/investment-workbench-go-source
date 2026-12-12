import {Fragment, memo, useEffect, useRef, useState, type ReactNode} from 'react'
import {Check, Copy, RotateCcw, Sparkles, Undo2} from 'lucide-react'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import {app, type ChatAcpEvent, type ChatAgentTrace, type ChatMessage, type ChatStage} from '../core/appState'
import {AI_EXECUTOR_UNAVAILABLE, backend} from '../core/backend'
import {execute} from '../core/commands'
import {useStore} from '../core/store'
import {CHAT_RETRY_BUSY_LABEL, CHAT_RETRY_LABEL, chatRetryPlan, chatRetryText} from '../core/retry'
import {showToast} from '../core/toast'
import {appendTimelineNote} from '../core/timelineFeed'
import {isAcpEngine} from './acpChat'
import {activeAiConfig, aiConnHealth, aiConfigs, switchActiveAiModel} from './aiConfigs'
import {cn} from '../lib/cn'
import {shortError} from '../lib/format'
import {DEMO_PROMPTS} from './demoPrompts'
import {guideOf} from './guideModel'
import {MD_WIDGETS} from './MarkdownWidgets'
import {RefChip} from './RefChip'
import {retryTurn} from './chatClient'
import {undoBusy} from './sendQueue'
import {aiSessions, timingLine} from './session'
import {msText, listTitle, statusText} from './sessionModel'
import {ProcGroup, ProcRow, StepStatusMark} from './stepView'
import {stageAnchorId, stageDirectory, stageSegments, type StageAnchor} from './stageModel'
import {agentHeadline, planStepsInTurn, toolTraceOf, type ToolLine} from './stepTrace'
import {JudgmentCard} from './JudgmentCard'
import {toolGroupLabel, toolStatusText, toolWallOf} from './toolWallModel'
import {ensureNameLinks} from './nameLinks'
import {planGate} from './planGate'
import {AI_MODES, type PlanCard} from './planGateModel'
import {toolDisplayLabel} from './toolLabels'

// 对话：内容经 Go 后端流式回来，写进同一条 AI 消息。
// 用户选择的关注项随问题保存，工具状态来自本轮后端回执。

/** 回复里的链接一律交给系统浏览器打开，别让 WebView 被导航走、把工作台顶掉。 */
function SafeLink({href, children}: {href?: string; children?: ReactNode}) {
  return (
    <a
      href={href}
      onClick={e => {
        e.preventDefault()
        if (!href) return
        const rt = window.runtime
        if (rt?.BrowserOpenURL) rt.BrowserOpenURL(href)
        else window.open(href, '_blank', 'noopener')
      }}
    >
      {children}
    </a>
  )
}

export function ChatPane() {
  const messages = useStore(app, s => s.messages)
  const aiEngine = useStore(app, s => s.aiEngine)
  const api = backend()
  // 计划卡的当前一步（R-WB-249）：执行中时状态条写「第 N/M 步」，卡片与消息看的是同一份计划状态
  const plan = useStore(planGate, s => s.card)
  // 撤销进行中（R-WB-260）：按钮禁用并写「正在停止…」，不叠第二次回卷
  const undoing = useStore(undoBusy, s => s)
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => { end.current?.scrollIntoView({block: 'end'}) }, [messages.length, messages[messages.length - 1]?.text])
  // 板块名录（R-WB-284 D5）：拉一次工作台唯一的板块字典；指数名表随模块就绪，不用等
  useEffect(() => { void ensureNameLinks() }, [])

  // 只有最后一轮给撤销（方案 §3.4）：中途那轮后面已有新对话，撤它会改写已经发生的上下文
  let lastUser = -1
  for (let i = messages.length - 1; i >= 0; i--) {
    if (messages[i].role === 'user') { lastUser = i; break }
  }
  const acpMode = isAcpEngine(aiEngine)

  return (
    <>
      <SessionBar />
      {api.kind === 'mock' && <p className="px-3.5 pt-2 text-[11px] text-faint">浏览器预览 · 回复为模拟数据</p>}
      <StageDirectory items={stageDirectory(messages)} />
      {/* 消息区只纵向滚（R-WB-194 现象 5）：长 URL / JSON / 无空格长串在正文里折行，代码块自己内部滚 */}
      <div role="log" aria-live="polite" className="flex min-h-0 min-w-0 flex-1 flex-col gap-4 overflow-x-hidden overflow-y-auto px-3.5 pt-3 pb-2.5">
      {messages.length === 0 && (
        acpMode
          ? (
            <div className="min-w-0 rounded-ctl border border-dashed border-field-line px-3 py-3 text-[12.5px] leading-relaxed text-muted" data-acp-empty-guide="1">
              <p className="font-medium text-fg">已连接到 ACP 智能体会话</p>
              <p className="mt-1 text-[12px] text-muted">直接输入问题开始对话；工具调用、计划、用量、配置、可用命令等全部更新都会原样呈现在对话流中。</p>
            </div>
          )
          : (api.ChatStream ? <EmptyGuide /> : <p className="text-[12px] text-muted">{AI_EXECUTOR_UNAVAILABLE}</p>)
      )}
      {messages.map((m, i) => (
        <Message
          key={m.id}
          m={m}
          prev={messages[i - 1]}
          last={i === messages.length - 1}
          plan={plan}
          undoable={!!api.RewindChatSession && i === lastUser}
          undoing={undoing}
          // 能不能重发问的是发送那边同一份判定（chatRetryPlan）：能给按钮就一定发得出去
          retryable={!!chatRetryPlan(messages, m.id)}
        />
      ))}
      <div ref={end} />
      </div>
    </>
  )
}

/** 空态引导（R-WB-194 现象 3）：按连接的真实状态分三档，第一步能一键跳到 AI 接入。
 *  文案与分档都在 ai/guideModel.ts（纯函数，单测覆盖），这里只管画。 */
function EmptyGuide() {
  const cfgList = useStore(aiConfigs, s => s.list)
  const cfgPick = useStore(app, s => s.aiConfigId)
  const health = useStore(aiConnHealth, s => s)
  const list = cfgList
  const pick = cfgPick != null && list.some(c => c.id === cfgPick) ? cfgPick : list[0]?.id ?? null
  const guide = guideOf({
    configs: list.length,
    activeId: pick,
    health,
    activeModel: list.find(c => c.id === pick)?.modelName ?? '',
  })
  return (
    <div className="min-w-0 rounded-ctl border border-dashed border-field-line px-3 py-3 text-[12.5px] leading-relaxed text-muted" data-guide-state={guide.state}>
      <p className="font-medium text-fg">{guide.title}</p>
      <ol className="mt-1.5 flex flex-col gap-1.5">
        {guide.steps.map((s, i) => {
          const primary = guide.primary === i
          return (
            <li key={i} className="flex min-w-0 items-start gap-1.5" data-guide-step={i + 1} data-guide-primary={primary ? '1' : undefined}>
              <span className={primary ? 'num flex-none text-accent' : 'num flex-none text-faint'}>{i + 1}.</span>
              <span className="min-w-0 flex-1">
                <span className={primary ? 'font-medium text-fg' : 'text-fg'}>{s.text}</span>
                {s.hint && <span className="block text-[11.5px] text-faint">{s.hint}</span>}
              </span>
              {s.jump === 'ai' && (
                <button
                  type="button"
                  className={primary ? 'btn btn-pri h-[24px] flex-none px-2 text-[11.5px]' : 'btn h-[24px] flex-none px-2 text-[11.5px]'}
                  data-guide-jump={s.jump}
                  onClick={() => void execute('nav.go', {page: 'ai'})}
                >
                  去 AI 接入
                </button>
              )}
            </li>
          )
        })}
      </ol>
      <div className="mt-2 border-t border-field-line pt-2" data-demo-prompts="1">
        <p className="text-[11.5px] text-faint">可以这样问：</p>
        <ul className="mt-1 flex flex-col gap-1">
          {DEMO_PROMPTS.map((q, i) => (
            <li key={i} className="text-[12px] leading-relaxed text-muted">· {q}</li>
          ))}
        </ul>
      </div>
    </div>
  )
}

/** 会话条显示标题与保存状态，提供会话 ID 供复制。 */
function SessionBar() {
  const st = useStore(aiSessions, s => s)
  const id = st.current
  const title = id ? listTitle(st.list.find(m => m.sessionId === id)?.title ?? '', id) : ''
  const saveLine =
    st.save.status === 'saving' ? '正在存…'
      : st.save.status === 'saved' ? `${st.store === 'memory' ? '只存进本次运行的内存' : '已存库'} ${st.save.at ?? ''}`
        : st.save.status === 'error' ? `未存：${st.save.error ?? '原因未知'}`
          : st.store === 'memory' ? '未连会话库（只在内存）' : '还没存'
  return (
    <div className="flex flex-none flex-col gap-0.5 border-b border-inner px-3.5 pt-1.5 pb-1.5 text-[10.5px] leading-[1.4]">
      <div className="flex items-center gap-1.5">
        <span className="flex-none text-faint">会话</span>
        <span className="min-w-0 truncate text-muted" title={id ? `完整 id：${id}` : '还没有会话 id'} data-session-id={id ?? ''}>{id ? title : '未开始'}</span>
        {id && (
          <button
            type="button"
            className="ib h-[18px] w-[18px] flex-none"
            aria-label="复制会话 id"
            title="复制会话 id"
            onClick={() => void execute('ai.session.copyId', {})}
          >
            <Copy size={11} />
          </button>
        )}
        <span className="flex-1" />
        <span
          className={st.save.status === 'error' ? 'flex-none text-[var(--red)]' : 'flex-none text-faint'}
          title={st.save.status === 'error' ? st.save.error : '每轮结束自动存入会话库'}
        >
          {st.save.status === 'error' ? <span className="mr-0.5">!</span> : st.save.status === 'saved' ? <Check size={10} className="mr-0.5 inline" /> : null}
          {saveLine}
        </span>
      </div>
    </div>
  )
}

/** 模型名不支持时的一键修正（R-WB-194）：保存后再提示重发；失败照实说，不改别的东西。 */
async function fixModel(modelName: string): Promise<void> {
  try {
    await switchActiveAiModel(modelName)
    showToast(`已把侧栏连接的模型名改成 ${modelName}，重发这一句即可。`, {tone: 'info', ms: 6000})
  } catch (e) {
    showToast(`没改成：${String((e as Error)?.message ?? e)}`, {tone: 'error', ms: 6000})
  }
}

/** 阶段目录（R-WB-264）：同会话阶段 ≥2 时才出现；点一项平滑跳到那条分隔线。
 *  这是跳转目录，不是待办清单：计划模式已有 PlanGateCard 的步骤清单，这里不另造第二套顶层 todo。 */
function StageDirectory({items}: {items: StageAnchor[]}) {
  if (items.length < 2) return null
  return (
    <div
      className="flex flex-none items-center gap-1 overflow-x-auto border-b border-inner px-3.5 py-1 text-[11px] leading-[1.4]"
      data-stage-dir={String(items.length)}
    >
      <span className="flex-none text-faint">阶段</span>
      {items.map(a => (
        <button
          key={`${a.msgId}-${a.index}`}
          type="button"
          className="inline-flex h-[20px] flex-none items-center gap-1 whitespace-nowrap rounded border border-field-line bg-panel px-1.5 text-[11px] text-muted hover:bg-hover hover:text-fg"
          title={a.summary ? `${a.title} · ${a.summary}` : a.title}
          data-stage-jump={String(a.seq)}
          onClick={() => {
            document.getElementById(stageAnchorId(a.msgId, a.index))?.scrollIntoView({behavior: 'smooth', block: 'start'})
          }}
        >
          <span className="num text-faint">{a.seq}</span>
          <span>{a.title}</span>
        </button>
      ))}
    </div>
  )
}

/** 阶段分隔线（R-WB-264）：序号徽标 + 标题 + 可选一句话说明，右侧补一条细线。
 *  同时是目录的跳转锚点；计划模式下也只画在消息流里，不生成第二套顶层待办清单。 */
function StageDivider({stage, msgId, index}: {stage: ChatStage; msgId: string; index: number}) {
  return (
    <div
      id={stageAnchorId(msgId, index)}
      data-stage-divider={String(stage.seq)}
      data-stage-title={stage.title}
      className="flex min-w-0 scroll-mt-2 items-center gap-2 pt-0.5 text-[11px] leading-snug text-faint"
    >
      <span className="num flex-none rounded bg-tile px-1.5 py-[1px] text-muted">阶段 {stage.seq}</span>
      <span className="min-w-0 max-w-[70%] flex-none truncate font-medium text-muted" title={stage.summary ?? stage.title}>{stage.title}</span>
      {stage.summary && <span className="min-w-0 flex-1 truncate">{stage.summary}</span>}
      <span className="h-px min-w-4 flex-1 bg-field-line" />
    </div>
  )
}

/** 回复正文：有阶段时按 at 切成「导语 + 每阶段一段」（R-WB-264），没有阶段时就是原来那一段。
 *  每段各自渲染 Markdown，分隔线落在两段之间；读回会话后按同一串 at 还原同样的切法。 */
function StageBody({m, streaming}: {m: ChatMessage; streaming: boolean}) {
  const md = m.status === 'error'
    ? 'min-w-0 text-[12.5px] leading-relaxed text-[var(--red)] [overflow-wrap:anywhere]'
    : 'md min-w-0 text-[12.5px] leading-relaxed [overflow-wrap:anywhere]'
  return (
    <>
      {stageSegments(m.text, m.stages).map((seg, i) => (
        <Fragment key={i}>
          {seg.stage && <StageDivider stage={seg.stage} msgId={m.id} index={i - 1} />}
          {seg.text ? (
            <div className={md}>
              <Markdown remarkPlugins={[remarkGfm]} components={{...MD_WIDGETS, a: SafeLink}}>{seg.text}</Markdown>
            </div>
          ) : null}
        </Fragment>
      ))}
      {streaming && !m.text && (
        <span className="flex items-center gap-1 text-[11.5px] text-faint" aria-label="等待回复">
          <i className="dot" /><i className="dot" /><i className="dot" />
        </span>
      )}
    </>
  )
}

/** 「沉淀到当日实况轴」：把这条回复的首段记成一条速记（写入时冻结快照），不改对话。 */
function SaveToTimeline({text}: {text: string}) {
  const [state, setState] = useState<'idle' | 'busy' | 'done'>('idle')
  const first = text.trim().split(/\n\s*\n/)[0].replace(/\s+/g, ' ').slice(0, 200)
  return (
    <div className="flex">
      <button
        type="button"
        className="text-[11px] text-muted hover:text-fg disabled:opacity-60"
        disabled={state !== 'idle'}
        data-save-timeline
        onClick={() => {
          setState('busy')
          appendTimelineNote(`AI：${first}`)
            .then(() => { setState('done'); showToast('已沉淀到当日实况轴') })
            .catch(e => { setState('idle'); showToast(`没有沉淀：${e instanceof Error ? e.message : String(e)}`, {tone: 'error'}) })
        }}
      >
        {state === 'done' ? '已沉淀到实况轴' : '沉淀到当日实况轴'}
      </button>
    </div>
  )
}

const Message = memo(function Message({m, prev, last, plan, retryable, undoable, undoing}: {m: ChatMessage; prev?: ChatMessage; last: boolean; plan: PlanCard | null; retryable: boolean; undoable: boolean; undoing: boolean}) {
  if (m.role === 'user') {
    return (
      <div className="group anim-rise flex min-w-0 flex-col items-end gap-1.5">
        <span className="num text-[11px] text-faint">{m.time}</span>
        {m.refs.length > 0 && <div className="flex flex-wrap justify-end gap-1">{m.refs.map(r => <RefChip key={r.key} title={r.title} asOf={r.asOf} asOfDate={r.asOfDate} fetchedAt={r.fetchedAt} />)}</div>}
        <div className="max-w-[88%] min-w-0 rounded-[12px_12px_4px_12px] bg-me px-3 py-2 text-[12.5px] leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]">{m.text}</div>
        {/* 撤销这一轮（R-WB-260，产品面：悬停最后一条用户消息才出现）。
            点击先 Go 回卷（在流就停掉并等终态），成功后才撤界面并把原话放回输入框。 */}
        {undoable && (
          <div className="flex items-center gap-1" data-undo-turn={undoing ? 'busy' : 'ready'}>
            <button
              type="button"
              disabled={undoing}
              className="flex items-center gap-1 rounded-ctl px-1.5 py-0.5 text-[11px] text-faint opacity-0 transition-opacity hover:bg-hover hover:text-fg focus-visible:opacity-100 group-hover:opacity-100 disabled:opacity-60"
              aria-label="撤销这一轮对话"
              title={undoing ? '正在停止这一轮并回卷…' : '撤销这一轮（问 + 答）：界面、会话库与模型上下文一起回到这条之前'}
              onClick={() => { void execute('ai.undoTurn', {}) }}
            >
              <Undo2 size={11} />{undoing ? '正在停止…' : '撤销此轮'}
            </button>
          </div>
        )}
        {m.refs.some(ref => ref.snapshot != null) && (
          <details className="max-w-full text-[11px] text-faint">
            <summary className="cursor-default text-right">查看历史引用快照</summary>
            <pre className="mt-1 max-h-48 overflow-auto rounded-ctl bg-tile p-2 text-[10.5px] whitespace-pre-wrap">{JSON.stringify(m.refs.filter(ref => ref.snapshot != null).map(ref => ref.snapshot), null, 1)}</pre>
          </details>
        )}
      </div>
    )
  }
  const used = prev?.role === 'user' ? prev.refs : []
  const streaming = m.status === 'streaming'
  const retryBusyText = chatRetryText(m.retried)
  // 只有最后一条失败消息能重发（中途那轮后面已有新对话，重发它会改写已发生的上下文）；
  // 重发进行中按钮留在原处、变文案并禁用（R-WB-225 判据 D 的并发半：禁用是视觉，真正挡住重复请求的是 chatClient 里的同步置位）。
  // 可不可点只看 retryable（发送那边同一份判定）；进行中那条消息会转成 streaming，
  // 它自己就不再 retryable——不拿模块里的临时标记进渲染，否则标记清掉时界面不会重画。
  const canRetry = retryable
  // 这一轮的工具行（R-WB-249 / R-WB-204）：结构化事件与步骤行合成一份，摘要行、过程明细、
  // 空态文案都从这里取——同一轮不能一处说「调用工具：X」、另一处说「这一轮没有工具调用」。
  const tools = toolTraceOf(m)
  // 工具墙（R-WB-284 D2）：同名成功合并 ×N，失败/被拒逐条单列；摘要行与展开抽屉都从这一份取
  const wall = toolWallOf(tools)
  const planRunning = streaming && plan?.state === 'executing' && plan.plan.length > 0
  // 这一轮出过几步计划：本轮自己的记录为准（历史里计划卡不存在），执行中直接用卡里的步数。
  const planSteps = planRunning ? plan!.plan.length : planStepsInTurn(m)
  // 没有工具行时照实在的那件事写：计划执行中写清步数；计划轮只出了计划，就不假装调用过工具。
  const noToolText = planRunning
    ? `本轮由计划执行（${planSteps} 步）`
    : planSteps ? `本轮只出了 ${planSteps} 步计划，没有直接调用工具`
      : m.mode === 'plan' ? '这一轮只出了计划，没有直接调用工具' : '这一轮没有工具调用'
  const planStep = planRunning && plan!.currentStep ? `第 ${plan!.currentStep}/${plan!.plan.length} 步` : ''
  // 状态条那一行：有实时步骤就写步骤；还没有正文时是等首字，已经在出正文时是生成回复（R-WB-249）
  const barText = m.activeStep || (m.text || m.stages?.length ? '正在生成回复' : '等待模型首字')
  // 身份行（R-WB-284 D6）：模式 · 模型简名 · 精确时刻 · 步数 · 整轮耗时 + 状态徽章；
  // 每项只在真有值时才出现，缺的字段不拿占位符冒充。
  const modeLabel = AI_MODES.find(x => x.id === m.mode)?.label ?? ''
  const modelName = String(m.model ?? '').trim()
  const badge = streaming ? (retryBusyText ? '重试中' : '生成中')
    : m.status === 'error' ? '失败'
      : m.status === 'cancelled' ? '已停止'
        : m.status === 'done' ? '完成' : ''
  const badgeClass = streaming ? 'bg-link-bg text-link'
    : m.status === 'error' ? 'bg-hover text-[var(--red)]'
      : m.status === 'cancelled' ? 'bg-hover text-faint' : 'bg-hover text-muted'
  return (
    <div className="anim-rise flex min-w-0 flex-col gap-1.5">
      <div
        className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[11.5px] leading-snug text-muted"
        data-ai-identity={m.id}
        data-ai-mode={m.mode ?? ''}
        data-ai-model={modelName}
        data-ai-status={m.status ?? ''}
      >
        <Sparkles size={13} className="flex-none text-accent" />
        <span className="font-medium text-fg">AI 助手</span>
        {modeLabel && <><span className="text-faint">·</span><span data-ai-mode-label>{modeLabel}</span></>}
        {modelName && (
          <><span className="text-faint">·</span>
            <span className="max-w-[13em] truncate" title={`模型：${modelName}`} data-ai-model-name>{modelName}</span></>
        )}
        <span className="text-faint">·</span>
        <span className="num" title={m.sentAt ?? ''} data-ai-time>{preciseTimeOf(m)}</span>
        {!!m.steps?.length && <><span className="text-faint">·</span><span className="num" data-ai-steps={m.steps.length}>{m.steps.length} 步</span></>}
        {m.timing?.totalMs != null && <><span className="text-faint">·</span><span className="num" data-ai-total-ms={m.timing.totalMs}>{msText(m.timing.totalMs)}</span></>}
        {badge && (
          <span
            className={cn('rounded px-1 text-[10px] whitespace-nowrap', badgeClass)}
            data-ai-badge={streaming ? 'streaming' : m.status}
            data-chat-retry-busy={streaming && retryBusyText ? '1' : undefined}
          >
            {badge}
          </span>
        )}
      </div>
      {streaming && (
        // 实时状态条（R-WB-190 环节 4 / R-WB-249）：正在跑哪一步、执行到第几步，一眼可见，
        // 不用展开「推理过程」。底边一条扫光只动 transform，pointer-events-none，不抢焦点也不挡操作。
        <div
          role="status"
          aria-label="当前步骤"
          data-active-step={m.activeStep ?? ''}
          data-step-progress={planStep || undefined}
          className="relative flex items-start gap-1.5 overflow-hidden rounded-ctl bg-tile px-2 py-1 text-[11.5px] leading-snug text-muted"
        >
          <span className="mt-[1px]"><StepStatusMark status="current" size={14} /></span>
          {planStep && <span className="num flex-none rounded bg-hover px-1 text-[10.5px] text-fg">{planStep}</span>}
          <span className="min-w-0 [overflow-wrap:anywhere]">{barText}</span>
          <span
            aria-hidden
            className="anim-step-sweep pointer-events-none absolute inset-x-0 bottom-0 h-px"
            style={{background: 'linear-gradient(90deg, transparent, var(--accent), transparent)'}}
          />
        </div>
      )}
      {m.reasoning && (
        <details className="text-[11.5px] text-faint">
          <summary className="cursor-default">推理过程</summary>
          <p className="mt-1 whitespace-pre-wrap">{m.reasoning}</p>
        </details>
      )}
      {m.text || m.stages?.length ? (
        <StageBody m={m} streaming={streaming} />
      ) : streaming ? (
        <span className="flex items-center gap-1 text-[11.5px] text-faint" aria-label="等待回复">
          <i className="dot" /><i className="dot" /><i className="dot" />
        </span>
      ) : null}
      {!streaming && m.status !== 'error' && !!m.text?.trim() && <SaveToTimeline text={m.text} />}
      {!!m.judgments?.length && (
        <div className="flex min-w-0 flex-col gap-1.5" data-judgment-cards={String(m.judgments.length)}>
          {m.judgments.map(j => <JudgmentCard key={j.candidateId} j={j} />)}
        </div>
      )}
      {!!m.agents?.length && <AgentTraceList agents={m.agents} streaming={streaming} />}
      {!!m.acpEvents?.length && <AcpRawEventList events={m.acpEvents} />}
      {(m.status === 'error' || (streaming && retryBusyText)) && (
        // 失败后的出口（R-WB-225）：重发这一轮——同一问题、同一组关注项、同一段上下文，
        // 不是把话抄回输入框。重发进行中就地变文案并禁用，状态仍写「重试中」，不先摆成功再回滚。
        <div className="flex flex-wrap items-center gap-1.5" data-chat-retry={m.id} data-chat-retry-state={streaming ? 'busy' : canRetry ? 'ready' : 'blocked'}>
          <button
            type="button"
            className="btn h-[24px] px-2 text-[11.5px]"
            disabled={!canRetry}
            aria-busy={streaming || undefined}
            title={streaming ? '正在重发这一轮，等它结束' : canRetry ? '重发这一轮：同一个问题、同一组关注项与上下文，不新开一轮' : '已有另一轮在进行，等它结束或停止后再重发'}
            onClick={() => { void retryTurn(m.id) }}
          >
            <RotateCcw size={12} className="mr-1 inline" />
            {streaming ? CHAT_RETRY_BUSY_LABEL : CHAT_RETRY_LABEL}
          </button>
          {!streaming && !canRetry && (
            <span className="text-[11px] text-faint">
              {last ? '这条历史消息没有可重发的提问。' : '这一轮后面已有新的对话，不重发（回输入框重新提问）。'}
            </span>
          )}
        </div>
      )}
      {m.status === 'error' && m.connFix?.models.length ? (        // 模型名不支持时的一键修正（R-WB-194）：把侧栏当前连接换成接口支持的第一个，用户重发即可
        <div className="flex flex-wrap items-center gap-1.5" data-model-fix={m.connFix.models[0]}>
          <button type="button" className="btn h-[24px] px-2 text-[11.5px] btn-pri"
            onClick={() => void fixModel(m.connFix!.models[0])}
            title={`把侧栏连接「${activeAiConfig()?.name ?? '当前连接'}」的模型名改成 ${m.connFix!.models[0]}`}>
            改用 {m.connFix.models[0]}
          </button>
          <span className="text-[11px] text-faint">
            只改侧栏连接的模型名（当前填的是「{m.connFix.current}」），改完重发这一句。
          </span>
        </div>
      ) : null}
      {/* 过程横条（R-WB-284 D2/D8）：常驻只占一行——耗时、步数、合并后的工具摘要与失败项；
          引用 / 步骤 / 每组工具的逐次明细 / 子代理收进展开抽屉，正文优先。
          工具墙：同名成功合并「中文名 ×N」，失败或被拒逐条标红单列（不参与合并，原因原样显示）。 */}
      <div className="border-t border-line-soft pt-2 text-[11.5px] text-muted" data-turn-process={m.id}>
        <details
          className="text-[11px]"
          data-turn-timing={m.timing ? String(m.timing.totalMs ?? '') : ''}
          data-tool-wall={wall.total}
          data-tool-group-count={wall.groups.length}
          data-tool-failures={wall.failures.length}
          data-proc-tools={tools.length}
          data-tool-source={tools[0]?.from ?? 'none'}
        >
          <summary className="flex min-w-0 cursor-default flex-wrap items-center gap-x-1.5 gap-y-0.5 text-faint [overflow-wrap:anywhere]">
            <span>过程</span>
            <span>· {timingLine(m.timing)}</span>
            {!!m.steps?.length && <span>· {m.steps.length} 步</span>}
            {wall.total > 0 ? (
              <>
                {wall.groups.map(g => (
                  <span key={g.name} className="text-muted" data-tool-wall-group={g.name} data-tool-wall-count={g.count}>
                    · {toolGroupLabel(g)}
                  </span>
                ))}
                {wall.failures.map((f, i) => (
                  <span key={`fail${i}`} className="text-[var(--red)]" title={failureText(f)} data-tool-failure={f.name}>
                    · {toolDisplayLabel(f.name)}（{clipText(failureText(f), 28)}）
                  </span>
                ))}
              </>
            ) : (
              <span className="text-muted">· {noToolText}</span>
            )}
            {!!m.agents?.length && <span>· {m.agents.length} 个子代理</span>}
            {!!m.acpEvents?.length && <span>· {m.acpEvents.length} 条 ACP 事件</span>}
            {used.length > 0 && <span>· 关注项 {used.length}</span>}
          </summary>
          <div className="mt-1 flex flex-col gap-1.5 pl-0">
            <ProcRow label="耗时">{timingLine(m.timing)}</ProcRow>
            <ProcRow label="状态">{statusText(m.status) || '未知'}</ProcRow>
            <ProcRow label="模型">{modelName || '未记录'}</ProcRow>
            {used.length > 0 && (
              <ProcRow label="关注项">{used.map(r => r.title).join(' · ')}</ProcRow>
            )}
            {!!m.steps?.length && (
              <ProcGroup title="步骤" count={m.steps.length} unit=" 步">
                {m.steps.map((s, i) => {
                  // 流式时最后一条是「执行中」，之前的都是走过的；整轮结束后全部按已完成看。
                  // 序号按轨迹顺序给，同轮不重号；当前一条加粗并呼吸，一眼看出走到哪。
                  const current = streaming && i === m.steps!.length - 1
                  return (
                    <ProcRow key={`${i}-${s}`} label={i === 0 ? '步骤' : ''}>
                      <span className={current ? 'flex min-w-0 items-start gap-1.5 text-fg' : 'flex min-w-0 items-start gap-1.5'}>
                        <span className="mt-[1px]"><StepStatusMark status={current ? 'current' : 'done'} size={13} /></span>
                        <span className="num w-4 flex-none text-right text-[10.5px] text-faint">{i + 1}</span>
                        <span className="min-w-0">{s}</span>
                      </span>
                    </ProcRow>
                  )
                })}
              </ProcGroup>
            )}
            {wall.total > 0 ? (
              <ProcGroup title="工具" count={wall.total} unit=" 次">
                {wall.groups.map(g => (
                  <details key={g.name} className="min-w-0" data-tool-group={g.name} data-tool-group-count={g.count}>
                    <summary className="cursor-default text-fg">
                      {toolGroupLabel(g)}
                    </summary>
                    <div className="mt-0.5 flex flex-col gap-0.5 pl-2">
                      {g.items.map((t, i) => (
                        <div key={`${t.name}-${i}`} className="flex min-w-0 items-start gap-1.5 text-[11px]" data-tool-call={t.name}>
                          <span className="num w-4 flex-none text-right text-[10.5px] text-faint">{i + 1}</span>
                          <div className="min-w-0 flex-1 text-faint">
                            {toolLineStatus(t)}
                            {t.asOf ? ` · 数据时点 ${t.asOf}` : ''}
                            {t.from === 'event' ? (t.ms != null ? ` · ${msText(t.ms)}` : ' · 耗时未记录') : ''}
                            <ToolReceipt tool={t} />
                          </div>
                        </div>
                      ))}
                    </div>
                  </details>
                ))}
                {/* 失败项不并入任何组：逐条标红、写原因与耗时，展开就能对账 */}
                {wall.failures.map((t, i) => (
                  <div key={`fail${i}`} className="flex min-w-0 flex-col gap-0.5 text-[11px] text-[var(--red)]" data-tool-failure-row={t.name}>
                    <span className="flex min-w-0 items-start gap-1.5">
                      <span className="mt-[1px] flex-none">✕</span>
                      <span className="min-w-0 text-fg">{toolDisplayLabel(t.name)}</span>
                      <span className="min-w-0">{failureText(t)}</span>
                    </span>
                    <span className="pl-[18px] text-[10.5px] text-faint">
                      {t.asOf ? `数据时点 ${t.asOf}` : '数据时点未记录'}
                      {t.from === 'event' ? (t.ms != null ? ` · ${msText(t.ms)}` : ' · 耗时未记录') : ''}
                    </span>
                    <ToolReceipt tool={t} />
                  </div>
                ))}
              </ProcGroup>
            ) : (
              <ProcRow label="工具">{noToolText}</ProcRow>
            )}
            {!!m.agents?.length && (
              <ProcRow label="子代理">{m.agents.map(a => `${a.agent || '子代理'}（${a.fetches.length} 个工具）`).join(' · ')}</ProcRow>
            )}
          </div>
        </details>
      </div>
    </div>
  )
})

/** 展开抽屉里一次调用的状态：步骤行只认得出「已调用 / 已返回」，事件行按状态词表。 */
function ToolReceipt({tool}: {tool: ToolLine}) {
  const [open, setOpen] = useState(false)
  const [chartStatus, setChartStatus] = useState('')
  const [opening, setOpening] = useState(false)
  async function openHistorical() {
    if (!tool.result) return
    setOpening(true)
    setChartStatus('')
    try {
      // 走命令层（chart.openHistorical）：AI 侧栏不直接引用面板（R-WB-227 依赖边界）
      const opened = await execute('chart.openHistorical', {result: tool.result, resultRef: tool.resultRef})
      if (!opened.ok) throw new Error(opened.error)
      setChartStatus('已在K线打开')
    } catch (err) {
      setChartStatus(shortError(err))
    } finally {
      setOpening(false)
    }
  }
  if (!tool.args && !tool.result) return null
  return <details className="mt-1 min-w-0 text-faint" onToggle={event => setOpen(event.currentTarget.open)}>
    <summary className="cursor-pointer">查看查询与依据</summary>
    {open && <div className="mt-1 space-y-1">
      {tool.args && <pre className="max-h-24 overflow-auto whitespace-pre-wrap break-all text-[10px]">{tool.args}</pre>}
      {tool.result && <pre className="max-h-64 overflow-auto whitespace-pre-wrap break-all text-[10px]">{tool.result}</pre>}
      {/(?:^|[._])historical_bars$/.test(tool.name) && tool.result && <>
        <button type="button" disabled={opening} onClick={() => void openHistorical()}
          className="rounded border border-line px-1 text-fg">在K线查看</button>
        {chartStatus && <span className="ml-1" role="status">{chartStatus}</span>}
      </>}
      {tool.resultRef && <div className="break-all text-[10px]" title={tool.resultRef}>依据编号：{tool.resultRef}</div>}
    </div>}
  </details>
}

function toolLineStatus(t: ToolLine): string {
  if (t.from === 'step') return t.status === 'ok' ? '已返回' : '已调用'
  return toolStatusText(t.status)
}

/** 失败项的原因：Go 带的 error 原文优先；没有就写状态（不编原因）。 */
function failureText(t: ToolLine): string {
  const err = String(t.error ?? '').trim()
  return err || toolStatusText(t.status)
}

/** 身份行的时刻（R-WB-284 D6）：有完整发送时刻就用 HH:MM:SS；只有 HH:MM 时原样。 */
function preciseTimeOf(m: ChatMessage): string {
  const full = String(m.sentAt ?? '').trim()
  const hit = /^\d{4}-\d{2}-\d{2}[ T](\d{2}:\d{2}(?::\d{2})?)/.exec(full)
  return hit ? hit[1] : m.time
}

/** 横条上的一句话截断：完整内容留在 title，常驻行不因一条长错误把正文挤走。 */
function clipText(text: string, limit: number): string {
  const s = String(text ?? '').trim()
  const runes = [...s]
  return runes.length > limit ? runes.slice(0, limit).join('') + '…' : s
}

/** 子代理块（R-WB-245）：对话流内嵌的手风琴，一块一个 agentCallId。
 *  块头写名称/目标/状态/工具数/耗时；展开看它的工具与回执摘要。两个同名子代理并行就是两块。 */
function AgentTraceList({agents, streaming}: {agents: ChatAgentTrace[]; streaming: boolean}) {
  return (
    <div className="flex flex-col gap-1" data-agent-blocks={agents.length}>
      {agents.map(a => (
        <details
          key={a.agentCallId}
          className="rounded-ctl bg-tile px-2 py-1 text-[11.5px]"
          data-agent-call-id={a.agentCallId}
          data-agent-status={a.status}
          // 只有一个还在跑的子代理时默认展开；多块或已结束就收起，免得把正文挤走
          open={streaming && agents.length === 1 && a.status === 'running'}
        >
          <summary className="cursor-default text-muted">{agentHeadline(a)}</summary>
          {a.status !== 'done' && a.step && <p className="mt-1 text-muted">{a.step}</p>}
          {a.fetches.length > 0 && (
            <div className="mt-1 flex flex-col gap-0.5" data-agent-tools={a.fetches.length}>
              {a.fetches.map((f, i) => (
                <div key={`${f.callId ?? f.name}-${i}`} className="flex min-w-0 items-start gap-1.5">
                  <span className="text-fg">{toolDisplayLabel(f.name)}</span>
                  <span className="min-w-0 text-faint">
                    {' · '}{toolStatusText(f.status)}
                    {f.asOf ? ` · 数据时点 ${f.asOf}` : ''}
                    {f.ms != null ? ` · ${msText(f.ms)}` : ''}
                  </span>
                </div>
              ))}
            </div>
          )}
          {a.result && <p className="mt-1 whitespace-pre-wrap text-faint [overflow-wrap:anywhere]">{a.result}</p>}
        </details>
      ))}
    </div>
  )
}

const ACP_EVENT_LABEL: Record<string, string> = {
  plan: '计划',
  context: '用量',
  config: '配置',
  commands: '可用命令',
  session_info: '会话信息',
  user_message: '用户消息',
  notice: '通知',
  compaction: '上下文压缩',
  subagent: '子智能体',
  session_message: '会话消息',
  delta: '正文片段',
  reasoning: '思考片段',
}

/** 朴素原始事件行：没有专门组件的 ACP 更新原样按行展示，点击可展开完整 JSON。 */
function AcpRawEventList({events}: {events: ChatAcpEvent[]}) {
  return (
    <div className="flex min-w-0 flex-col gap-1" data-acp-events={events.length}>
      {events.map((ev, idx) => {
        const label = ACP_EVENT_LABEL[ev.kind] ?? ev.kind
        const raw = ev.payload !== undefined ? JSON.stringify(ev.payload, null, 2) : ''
        return (
          <details
            key={`${ev.kind}-${idx}`}
            className="min-w-0 rounded-ctl border border-line-soft bg-tile px-2 py-1 text-[11px] text-muted"
            data-acp-event-kind={ev.kind}
          >
            <summary className="flex min-w-0 cursor-default items-baseline gap-1.5 [overflow-wrap:anywhere]">
              <span className="shrink-0 rounded bg-panel px-1 py-[1px] text-[10px] font-medium text-fg">{label}</span>
              <span className="min-w-0 flex-1 truncate text-muted" title={ev.text || ev.kind}>{ev.text || ev.kind}</span>
            </summary>
            {raw && (
              <pre className="mt-1 max-h-40 overflow-auto rounded bg-panel p-1.5 text-[10px] leading-snug whitespace-pre-wrap break-all text-faint">
                {raw}
              </pre>
            )}
          </details>
        )
      })}
    </div>
  )
}
