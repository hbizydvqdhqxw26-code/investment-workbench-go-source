import {useEffect, useRef, useState} from 'react'
import {app} from '../core/appState'
import {AI_EXECUTOR_UNAVAILABLE, backend, type AiConfigInput, type AiConfigTest, type AiConfigView} from '../core/backend'
import {execute} from '../core/commands'
import {useStore} from '../core/store'
import {cn} from '../lib/cn'
import {aiConfigs, deleteAiConfig, fetchAiModelInfo, loadAiConfigs, saveAiConfig, testAiConfig} from '../ai/aiConfigs'
import {applyProbe, formFromView, formHints, isKeylessLocalUrl, modelCheckOf, parseTimeoutInput, parseTokenInput, probeResultOf, savedConfigLine, saveInputOf} from '../ai/aiConfigForm'
import {SetCard, SetRow} from './SetCard'

// AI 接入页（规范 v3 §4、§6）：MVP 只做通道 A（自带 API 密钥）。
// Key 明文存在本机数据目录的 SQLite（沿用 go-stock 写法），前端只拿掩码；
// 模型调用只在 Go 后端，WebView 拿不到明文。

// 侧栏使用 OpenAI 兼容的 Chat Completions 接口。预设模型只作占位提示。
interface Preset {name: string; base: string; model: string}

const PRESETS: Preset[] = [
  {name: 'OpenAI', base: 'https://api.openai.com/v1', model: 'gpt-4o'},
  {name: 'Gemini 兼容接口', base: 'https://generativelanguage.googleapis.com/v1beta/openai', model: 'gemini-2.5-flash'},
  {name: 'DeepSeek', base: 'https://api.deepseek.com/v1', model: 'deepseek-chat'},
  {name: '通义千问', base: 'https://dashscope.aliyuncs.com/compatible-mode/v1', model: 'qwen-plus'},
  {name: '火山方舟', base: 'https://ark.cn-beijing.volces.com/api/v3', model: 'doubao-1-5-pro-32k-250115'},
  {name: 'OpenRouter', base: 'https://openrouter.ai/api/v1', model: 'anthropic/claude-3.5-sonnet'},
  {name: 'Ollama 本地', base: 'http://127.0.0.1:11434/v1', model: 'qwen2.5:14b'},
  {name: '兼容网关', base: '', model: '模型 id'},
]

/** 当前地址对上哪个预设：只用来取模型的占位示例和那句附注，不改任何已填值。 */
function presetOf(baseUrl: string): Preset | undefined {
  const norm = (v: string) => v.trim().replace(/\/+$/, '').toLowerCase()
  return PRESETS.find(p => p.base && norm(p.base) === norm(baseUrl))
}

type ProbeNotice = {tone: 'ok' | 'warn' | 'error'; text: string}

const emptyForm = (): AiConfigInput => ({name: '', baseUrl: 'https://api.openai.com/v1', apiKey: '', modelName: '', contextWindow: 0, timeOut: 0, thinking: false})

/** 数字输入框的原文：0/未设显示为空（token 是「自动」，请求超时是「默认 300 秒」）。 */
const tokenTextOf = (v: number | undefined): string => (typeof v === 'number' && v > 0 ? String(v) : '')

