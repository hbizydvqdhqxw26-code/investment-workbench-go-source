import type {AiConfigInput, AiConfigView, AiModelInfo} from '../core/backend'

// AI 接入页的表单换算：从 View 回填、保存载荷、探测填表、已保存配置文案。
// 都是纯函数，单测不依赖 React 和宿主绑定（真机逻辑在 Go 侧）。

export interface ProbeFill {
  form: AiConfigInput
  filledContextWindow: boolean
  filledMaxTokens: boolean
}

export interface FormHints {
  context: string
  output: string
  timeout: string
}

/** 数字输入框的解析结果：error 非空时 value 不可用，本次不写表单。 */
export interface NumberInput {
  /** 空/0 = 按该字段的默认语义（token 是自动，请求超时是 300 秒） */
  value: number
  /** null = 接受；否则是给用户看的原因（不再静默吞字符） */
  error: string | null
}

/** 旧名：token 两框先用它，调用方仍按 TokenInput 读。 */
export type TokenInput = NumberInput

/** 严格整数解析的共同实现（R-WB-204：同一套判定只写一次）：
 *  整段必须全是 0-9，有一个别的字符就拒绝并给原因；空串/全空白按 0；
 *  超过该字段上限拒绝并说明，不静默截断。 */
function parseNumberInput(raw: string, rule: {max: number; charError: string; maxError: string}): NumberInput {
  const text = raw.trim()
  if (!text) return {value: 0, error: null}
  if (!/^[0-9]+$/.test(text)) return {value: 0, error: rule.charError}
  const digits = text.replace(/^0+(?=\d)/, '')
  const n = Number(digits)
  if (n > rule.max) return {value: 0, error: rule.maxError}
  return {value: n, error: null}
}

/** 手填 token 数：只接受非负整数。
 *
 *  以前 `replace(/\D/g, '')` 会把 -500 存成 500、1e6 存成 16、12.8 存成 128——
 *  用户看到的和存下去的不是同一个数。现在整段校验：有一个非 0-9 字符就拒绝并给原因，
 *  空串/全空白按 0（自动）。>9 位拒绝，不再静默截断。 */
export function parseTokenInput(raw: string): NumberInput {
  return parseNumberInput(raw, {
    max: 999999999,
    charError: '只接受非负整数（只能填数字 0-9，不接受负号、小数点、科学计数法或字母）。',
    maxError: '最多 9 位数字（上限 999,999,999）。',
  })
}

/** 单次模型请求超时的上限（自定）：一天。再长的秒数多半是把毫秒当秒之类填错了。 */
export const MAX_TIMEOUT_SEC = 86400

/** 请求超时（秒，R-WB-253）：空/0 = 默认 300 秒（Go 侧 TimeOut<=0 时按 300 运行）；
 *  只接受正整数秒；超过一天拒绝并说明，不静默截断。 */
export function parseTimeoutInput(raw: string): NumberInput {
  return parseNumberInput(raw, {
    max: MAX_TIMEOUT_SEC,
    charError: '只接受正整数秒（只能填数字 0-9，不接受负号、小数点、科学计数法或字母）。',
    maxError: `单次请求超时最多 ${MAX_TIMEOUT_SEC.toLocaleString('zh-CN')} 秒（24 小时）；再长多半是填错了。`,
  })
}

export interface ProbeResult {
  tone: 'ok' | 'warn'
  text: string
}

const SOURCE_LABEL: Record<string, string> = {api: '接口返回', builtin: '内置表'}

export function formatTokens(n: number): string {
  return Math.max(0, Math.round(n)).toLocaleString('zh-CN')
}

/** 打开编辑：把 View 里所有会被保存改写的字段带回表单。
 *
 *  `contextWindow` 只在 View 真的给了这个字段时才带：旧宿主没有它，带 0 会把库里
 *  用户手设的窗口清成自动（Go 里 0 是「自动」，不是「保留」）。
 *  `thinking` 必须带：Go 的 SaveAiConfig 对它是无条件写入，不带就会被清成 false。 */
export function formFromView(cfg: AiConfigView): AiConfigInput {
  const form: AiConfigInput = {
    id: cfg.id,
    name: cfg.name,
    baseUrl: cfg.baseUrl,
    modelName: cfg.modelName,
    apiKey: '',
    temperature: cfg.temperature,
    maxTokens: cfg.maxTokens,
    timeOut: cfg.timeOut,
    thinking: cfg.thinking,
  }
  if (typeof cfg.contextWindow === 'number') form.contextWindow = cfg.contextWindow
  return form
}

/** 保存载荷：名称留空时回落到模型名；contextWindow 按表单传（0＝自动）。
 *  字段从没拿到过（旧宿主）就不传，Go 侧 nil 表示保留原值。 */
