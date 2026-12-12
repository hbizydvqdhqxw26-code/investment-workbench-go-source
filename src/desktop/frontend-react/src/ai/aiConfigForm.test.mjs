import assert from 'node:assert/strict'
import {
  MAX_TIMEOUT_SEC,
  applyProbe,
  chatErrorText,
  formFromView,
  formHints,
  formatTokens,
  isKeylessLocalUrl,
  modelCheckOf,
  modelMismatchOf,
  parseTimeoutInput,
  parseTokenInput,
  probeResultOf,
  savedConfigLine,
  saveInputOf,
} from './aiConfigForm.ts'

// 运行：node --experimental-strip-types src/ai/aiConfigForm.test.mjs
// 不依赖 React / Go：验表单回填、保存载荷、探测填表、已保存配置文案。

const view = {
  id: 7,
  name: '主力模型',
  baseUrl: 'https://api.deepseek.com/v1',
  modelName: 'deepseek-chat',
  apiKeyMask: 'sk-1…abcd',
  hasKey: true,
  temperature: 0.7,
  maxTokens: 4096,
  timeOut: 120,
  thinking: true,
  contextWindow: 128000,
}

// 1. 表单初值来自 View：所有会被保存改写的字段都要带回
const form = formFromView(view)
assert.deepEqual(form, {
  id: 7,
  name: '主力模型',
  baseUrl: 'https://api.deepseek.com/v1',
  modelName: 'deepseek-chat',
  apiKey: '',
  temperature: 0.7,
  maxTokens: 4096,
  timeOut: 120,
  thinking: true,
  contextWindow: 128000,
})
assert.equal(form.apiKey, '', '编辑时 Key 留空＝沿用已存 Key')

// 2. 旧宿主没有 contextWindow：不带这个键，保存时 Go 侧 nil＝保留原值
const oldView = {...view}
delete oldView.contextWindow
const oldForm = formFromView(oldView)
assert.equal('contextWindow' in oldForm, false, '旧宿主没给字段时不能带 contextWindow')
assert.equal('contextWindow' in saveInputOf(oldForm), false, '保存载荷也不能补 0')
assert.equal(oldForm.thinking, true, 'thinking 必须带回（Go 无条件写入）')

// 3. 保存携带 contextWindow：0＝自动；具体值＝按该值写
assert.equal(saveInputOf({...form, contextWindow: 0}).contextWindow, 0)
assert.equal(saveInputOf({...form, contextWindow: 128000}).contextWindow, 128000)
assert.equal(saveInputOf({...form, contextWindow: -5}).contextWindow, 0, '负值按自动处理')
assert.equal(saveInputOf({...form, contextWindow: 127999.6}).contextWindow, 128000, '保存前取整')
assert.equal(saveInputOf({...form, name: '  '}).name, 'deepseek-chat', '名称留空回落到模型名')

// 4. 探测只填查到的字段，0 不覆盖已填值
const info = {modelName: 'deepseek-chat', maxTokens: 8192, contextWindow: 1000000, source: 'builtin'}
const both = applyProbe({...form, contextWindow: 0, maxTokens: 0}, info)
assert.equal(both.form.contextWindow, 1000000)
assert.equal(both.form.maxTokens, 8192)
assert.equal(both.filledContextWindow, true)
assert.equal(both.filledMaxTokens, true)

const partial = applyProbe({...form, contextWindow: 123456, maxTokens: 4096}, {...info, maxTokens: 0})
assert.equal(partial.form.contextWindow, 1000000)
assert.equal(partial.form.maxTokens, 4096, '没查到的字段不能把用户已填值冲成 0')
assert.equal(partial.filledMaxTokens, false)

const none = applyProbe({...form, contextWindow: 0, maxTokens: 0}, {...info, contextWindow: 0, maxTokens: 0})
assert.equal(none.filledContextWindow, false)
assert.equal(none.filledMaxTokens, false)
assert.equal(none.form.contextWindow, 0)
assert.equal(none.form.maxTokens, 0)

