import type {PanelNote} from './panelNote'
import {createStore} from './store'

// 应用状态：只由命令改写（core/registerCommands.ts）。视图读、命令写，模型经 getUiState() 读同一份。

export type PageId = 'board' | 'fupan' | 'review' | 'screener' | 'market' | 'map' | 'backtest' | 'store' | 'ai' | 'settings'
export type ThemePref = 'light' | 'dark' | 'system'
export type AiTab = 'chat' | 'mon' | 'ops'

/** 已存会话中的旧发送模式。 */
export type AiMode = 'auto' | 'fast' | 'plan' | 'deep' | 'normal'

/** 画布上的一个容器实例。 */
export interface SymbolRef {
  code: string
  name?: string
  /** stock / sector（板块）；成分股等组件据此换算 secid */
  type?: 'stock' | 'sector'
}

/** 联动组：同组容器跟随同一标的；'none' 表示该容器自己固定（如大盘参照）。 */
export type LinkId = '1' | '2' | '3' | '4' | 'none'
export const LINK_IDS = ['1', '2', '3', '4'] as const

/** 一组联动持有的标的两路：symbol 给日K/分时/盘口，sector 给成分股（点成分股时 sector 不变）。 */
export interface LinkGroup {
  symbol: SymbolRef | null
  sector: {bk: string; name: string} | null
}

export type LinkGroups = Record<(typeof LINK_IDS)[number], LinkGroup>

export const DEFAULT_SYMBOL: SymbolRef = {code: 'sh000001', name: '上证指数', type: 'stock'}

export function blankLinks(): LinkGroups {
  const one = (): LinkGroup => ({symbol: null, sector: null})
  return {'1': one(), '2': one(), '3': one(), '4': one()}
}

export interface PanelInstance {
  id: string
  /** 组件类型。**null = 空白容器**：还没放组件，但 id、params 槽和联动组已经存在（WB-030）。
   *  与「类型未注册」（字符串查不到组件定义，旧存档/新版本带来）是两回事，读侧必须分开报。 */
  type: string | null
  /** 组件自己的参数槽。空白容器保留 `{}`；填充/替换组件时整份换掉，不沿用上一个组件的参数。 */
  params?: Record<string, unknown>
  /** 所属联动组；缺省 '1'。'none' 时用自身 symbol，再退到全局选中。 */
  link?: LinkId
  /** link 为 'none' 时的固定证券 */
  symbol?: SymbolRef
  /** 解读槽：一两句话，容器框统一渲染在标题下方（core/panelNote.ts）；没有就不占位 */
  note?: PanelNote
}

export interface GridItem {
  i: string
  x: number
  y: number
  w: number
  h: number
}

/** 画布网格：12 列 × 24 行，一屏放下不滚动（与复盘版一致，见 canvas/Canvas.tsx）。 */
export const GRID = {cols: 12, rows: 24} as const

export interface LayoutDef {
  id: string
  title: string
  items: GridItem[]
  /** 联动组按布局保存：换一套布局就换一组标的（同花顺式） */
  links: LinkGroups
  /** 左侧组件库收起状态，随布局存档；没存过时按窗口宽度与侧栏开合取默认（core/library.ts） */
  library?: 'open' | 'closed'
  /** 最后一次真正写入成功的时刻（保存失败不回写） */
  savedAt?: string
}

export interface ChatRef {
  /** 画布容器实例 id，或组件库里的组件类型（以 'lib:' 开头） */
  key: string
  title: string
  /** 行情时点；取不到为 null */
  asOf: string | null
  /** 行情时点只有时刻时，源给的日期；没有就 null */
  asOfDate?: string | null
  /** 本机取数时刻，只在没有行情时点时写「取于 HH:MM」 */
  fetchedAt: string | null
  /** 旧引用的数据字段，当前关注项留空。 */
  snapshot: unknown
  /** 从会话库读回时快照没跟着存（只存了标题与时点）；界面照实说「快照未随会话保存」，不当空快照。 */
  snapshotMissing?: boolean
}

