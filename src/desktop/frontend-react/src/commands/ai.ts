import {z} from 'zod'
import {app, newId, type ChatMessage, type ChatRef} from '../core/appState'
import {defineCommand} from '../core/commands'
import {freezeRef, refExists} from '../ai/refs'
import {closeAcpSession, setChatEngine, undoLastTurn, startChat, stopCurrentChat, stopChat} from '../ai/chatClient'
import {engineUnavailable} from '../ai/acpChat'
import {AI_EXECUTOR_UNAVAILABLE, backend} from '../core/backend'
import {clearSendQueue, enqueueSend, removeQueued} from '../ai/sendQueue'
import {localHM} from '../lib/format'

// 侧栏发送时记录用户选择的关注项，流式内容写进同一条 AI 消息。

defineCommand({
  id: 'ai.setTab',
  title: '切换 AI 侧栏页签：chat 对话、mon 监控、ops 操作记录',
  params: z.object({tab: z.enum(['chat', 'mon', 'ops'])}),
  view: true,
  risk: 'edit',
  run({tab}) {
    const prev = {tab: app.get().aiTab, open: app.get().aiOpen}
    app.set(s => ({...s, aiTab: tab, aiOpen: true}))
    return prev
  },
  undo(prev) { app.set(s => ({...s, aiTab: prev.tab, aiOpen: prev.open})) },
})

defineCommand({
  id: 'ai.setWidth',
  title: 'AI 侧栏展开宽度：窄档 384 / 宽档 560（收起时只剩窄条，Ctrl+J）',
  params: z.object({width: z.enum(['normal', 'wide'])}),
  view: true,
  risk: 'read',
  log: false,
  run({width}) {
    const prev = app.get().aiWidth
    app.set(s => ({...s, aiWidth: width}))
    return {prev}
  },
  undo({prev}) { app.set(s => ({...s, aiWidth: prev})) },
})

defineCommand({
  id: 'ai.ref.add',
  title: '把组件加入输入框引用（画布容器 id，或组件库类型 lib:<type>）；会展开侧栏',
  params: z.object({key: z.string()}),
  risk: 'edit',
  describe: () => '把组件加入 AI 引用',
  // 已经引用、侧栏也开着在对话页：界面上什么都没变，不记（R-WB-023）
  changed({key}: {key: string}, r: {refs: string[]; open: boolean; tab: string}) {
    return !(r.refs.includes(key) && r.open && r.tab === 'chat')
  },
  run({key}) {
    if (!refExists(key)) throw new Error(`没有可引用的组件 ${key}`)
    const s = app.get()
    const prev = {refs: s.composerRefs, open: s.aiOpen, tab: s.aiTab}
    app.set(x => ({...x, aiOpen: true, aiTab: 'chat', composerRefs: x.composerRefs.includes(key) ? x.composerRefs : [...x.composerRefs, key]}))
    return prev
  },
  undo(prev) { app.set(s => ({...s, composerRefs: prev.refs, aiOpen: prev.open, aiTab: prev.tab})) },
})

defineCommand({
  id: 'ai.ref.remove',
  describe: () => '把组件移出 AI 引用',
  title: '移除输入框里的一个引用',
  params: z.object({key: z.string()}),
  risk: 'edit',
  // 本来就不在引用里：没有变化，不记（R-WB-023）
  changed({key}: {key: string}, r: {prev: string[]}) { return r.prev.includes(key) },
  run({key}) {
    const prev = app.get().composerRefs
    app.set(s => ({...s, composerRefs: s.composerRefs.filter(k => k !== key)}))
    return {prev}
  },
  undo({prev}) { app.set(s => ({...s, composerRefs: prev})) },
})

/** ai.send 的参数校验：出队沿用入队时记录的关注项。 */
const chatRefParam = z.object({
  key: z.string(),
  title: z.string(),
  asOf: z.string().nullable(),
  asOfDate: z.string().nullable().optional(),
  fetchedAt: z.string().nullable(),
  snapshot: z.unknown(),
  snapshotMissing: z.boolean().optional(),
})

