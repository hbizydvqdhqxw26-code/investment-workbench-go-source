// G2（前端半）：遍历 panels/index.ts 登记的全部 PanelDef，用 mockBackend 取一次数据，
// 把 toPacket(snapshot()) 交给 contracts/packet.schema.json 校验，并按 C01/C02/C04/C06 查语义。
// 棘轮基线 tools/contract_packet_baseline.json 只许变短（规则同 Go 的 contracts/baseline/go.json）。
//
// 为什么跑在预览页里：snapshot() 读的是 core/feed 的取数结果，而 feed 条目由挂载的 View（useFeed）
// 建立；纯 Node 里 import 投影拿不到任何数据。panels/index.ts 又引入 .tsx，node --experimental-strip-types
// 跑不了 JSX。所以用 tools/workbench_page.mjs 起预览页，在应用自己的注册表上枚举类型（不写名单），
// 逐个建容器取包——新增面板自动纳入。
//
// 用法（在后端仓 src/desktop/frontend-react 目录下，需要 ../contracts）：
//   node tools/contract_packet_check.mjs
//   node .../contract_packet_check.mjs --update      把当前违规记进基线（只允许删，不允许加需要 --allow-add）
//   node .../contract_packet_check.mjs --dump tmp/packets.json
//   node .../contract_packet_check.mjs --empty       空数据夹具：所有接口回「成功但为空」，
//                                                    断言每个包过 schema 且 status=empty（不可达的见 EMPTY_EXEMPT）
import {readFileSync, writeFileSync} from 'node:fs'
import {pathToFileURL} from 'node:url'
import {startSession} from '../../../../../tools/workbench_page.mjs'

const HERE = new URL('.', import.meta.url)
const SCHEMA = JSON.parse(readFileSync(new URL('../../../marketdata/contracts/packet.schema.json', import.meta.url), 'utf8'))
const UNITS = JSON.parse(readFileSync(new URL('../../../marketdata/contracts/vectors/units.json', import.meta.url), 'utf8'))
const BASE_FILE = new URL('./contract_packet_baseline.json', import.meta.url)

const argv = process.argv.slice(2)
const flagVal = k => { const i = argv.indexOf(k); return i >= 0 ? argv[i + 1] : null }
const UPDATE = argv.includes('--update')
const EMPTY = argv.includes('--empty')
const DUMP = flagVal('--dump')
const URL_BASE = flagVal('--url') || 'http://localhost:5180'

// 空数据夹具（卡 WB-FE-G3-ZERO-C11 验收 ③）：mockBackend 已有的 ?wb_*=empty 开关逐个打开
// （真机同义：源成功、目标集合为空，不是失败），没有开关的接口由下面的 emptyBackendInit 兜底回空。
const EMPTY_QS = EMPTY ? [
  'wb_breadth=empty', 'wb_breadth_hist=empty', 'wb_rank=empty', 'wb_board=empty',
  'wb_uplimit=empty', 'wb_news=empty', 'wb_lhb=empty', 'wb_fund=empty',
  'wb_review=empty', 'wb_notice=empty', 'wb_research=empty', 'wb_trades=empty',
  'wb_anomaly_hist=empty', 'wb_mt_anchors=empty',
].join('&') : ''

/** 空夹具兜底：把每个 mock 后端返回值里的**集合清空**（数组→[]、对象递归），
 *  让没有 ?wb_*=empty 开关的接口也回「成功但为空」的形状。
 *  数值与字符串保留：快照是否建好（quoted）、日期、状态、来源还要按原样走 C01/C05/C06；
 *  只清集合，不清度量值——「空」指目标集合为空，不是把真实数值改成 0 再让面板误判未知。 */