/** 一轮的耗时（R-WB-153）：发送时刻、首个增量到达、整轮结束。取不到写 null，界面显示「未记录」。 */
export interface ChatTiming {
  /** 发送时刻 ISO，本机时间 */
  startedAt: string
  /** 首个 delta/reasoning 到达距发送的毫秒数；整轮没有任何增量时为 null */
  firstTokenMs: number | null
  /** 整轮（done / error / cancelled）距发送的毫秒数；还没结束或事件没到为 null */
  totalMs: number | null
}

/** 结构化阶段（R-WB-264）：模型调 wb_mark_step 时 Go 把同一条事件写进执行日志并发到 ai:chat，
 *  前端把它挂在这条回复上。seq 是会话内已标记序号（Go 按日志顺序给）；at 是标记到达时正文已收到的
 *  长度，分隔线按它插在正文中间；重启后从会话库读回同一串 at，分隔位置与阶段目录不变。 */
export interface ChatStage {
  seq: number
  title: string
  summary?: string
  at?: number
}

/** 判断候选卡（STAGE4）：模型调 wb_propose_judgment 时随 ai:chat 发来，挂在这条回复上渲染。
 *  只是候选：确认冻结/丢弃走 Go 绑定，冻结后的账本状态以绑定回执为准。 */
export interface ChatJudgment {
  candidateId: string
  target: string
  targetName?: string
  thesis: string
  invalidation: string
  propositionKind: string
  proposition: string
  threshold: number
  p: number
  asOf: string
  settleDate: string
  evidenceRefs?: string[]
  /** candidate | frozen | discarded */
  status: string
  frozenRecordId?: string
}

/** 一条 ACP 原始更新记录：没有专门组件的更新类型原样留痕并可展开查看 JSON。 */
export interface ChatAcpEvent {
  kind: string
  text: string
  payload?: unknown
}

export interface ChatMessage {
  /** 本轮完成后的 Eino assistant/tool 消息，供继续会话，展示仍使用 text/fetches。 */
  modelMessages?: import('./backend').ModelMessage[]
  id: string
  role: 'user' | 'ai'
  /** 只显示用的时刻 HH:MM（旧字段） */
  time: string
  /** 完整发送时刻 ISO（本机时间），存会话时用；旧调用方没给就是 undefined，不拿 time 拼日期 */
  sentAt?: string
  text: string
  refs: ChatRef[]
  /** ai 消息的生命周期；流式期间是 streaming，失败是 error。 */
  status?: 'streaming' | 'done' | 'error' | 'cancelled'
  /** 推理增量（部分模型才有），与正文分开显示。 */
  reasoning?: string
  /** 正在做什么（R-WB-190 环节 4）：计划推进一步或委派子代理时的一行实时状态，流式气泡顶上看。 */
  activeStep?: string
  /** 本轮经历过的步骤/子代理轨迹（去重追加，最新在末尾；给诊断用）。 */
  steps?: string[]
  /** 这条回复自己取过的数（工具名、状态、时点），给「自取」那一行看。 */
  fetches?: ChatFetch[]
  /** 这一轮委派过的子代理（R-WB-245）：每个子代理一块，工具与阶段各自归块，不混进主代理平铺行。 */
  agents?: ChatAgentTrace[]
  /** 这一轮收到的 ACP 原始更新事件（计划、配置、可用命令、用量、会话信息、压缩、子智能体、会话消息等）。 */
  acpEvents?: ChatAcpEvent[]
  /** 这一轮里模型标记过的阶段（R-WB-264），按标记顺序；消息流按 at 切正文画分隔线。 */
  stages?: ChatStage[]
  /** 这一轮里模型提交的候选判断卡（STAGE4），按提交顺序挂在回复下；确认/丢弃走 Go 绑定。 */
  judgments?: ChatJudgment[]
  /** 这一轮关联的计划卡最终状态（R-WB-284 D3b）：随会话落库，切回/重开后历史卡原样恢复。 */
  plan?: ChatPlan
  /** 这一轮用的模型名（Go 的 ai:chat start 事件带 model）：身份行显示简名，随会话落库。 */
  model?: string
  /** 一轮耗时（R-WB-153）：发送时刻 / 首字 / 整轮；跑完才有整轮值。 */
  timing?: ChatTiming
  /** 模型名不支持时带回的修正数据（R-WB-194）：接口支持哪些、当前填的是什么；只用于这条错误消息上的按钮，不写库。 */
  connFix?: {current: string; models: string[]}
  /** 这一轮按哪个发送模式发的（'auto'/'plan'/…）：失败后手动重发要发同一轮，模式随消息记下来，
   *  不拿输入框此刻的选择顶替（R-WB-225）。 */
  mode?: AiMode
  /** 失败后手动重发了几次（没有就是 undefined）；界面按它区分「生成中」与「重试中（第 N 次）」。 */
  retried?: number
  /** 这一条是「批准计划后的续跑」：前面没有用户新话；保留历史标记。 */
  resume?: boolean
}