defineCommand({
  id: 'ai.send',
  title: '发送消息（生成中再发会排进队，当前这轮结束后按顺序发出）；关注项随消息保存，发送后画布高亮撤掉',
  params: z.object({
    text: z.string().trim().min(1),
    refs: z.array(chatRefParam).optional(),
    queued: z.boolean().optional(),
  }),
  risk: 'edit',
  notice: true,
  describe: () => '发送消息给 AI',
  run({text, refs, queued}) {
    // ACP 模式只看 ACPChatStream；内置模型只看 ChatStream（连接没配由 startChat 写进回复）
    const why = engineUnavailable(app.get().aiEngine, backend(), AI_EXECUTOR_UNAVAILABLE)
    if (why) throw new Error(why)
    const s = app.get()
    const running = s.messages.some(m => m.status === 'streaming')
    if (running && !queued) {
      // 生成中按 Enter：排进浅队列（引用在入队这一刻冻结），输入框清空可继续打字。
      const frozen = refs ?? s.composerRefs.map(k => freezeRef(k, s)).filter((r): r is ChatRef => !!r)
      const q = enqueueSend({text, refs: frozen})
      if (!q.ok) throw new Error(q.error)
      app.set(x => ({...x, composerRefs: []}))
      return {queued: true as const, queueId: q.id, refs: s.composerRefs}
    }
    if (running) throw new Error('当前还有一轮在生成：排队的一条等它结束再发')
    const useRefs = refs ?? s.composerRefs.map(k => freezeRef(k, s)).filter((r): r is ChatRef => !!r)
    const time = localHM()
    const me: ChatMessage = {id: newId('m'), role: 'user', time, text, refs: useRefs}
    // 先插一条空 AI 消息，流式内容写进它：失败也落在同一条，不另造错误气泡。
    const reply: ChatMessage = {id: newId('m'), role: 'ai', time, text: '', refs: [], status: 'streaming'}
    const history = s.messages
    // 出队发送带着自己的引用：不动输入框里新写的引用标签；手发才清空。
    app.set(x => ({...x, messages: [...x.messages, me, reply], composerRefs: refs ? x.composerRefs : []}))
    void startChat(reply.id, text, useRefs, history)
    return {queued: false as const, ids: [me.id, reply.id], refs: s.composerRefs}
  },
  undo(r) {
    if (r.queued) {
      // 排队这一步的撤销 = 不再排这条，引用标签还给输入框。
      removeQueued(r.queueId)
      app.set(s => ({...s, composerRefs: r.refs}))
      return
    }
    if (app.get().messages.some(m => r.ids.includes(m.id) && m.status === 'streaming')) void stopChat()
    app.set(s => ({...s, messages: s.messages.filter(m => !r.ids.includes(m.id)), composerRefs: r.refs}))
  },
})

defineCommand({
  id: 'ai.undoTurn',
  title: '撤销最后一轮对话（问 + 答）：界面、会话库与模型上下文一起回到这条之前；raw 只追加撤销边界',
  params: z.object({}),
  risk: 'confirm',
  notice: true,
  describe: () => '撤销最后一轮对话',
  run: () => undoLastTurn(),
})

defineCommand({
  id: 'ai.clearChat',
  title: '清空对话记录（可撤销）',
  params: z.object({}),
  risk: 'edit',
  describe: () => '清空 AI 对话',
  // 对话本来就是空的：不记
  changed(_p: unknown, r: {prev: unknown[]}) { return r.prev.length > 0 },
  run() {
    clearSendQueue('清空对话')
    const messages = app.get().messages
    const running = messages.some(m => m.status === 'streaming')
    // 还流着就先收掉（R-WB-200 缺陷 2）：currentId 同步清空，晚到的旧事件不会写进下面新起的会话
    if (running) void stopCurrentChat()
    // 清空 = 这段对话结束：ACP 子进程一起关（不随撤销复活，撤销只还原界面消息）
    void closeAcpSession()
    const prev = running ? messages.map(m => m.status === 'streaming' ? {...m, status: 'cancelled' as const} : m) : messages
    const prevMeter = app.get().contextMeter
    app.set(s => ({...s, messages: [], contextMeter: undefined}))
    return {prev, prevMeter}
  },
  undo({prev, prevMeter}) { app.set(s => ({...s, messages: prev, contextMeter: prevMeter})) },
})

defineCommand({
  id: 'ai.setEngine',
  title: "切换侧栏对话引擎：eino = 内置模型（默认）；acp:<agentId> = 外部 ACP Agent（agentId 取自 ListACPAgents）。切换会关掉旧的 ACP 会话子进程",
  params: z.object({engine: z.string().regex(/^(eino|acp:[A-Za-z0-9._-]+)$/)}),
  view: true,
  risk: 'edit',
  describe: ({engine}: {engine: string}) => (engine === 'eino' ? '侧栏切回内置模型' : `侧栏切到 ACP Agent「${engine.slice(4)}」`),
  async run({engine}) {
    const prev = app.get().aiEngine
    const closed = await setChatEngine(engine)
    return {prev, closed}
  },
})

defineCommand({
  id: 'ai.acp.disconnect',
  title: '断开当前 ACP 会话：停止在流的一轮并关闭外部 Agent 子进程；下次发送会重新拉起',
  params: z.object({}),
  view: true,
  risk: 'edit',
  describe: () => '断开 ACP 会话',
  async run() {
    return {closed: await closeAcpSession()}
  },
})
