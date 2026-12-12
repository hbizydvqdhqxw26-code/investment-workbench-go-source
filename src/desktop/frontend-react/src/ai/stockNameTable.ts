// 股票名称表（R-WB-210 追加条）：全量 A 股名称拉一次留存，解析层据此判断「这段是不是真股票名」，
// 不再靠正则猜「三字公司名 vs 三字短语」。
//
// 表是**派生数据，不是维护源**：唯一来源是 Go 的 GetStockList('')（StockBasic，与工作台搜索同一张表），
// 别名由原名机械派生，缓存读写只在本文件——别处不许再写第二份名单。
// 解析层（markdownWidgetsModel）只拿一个「查得到吗」的函数：没人注册时它走原来的正则，历史消息不退化。

import {isTickerCode, setNameMatcher} from './markdownWidgetsModel.ts'
import {localDate} from '../lib/format.ts'
export {localDate}

/** GetStockList 返回项里本模块要的两列（其余字段不取）。 */
export interface StockNameRow {
  ts_code: string
  name: string
}

export interface StockNameDoc {
  /** 结构版本：形状变了就换 v，旧档自动作废 */
  v: 1
  /** 名称表来源日期（本地 YYYY-MM-DD），不是拉取时刻的时分秒 */
  asOf: string
  /** 表内全部原名（A 股正股，规范化后去重） */
  names: string[]
}

export const STOCK_NAME_KEY = 'wb.stockNames.v1'
/** 刷新口径（自定阈值）：ST 改名、新股上市都不频繁，7 天过期一次；过期只在启动后异步刷，不挡首屏。 */
export const STOCK_NAME_DAYS = 7

/** 名称规范化（表侧与文本侧共用这一个）：去掉全部空白（含全角空格）、全角字符转半角、统一小写。
 *  源表（Tushare）的名字不干净——`万  科Ａ`、`京东方Ａ`、`华泽退`——不规范化永远查不到「万科A」。
 *  显示仍用模型自己写的那个写法，不拿表里的写法回填。 */
export function normalizeName(name: string): string {
  return String(name ?? '')
    .replace(/[\s　]+/g, '')
    .replace(/[！-～]/g, ch => String.fromCharCode(ch.charCodeAt(0) - 0xfee0))
    .toLowerCase()
}

/** 去掉交易标记：`*ST`/`ST`/`N`/`C` 前缀、`退` 后缀（文本侧与表侧都走这里）。 */
export function stripMarks(name: string): string {
  return String(name ?? '')
    .replace(/^(\*st|st|n|c)/, '')
    .replace(/退$/, '')
}

/** 文本候选的全部查表写法：规范化后的原样 + 去标记后的核心（同一需求只存在这一处）。 */
export function nameVariants(name: string): string[] {
  const n = normalizeName(name)
  if (!n) return []
  const core = stripMarks(n)
  return core && core !== n ? [n, core] : [n]
}

/** 由原名机械派生的别名，唯一实现：
 *  ① 去尾字母：`万科Ａ`→`万科`、`京东方A`→`京东方`（尾部单字母是 A/B 股标记）；
 *  ② 去交易标记：`*ST华泽`→`华泽`、`华泽退`→`华泽`（风险警示 / 退市整理标记）；
 *  两步叠加时两者都要（`*ST华泽A` 能拿到 `华泽A` 和 `华泽`）。 */
export function aliasesOf(name: string): string[] {
  const n = normalizeName(name)
  if (!n) return []
  const core = stripMarks(n)
  const hasMarks = !!core && core !== n
  const out = new Set<string>()
  if (hasMarks) out.add(core)
  // 去尾字母只在「已去掉标记的核心」上做：不然 `*ST华泽A` 会多派生出 `*ST华泽`
  for (const b of hasMarks ? [core] : [n]) {
    const m = /^(.+?)[a-z]$/.exec(b)
    if (m && m[1].length >= 2) out.add(m[1])
  }
  out.delete(n)
  return [...out]
}

/** 非正股名称（ETF/LOF/认购/认沽）：只收正股，规则只在这一处。
 *  这些代码本来就不在 A 股号段里、进不了胶囊；这条是第二道闸，防将来号段表变化把 ETF 名放进来。 */
