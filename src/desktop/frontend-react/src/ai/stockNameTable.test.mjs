import assert from 'node:assert/strict'
import {
  STOCK_NAME_KEY,
  aliasesOf,
  buildDoc,
  normalizeName,
  installDoc,
  isExcludedName,
  isKnownName,
  isStale,
  localDate,
  nameTableState,
  clearTable,
  parseDoc,
  serializeDoc,
  startStockNameTable,
} from './stockNameTable.ts'
import {setNameMatcher, tickerOfText} from './markdownWidgetsModel.ts'

// 运行：node --experimental-strip-types src/ai/stockNameTable.test.mjs
// R-WB-210 追加条：名称表留存 + 别名派生 + 解析层查表。这里的股票名是**测试夹具**（mock 用），不是维护源。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

const memStore = (init = {}) => {
  const m = new Map(Object.entries(init))
  return {m, getItem: k => (m.has(k) ? m.get(k) : null), setItem: (k, v) => { m.set(k, String(v)) }}
}

// 1. 名称归一：源表（Tushare）带空格和全角，必须先归一才能查
eq(normalizeName('万  科Ａ'), '万科a', '去空格 + 全角字母转半角 + 统一小写')
eq(normalizeName('*ＳＴ国华'), '*st国华', '全角 *ＳＴ 也转')
eq(normalizeName(' 贵州茅台 '), '贵州茅台', '前后空白剥掉')

// 2. 别名：只由原名机械派生（去尾字母 / 去 ST 前缀），没有手写名单
eq(aliasesOf('万科A'), ['万科'], '去尾字母：万科A → 万科（别名统一小写）')
eq(aliasesOf('万 科Ａ'), ['万科'], '归一后再派生：万 科Ａ → 万科')
eq(aliasesOf('京东方A'), ['京东方'], '去尾字母：京东方A → 京东方')
eq(aliasesOf('*ST华泽'), ['华泽'], '去 ST 前缀：*ST华泽 → 华泽')
eq(aliasesOf('ST华泽'), ['华泽'], '去 ST 前缀：ST华泽 → 华泽')
eq(aliasesOf('贵州茅台'), [], '两样都没有就不派生')
eq(aliasesOf('*ST华泽A').sort(), ['华泽', '华泽a'], '两样都有时两步叠加，且不多派生 *st华泽')
eq(aliasesOf('华泽退'), ['华泽'], '去退市标记：华泽退 → 华泽')
eq(aliasesOf('N万科'), ['万科'], '去上市首日标记：N万科 → 万科')
eq(aliasesOf('C华泽'), ['华泽'], '去上市前五日标记：C华泽 → 华泽')

// 3. 建表：只留 A 股（号段形状与 tickerOfText 同一张表），归一化后去重；港股/美股/场内基金不进表
const rows = [
  {ts_code: '600519.SH', name: '贵州茅台'},
  {ts_code: '000002.SZ', name: '万 科Ａ'},
  {ts_code: '832000.BJ', name: '北交所股'},
  {ts_code: '600519.SH', name: '贵州茅台'},
  {ts_code: '00700.HK', name: '腾讯控股'},
  {ts_code: 'gb_aapl', name: '苹果'},
  {ts_code: '513310.SH', name: '中韩半导体'},
  {ts_code: '', name: '没代码'},
  {ts_code: '300750.SZ', name: ''},
]
const doc = buildDoc(rows, '2026-11-10')
eq(doc.names, ['万科a', '北交所股', '贵州茅台'].sort(), 'A 股留下、归一化去重、排序稳定；港股/美股/ETF 丢掉')
eq(doc.asOf, '2026-11-10', 'as-of 原样带进档')

// 3. 档的读写：坏档/旧版本/空表都当没有
eq(parseDoc(null), null, '没有档')
eq(parseDoc('{坏 json'), null, '坏 json')
eq(parseDoc(JSON.stringify({v: 2, asOf: '2026-11-10', names: ['x']})), null, '版本不认识就作废')
eq(parseDoc(JSON.stringify({v: 1, asOf: '2026-11-10', names: []})), null, '空表等于没有')
eq(parseDoc(serializeDoc(doc))?.names.length, 3, '写进去能读回来')
eq(parseDoc(JSON.stringify({v: 1, asOf: '2026-11-10', names: ['万 科Ａ', '万科A']}))?.names, ['万科a'], '旧档里的原始名读回来也归一、去重')

// 4. 新鲜度：7 天（自定阈值）为界，日期坏了当过期
eq(isStale(doc, new Date('2026-11-13T09:00:00')), false, '3 天内算新鲜')
eq(isStale(doc, new Date('2026-11-18T09:00:00')), true, '8 天算过期')
eq(isStale({v: 1, asOf: '不是日期', names: ['x']}, new Date()), true, '日期坏了当过期')
eq(localDate(new Date('2026-01-05T00:00:00+08:00')), '2026-01-05', '上海日期补零')