/** 一轮计划卡的落库形状（R-WB-284 D3b）：与 ai/planGateModel 的 PlanCard 同字段，
 *  state 用字符串存（读回时由 planOfWire 按 Go 的状态枚举校验，认不出就不当卡片显示）。 */
export interface ChatPlan {
  sessionId: string
  runId: string
  state: string
  /** 计划步骤原文，顺序即执行顺序 */
  plan: string[]
  /** 已批准执行的步骤 */
  approvedSteps: string[]
  /** 执行期当前第几步（1-based）；没有就是 undefined */
  currentStep?: number
  /** 已完成步骤序号（1-based） */
  completedSteps?: number[]
  note: string
  planPath: string
  checkpointId: string
  expiresAt: string
}

/** 一次自取：模型调了哪个工具、拿到什么状态、数据时点。 */
export interface ChatFetch {
  name: string
  status: string
  /** 查询与原始数据包随会话保存；引用由后端校验和按需回读。 */
  args?: string
  result?: string
  resultRef?: string
  asOf?: string
  /** Go 的 tool 事件里带的这一调用耗时（毫秒）；没给就是 undefined，不当 0 */
  ms?: number
  /** 失败原因（Go 的 tool 事件 error 字段，只有失败时才有）：工具墙单列时原样显示。 */
  error?: string
  /** 这条工具调用的身份（R-WB-245）：同一 callId 的 running/ok 等事件合并成一行。
   *  agentCallId 有值是子代理的调用；缺字段的是旧后端事件，按顺序追加。 */
  callId?: string
  agent?: string
  agentCallId?: string
  parent?: string
}

/** 一个子代理块（R-WB-245）：同一 agentCallId 的阶段、工具与回执归一块。
 *  两个并行同名子代理各有 agentCallId，块不合并、工具计数不互相串。 */
export interface ChatAgentTrace {
  agentCallId: string
  /** 子代理名（Go 的 agent 字段，如 research-readonly）。 */
  agent?: string
  /** 上一级 agentCallId（主代理事件里空，子代理事件必填）。 */
  parent?: string
  /** 委派目标：主代理 task 调用参数里的 description。 */
  goal?: string
  status: 'running' | 'done'
  /** 最近一条 agent_step 的状态行。 */
  step?: string
  /** agent_result 回给主会话的摘要。 */
  result?: string
  /** 首次见到与收到 agent_result 的时刻（毫秒），以及两者之差；没有回执就没有 ms。 */
  startedAt?: number
  endedAt?: number
  ms?: number
  fetches: ChatFetch[]
}