export function saveInputOf(form: AiConfigInput): AiConfigInput {
  const out: AiConfigInput = {...form, name: form.name.trim() || form.modelName.trim()}
  if (typeof form.contextWindow === 'number') {
    out.contextWindow = Math.max(0, Math.round(form.contextWindow))
  }
  // 输出上限同样不落负数：0 仍表示「不覆盖已存值」，>0 才生效（Go 侧语义不变）。
  if (typeof form.maxTokens === 'number') {
    out.maxTokens = Math.max(0, Math.round(form.maxTokens))
  }
  // 请求超时同理（Go 的 ai_config_view.go:199 只在 >0 时覆盖）；输入框已拒绝非法值，
  // 这里只是让任何来源的表单都按整数落库。
  if (typeof form.timeOut === 'number') {
    out.timeOut = Math.max(0, Math.round(form.timeOut))
  }
  return out
}

/** 探测结果只填「查到了」的字段；0 表示没查到，不拿它覆盖用户已填的值。 */
export function applyProbe(form: AiConfigInput, info: AiModelInfo): ProbeFill {
  const next = {...form}
  let filledContextWindow = false
  let filledMaxTokens = false
  if (info.contextWindow > 0) {
    next.contextWindow = info.contextWindow
    filledContextWindow = true
  }
  if (info.maxTokens > 0) {
    next.maxTokens = info.maxTokens
    filledMaxTokens = true
  }
  return {form: next, filledContextWindow, filledMaxTokens}
}

/** 探测结果怎么说：查到几个填几个；一个都没查到就说清是接口和内置表都没有。 */
export function probeResultOf(info: AiModelInfo, fill: ProbeFill): ProbeResult {
  const source = SOURCE_LABEL[info.source] ?? '来源未注明'
  const found: string[] = []
  if (fill.filledContextWindow) found.push(`上下文 ${formatTokens(info.contextWindow)}`)
  if (fill.filledMaxTokens) found.push(`输出上限 ${formatTokens(info.maxTokens)}`)
  if (found.length === 2) {
    return {tone: 'ok', text: `探测到${found.join('、')}（${source}），已填入表单；保存后更新配置。`}
  }
  if (found.length === 1) {
    const missing = fill.filledContextWindow ? '输出上限' : '上下文窗口'
    return {tone: 'ok', text: `只探测到${found[0]}（${source}），${missing}没查到，可手填；填进去的值保存后更新配置。`}
  }
  return {
    tone: 'warn',
    text: `没查到「${info.modelName || '这个模型'}」的上下文窗口和输出上限：接口没有返回，内置表里也没有。请手填。`,
  }
}

/** 表单说明只描述已保存配置，不推断模型执行时的有效参数。 */
export function formHints(form: AiConfigInput | null, saved?: AiConfigView): FormHints {
  if (!form) return {context: '', output: '', timeout: ''}
  return {
    context: contextHint(form),
    output: outputHint(form, saved),
    timeout: timeoutHint(form, saved),
  }
}

function contextHint(form: AiConfigInput): string {
  const raw = form.contextWindow
  if (raw === undefined) return '当前宿主没有返回已存值；这次保存不会改动它。'
  return raw <= 0 ? '未指定上下文窗口。' : `配置上下文 ${formatTokens(raw)}；保存后更新配置。`
}

function outputHint(form: AiConfigInput, saved: AiConfigView | undefined): string {
  const raw = form.maxTokens ?? 0
  if (raw <= 0) {
    // Go 保存时仅用正数覆盖；0 不会清除既有值。
    if (saved && saved.maxTokens > 0) {
      return `已存输出上限 ${formatTokens(saved.maxTokens)}；0 不会清除已设值，要改请填 >0 的数。`
    }
    return '未指定输出上限。'
  }
  return `配置输出上限 ${formatTokens(raw)}；保存后更新配置。`
}

/** 请求超时那一行（R-WB-253）：Go 在保存时同样「>0 才覆盖」（ai_config_view.go:199），
 *  已存正数时填 0 不会把它清回 300，所以不能写成「自动」。
 *  「只管单次模型请求」这句写在高级区分组说明里，这里只报当前值与保存后会发生什么。 */
function timeoutHint(form: AiConfigInput, saved: AiConfigView | undefined): string {
  const raw = form.timeOut
  if (raw === undefined) return '当前宿主没有返回已存值；这次保存不会改动它（旧 exe）。'
  if (raw <= 0) {
    if (saved && saved.timeOut > 0) {
      return `已存请求超时 ${saved.timeOut} 秒；0 不会清除已设值，要改请填 >0 的数。`
    }
    return '留空按默认 300 秒运行。'
  }
  if (saved && saved.timeOut > 0) {
    if (saved.timeOut === raw) return `手设 ${raw} 秒 · 当前实际 ${raw} 秒`
    return `手设 ${raw} 秒；已保存配置当前 ${saved.timeOut} 秒，保存后按新值运行。`
  }
  return `手设 ${raw} 秒；保存后按该值运行。`
}

/** 本地 Ollama 免密钥（R-WB-190）：Go 的 chat_model_factory 对 providerOllama 免填 Key。
 *  前端按地址认本地：含 `11434`（默认端口）或 `ollama`（忽略大小写）。
 *  只认这两个标记，地址不含它们就按远程处理——不按 127.0.0.1 / localhost 猜，本地其它服务仍要密钥。 */