function emptyBackendInit() {
  const empty = v => {
    if (Array.isArray(v)) return []
    if (v === null || typeof v !== 'object') return v
    const out = {}
    for (const k of Object.keys(v)) out[k] = empty(v[k])
    return out
  }
  // 市场热度是「字符串数字」接口（market_degree "56" / shsz_balance "1.86万亿"）：叶子一律当没给（null），
  // 0 是真实值，不能在夹具里拿 0 冒充「没给」
  const nullLeaves = v => {
    if (Array.isArray(v)) return []
    if (v === null || typeof v !== 'object') return null
    const out = {}
    for (const k of Object.keys(v)) out[k] = nullLeaves(v[k])
    return out
  }
  const transform = (name, r) => {
    if (name === 'GetMarketEmotion') return nullLeaves(r)   // 热度对象在、每一项都没给
    const out = empty(r)
    // 盘口：报价在、五档全无（停牌/指数的真实形态），清掉五档报价与申报，让 hasDepth=false
    if (name === 'Greet' && out && typeof out === 'object') {
      for (const k of Object.keys(out)) if (/^[买卖][一二三四五](报价|申报)$/.test(k)) out[k] = ''
    }
    // Go 自己的包状态（如成分股 bk_constituents_api.go）：行集为空且原本 ok → empty
    if (out && typeof out === 'object' && typeof out.status === 'string'
        && Array.isArray(out.rows) && out.status === 'ok' && out.rows.length === 0) {
      out.status = 'empty'
    }
    return out
  }
  window.go = {
    main: {
      App: new Proxy({}, {
        get(_t, name) {
          if (typeof name !== 'string') return undefined
          return (...args) => import('/src/core/mockBackend.ts')
            .then(m => m.mockBackend[name](...args))
            .then(r => transform(name, r))
        },
      }),
    },
  }
}

/** 空夹具下允许不是 empty 的面板与原因（其余一律要求 empty）。
 *  ztPool 的 empty 分支已落 panels/pool/index.ts（当前池取到且 0 家），不再豁免。 */
const EMPTY_EXEMPT = new Map([
  ['breadth', '0 样本 = 全市场快照在建（R-WB-160 不拿 0 冒充真实值），没有「成功且为空」的可表达形态'],
])

// ---- JSON Schema 子集校验（只支持 packet.schema.json 实际用到的关键字；遇到没实现的直接报错，schema 变了要在这里补）----
const KNOWN = new Set(['$schema', '$id', 'title', 'description', 'type', 'required', 'additionalProperties', 'properties',
  'enum', 'const', 'pattern', 'minLength', 'oneOf', 'allOf', 'if', 'then', 'not', 'items'])

function typeOk(t, v) {
  if (Array.isArray(t)) return t.some(x => typeOk(x, v))
  switch (t) {
    case 'null': return v === null
    case 'string': return typeof v === 'string'
    case 'number': return typeof v === 'number' && Number.isFinite(v)
    case 'integer': return Number.isInteger(v)
    case 'boolean': return typeof v === 'boolean'
    case 'object': return v !== null && typeof v === 'object' && !Array.isArray(v)
    case 'array': return Array.isArray(v)
    default: throw new Error(`schema 里出现没实现的 type：${t}`)
  }
}