export interface AppState {
  page: PageId
  theme: ThemePref
  upDown: 'red-up' | 'green-up'
  density: 'standard' | 'compact'
  refreshMs: number
  navMini: boolean
  aiOpen: boolean
  aiTab: AiTab
  /** 侧栏展开宽度：窄档 384 / 宽档 560（R-WB-194 常驻侧边）；收起时只剩窄条。 */
  aiWidth: 'normal' | 'wide'
  /** 侧栏对话引擎：'eino' 内置模型（默认）或 'acp:<agentId>' 外部 ACP Agent；不进存档 */
  aiEngine: string
  activeLayout: string
  layouts: LayoutDef[]
  panels: Record<string, PanelInstance>
  /** 全局最近选中：「点过谁」的记录，给 AI 与命令用；**不再**兜底成容器的显示标的（会把联动组串在一起，见 panelSymbol） */
  selection: SymbolRef | null
  /** 输入框上方已引用的组件 key（有序）；画布据此高亮 */
  composerRefs: string[]
  messages: ChatMessage[]
  /** 侧栏默认使用的模型连接 id；为空时用第一条已保存的连接。 */
  aiConfigId: number | null
  /** 侧栏上下文余量（R-WB-052）：Go 每轮的 context 事件，含常驻；还没跑过一轮时没有。 */
  contextMeter?: ContextMeter
}

/** 上下文用量：used 含常驻（system + 工具 schema）+ 会话估算；limit = 窗口 − 输出。 */
export interface ContextMeter {
  used: number
  limit: number
  compressing: boolean
}

const L = (i: string, x: number, y: number, w: number, h: number): GridItem => ({i, x, y, w, h})

/** 默认布局的联动组：组 1 先放上宁德时代（以前这是靠「空组回退到全局选中」显示出来的，
 *  去掉那个回退后要显式给，否则首次打开每个容器都是参照指数）。 */
function initialLinks(): LinkGroups {
  const links = blankLinks()
  links['1'] = {symbol: {code: 'sz300750', name: '宁德时代', type: 'stock'}, sector: null}
  return links
}

function initialState(): AppState {
  const narrow = typeof window !== 'undefined' && window.innerWidth < 1600
  return {
    page: 'board',
    theme: 'light',
    upDown: 'red-up',
    density: 'standard',
    refreshMs: 3000,
    navMini: narrow,
    aiOpen: true,
    aiTab: 'chat',
    aiWidth: 'normal',
    aiEngine: 'eino',
    // 默认「自动」：程序自己的分流当默认值，不是唯一入口（R-WB-181）；其余三种用户随时可点
    activeLayout: 'live',
    layouts: [
      {id: 'live', title: '盘中', links: initialLinks(), items: [L('w1', 0, 0, 4, 24), L('ob1', 4, 0, 4, 24), L('ob2', 8, 0, 4, 24)]},
      {id: 'review', title: '复盘', links: initialLinks(), items: [L('w2', 0, 0, 7, 24), L('ob3', 7, 0, 5, 24)]},
      {id: 'short', title: '短线', links: initialLinks(), items: [L('ob4', 0, 0, 3, 24), L('w3', 3, 0, 5, 24), L('ob5', 8, 0, 4, 24)]},
    ],
    panels: {
      w1: {id: 'w1', type: 'watchlist', link: '1'},
      ob1: {id: 'ob1', type: 'orderbook', link: '1'},
      ob2: {id: 'ob2', type: 'orderbook', link: 'none', symbol: {code: 'sh600519', name: '贵州茅台'}},
      w2: {id: 'w2', type: 'watchlist', link: '1'},
      ob3: {id: 'ob3', type: 'orderbook', link: '1'},
      ob4: {id: 'ob4', type: 'orderbook', link: '1'},
      w3: {id: 'w3', type: 'watchlist', link: '1'},
      ob5: {id: 'ob5', type: 'orderbook', link: 'none', symbol: {code: 'sz300750', name: '宁德时代'}},
    },
    selection: {code: 'sz300750', name: '宁德时代'},
    composerRefs: [],
    messages: [],
    aiConfigId: null,
  }
}