export function isExcludedName(name: string): boolean {
  return /(etf|lof|认购|认沽)/i.test(String(name ?? ''))
}

/** 全表 → 留存文档：只留能成胶囊的 A 股（号段形状与 tickerOfText 同一张表），归一化后去重。
 *  ETF/债/港美股的名额对胶囊没用，留在表里只会让短语更容易撞上。 */
export function buildDoc(rows: StockNameRow[], asOf: string): StockNameDoc {
  const seen = new Set<string>()
  for (const r of rows ?? []) {
    const code = String(r?.ts_code ?? '').trim()
    const name = normalizeName(r?.name)
    if (!code || !name) continue
    if (!isTickerCode(code)) continue
    if (isExcludedName(name)) continue
    seen.add(name)
  }
  return {v: 1, asOf, names: [...seen].sort()}
}

export function parseDoc(raw: string | null): StockNameDoc | null {
  if (!raw) return null
  try {
    const d = JSON.parse(raw) as Partial<StockNameDoc> | null
    if (!d || d.v !== 1 || typeof d.asOf !== 'string' || !Array.isArray(d.names)) return null
    const names = [...new Set(d.names
      .filter(n => typeof n === 'string')
      .map(n => normalizeName(n as string))
      .filter(Boolean))]
    return names.length ? {v: 1, asOf: d.asOf, names} : null
  } catch {
    return null
  }
}

export function serializeDoc(doc: StockNameDoc): string {
  return JSON.stringify(doc)
}

/** 表超过 days 天算过期（按 asOf 当天零点算，日期坏了当过期）。 */
export function isStale(doc: StockNameDoc, now: Date, days = STOCK_NAME_DAYS): boolean {
  const t = Date.parse(`${doc.asOf}T00:00:00`)
  if (!Number.isFinite(t)) return true
  return now.getTime() - t > days * 86_400_000
}

let known: Set<string> | null = null
let tableAsOf: string | null = null

/** 解析层用的判定：这段文本是否是表里的名称或别名（规范化后按变体逐个查）。
 *  表没装上时一律 false（解析层这时候走正则）。 */
export function isKnownName(text: string): boolean {
  if (!known) return false
  return nameVariants(text).some(v => known!.has(v))
}

export function nameTableState(): {loaded: boolean; names: number; asOf: string | null} {
  return {loaded: !!known, names: known?.size ?? 0, asOf: tableAsOf}
}

/** 装上表：原名 + 别名合成一个集合，并把它注册进解析层。空表不注册——解析层继续走正则。 */
export function installDoc(doc: StockNameDoc): void {
  const set = new Set(doc.names)
  for (const n of doc.names) for (const a of aliasesOf(n)) set.add(a)
  known = set
  tableAsOf = doc.asOf
  setNameMatcher(isKnownName)
}

/** 清掉表并撤销注册（单测与「表不可用」时用）。 */
export function clearTable(): void {
  known = null
  tableAsOf = null
  setNameMatcher(null)
}

export interface StorageLike {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
}

function defaultStorage(): StorageLike | null {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage
  } catch {
    return null
  }
}

/** 启动入口（main.tsx 调用）：先装缓存，过期则异步拉一次新表写回缓存。
 *  拉取失败什么都不做——沿用旧表；没有旧表时解析层本来就是正则回退。 */
export async function startStockNameTable(
  load: () => Promise<StockNameRow[]>,
  opts: {storage?: StorageLike | null; now?: () => Date} = {},
): Promise<void> {
  const store = opts.storage === undefined ? defaultStorage() : opts.storage
  const now = opts.now ?? (() => new Date())
  let cached: StockNameDoc | null = null
  try {
    cached = parseDoc(store?.getItem(STOCK_NAME_KEY) ?? null)
  } catch {
    cached = null
  }
  if (cached) installDoc(cached)
  if (cached && !isStale(cached, now())) return
  try {
    const rows = await load()
    const doc = buildDoc(rows ?? [], localDate(now()))
    if (!doc.names.length) return
    try {
      store?.setItem(STOCK_NAME_KEY, serializeDoc(doc))
    } catch {
      // 存不下（隐私模式/配额）就只用内存这份，下次启动重新拉
    }
    installDoc(doc)
  } catch {
    // 拉不到：旧表继续用
  }
}