// 5. 探测结果文案：来源、补齐提示、没查到都要说清
assert.match(probeResultOf(info, both).text, /上下文 1,000,000、输出上限 8,192（内置表）/)
assert.match(probeResultOf(info, both).text, /保存后更新配置/)
assert.match(probeResultOf({...info, source: 'api'}, both).text, /接口返回/)
assert.match(probeResultOf(info, partial).text, /输出上限没查到，可手填/)
assert.equal(probeResultOf(info, none).tone, 'warn')
assert.match(probeResultOf(info, none).text, /接口没有返回，内置表里也没有。请手填/)

// 6. 表单与列表只展示配置，不把保存值或缺省值冒充实际执行参数。
const autoSaved = {...view, contextWindow: 0}
const autoHints = formHints(formFromView(autoSaved), autoSaved)
assert.equal(autoHints.context, '未指定上下文窗口。')
assert.equal(autoHints.output, '配置输出上限 4,096；保存后更新配置。')
assert.equal(formHints({...form, contextWindow: 64000}, view).context, '配置上下文 64,000；保存后更新配置。')
assert.equal(formHints({...form, maxTokens: 0}, view).output, '已存输出上限 4,096；0 不会清除已设值，要改请填 >0 的数。')
assert.match(formHints(oldForm, oldView).context, /当前宿主没有返回已存值；这次保存不会改动它/)
const newHints = formHints({name: '', baseUrl: '', modelName: '', contextWindow: 0})
assert.equal(newHints.context, '未指定上下文窗口。')
assert.equal(newHints.output, '未指定输出上限。')
assert.deepEqual(formHints(null), {context: '', output: '', timeout: ''})

// 7. 旧宿主遗留的 effective 字段也不能覆盖当前保存值。
assert.equal(savedConfigLine(view), '已保存：上下文 128,000 · 输出 4,096')
assert.equal(savedConfigLine({...view, maxTokens: 0}), '已保存：上下文 128,000')
assert.equal(savedConfigLine({...view, contextWindow: 0, maxTokens: 0}), null)
assert.equal(savedConfigLine({...view, effectiveContextWindow: 1, effectiveMaxTokens: 1}), '已保存：上下文 128,000 · 输出 4,096')

// 8. token 数字格式
assert.equal(formatTokens(1000000), '1,000,000')
assert.equal(formatTokens(8192), '8,192')

// 9. token 输入：整段校验，不再静默改写（-500 / 1e6 / 12.8 / abc）
assert.deepEqual(parseTokenInput(''), {value: 0, error: null}, '空＝自动')
assert.deepEqual(parseTokenInput('   '), {value: 0, error: null}, '全空白＝自动')
assert.deepEqual(parseTokenInput('0'), {value: 0, error: null}, '0＝自动')
assert.deepEqual(parseTokenInput('128000'), {value: 128000, error: null})
assert.deepEqual(parseTokenInput('000128000'), {value: 128000, error: null}, '前导 0 不改变数值')
assert.deepEqual(parseTokenInput('999999999'), {value: 999999999, error: null}, '9 位上限内')
for (const raw of ['-500', '1e6', '12.8', 'abc', '+5', '１２８']) {
  const got = parseTokenInput(raw)
  assert.equal(got.error !== null, true, `${raw} 必须被拒绝`)
  assert.match(got.error, /只接受非负整数/, `${raw} 的提示要说明只接受非负整数`)
}
assert.match(parseTokenInput('1234567890').error, /最多 9 位/, '超 9 位拒绝而不是截断')

// 保存载荷不落负数/小数：负值按 0（不覆盖），小数取整；0 的语义不变
assert.equal(saveInputOf({...form, maxTokens: -5}).maxTokens, 0, '输出上限负值按 0')
assert.equal(saveInputOf({...form, maxTokens: 12.8}).maxTokens, 13, '输出上限小数取整')
assert.equal(saveInputOf({...form, maxTokens: 0}).maxTokens, 0, '0 照传，Go 侧不清已存值')

// 已存的旧分层字段不会随当前连接表单改写。
const oldLayerFields = {refsMode: 'pointer', commandsMode: 'onDemand', contextTier: 'extreme'}
const saved = saveInputOf(formFromView({...view, ...oldLayerFields}))
for (const key of Object.keys(oldLayerFields)) {
  assert.equal(key in saved, false, key + ' 交给宿主保留')
}