export function isKeylessLocalUrl(baseUrl: string): boolean {
  const url = String(baseUrl ?? '').trim().toLowerCase()
  return url.includes('11434') || url.includes('ollama')
}

/** 连接列表仅展示已保存的配置值。 */
export function savedConfigLine(cfg: AiConfigView): string | null {
  const parts: string[] = []
  if (typeof cfg.contextWindow === 'number' && cfg.contextWindow > 0) {
    parts.push(`上下文 ${formatTokens(cfg.contextWindow)}`)
  }
  if (cfg.maxTokens > 0) parts.push(`输出 ${formatTokens(cfg.maxTokens)}`)
  return parts.length ? `已保存：${parts.join(' · ')}` : null
}

// —— 模型名与接口返回的对账（R-WB-194）——
// 测试连接已经拿到接口支持的模型列表，保存前和对话失败时都用这份列表说话，
// 不再让服务端 JSON 原文直接糊到用户脸上。

/** 接口不认这个模型名：当前填的是什么、接口支持哪些（可能没给列表）。 */
export interface ModelMismatch {
  current: string
  supported: string[]
}

function cleanModelName(v: string): string {
  return String(v ?? '').trim().replace(/^[`"'\s]+|[`"'\s.,;]+$/g, '')
}

/** 从 400 原文里认出「模型名不支持」。认不出（不是这类错误）返回 null，调用方原样保留 message。
 *
 *  覆盖三种常见写法：
 *  - OpenAI 兼容网关（DeepSeek / vLLM 等）：`The supported API model names are a, b, but you passed c`
 *  - OpenAI：`The model \`x\` does not exist or you do not have access to it.`
 *  - Anthropic：`{"type":"error","error":{"type":"not_found_error","message":"model: x"}}`
 */
export function modelMismatchOf(raw: string): ModelMismatch | null {
  const text = String(raw ?? '')
  if (!text.trim()) return null
  const listed = /supported API model names are\s+([^"]+?),\s*but you passed\s+([^\s",}\\]+)/i.exec(text)
  if (listed) {
    const supported = listed[1].split(',').map(cleanModelName).filter(Boolean)
    const current = cleanModelName(listed[2])
    if (current) return {current, supported}
  }
  const openai = /(?:the model|model)\s+[`"']([^`"']+)[`"']\s+(?:does not exist|not found)/i.exec(text)
  if (openai) return {current: cleanModelName(openai[1]), supported: []}
  const anthropic = /not_found_error[^}]*?"message"\s*:\s*"model:\s*([^"\\]+)"/i.exec(text)
    ?? /"message"\s*:\s*"model:\s*([^"\\]+)"/i.exec(text)
  if (anthropic) return {current: cleanModelName(anthropic[1]), supported: []}
  return null
}

/** 对话失败怎么说：模型名对不上就给出「支持 A、B，当前是 C」并带回修数据；其余错误保留原文加中文前缀。 */
export function chatErrorText(raw: string): {text: string; fix: ModelMismatch | null} {
  const text = String(raw ?? '').trim()
  if (!text) return {text: '请求失败：后端没有给出原因。', fix: null}
  const mismatch = modelMismatchOf(text)
  if (mismatch?.supported.length) {
    return {
      text: `模型名对不上：该接口支持 ${mismatch.supported.join('、')}；当前填的是「${mismatch.current}」。\n下面可以一键把侧栏连接改成 ${mismatch.supported[0]}，再重发这一句。`,
      fix: mismatch,
    }
  }
  if (mismatch) {
    return {
      text: `模型名对不上：「${mismatch.current}」这个模型接口不认。到「AI 接入」页点一次测试连接，从返回的模型里挑一个再发。`,
      fix: null,
    }
  }
  if (/invalid_request_error/i.test(text)) {
    return {text: `接口拒绝了这次请求（invalid_request_error）：${text}`, fix: null}
  }
  return {text: `请求失败：${text}`, fix: null}
}

/** 保存前模型名对账：测过的列表里有它才算验证过；不在列表里只提示、不硬拦（自建网关常不列 /models）。 */
export interface ModelCheck {
  state: 'untested' | 'verified' | 'mismatch' | 'unlisted'
  hint: string
  /** 一键改成列表里的第一个；没有列表时是 null */
  first: string | null
}

export function modelCheckOf(modelName: string, testedModels: string[], tested: boolean): ModelCheck {
  const name = String(modelName ?? '').trim()
  if (!tested) {
    return {state: 'untested', hint: '未验证：还没测过这条连接。模型名不对的话会等到对话时才报出来。', first: null}
  }
  if (!testedModels.length) {
    return {state: 'unlisted', hint: '测试通了，但接口没有返回模型列表：模型名未验证。', first: null}
  }
  const first = testedModels[0]
  if (testedModels.includes(name)) {
    return {state: 'verified', hint: `已核对：测试返回的 ${testedModels.length} 个模型里包含它。`, first}
  }
  return {
    state: 'mismatch',
    hint: `「${name || '（空）'}」不在测试返回的 ${testedModels.length} 个模型里。自建网关可能不列在 /models 里，仍可保存；要稳妥就改成 ${first}。`,
    first,
  }
}