function validate(schema, value, path, out) {
  for (const k of Object.keys(schema)) if (!KNOWN.has(k) && !k.startsWith('x-')) throw new Error(`schema 关键字没实现：${k} @ ${path}`)
  if (schema.type !== undefined && !typeOk(schema.type, value)) {
    out.push({path, keyword: 'type', detail: JSON.stringify(schema.type)})
    return
  }
  if (schema.enum && !schema.enum.includes(value)) out.push({path, keyword: 'enum', detail: JSON.stringify(value)})
  if (schema.const !== undefined && value !== schema.const) out.push({path, keyword: 'const', detail: JSON.stringify(value)})
  if (schema.pattern && typeof value === 'string' && !new RegExp(schema.pattern).test(value)) {
    out.push({path, keyword: 'pattern', detail: JSON.stringify(value)})
  }
  if (schema.minLength && typeof value === 'string' && value.length < schema.minLength) {
    out.push({path, keyword: 'minLength', detail: JSON.stringify(value)})
  }
  if (schema.not && value !== undefined) {
    const tmp = []
    validate(schema.not, value, path, tmp)
    if (!tmp.length) out.push({path, keyword: 'not', detail: JSON.stringify(value)})
  }
  if (schema.properties && value !== null && typeof value === 'object' && !Array.isArray(value)) {
    for (const req of schema.required || []) {
      if (!(req in value)) out.push({path: path + '/' + req, keyword: 'required', detail: 'missing'})
    }
    for (const [k, v] of Object.entries(value)) {
      if (schema.properties[k]) validate(schema.properties[k], v, path + '/' + k, out)
      else if (schema.additionalProperties === false) out.push({path: path + '/' + k, keyword: 'additionalProperties', detail: JSON.stringify(v)?.slice(0, 40)})
      else if (schema.additionalProperties && typeof schema.additionalProperties === 'object') {
        validate(schema.additionalProperties, v, path + '/' + k, out)
      }
    }
  }
  if (schema.items && Array.isArray(value)) value.forEach((v, i) => validate(schema.items, v, `${path}/${i}`, out))
  if (schema.oneOf) {
    const hits = schema.oneOf.filter(s => { const t = []; validate(s, value, path, t); return t.length === 0 }).length
    if (hits !== 1) out.push({path, keyword: 'oneOf', detail: `${hits} 支命中：${JSON.stringify(value)}`})
  }
  if (schema.allOf) for (const s of schema.allOf) validate(s, value, path, out)
  if (schema.if) {
    const t = []
    validate(schema.if, value, path, t)
    if (!t.length && schema.then) validate(schema.then, value, path, out)
  }
}

// ---- 语义检查 ----
const normPath = p => p.replace(/\/\d+(?=\/|$)/g, '/[]')

// 「数组装代码」的键：codes / xxx_codes / code？按 C02，数组里同样是证券代码，逐项判。
const CODE_ARRAY_KEY = /(^|_)codes?$/i

function walkData(v, path, onCode) {
  // 数组带真实下标：普通字段的路径最后由 normPath 折成 []，codes 数组要留到下标
  if (Array.isArray(v)) { v.forEach((x, i) => walkData(x, `${path}/${i}`, onCode)); return }
  if (v && typeof v === 'object') {
    for (const [k, x] of Object.entries(v)) {
      if (typeof x === 'string' && /code|symbol/i.test(k)) onCode(`${path}/${k}`, k, x, false)
      else if (Array.isArray(x) && CODE_ARRAY_KEY.test(k)) {
        // 逐项回调，路径写到具体下标（/data/ladder/0/codes/0）；非字符串项（null 占位）不判
        x.forEach((el, i) => { if (typeof el === 'string') onCode(`${path}/${k}/${i}`, k, el, true) })
      }
      walkData(x, `${path}/${k}`, onCode)
    }
  }
}

/** 数值字段 → 需要 units 里的基本单位键（C04：金额元、成交量手、比率百分数）。 */
function numericKeys(v, out = new Set()) {
  if (Array.isArray(v)) { for (const x of v) numericKeys(x, out); return out }
  if (v && typeof v === 'object') {
    for (const [k, x] of Object.entries(v)) {
      if (typeof x === 'number' && Object.hasOwn(UNITS.base, k)) out.add(k)
      else numericKeys(x, out)
    }
  }
  return out
}