// 5. 装表：原名与别名都能查到；解析层随之改走查表
clearTable()
installDoc(buildDoc(rows, '2026-11-10'))
eq(nameTableState().loaded, true, '装上了')
eq(isKnownName('万科A'), true, '原名查得到')
eq(isKnownName('万科'), true, '别名（去尾字母）查得到')
eq(isKnownName('涨停了'), false, '短语查不到')
eq(tickerOfText('涨停了 600519.SH'), null, '查表后三字短语不出名称')
eq(tickerOfText('万科 000002.SZ'), {code: '000002.SZ', link: 'sz000002', name: '万科'}, '别名在前也认')
eq(tickerOfText('万科A 000002.SZ'), {code: '000002.SZ', link: 'sz000002', name: '万科A'}, '源表里是「万 科Ａ」，归一后「万科A」照认')
clearTable()
eq(nameTableState().loaded, false, '清掉后表为空')
eq(tickerOfText('涨停了 600519.SH'), {code: '600519.SH', link: 'sh600519', name: '涨停了'}, '清掉后回到正则')

// 6. 启动流程：有新鲜档就只用档、不拉；过期才异步刷；拉失败沿用旧表；没旧表就走正则
const fresh = serializeDoc(buildDoc(rows, localDate(new Date())))
const s1 = memStore({[STOCK_NAME_KEY]: fresh})
let calls = 0
await startStockNameTable(async () => { calls += 1; return rows }, {storage: s1, now: () => new Date()})
eq(calls, 0, '档是新鲜的：启动不拉表')
eq(nameTableState().loaded, true, '档直接装上')

clearTable()
const s2 = memStore({[STOCK_NAME_KEY]: serializeDoc(buildDoc(rows, '2020-01-01'))})
await startStockNameTable(async () => { calls += 1; return [{ts_code: '600000.SH', name: '浦发银行'}] }, {storage: s2, now: () => new Date()})
eq(calls, 1, '档过期：拉一次')
eq(s2.getItem(STOCK_NAME_KEY).includes('浦发银行'), true, '新表写回缓存')
eq(isKnownName('浦发银行'), true, '新表生效')

clearTable()
const s3 = memStore({[STOCK_NAME_KEY]: serializeDoc(buildDoc(rows, '2020-01-01'))})
await startStockNameTable(async () => { throw new Error('offline') }, {storage: s3, now: () => new Date()})
eq(isKnownName('万科A'), true, '拉失败：沿用旧表')
eq(s3.getItem(STOCK_NAME_KEY).includes('万科a'), true, '拉失败：缓存不被清')

clearTable()
const s4 = memStore()
await startStockNameTable(async () => { throw new Error('offline') }, {storage: s4, now: () => new Date()})
eq(nameTableState().loaded, false, '没有旧表且拉失败：表为空')
eq(tickerOfText('涨停了 600519.SH'), {code: '600519.SH', link: 'sh600519', name: '涨停了'}, '没有表：解析层走正则（历史行为）')

clearTable()
const s5 = memStore({[STOCK_NAME_KEY]: serializeDoc(buildDoc(rows, '2020-01-01'))})
const noWrite = {getItem: s5.getItem, setItem: () => { throw new Error('quota') }}
await startStockNameTable(async () => [{ts_code: '600000.SH', name: '浦发银行'}], {storage: noWrite, now: () => new Date()})
eq(isKnownName('浦发银行'), true, '存不下缓存也照样用内存这份')

// 6.5 车尾标记 + 退市改名：表里现名 `华泽退`，文本写 `*ST华泽` 也要命中（卡面 §3.1）
clearTable()
installDoc(buildDoc([{ts_code: '000693.SZ', name: '华泽退'}, {ts_code: '000002.SZ', name: '万  科Ａ'}], '2026-11-10'))
eq(isKnownName('*ST华泽'), true, '文本侧去 *ST、表侧去退：华泽退 ↔ *ST华泽 命中')
eq(isKnownName('华泽退'), true, '表里的现名本身也命中')
eq(tickerOfText('*ST华泽 000693.SZ'), {code: '000693.SZ', link: 'sz000693', name: '*ST华泽'}, '整段：*ST华泽 000693.SZ 出名称')
eq(tickerOfText('万科A 000002.SZ'), {code: '000002.SZ', link: 'sz000002', name: '万科A'}, '源表 `万  科Ａ`，文本 `万科A` 命中')

// 6.6 只收正股：ETF/LOF/认购/认沽排除规则只有一处，且有测试
eq(isExcludedName('科创芯片ETF嘉实'), true, 'ETF 名排除')
eq(isExcludedName('九泰锐智LOF'), true, 'LOF 名排除')
eq(isExcludedName('认购款'), true, '认购款排除')
eq(isExcludedName('万科A'), false, '正股不排除')
const docEx = buildDoc([
  {ts_code: '000002.SZ', name: '万科A'},
  {ts_code: '588200.SH', name: '科创芯片ETF嘉实'},
  {ts_code: '563104.SH', name: '认购款'},
], '2026-11-10')
eq(docEx.names, ['万科a'], 'ETF/认购款不进场，正股留下')

// 7. 表里没有名字时不动旧表（拉回空表/全是港股）
clearTable()
const s6 = memStore({[STOCK_NAME_KEY]: serializeDoc(buildDoc(rows, '2020-01-01'))})
await startStockNameTable(async () => [{ts_code: '00700.HK', name: '腾讯控股'}], {storage: s6, now: () => new Date()})
eq(isKnownName('万科A'), true, '拉回的全被过滤掉：旧表继续用')

setNameMatcher(null)
console.log(`stockNameTable: ${n} 项通过`)
