import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {asOfNote, codeWithMarket, intOrNull, normalizeAsOf, normalizeAsOfWithReason, normalizeCode, num, UNITS_BASE, UNIT_VOCABULARY} from './contract.ts'
import * as contract from './contract.ts'

// 运行：node --experimental-strip-types src/lib/contract.test.mjs
// G1（工作台口径契约 §4）：Go 与 Node 读同一批样例 后端仓 `src/marketdata/contracts/vectors/*.json`，逐条断言。
// 样例归 Router，发现样例错先在回执里给反例，不在这里改期望、也不改样例文件。

const VECTORS = new URL('../../../../marketdata/contracts/vectors/', import.meta.url)
const load = name => JSON.parse(readFileSync(new URL(name, VECTORS), 'utf8'))

let n = 0
const eq = (actual, expected, msg) => { assert.deepEqual(actual, expected, msg); n += 1 }

// ① C01 时点：每条都跑；ref / date 是样例给的提示，没有就不带
{
  const {cases} = load('asof.json')
  assert.ok(Array.isArray(cases) && cases.length > 0, 'asof.json 要有 cases')
  for (const c of cases) {
    const hint = {}
    if (c.date !== undefined) hint.date = c.date
    if (c.ref !== undefined) hint.ref = c.ref
    const got = normalizeAsOf(c.raw, hint)
    eq(got, c.want ?? null, `C01 ${JSON.stringify(c.raw)} hint=${JSON.stringify(hint)}${c.note ? ' · ' + c.note : ''}`)
  }
  // ref 也接受 Date（调用方拿本机取数时刻时常给 Date）：与字符串等价
  eq(normalizeAsOf('11-09 16:12:03', {ref: new Date(2026, 10, 10, 9, 0, 0)}), '2026-11-09 16:12:03', 'C01 ref 传 Date 与字符串等价')
}

// ② C02 证券代码
{
  const {cases} = load('code.json')
  assert.ok(Array.isArray(cases) && cases.length > 0, 'code.json 要有 cases')
  for (const c of cases) {
    eq(normalizeCode(c.raw), c.want ?? null, `C02 ${JSON.stringify(c.raw)}${c.note ? ' · ' + c.note : ''}`)
  }
}

// ③ C03 数值
{
  const {cases} = load('num.json')
  assert.ok(Array.isArray(cases) && cases.length > 0, 'num.json 要有 cases')
  for (const c of cases) {
    eq(num(c.raw), c.want ?? null, `C03 ${JSON.stringify(c.raw)}`)
  }
}

// ④ C04 单位表：TS 词表与 base 必须与共用样例逐键一致（Go 侧同表）
{
  const v = load('units.json')
  eq([...UNIT_VOCABULARY], v.vocabulary, 'C04 词表与 vectors/units.json 一致')
  eq({...UNITS_BASE}, v.base, 'C04 base 字段表与 vectors/units.json 一致')
}

// ⑤ C01 带原因入口：四种原因各一条；认得出时 reason 为 null
{
  const reason = (raw, hint) => normalizeAsOfWithReason(raw, hint).reason
  const value = (raw, hint) => normalizeAsOfWithReason(raw, hint).asOf
  eq(reason('收盘', {}), '格式不认识', 'C01 原因：中文')
  eq(reason('2026-13-40', {}), '格式不认识', 'C01 原因：非法日期')
  // 空串与占位符是「源没给」，不是「认不出」：asOf 与 reason 都是 null，调用方不写 note
  for (const empty of ['', null, undefined, '-', '--', '—', '   ']) {
    eq(value(empty, {}), null, `C01 源没给 ${JSON.stringify(empty)}：asOf 为 null`)
    eq(reason(empty, {}), null, `C01 源没给 ${JSON.stringify(empty)}：reason 也为 null`)
  }
  eq(reason('15:00:05', {}), '只有时刻，源没给日期', 'C01 原因：只有时刻')
  eq(reason('11-06 15:00:00', {}), '只有月日，没有锚点推年份', 'C01 原因：只有月日')
  eq(reason('01-02 09:00:00', {date: '2026-12-31'}), '月日与锚点对不上', 'C01 原因：31 天窗')
  eq(reason('2026-11-10 09:00:00', {}), null, 'C01 认得出时 reason 为 null')
  eq(value('15:00:05', {date: '20261106'}), '2026-11-06 15:00:05', 'C01 带原因入口与 normalizeAsOf 同值')
  // 带原因入口与 normalizeAsOf 的每个样例同结论（24 例 + 后面 Router 补的）：不另写一套判断
  for (const c of load('asof.json').cases) {
    const hint = {}
    if (c.date !== undefined) hint.date = c.date
    if (c.ref !== undefined) hint.ref = c.ref
    const r = normalizeAsOfWithReason(c.raw, hint)
    eq(r.asOf, normalizeAsOf(c.raw, hint), `C01 两条入口同值 ${JSON.stringify(c.raw)}`)
  }
}