// ---- C02 代码形态（正向判据）。规则名仍是 code，基线键 ${panel}|code 不变。----
// 旧判据只把「裸 6 位」和「6 位 + .sh|.sz|.bj 后缀」记为违规，带**错市场前缀**或**不该带前缀**的品种
// （典型：场外基金写成 sh110022）从缝里漏过去。现在先认出「像证券代码」的值，再要求它落在合法形态里。
const CODE_SHAPES = [
  [/^\d{6}$/, '裸 6 位'],
  [/^[A-Za-z]{2}\d{6}$/, '2 字母 + 6 位'],
  [/^[A-Za-z]{2}\d{4}$/, '2 字母 + 4 位'],
  [/^\d{6}\.(sh|sz|bj)$/i, '6 位 + 后缀'],
]
// 合法形态：A 股 / 场内基金 / 可转债的交易所前缀；板块 BK+4；C02 范围外的海外指数前缀（news 面板现役写法）
const CODE_EXCHANGE = /^(sh|sz|bj)\d{6}$/i
const CODE_BOARD = /^BK\d{4}$/i
const CODE_OVERSEAS = /^(hk|us|jp|kr|sg|uk|de|fr|au|ca|in|br|ru|tw|mo)[A-Za-z0-9.]*$/i
// 场内基金号段：15 / 16 / 50 / 51 / 52 / 53 / 56 / 58；场外基金写裸 6 位的 fund_code
const CODE_FUND_ON_EXCHANGE = /^(15|16|50|51|52|53|56|58)\d{4}$/

/** 一个 code 类键值的违规说明；返回 null 表示合规，或不像证券代码、不判（名称与文本）。 */
function codeDeviation(panelType, key, val) {
  const shape = CODE_SHAPES.find(([re]) => re.test(val))
  if (!shape) return null
  const bare = /^\d{6}$/.test(val)
  // 基金家族代码：只许裸 6 位，带任何前缀都是错的（sh110022 这类要拦在 fund_code 上）
  if (/fund_?code/i.test(key)) return bare ? null : `${shape[1]}：fund_code 只许裸 6 位`
  if (panelType === 'fund') {
    // 基金面板的 code 只放场内基金：前缀必须合法，号段必须在场内号段里
    if (!/^(sh|sz|bj)\d{6}$/i.test(val)) return `${shape[1]}：code 必须是 sh|sz|bj + 6 位`
    if (!CODE_FUND_ON_EXCHANGE.test(val.slice(2))) return `号段 ${val.slice(2, 4)} 不是场内基金号段（15/16/50/51/52/53/56/58），场外应写裸 6 位的 fund_code`
    return null
  }
  if (bare) return '裸 6 位：要带交易所前缀'
  if (/^\d{6}\.(sh|sz|bj)$/i.test(val)) return '6 位 + 后缀：要写成 sh|sz|bj + 6 位'
  if (CODE_EXCHANGE.test(val) || CODE_BOARD.test(val) || CODE_OVERSEAS.test(val)) return null
  return `${shape[1]}：前缀不在 sh|sz|bj / BK / 海外市场范围内`
}

function inspect(packet, panelType) {
  const raw = []
  validate(SCHEMA, packet, '', raw)
  const v = raw.map(x => ({
    ...x,
    // as_of / provider / units 有自己的规则名：基线按规则清零，不重复记在 schema 下
    rule: x.path.startsWith('/as_of') ? 'as_of' : x.path.startsWith('/provider') || x.path.startsWith('/note') ? 'provider'
      : x.path.startsWith('/units') ? 'units' : 'schema',
    path: normPath(x.path || '/'),
  }))
  const codes = []
  walkData(packet.data, '/data', (p, k, val, inArray) => {
    const why = codeDeviation(panelType, k, val)
    // 数组项保留具体下标（/data/ladder/0/codes/0），字段值的数组下标照旧折成 []
    if (why) codes.push({path: inArray ? p : normPath(p), value: val, why})
  })
  if (codes.length) {
    const byPath = new Map()
    for (const c of codes) { const a = byPath.get(c.path) ?? []; if (a.length < 3) a.push(`${c.value}（${c.why}）`); byPath.set(c.path, a) }
    for (const [p, samples] of byPath) v.push({rule: 'code', path: p, keyword: 'prefix', detail: samples.join(' / ')})
  }
  const missing = [...numericKeys(packet.data)].filter(k => !(packet.units && typeof packet.units[k] === 'string'))
  for (const k of missing) v.push({rule: 'units', path: '/units', keyword: 'missing', detail: k})
  return v
}