export function AiPage() {
  // 浏览器直接开页面时没有 window.go，走的是内置假数据；必须当场说清楚，否则真 Key 填进去也不会发出去。
  const api = backend()
  const mock = api.kind === 'mock'
  const chatReady = !mock && !!api.ChatStream
  const state = useStore(aiConfigs, s => s)
  const defaultId = useStore(app, s => s.aiConfigId)
  const [form, setForm] = useState<AiConfigInput | null>(null)
  const [test, setTest] = useState<AiConfigTest | null>(null)
  const [models, setModels] = useState<string[]>([])
  // 这次测试是拿哪组值测的（R-WB-194）：结果要写明「测的是当前表单里的值」；表单改了就算过期。
  const [tested, setTested] = useState<{ok: boolean; baseUrl: string; modelName: string} | null>(null)
  const topRef = useRef<HTMLDivElement>(null)
  const [busy, setBusy] = useState<'test' | 'save' | 'probe' | null>(null)
  const [probe, setProbe] = useState<ProbeNotice | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  // token 两个框显示用户原文：-500 / 1e6 / 12.8 这类非法输入留在框里并给出原因，
  // 不再被静默吞成另一个数；只有整段合法才写进 form。
  const [tokenText, setTokenText] = useState({context: '', output: ''})
  // 请求超时（R-WB-253）同样显示用户原文：非法输入留在框里并给出原因。
  const [timeoutText, setTimeoutText] = useState('')

  useEffect(() => { void loadAiConfigs() }, [])

  const effectiveId = defaultId != null && state.list.some(c => c.id === defaultId) ? defaultId : state.list[0]?.id ?? null
  // 表单对应的已存配置：显示「当前实际」、判断这次保存会不会改动已存值都看它。
  const editing = form?.id != null ? state.list.find(c => c.id === form.id) : undefined
  const hints = formHints(form, editing)
  // 本地 Ollama 免密钥（R-WB-190）：地址认出来就允许空 Key 保存，并换用对应文案；
  // 其余地址沿用原来的「新建必须填密钥」。
  const keylessLocal = form ? isKeylessLocalUrl(form.baseUrl) : false
  const preset = form ? presetOf(form.baseUrl) : undefined
  const contextToken = parseTokenInput(tokenText.context)
  const outputToken = parseTokenInput(tokenText.output)
  const tokenError = contextToken.error ?? outputToken.error
  const timeoutToken = parseTimeoutInput(timeoutText)
  // 模型名对账（R-WB-194）：测过并且拿到列表才说「已核对」，否则只提示未验证；对不上也不硬拦。
  const modelCheck = form ? modelCheckOf(form.modelName, models, tested?.ok === true) : null
  const testStale = tested != null && form != null
    && (tested.baseUrl !== form.baseUrl.trim() || tested.modelName !== form.modelName.trim())

  function edit(cfg?: AiConfigView) {
    setNotice(null)
    setTest(null)
    setTested(null)
    setProbe(null)
    setModels([])
    // 编辑时带回所有会被保存改写的字段（thinking 是无条件写入，必须带；
    // contextWindow 只在 View 提供了字段时带，旧宿主没有它就不传）。
    const next = cfg ? formFromView(cfg) : emptyForm()
    setForm(next)
    setTokenText({context: tokenTextOf(next.contextWindow), output: tokenTextOf(next.maxTokens)})
    setTimeoutText(tokenTextOf(next.timeOut))
    // 表单换成「整屏一组」后，从顶部开始看：填、测、选、存不用先往下滚
    topRef.current?.scrollTo({top: 0})
  }

  /** 输入框改 token：先原样显示，整段合法才写 form；非法时保留上一个有效值并给出原因。 */
  function changeToken(field: 'context' | 'output', raw: string) {
    setTokenText(t => ({...t, [field]: raw}))
    const parsed = parseTokenInput(raw)
    if (parsed.error) return
    setForm(f => (f ? {...f, [field === 'context' ? 'contextWindow' : 'maxTokens']: parsed.value} : f))
  }

  /** 请求超时同理：非法原文留在框里，form 保留上一个有效值。 */
  function changeTimeout(raw: string) {
    setTimeoutText(raw)
    const parsed = parseTimeoutInput(raw)
    if (parsed.error) return
    setForm(f => (f ? {...f, timeOut: parsed.value} : f))
  }

  async function runTest() {
    if (!form) return
    const probeOf = {baseUrl: form.baseUrl.trim(), modelName: form.modelName.trim()}
    setBusy('test')
    setNotice(null)
    setProbe(null)
    try {
      const res = await testAiConfig(form)
      setTest(res)
      setModels(res.ok ? res.models : [])
      setTested({ok: res.ok, ...probeOf})
    } catch (e) {
      setTest({ok: false, models: [], error: String((e as Error)?.message ?? e)})
      setModels([])
      setTested({ok: false, ...probeOf})
    } finally {
      setBusy(null)
    }
  }

  /** 探测只把查到的值填进表单，不保存、不改已存配置；保存仍由用户点。 */
  async function probeModel() {
    if (!form) return
    setBusy('probe')
    setNotice(null)
    setProbe(null)
    try {
      const info = await fetchAiModelInfo({baseUrl: form.baseUrl, apiKey: form.apiKey, modelName: form.modelName})
      const fill = applyProbe(form, info)
      // 用最新的表单承接探测结果，避免等网络期间用户改了别的字段被旧快照覆盖。
      setForm(prev => (prev ? applyProbe(prev, info).form : prev))
      // 探测填到哪一项，就把那一项的输入原文同步成填到的值；没填到的保留用户原文。
      setTokenText(prev => ({
        context: info.contextWindow > 0 ? String(info.contextWindow) : prev.context,
        output: info.maxTokens > 0 ? String(info.maxTokens) : prev.output,
      }))
      setProbe(probeResultOf(info, fill))
    } catch (e) {
      setProbe({tone: 'error', text: String((e as Error)?.message ?? e)})
    } finally {
      setBusy(null)
    }
  }

  async function save() {
    if (!form) return
    // 输入框里还留着非法原文时不许保存：否则保存的是上一个有效值，和用户看到的不一致。
    if (tokenError) { setNotice('先修正 token 数：只接受非负整数。'); return }
    if (timeoutToken.error) { setNotice('先修正请求超时：只接受正整数秒（留空＝默认 300 秒）。'); return }
    // 密钥：编辑已存连接且库里有 Key 时留空＝沿用；本地 Ollama 免填（Go 侧同样放行）；其余必须填。
    if (!(form.apiKey ?? '').trim() && !editing?.hasKey && !keylessLocal) {
      setNotice('新建连接请填密钥。')
      return
    }
    setBusy('save')
    try {
      await saveAiConfig(saveInputOf(form))
      setForm(null)
      setTest(null)
      setTested(null)
      setProbe(null)
      setModels([])
      setNotice('已保存。')
    } catch (e) {
      setTest({ok: false, models: [], error: String((e as Error)?.message ?? e)})
    } finally {
      setBusy(null)
    }
  }

  async function remove(cfg: AiConfigView) {
    if (!window.confirm(`删除「${cfg.name}」这条连接？`)) return
    try {
      await deleteAiConfig(cfg.id)
      if (form?.id === cfg.id) setForm(null)
    } catch (e) {
      setNotice(`删除失败：${String((e as Error)?.message ?? e)}`)
    }
  }

  return (
    <div ref={topRef} className="h-full overflow-auto">
      {/* 表单打开时收紧页间距（R-WB-194）：1366×768 里「填→测→选→存」一屏办完 */}
      <div className={cn('mx-auto flex max-w-[880px] flex-col px-10 pb-14', form ? 'gap-2 pt-2' : 'gap-[22px] pt-9')}>
        {!form && (
          <div>
            <h1 className="text-[20px] font-semibold tracking-tight">AI 接入</h1>
            <p className="mt-1.5 max-w-[620px] text-[13px] leading-relaxed text-muted">管理模型连接、测试接口和探测模型上限。{chatReady && '侧栏对话使用 OpenAI 兼容的 Chat Completions 接口。'}{!mock && !chatReady && AI_EXECUTOR_UNAVAILABLE}</p>
          </div>
        )}

        {mock && (
          <div className="rounded-ctl border border-line bg-tile px-3.5 py-3 text-[12.5px] leading-relaxed text-muted">
            <b className="font-medium text-fg">这里没有后端，是浏览器预览。</b>测试连接使用内置示例数据。管理真实连接请打开桌面版：<span className="num">guanlan.exe</span>。
          </div>
        )}

        {!form && (
        <SetCard title="连接" desc="一条连接＝一个接口地址 + 一把 Key + 一个模型名。可保存一条连接为默认。">
          {state.loading && state.list.length === 0 && <p className="px-[18px] py-4 text-[12.5px] text-muted">正在读取…</p>}
          {!state.loading && state.list.length === 0 && (
            <div className="px-[18px] pb-4">
              <p className="text-[12.5px] leading-relaxed text-muted">还没有连接。点下面「添加连接」，填接口地址、模型名和 API Key。</p>
            </div>
          )}
          {state.list.map(c => {
            const limits = savedConfigLine(c)
            return (
              <div key={c.id} className="flex items-center gap-2.5 border-t border-line-soft px-[18px] py-2.5">
                <span className="grid size-7 flex-none place-items-center rounded-[7px] bg-kbd text-[11px] font-semibold text-muted">AI</span>
                <span className="min-w-0 flex-1">
                  <b className="flex items-center gap-1.5 text-[13px] font-medium">
                    {c.name}
                    {effectiveId === c.id && <span className="rounded-[4px] bg-row-on px-1 py-px text-[10.5px] font-normal text-accent">默认</span>}
                    {c.thinking && <span className="rounded-[4px] bg-kbd px-1 py-px text-[10.5px] font-normal text-muted">思考</span>}
                    {!c.hasKey && (isKeylessLocalUrl(c.baseUrl)
                      ? <span className="rounded-[4px] bg-kbd px-1 py-px text-[10.5px] font-normal text-muted">本地免密</span>
                      : <span className="rounded-[4px] bg-kbd px-1 py-px text-[10.5px] font-normal text-faint">无 Key</span>)}
                  </b>
                  <small className="mt-px block truncate text-[11.5px] text-faint">{c.modelName} · {c.baseUrl} · {c.apiKeyMask || (isKeylessLocalUrl(c.baseUrl) ? '本地免密' : '未填 Key')}</small>
                  {limits && <small className="mt-px block truncate text-[11.5px] text-faint">{limits}</small>}
                </span>
                {effectiveId !== c.id && <button type="button" className="btn" onClick={() => void execute('settings.setAiConfig', {id: c.id})}>设为默认</button>}
                <button type="button" className="btn" onClick={() => edit(c)}>编辑</button>
                <button type="button" className="btn" onClick={() => void remove(c)}>删除</button>
              </div>
            )
          })}
          <div className="flex items-center gap-2 border-t border-line-soft px-[18px] py-3">
            <button type="button" className="btn" onClick={() => edit()} disabled={!!form}>＋ 添加连接</button>
            {notice && !form && <span className="text-[11.5px] text-muted">{notice}</span>}
            {state.error && <span className="text-[11.5px] text-[var(--red)]">读取失败：{state.error}</span>}
          </div>
        </SetCard>
        )}

        {form && (
          <SetCard title={form.id ? '编辑连接' : '新连接'} desc="编辑已有连接时，API Key 留空表示沿用原来那把，不需要重新输入。">
            <SetRow k="名称" sub="用于区分已保存的连接">
              <input className="field flex-1" value={form.name} placeholder="如 主力模型" aria-label="连接名称"
                onChange={e => setForm({...form, name: e.target.value})} />
            </SetRow>
            <SetRow k="接口地址" sub="侧栏对话需要支持 OpenAI 兼容 Chat Completions 的服务地址">
              <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                <input className="field" value={form.baseUrl} placeholder="https://api.openai.com/v1" aria-label="接口地址"
                  onChange={e => setForm({...form, baseUrl: e.target.value})} />
                <div className="wb-scroll-x flex flex-nowrap items-center gap-1 overflow-x-auto pb-0.5">
                  {PRESETS.map(p => (
                    <button key={p.name} type="button" className="chip flex-none whitespace-nowrap" title={p.base || '自己填一个 OpenAI 兼容地址'}
                      onClick={() => setForm({...form, baseUrl: p.base})}>{p.name}</button>
                  ))}
                </div>
              </div>
            </SetRow>
            <SetRow k="API Key" sub={keylessLocal ? '本地 Ollama：可不填密钥' : form.id ? '留空＝沿用已存的 Key' : '只存本机数据目录'}>
              <input className="field flex-1" type="password" autoComplete="off" value={form.apiKey ?? ''}
                placeholder={keylessLocal ? '本地 Ollama 可留空' : form.id ? '留空表示不改' : 'sk-…'} aria-label="API Key"
                onChange={e => setForm({...form, apiKey: e.target.value})} />
            </SetRow>
            <SetRow k="模型名" sub="点测试返回的名字就填进来">
              <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                <div className="flex min-w-0 items-center gap-2">
                  <input className="field min-w-0 flex-1" value={form.modelName} placeholder={`模型 id，如 ${preset?.model || 'deepseek-chat'}`} aria-label="模型名"
                    onChange={e => setForm({...form, modelName: e.target.value})} />
                  {/* 测试入口就地放在模型名旁边（R-WB-194）：填完不用滚到卡底，测的就是当前表单里的值 */}
                  <button type="button" className="btn flex-none" onClick={() => void runTest()}
                    disabled={busy !== null || !form.baseUrl.trim()} data-test-connection>
                    {busy === 'test' ? '测试中…' : '测试连接'}
                  </button>
                </div>
                {test && (
                  <p className={cn('text-[11.5px] leading-relaxed', test.ok ? 'text-muted' : 'text-[var(--red)]')} data-test-result={test.ok ? 'ok' : 'fail'}>
                    {test.ok ? '接口返回 ' + test.models.length + ' 个模型。侧栏对话需实际发送验证。' : '没通：' + test.error}
                  </p>
                )}
                {tested && (
                  <p className="text-[11px] leading-relaxed text-faint" data-tested-for={`${tested.baseUrl}|${tested.modelName}`}>
                    测试地址 {tested.baseUrl || '（地址为空）'} · 模型 {tested.modelName || '（未填）'}{testStale ? '；表单已改，结果可能过期，可再测一次' : ''}
                  </p>
                )}
                {models.length > 0 && (
                  <div className="flex flex-wrap gap-1" aria-label="测试返回的模型" data-model-chips>
                    {models.map(m => (
                      <button key={m} type="button"
                        className={cn('chip', form.modelName.trim() === m && 'text-accent bg-row-on')}
                        title="填入模型名"
                        onClick={() => setForm({...form, modelName: m})}>{m}</button>
                    ))}
                  </div>
                )}
                {modelCheck && modelCheck.state !== 'verified' && (
                  <div className={cn('flex flex-wrap items-center gap-1.5 text-[11px] leading-relaxed', modelCheck.state === 'mismatch' ? 'text-[var(--warn)]' : 'text-faint')}
                    data-model-check={modelCheck.state}>
                    <span className="min-w-0">{modelCheck.hint}</span>
                    {modelCheck.first && (
                      <button type="button" className="btn h-[22px] px-1.5 text-[11px]"
                        onClick={() => setForm({...form, modelName: modelCheck.first!})}>改成 {modelCheck.first}</button>
                    )}
                  </div>
                )}
              </div>
            </SetRow>
            <SetRow k="思考模式（Thinking）" sub="保存到模型连接配置">
              <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-[12.5px]" title="模型与接口需支持思考">
                <input type="checkbox" className="size-4 cursor-pointer" aria-label="思考模式（Thinking）"
                  checked={!!form.thinking}
                  onChange={e => setForm({...form, thinking: e.target.checked})} />
                <span>开启思考模式</span>
                <span className="min-w-0 truncate text-[11px] text-faint">模型与接口需支持思考</span>
              </label>
            </SetRow>
            {/* 高级参数默认收起（R-WB-194）：核心四步在同一屏，展开也能看，但不用先滚过它们 */}
            <details className="border-t border-line-soft" data-form-section="advanced">
              <summary className="cursor-pointer list-none px-[18px] py-2.5 text-[12.5px] font-semibold">
                高级 · 上下文与输出 <span className="ml-1 font-normal text-faint">（默认自动，一般不用改）</span>
              </summary>
            <SetRow k="上下文窗口" sub="tokens；0 或留空＝自动">
              <div className="flex min-w-0 flex-1 flex-col gap-1">
                <div className="flex items-center gap-2">
                  <input className="field w-[150px]" inputMode="numeric" placeholder="自动"
                    aria-label="上下文窗口（tokens）"
                    aria-invalid={contextToken.error ? true : undefined}
                    value={tokenText.context}
                    onChange={e => changeToken('context', e.target.value)} />
                  <span className="text-[11.5px] text-faint">tokens</span>
                </div>
                {contextToken.error
                  ? <p className="text-[11.5px] leading-relaxed text-[var(--red)]">{contextToken.error}</p>
                  : <p className="text-[11.5px] leading-relaxed text-faint">{hints.context}</p>}
              </div>
            </SetRow>
            <SetRow k="输出上限" sub="tokens；0 或留空＝跟随模型默认">
              <div className="flex min-w-0 flex-1 flex-col gap-1">
                <div className="flex items-center gap-2">
                  <input className="field w-[150px]" inputMode="numeric" placeholder="模型默认"
                    aria-label="输出上限（tokens）"
                    aria-invalid={outputToken.error ? true : undefined}
                    value={tokenText.output}
                    onChange={e => changeToken('output', e.target.value)} />
                  <span className="text-[11.5px] text-faint">tokens</span>
                </div>
                {outputToken.error
                  ? <p className="text-[11.5px] leading-relaxed text-[var(--red)]">{outputToken.error}</p>
                  : <p className="text-[11.5px] leading-relaxed text-faint">{hints.output}</p>}
              </div>
            </SetRow>
            <SetRow k="请求超时" sub="秒；单次模型请求的等待上限">
              <div className="flex min-w-0 flex-1 flex-col gap-1">
                <div className="flex items-center gap-2">
                  <input className="field w-[150px]" inputMode="numeric" placeholder="默认 300"
                    aria-label="请求超时（秒）"
                    aria-invalid={timeoutToken.error ? true : undefined}
                    value={timeoutText}
                    onChange={e => changeTimeout(e.target.value)} />
                  <span className="text-[11.5px] text-faint">秒</span>
                </div>
                {timeoutToken.error
                  ? <p className="text-[11.5px] leading-relaxed text-[var(--red)]">{timeoutToken.error}</p>
                  : <p className="text-[11.5px] leading-relaxed text-faint">{hints.timeout}</p>}
              </div>
            </SetRow>
            <SetRow k="探测" sub="只填表单，不保存">
              <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
                <button type="button" className="btn" onClick={() => void probeModel()}
                  disabled={busy !== null || !form.baseUrl.trim() || !form.modelName.trim()}>
                  {busy === 'probe' ? '探测中…' : '探测模型上限'}
                </button>
                <span className="text-[11.5px] leading-relaxed text-faint">
                  从接口 /models 或内置表读取{form.id && !form.apiKey?.trim() ? '；Key 留空时只查内置表' : ''}
                </span>
                {probe && (
                  <p className={cn(
                    'w-full text-[11.5px] leading-relaxed',
                    probe.tone === 'ok' ? 'text-muted' : probe.tone === 'warn' ? 'text-[var(--warn)]' : 'text-[var(--red)]',
                  )}>
                    {probe.text}
                  </p>
                )}
              </div>
            </SetRow>
            </details>
            {/* 操作条固定在可视区底部（R-WB-194）：展开高级也不会把「保存」滚出屏幕 */}
            <div className="sticky bottom-0 z-10 flex flex-wrap items-center gap-2 border-t border-line-soft bg-panel px-[18px] py-3" data-form-actions>
              <button type="button" className="btn btn-pri" onClick={() => void save()} disabled={busy !== null || !form.baseUrl.trim() || !form.modelName.trim() || !!tokenError || !!timeoutToken.error}>
                {busy === 'save' ? '保存中…' : '保存'}
              </button>
              <button type="button" className="btn" onClick={() => void runTest()} disabled={busy !== null || !form.baseUrl.trim()} data-test-connection-bar>
                {busy === 'test' ? '测试中…' : '测试连接'}
              </button>
              <button type="button" className="btn" onClick={() => { setForm(null); setTest(null); setTested(null); setProbe(null); setModels([]) }} disabled={busy !== null}>取消</button>
              {notice && <span className="text-[11.5px] text-muted">{notice}</span>}
            </div>
          </SetCard>
        )}

        <SetCard title="说明">
          <div className="flex flex-col gap-2 px-[18px] pt-1 pb-4 text-[12.5px] leading-relaxed text-muted">
            <p><b className="font-medium text-fg">Key 存在哪</b>：明文存在本机数据目录的 SQLite 里（沿用上游写法），界面只显示头尾各四位。换机器就等于换一份数据。</p>
            <p>测试连接会检查模型列表接口，探测会读取模型上限信息。新 AI 执行器接入后才能验证对话。</p>
          </div>
        </SetCard>
      </div>
    </div>
  )
}