// ⑥ note 片段：契约写法，调用方用「；」接在已有说明后面
{
  eq(asOfNote('20261106', '格式不认识'), 'as_of 未识别：20261106（格式不认识）', 'note 片段格式')
  eq(asOfNote('  15:00:05  ', '只有时刻，源没给日期'), 'as_of 未识别：15:00:05（只有时刻，源没给日期）', 'note 片段去掉首尾空白')
  eq(asOfNote(null, '格式不认识'), 'as_of 未识别：（格式不认识）', 'note 片段对 null 原串')
  const note = ['源没给交易日', asOfNote('01-02 09:00:00', '月日与锚点对不上')].join('；')
  eq(note, '源没给交易日；as_of 未识别：01-02 09:00:00（月日与锚点对不上）', '已有说明时「；」接在后面')
}

// ⑦ C02 另一种入口：裸 6 位补市场前缀；C03 取整入口
{
  eq(codeWithMarket('600519'), 'sh600519', 'codeWithMarket 6→sh')
  eq(codeWithMarket('000001'), 'sz000001', 'codeWithMarket 0→sz')
  eq(codeWithMarket('300750'), 'sz300750', 'codeWithMarket 3→sz')
  eq(codeWithMarket('830799'), 'bj830799', 'codeWithMarket 8→bj')
  eq(codeWithMarket('920001'), 'bj920001', 'codeWithMarket 92→bj（号段表为准）')
  eq(codeWithMarket('900901'), 'sh900901', 'codeWithMarket 900→sh（B 股，不按 9 一律北交所）')
  eq(codeWithMarket('sh600519'), 'sh600519', 'codeWithMarket 已带前缀原样')
  eq(codeWithMarket(''), '', 'codeWithMarket 空串')
  eq(codeWithMarket('510300'), 'sh510300', 'codeWithMarket 5 开头 ETF 在沪市')
  eq(codeWithMarket('100001'), '100001', 'codeWithMarket 号段表不认识时原样，不硬猜')
  eq(intOrNull(3.9), 3, 'intOrNull 向零取整')
  eq(intOrNull(-3.9), -3, 'intOrNull 负数向零取整')
  eq(intOrNull('12'), 12, 'intOrNull 完整数字串')
  eq(intOrNull(''), null, 'intOrNull 空串未知')
  eq(intOrNull('12.5%'), null, 'intOrNull 带 % 未知')
  eq(intOrNull(0), 0, 'intOrNull 真实 0')
}

// ⑧ 跨市场代码格式：与 Go contract/code_formats.go 逐条读同一份向量，不另写期望
{
  const vectors = load('code_formats.json')
  const checks = [
    ['NormalizeQuoteCode', contract.normalizeQuoteCode, null],
    ['NormalizeQuoteInput', contract.normalizeQuoteInput, ''],
    ['EastmoneySecID', contract.eastmoneySecid, ''],
    ['BoardForCode', contract.boardForCode, ''],
  ]
  for (const [name, fn, empty] of checks) {
    eq(typeof fn, 'function', `${name} 必须由 contract.ts 导出`)
    assert.ok(Array.isArray(vectors[name]) && vectors[name].length > 0, `${name} 要有向量`)
    for (const c of vectors[name]) {
      eq(fn(c.raw), c.want ?? empty, `${name} ${JSON.stringify(c.raw)}${c.note ? ' · ' + c.note : ''}`)
    }
  }
  eq(contract.normalizeQuoteCode('USB.US'), 'gb_usb', '以 US 开头的美股 .US 后缀优先于 us 前缀')
  eq(contract.normalizeQuoteCode('USMV.US'), 'gb_usmv', 'USMV.US 正确归一为 gb_usmv')
  eq(contract.normalizeQuoteInput('USB.US'), 'gb_usb', 'NormalizeQuoteInput USB.US -> gb_usb')
}

console.log(`PASS contract: ${n} 条断言全部通过`)