// ---- 页面侧：枚举注册表 + 逐个取包 ----
// 每个面板一次 evaluate：某个面板卡住或页面重载只丢它自己这一行，不会整轮作废。
async function types(p) {
  return p.evaluate(() => {
    const add = window.workbench.listCommands().find(c => c.id === 'canvas.addPanel')
    if (!add) throw new Error('listCommands 里没有 canvas.addPanel：注册表没装起来？')
    const enums = []
    const walk = s => {
      if (!s || typeof s !== 'object') return
      if (Array.isArray(s.enum)) enums.push(s.enum)
      for (const x of Object.values(s)) walk(x)
    }
    walk(add.parameters)
    return [...new Set(enums.flat())].filter(t => t !== 'none')
  })
}

async function one(p, type, emptyMode = false) {
  return p.evaluate(async ([type, emptyMode]) => {
    const wb = window.workbench
    const sleep = ms => new Promise(r => setTimeout(r, ms))
    const row = {type}
    let panelId = null
    let sectorMoved = false
    try {
      // 成分股要先有板块才出包：临时把联动组 1 切到板块，取完包再切回标的
      if (emptyMode && type === 'constituents') {
        const r0 = await wb.execute('link.setSector', {link: '1', bk: 'BK0475', name: '半导体'})
        if (!r0.ok) throw new Error('link.setSector 失败：' + r0.error)
        sectorMoved = true
      }
      const r = await wb.execute('canvas.addPanel', {type})
      if (!r.ok) throw new Error(r.error)
      panelId = r.result.panelId
      const t0 = performance.now()
      // 刚挂上的容器先报 unavailable（取数中），取到数的包 status 会是 ok/empty/partial/stale 之一；
      // 一直 unavailable 的（如 constituents 未选板块）等满 20 秒后按现役状态记一笔。
      while (performance.now() - t0 < 20000) {
        const s = await wb.execute('panel.getSnapshot', {panelId})
        if (!s.ok) { row.error = s.error; break }
        row.packet = s.result
        if (s.result.status !== 'unavailable') break
        await sleep(200)
      }
      row.ms = Math.round(performance.now() - t0)
    } catch (e) {
      row.error = String(e.message || e)
    } finally {
      if (panelId) { try { await wb.execute('canvas.removePanel', {panelId}) } catch {} }
      if (sectorMoved) {
        try { await wb.execute('link.setSymbol', {link: '1', code: 'sh600519', name: '贵州茅台'}) } catch {}
      }
    }
    return row
  }, [type, emptyMode])
}