export const app = createStore<AppState>(initialState())

/** 流式增量只改这条消息；不是用户动作，所以不走命令（与 feed 的行情刷新同类）。 */
export function patchMessage(id: string, patch: Partial<ChatMessage>): void {
  app.set(s => {
    const idx = s.messages.findIndex(m => m.id === id)
    if (idx < 0) return s
    const messages = s.messages.slice()
    messages[idx] = {...messages[idx], ...patch}
    return {...s, messages}
  })
}

export function appendMessageDelta(id: string, text: string): void {
  app.set(s => {
    const idx = s.messages.findIndex(m => m.id === id)
    if (idx < 0) return s
    const messages = s.messages.slice()
    const m = messages[idx]
    messages[idx] = {...m, text: m.text + text}
    return {...s, messages}
  })
}

export function activeLayout(s: AppState = app.get()): LayoutDef {
  return s.layouts.find(l => l.id === s.activeLayout) ?? s.layouts[0]
}

/** 容器所属联动组；缺省 '1'。 */
export function panelLink(p: PanelInstance): LinkId {
  return p.link ?? '1'
}

/** 容器在哪个布局里：按容器 id 找。读别的页签里的容器（快照、引用）时，按它自己的布局解析联动组，
 *  不能一律拿当前页签——那会把另一套布局的标的串进来。找不到（还没上画布）才退到当前页签。 */
function layoutOfPanel(p: PanelInstance, s: AppState): LayoutDef | undefined {
  return s.layouts.find(l => l.items.some(it => it.i === p.id)) ?? s.layouts.find(l => l.id === s.activeLayout)
}

/** 展台只读桥接：core/stage.ts 加载时注册，避免 appState → stage 循环依赖。
 *  面板落在展台里时，panelSymbol / panelSector 自动读展台自己的独立联动组，与主画布互不串扰。 */
interface StageLinkView {
  panels: Record<string, PanelInstance>
  links: LinkGroups
}
let readStageLinkView: () => StageLinkView | null = () => null

export function registerStageLinkReader(reader: () => StageLinkView | null): void {
  readStageLinkView = reader
}

/** 联动组空着时容器看什么：参照指数。**不再回退到全局选中**——全局选中是「最近点过谁」，
 *  别的组换股会写它，回退过来就等于两组串在一起（WB-018）。 */
export const REF_SYMBOL: SymbolRef = DEFAULT_SYMBOL

/** 容器实际显示的证券：联动组有标的就用它，空组看参照指数；「无」用容器自己的固定标的。
 *  展台容器只读展台自己的独立联动组，绝不串读主画布。 */
export function panelSymbol(p: PanelInstance, s: AppState = app.get()): SymbolRef | null {
  const link = panelLink(p)
  const st = readStageLinkView()
  if (st?.panels[p.id]) {
    if (link !== 'none') {
      return st.links[link]?.symbol ?? p.symbol ?? REF_SYMBOL
    }
    return p.symbol ?? REF_SYMBOL
  }
  if (link !== 'none') {
    const group = layoutOfPanel(p, s)?.links?.[link]
    return group?.symbol ?? REF_SYMBOL
  }
  return p.symbol ?? REF_SYMBOL
}

/** 容器看哪个板块：联动组给的 sector；"无"不看板块。展台容器读展台自己的独立联动组。 */
export function panelSector(p: PanelInstance, s: AppState = app.get()): {bk: string; name: string} | null {
  const link = panelLink(p)
  if (link === 'none') return null
  const st = readStageLinkView()
  if (st?.panels[p.id]) {
    return st.links[link]?.sector ?? null
  }
  return layoutOfPanel(p, s)?.links?.[link]?.sector ?? null
}

let seq = 0
export function newId(prefix: string): string {
  seq += 1
  return `${prefix}${Date.now().toString(36)}${seq}`
}