// 11. 本地 Ollama 免密钥（R-WB-190）：只认地址里的 11434 / ollama，其余按远程处理
assert.equal(isKeylessLocalUrl('http://127.0.0.1:11434'), true, '127.0.0.1:11434 认作本地')
assert.equal(isKeylessLocalUrl('http://localhost:11434/v1'), true, 'localhost:11434/v1 认作本地')
assert.equal(isKeylessLocalUrl('HTTP://OLLAMA.LOCAL:8080/v1'), true, '含 ollama、忽略大小写')
assert.equal(isKeylessLocalUrl('  http://127.0.0.1:11434/v1  '), true, '首尾空白不影响')
assert.equal(isKeylessLocalUrl('https://api.deepseek.com/v1'), false, '远程地址要密钥')
assert.equal(isKeylessLocalUrl('https://ollama-proxy.example.com/v1'), true, '规则就是含 ollama 即本地（卡面口径）')
assert.equal(isKeylessLocalUrl(''), false, '空地址不算本地')
assert.equal(isKeylessLocalUrl(undefined), false, '缺字段不算本地')

// 12. 思考模式随保存载荷原样传递（Go 对 thinking 是无条件写入）
assert.equal(saveInputOf({...form, thinking: true}).thinking, true, '开：传到 Go')
assert.equal(saveInputOf({...form, thinking: false}).thinking, false, '关：同样要传，不能省略')
assert.equal(saveInputOf({...form, thinking: undefined}).thinking, undefined, '未拿到过字段时不补值（旧宿主）')
assert.equal(formFromView({...view, thinking: false}).thinking, false, '回填按已存值，不默认开')

// 13. 400 人话化与模型名对账（R-WB-194）：从服务端原文里认出「模型名不支持」，给出可用列表
{
  const deepseek = 'HTTP 400: {"error":{"message":"The supported API model names are deepseek-flash, deepseek-v4-pro, but you passed ds","type":"invalid_request_error"}}'
  const mm = modelMismatchOf(deepseek)
  assert.equal(mm?.current, 'ds', '当前填的名字')
  assert.deepEqual(mm?.supported, ['deepseek-flash', 'deepseek-v4-pro'], '接口支持的模型列表')

  const openai = modelMismatchOf('HTTP 400: {"error":{"message":"The model `gpt-5` does not exist or you do not have access to it.","type":"invalid_request_error"}}')
  assert.equal(openai?.current, 'gpt-5', 'OpenAI 写法的当前模型名')
  assert.deepEqual(openai?.supported, [], '没给列表就是空数组，不编')

  const anthropic = modelMismatchOf('HTTP 404: {"type":"error","error":{"type":"not_found_error","message":"model: claude-3-5-sonnet-20990101"}}')
  assert.equal(anthropic?.current, 'claude-3-5-sonnet-20990101', 'Anthropic 写法的当前模型名')

  assert.equal(modelMismatchOf('HTTP 401 Unauthorized: invalid api key'), null, '不是模型错误就不认')
  assert.equal(modelMismatchOf(''), null, '空原文不认')

  const withList = chatErrorText(deepseek)
  assert.ok(withList.text.includes('模型名对不上'), '有列表：先说模型名对不上')
  assert.ok(withList.text.includes('deepseek-flash') && withList.text.includes('deepseek-v4-pro'), '把接口支持的模型列出来')
  assert.ok(withList.text.includes('「ds」'), '写明当前填的是什么')
  assert.deepEqual(withList.fix, {current: 'ds', supported: ['deepseek-flash', 'deepseek-v4-pro']}, '带回一键修正的数据')

  const noList = chatErrorText('HTTP 404: {"error":{"type":"not_found_error","message":"model: nope"}}')
  assert.ok(noList.text.includes('接口不认'), '没列表：说接口不认这个模型')
  assert.equal(noList.fix, null, '没有可用列表时不给一键修正')

  const other400 = chatErrorText('HTTP 400: {"error":{"type":"invalid_request_error","message":"max_tokens is too large"}}')
  assert.ok(other400.text.startsWith('接口拒绝了这次请求'), '其它 400 加中文前缀')
  assert.ok(other400.text.includes('max_tokens is too large'), '原始 message 保留')

  assert.equal(chatErrorText('网络超时').text, '请求失败：网络超时', '普通错误也加一句中文前缀')
  assert.equal(chatErrorText('').text, '请求失败：后端没有给出原因。', '空原因照实说')
}