async function main() {
  const session = await startSession({url: URL_BASE})
  const {p, close} = await session.openPage({
    waitMs: 1200,
    qs: EMPTY_QS,
    init: EMPTY ? emptyBackendInit : undefined,
  })
  let result
  try {
    const list = await types(p)
    // link.setSymbol 的 link 是字符串枚举（'1'..'4'）：传数字会被参数校验拒掉，这里按真实签名传
    await p.evaluate(() => window.workbench.execute('link.setSymbol', {link: '1', code: 'sh600519', name: '贵州茅台'})).catch(() => {})
    const rows = []
    for (const [i, type] of list.entries()) {
      const row = await one(p, type, EMPTY)
      process.stdout.write(`[${i + 1}/${list.length}] ${type} ${row.packet ? row.packet.status : 'FAIL'} ${row.ms ?? ''}ms\n`)
      rows.push(row)
    }
    result = {types: list, rows}
  } finally {
    await close(); await session.close()
  }

  if (DUMP) writeFileSync(DUMP, JSON.stringify(result, null, 2))

  const rows = result.rows
  const violations = new Map() // key -> {panel, rule, detail, samples}
  for (const row of rows) {
    if (!row.packet) { console.log(`✗ ${row.type}: 取不到包 ${row.error ?? '超时'}`); continue }
    for (const v of inspect(row.packet, row.type)) {
      const key = `${row.type}|${v.rule}`
      const cur = violations.get(key) ?? {panel: row.type, rule: v.rule, detail: []}
      cur.detail.push(`${v.path} ${v.keyword} ${v.detail}`)
      violations.set(key, cur)
    }
  }

  const base = JSON.parse(readFileSync(BASE_FILE, 'utf8'))
  const baseKey = e => `${e.panel}|${e.rule}`
  const baseMap = new Map(base.entries.map(e => [baseKey(e), e]))

  console.log(`覆盖面板 ${rows.filter(r => r.packet).length} / 注册表 ${result.types.length}（${result.types.join(' ')}）`)
  console.log(`本次违规 ${violations.size} 条，基线 ${baseMap.size} 条`)

  for (const [k, v] of [...violations].sort()) {
    const mark = baseMap.has(k) ? '·现状 ' : '✗新增 '
    console.log(`${mark}${k}  ${v.detail.slice(0, 4).join('；')}${v.detail.length > 4 ? ` …共 ${v.detail.length} 处` : ''}`)
  }
  const stale = [...baseMap.keys()].filter(k => !violations.has(k)).sort()
  if (!EMPTY) for (const k of stale) console.log(`△可删 ${k}（已经合规，从 ${BASE_FILE.pathname.split('/').slice(-1)} 删掉）`)

  // ---- 空夹具断言（验收 ③）：所有注册面板的包过 schema，且 status=empty（不可达的面板列在 EMPTY_EXEMPT）----
  if (EMPTY) {
    const bad = []
    const exempt = []
    for (const row of rows) {
      if (!row.packet) { bad.push(`${row.type}: 取不到包（${row.error ?? '超时'}）`); continue }
      const st = row.packet.status
      if (st === 'empty') continue
      if (EMPTY_EXEMPT.has(row.type)) { exempt.push(`${row.type}（status=${st}）: ${EMPTY_EXEMPT.get(row.type)}`); continue }
      bad.push(`${row.type}: status=${st}（空夹具下应为 empty；note：${row.packet.note ?? '无'}）`)
    }
    console.log(`空夹具状态：${rows.filter(r => r.packet).map(r => `${r.type}=${r.packet.status}`).join(' · ')}`)
    for (const e of exempt) console.log(`·豁免 ${e}`)
    for (const b of bad) console.log(`✗空态 ${b}`)
    const addedEmpty = [...violations.keys()].filter(k => !baseMap.has(k))
    console.log(`空夹具：${rows.filter(r => r.packet?.status === 'empty').length}/${rows.length} 个面板 status=empty，豁免 ${exempt.length}，空态违规 ${bad.length}，schema 新增违规 ${addedEmpty.length}`)
    process.exit(bad.length || addedEmpty.length ? 1 : 0)
  }

  if (UPDATE) {
    // 只按当前违规重建条目：键之外的值写明现值，方便 K2 按面板清零（--update 只在基线变动时手工跑）
    const entries = [...violations].map(([, v]) => ({panel: v.panel, rule: v.rule,
      why: v.detail.slice(0, 4).join('；') + (v.detail.length > 4 ? ` …共 ${v.detail.length} 处` : '')}))
    const doc = {rule: base.rule, updated: base.updated, entries: entries.sort((a, b) => baseKey(a).localeCompare(baseKey(b)))}
    writeFileSync(BASE_FILE, JSON.stringify(doc, null, 2) + '\n')
    console.log(`基线已写：${entries.length} 条`)
  }

  const added = [...violations.keys()].filter(k => !baseMap.has(k))
  const failed = added.length > 0 || stale.length > 0
  if (added.length) console.log(`\n新增违规 ${added.length} 条：确认是现役问题才记基线（--update），这次不为它改面板`)
  if (stale.length) console.log(`\n可删基线 ${stale.length} 条：基线条目已经合规（基线只许变短）`)
  process.exit(failed ? 1 : 0)
}

export {inspect}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) await main()