// 14. 保存前的模型名对账：测过且列表里有才算验证；不在列表只提示不硬拦
{
  assert.equal(modelCheckOf('deepseek-chat', ['deepseek-chat'], false).state, 'untested', '没测过＝未验证')
  assert.equal(modelCheckOf('deepseek-chat', ['deepseek-chat'], false).first, null, '没测过就没有可改的目标')

  const ok = modelCheckOf('deepseek-chat', ['deepseek-chat', 'deepseek-flash'], true)
  assert.equal(ok.state, 'verified', '列表里有它＝已核对')

  const bad = modelCheckOf('ds', ['deepseek-chat', 'deepseek-flash'], true)
  assert.equal(bad.state, 'mismatch', '列表里没有＝对不上')
  assert.equal(bad.first, 'deepseek-chat', '一键改成列表第一个')
  assert.ok(bad.hint.includes('deepseek-chat'), '提示里写出可改成的名字')

  assert.equal(modelCheckOf('x', [], true).state, 'unlisted', '测通了但接口没给列表＝未验证')
  assert.equal(modelCheckOf('', ['a'], true).state, 'mismatch', '空模型名也算对不上')
}

// 15. 请求超时（R-WB-253）：空/0＝默认 300 秒；只收正整数秒；越界给原因，不静默截断
assert.deepEqual(parseTimeoutInput(''), {value: 0, error: null}, '留空＝默认 300 秒')
assert.deepEqual(parseTimeoutInput('   '), {value: 0, error: null}, '全空白同留空')
assert.deepEqual(parseTimeoutInput('0'), {value: 0, error: null}, '0＝默认 300 秒')
assert.deepEqual(parseTimeoutInput('6000'), {value: 6000, error: null}, '库里已有的 6000 秒可读可写')
assert.deepEqual(parseTimeoutInput('000300'), {value: 300, error: null}, '前导 0 不改变数值')
assert.deepEqual(parseTimeoutInput(String(MAX_TIMEOUT_SEC)), {value: 86400, error: null}, '上限值本身接受')
for (const raw of ['-5', '3.5', '1e3', 'abc', '+60', '６００']) {
  const got = parseTimeoutInput(raw)
  assert.equal(got.error !== null, true, `${raw} 必须被拒绝`)
  assert.match(got.error, /只接受正整数秒/, `${raw} 的提示要说明只接受正整数秒`)
}
assert.match(parseTimeoutInput(String(MAX_TIMEOUT_SEC + 1)).error, /最多 86,400 秒/, '超一天拒绝而不是截断')
assert.match(parseTimeoutInput('999999999').error, /最多 86,400 秒/, '历史遗留的超大值也拒绝并说明')

// 保存载荷：整数落库，负值按 0（Go 侧不清已存值），没拿到过字段就不补
assert.equal(saveInputOf({...form, timeOut: 120}).timeOut, 120)
assert.equal(saveInputOf({...form, timeOut: 0}).timeOut, 0, '0 照传，Go 侧不会清除已存值')
assert.equal(saveInputOf({...form, timeOut: -5}).timeOut, 0)
assert.equal(saveInputOf({...form, timeOut: 12.7}).timeOut, 13)
const {timeOut: _omit, ...noTimeout} = form
assert.equal('timeOut' in saveInputOf(noTimeout), false, '没拿到过字段就不补值（旧宿主）')

// 提示：新连接写默认；已存正数时填 0 不能写成「默认」；改值写明保存后按新值
assert.equal(formHints({name: '', baseUrl: '', modelName: '', timeOut: 0}).timeout, '留空按默认 300 秒运行。')
assert.match(formHints({...form, timeOut: 0}, view).timeout, /^已存请求超时 120 秒；0 不会清除已设值/)
assert.equal(formHints({...form, timeOut: 120}, view).timeout, '手设 120 秒 · 当前实际 120 秒')
assert.match(formHints({...form, timeOut: 600}, view).timeout, /已保存配置当前 120 秒，保存后按新值运行/)
assert.equal(formHints({...form, timeOut: 600}).timeout, '手设 600 秒；保存后按该值运行。')
const {timeOut: _omit2, ...noTimeoutView} = form
assert.match(formHints(noTimeoutView, view).timeout, /当前宿主没有返回已存值/)

console.log('PASS aiConfigForm: 15 组断言全部通过')
