// 跨源同日/同刻脉络纯模型：打破「单接口对应单孤立面板」，按「同一时间 × 同一个股/板块/分钟轴」编织多源事实。
// 铁律：
//  1. 严格核对交易日期（normDate）：不同日期的数据绝不张冠李戴（例如查看历史龙虎榜时不贴今日实时连板签）；
//  2. 未知与真实零严格分开：未命中返回 null（界面不占位），绝不编造 0；
//  3. 纯函数无 React/DOM，可直接由 node --experimental-strip-types 跑单测。

import {normalizeCode} from '../../lib/contract.ts'
import type {AnchorRow} from '../board/projection.ts'
import type {LhbRow, SeatIn, SummaryIn} from '../lhb/model.ts'
import type {MinuteMark} from '../minute/marks.ts'
import type {PoolData, PoolRow} from '../pool/model.ts'
import type {Watchlist} from '../watchlist/projection.ts'

/** 任意日期串归一为 YYYY-MM-DD；认不出返回 null。 */
export function normDate(raw: string | null | undefined): string | null {
  const s = String(raw ?? '').trim()
  if (!s) return null
  const mIso = /^(\d{4})-(\d{2})-(\d{2})/.exec(s)
  if (mIso) return `${mIso[1]}-${mIso[2]}-${mIso[3]}`
  const m8 = /^(\d{4})(\d{2})(\d{2})$/.exec(s)
  if (m8) return `${m8[1]}-${m8[2]}-${m8[3]}`
  return null
}

/** 只有两边都有日期且不相等时才拒接；任一侧未标日期（如实时自选表）或两侧同日则允许汇流。 */
export function datesCompatible(a: string | null | undefined, b: string | null | undefined): boolean {
  const da = normDate(a)
  const db = normDate(b)
  if (!da || !db) return true
  return da === db
}

/** 任意证券代码提取 6 位数字键（如 sz300750 / 300750.SZ / 300750 → 300750）。 */
export function bareCode6(raw: string | null | undefined): string {
  const s = String(raw ?? '').trim().toLowerCase()
  if (!s) return ''
  const normalized = normalizeCode(s)
  return normalized ? normalized.slice(2) : s
}

/** 板块名归一（照《看板信息架构》第 142 行口径：去掉 概念/板块/行业/Ⅱ/Ⅲ 后精确匹配，防「银行」误配「浦发银行」）。 */
export function cleanSectorName(raw: string | null | undefined): string {
  const s = String(raw ?? '').trim()
  if (!s) return ''
  return s
    .replace(/(概念|板块|行业)+$/g, '')
    .replace(/[ⅠⅡⅢⅣI]+$/g, '')
    .trim()
}

export function hhmmOf(raw: string | null | undefined): string | null {
  const s = String(raw ?? '').trim()
  if (!s) return null
  const m = /(\d{2}:\d{2})/.exec(s)
  return m ? m[1] : null
}

// ---------------- 1. 个股同日跨源画像 ----------------

export interface StockPoolIdentity {
  kind: 'zt' | 'zb' | 'dt' | 'yzt_broken'
  /** 短胶囊文案：5板 / 首板 / 曾炸 / 跌停 / 昨涨停断 */
  shortLabel: string
  boards: number | null
  days: number | null
  prevBoard: number | null
  firstSeal: string | null
  lastSeal: string | null
  sealFund: number | null
  breaks: number | null
  boardType: string | null
  industry: string | null
  reason: string | null
}

export type LhbVerdictTone = 'accent' | 'warn' | 'up' | 'down' | 'subtle'

export interface StockLhbIdentity {
  tradeDate: string
  netAmt: number | null
  buyAmt: number | null
  sellAmt: number | null
  netRatio: number | null
  reason: string
  isThreeDay: boolean
  instBuyCount: number | null
  instSellCount: number | null
  instBuyAmt: number | null
  instSellAmt: number | null
  instNetAmt: number | null
  hotMoney: {name: string; tier: string | null; net: number | null}[]
  /** 未展开席位前一眼可读的席位主导定性：如「3机构净买」「游资合力」「游资甲」「机构分歧」「席位净卖」 */
  verdict: string
  verdictTone: LhbVerdictTone
}

export interface StockCrossProfile {
  code6: string
  pool: StockPoolIdentity | null
  lhb: StockLhbIdentity | null
  inWatchlist: boolean
  watchGroups: string[]
  sectorPulse: {name: string; hm: string; dir: 'up' | 'down'} | null
}

function poolIdentityFrom(kind: StockPoolIdentity['kind'], r: PoolRow): StockPoolIdentity {
  const bc = r.boardCount ?? r.boards
  const shortLabel =
    kind === 'zt'
      ? (bc != null && bc >= 2 ? `${bc}板` : '首板')
      : kind === 'zb'
        ? '曾炸'
        : kind === 'dt'
          ? '跌停'
          : '昨板断'
  return {
    kind,
    shortLabel,
    boards: bc ?? null,
    days: r.days ?? null,
    prevBoard: r.prevBoard ?? null,
    firstSeal: hhmmOf(r.firstSeal),
    lastSeal: hhmmOf(r.lastSeal),
    sealFund: r.sealFund ?? null,
    breaks: r.sealBreaks ?? null,
    boardType: r.boardType ?? null,
    industry: r.industry ?? null,
    reason: r.reason ?? null,
  }
}

export function classifyLhbVerdict(input: {
  netAmt: number | null
  netRatio: number | null
  instBuyCount: number | null
  instSellCount: number | null
  instNetAmt: number | null
  hotMoney: readonly {name: string; net: number | null}[]
}): {verdict: string; tone: LhbVerdictTone} {
  const ib = input.instBuyCount ?? 0
  const is = input.instSellCount ?? 0
  const iNet = input.instNetAmt ?? 0
  const hmPos = input.hotMoney.filter(h => (h.net ?? 0) >= 0)
  if (ib >= 2 && is === 0 && iNet > 0) {
    return {verdict: `${ib}机构净买`, tone: 'accent'}
  }
  if (ib > 0 && is > 0) {
    return {verdict: iNet >= 0 ? `机构做T(${ib}买${is}卖)` : `机构净卖(${is}卖)`, tone: iNet >= 0 ? 'subtle' : 'down'}
  }
  if (ib === 1 && iNet > 0 && hmPos.length >= 1) {
    return {verdict: '机游共振', tone: 'accent'}
  }
  if (hmPos.length >= 2 && (input.netAmt ?? 0) > 0) {
    return {verdict: '游资合力', tone: 'warn'}
  }
  if (hmPos.length === 1 && (input.netAmt ?? 0) > 0) {
    return {verdict: hmPos[0].name, tone: 'warn'}
  }
  if (input.netRatio != null && input.netRatio >= 22) {
    return {verdict: '高占比独食', tone: 'warn'}
  }
  if ((input.netAmt ?? 0) < 0) {
    return {verdict: '席位净卖', tone: 'down'}
  }
  return {verdict: '主力净买', tone: 'up'}
}

/** 识别买五与卖五同时出现的席位（如机构专用对倒做 T、拉萨营业部双边混战）。 */
export function findDualSideSeats(buy: readonly SeatIn[], sell: readonly SeatIn[]): Set<string> {
  const buyNames = new Set(buy.map(s => s.name.trim()).filter(Boolean))
  const out = new Set<string>()
  for (const s of sell) {
    const n = s.name.trim()
    if (n && buyNames.has(n)) out.add(n)
  }
  return out
}

export function buildStockCrossMap(opts: {
  targetDate?: string | null
  pool?: PoolData | null
  lhbRows?: readonly LhbRow[] | null
  lhbSummary?: SummaryIn | null
  watchlist?: Watchlist | null
  anchors?: readonly AnchorRow[] | null
  anchorDate?: string | null
}): Map<string, StockCrossProfile> {
  const map = new Map<string, StockCrossProfile>()
  const ensure = (c6: string): StockCrossProfile => {
    let cur = map.get(c6)
    if (!cur) {
      cur = {code6: c6, pool: null, lhb: null, inWatchlist: false, watchGroups: [], sectorPulse: null}
      map.set(c6, cur)
    }
    return cur
  }

  // 1. 盘面异动字典（按归一板块名取最新一条，严格校验日期）
  const anchorBySector = new Map<string, {name: string; hm: string; dir: 'up' | 'down'}>()
  if (opts.anchors?.length && datesCompatible(opts.targetDate, opts.anchorDate ?? opts.anchors[0]?.time)) {
    for (const a of opts.anchors) {
      if (opts.targetDate && !datesCompatible(opts.targetDate, a.time)) continue
      const key = cleanSectorName(a.name)
      if (!key || anchorBySector.has(key)) continue
      anchorBySector.set(key, {name: a.name, hm: hhmmOf(a.time) ?? '', dir: a.dir})
    }
  }

  // 2. 四池身份（严格校验日期）
  const pool = opts.pool
  if (pool && datesCompatible(opts.targetDate, pool.date)) {
    for (const r of pool.zt) {
      const c6 = bareCode6(r.code)
      if (!c6) continue
      const p = ensure(c6)
      p.pool = poolIdentityFrom('zt', r)
      const pulse = anchorBySector.get(cleanSectorName(r.industry))
      if (pulse) p.sectorPulse = pulse
    }
    for (const r of pool.zb) {
      const c6 = bareCode6(r.code)
      if (!c6) continue
      const p = ensure(c6)
      if (!p.pool) p.pool = poolIdentityFrom('zb', r)
    }
    for (const r of pool.dt) {
      const c6 = bareCode6(r.code)
      if (!c6) continue
      const p = ensure(c6)
      if (!p.pool) p.pool = poolIdentityFrom('dt', r)
    }
    for (const r of pool.yzt) {
      const c6 = bareCode6(r.code)
      if (!c6) continue
      const p = ensure(c6)
      const promoted = r.price != null && r.limitPrice != null && r.price >= r.limitPrice - 0.001
      if (!p.pool && !promoted) p.pool = poolIdentityFrom('yzt_broken', r)
    }
  }

  // 3. 龙虎榜与机构/游资交叉画像（严格校验日期）
  const instMap = new Map<string, SummaryIn['institutions'][number]>()
  const hmMap = new Map<string, {name: string; tier: string | null; net: number | null}[]>()
  if (opts.lhbSummary && datesCompatible(opts.targetDate, opts.lhbSummary.date)) {
    for (const inst of opts.lhbSummary.institutions) {
      const c6 = bareCode6(inst.code)
      if (c6) instMap.set(c6, inst)
    }
    for (const hm of opts.lhbSummary.hotMoney) {
      for (const st of hm.stocks) {
        const c6 = bareCode6(st.code)
        if (!c6) continue
        const arr = hmMap.get(c6) ?? []
        arr.push({name: hm.name, tier: hm.tier, net: st.net})
        hmMap.set(c6, arr)
      }
    }
  }

  if (opts.lhbRows?.length && datesCompatible(opts.targetDate, opts.lhbRows[0]?.tradeDate)) {
    for (const r of opts.lhbRows) {
      const c6 = bareCode6(r.code6 || r.code)
      if (!c6) continue
      const p = ensure(c6)
      // 同股多条原因（如当日+3日）优先保留净买额绝对值更大或首条记录，合并三日标记
      const prev = p.lhb
      const isThreeDay = /三个交易日|3个交易日|三日|3日/.test(r.reason) || (prev?.isThreeDay ?? false)
      if (prev && Math.abs(prev.netAmt ?? 0) >= Math.abs(r.netAmt ?? 0)) {
        prev.isThreeDay = isThreeDay
        continue
      }
      const inst = instMap.get(c6)
      const hotMoney = hmMap.get(c6) ?? []
      const {verdict, tone} = classifyLhbVerdict({
        netAmt: r.netAmt,
        netRatio: r.netRatio,
        instBuyCount: inst?.buyCount ?? null,
        instSellCount: inst?.sellCount ?? null,
        instNetAmt: inst?.net ?? null,
        hotMoney,
      })
      p.lhb = {
        tradeDate: r.tradeDate,
        netAmt: r.netAmt,
        buyAmt: r.buyAmt,
        sellAmt: r.sellAmt,
        netRatio: r.netRatio,
        reason: r.reason,
        isThreeDay,
        instBuyCount: inst?.buyCount ?? null,
        instSellCount: inst?.sellCount ?? null,
        instBuyAmt: inst?.buy ?? null,
        instSellAmt: inst?.sell ?? null,
        instNetAmt: inst?.net ?? null,
        hotMoney,
        verdict,
        verdictTone: tone,
      }
    }
  }

  // 4. 自选归属
  if (opts.watchlist) {
    const gNames = new Map<number, string>()
    for (const g of opts.watchlist.groups) gNames.set(g.ID, g.name)
    const memberByCode = new Map<string, string[]>()
    for (const m of opts.watchlist.memberships) {
      const c6 = bareCode6(m.stockCode)
      const gn = gNames.get(m.groupId)
      if (!c6 || !gn) continue
      const list = memberByCode.get(c6) ?? []
      if (!list.includes(gn)) list.push(gn)
      memberByCode.set(c6, list)
    }
    for (const w of opts.watchlist.rows) {
      const c6 = bareCode6(w.code)
      if (!c6) continue
      const p = ensure(c6)
      p.inWatchlist = true
      p.watchGroups = memberByCode.get(c6) ?? []
    }
  }

  return map
}

/** 附加行业盘中异动查询（供榜单等自带 industry 字段的行按行业名直接取异动）。 */
export function matchSectorPulse(
  sectorOrIndustry: string | null | undefined,
  anchors: readonly AnchorRow[] | null | undefined,
  targetDate?: string | null,
): {name: string; hm: string; dir: 'up' | 'down'} | null {
  const target = cleanSectorName(sectorOrIndustry)
  if (!target || !anchors?.length) return null
  for (const a of anchors) {
    if (targetDate && !datesCompatible(targetDate, a.time)) continue
    if (cleanSectorName(a.name) === target) {
      return {name: a.name, hm: hhmmOf(a.time) ?? '', dir: a.dir}
    }
  }
  return null
}

// ---------------- 2. 板块同日跨源画像（融合涨停梯队爆发力 + 盘中异动脉搏） ----------------

export interface SectorCrossProfile {
  cleanName: string
  ztCount: number
  zbCount: number
  maxBoard: number | null
  topStock: {code: string; name: string; boards: number | null; firstSeal: string | null} | null
  ztNames: string[]
  pulse: {hm: string; dir: 'up' | 'down'; count: number} | null
}

export function buildSectorCrossMap(opts: {
  targetDate?: string | null
  pool?: PoolData | null
  anchors?: readonly AnchorRow[] | null
}): Map<string, SectorCrossProfile> {
  const map = new Map<string, SectorCrossProfile>()
  const ensure = (clean: string): SectorCrossProfile => {
    let cur = map.get(clean)
    if (!cur) {
      cur = {cleanName: clean, ztCount: 0, zbCount: 0, maxBoard: null, topStock: null, ztNames: [], pulse: null}
      map.set(clean, cur)
    }
    return cur
  }

  const addZtToTag = (rawTag: string | null | undefined, r: PoolRow) => {
    const clean = cleanSectorName(rawTag)
    if (!clean) return
    const sec = ensure(clean)
    if (sec.ztNames.includes(r.name)) return
    sec.ztCount += 1
    sec.ztNames.push(r.name)
    const b = r.boardCount ?? r.boards ?? 1
    if (sec.maxBoard == null || b > sec.maxBoard) {
      sec.maxBoard = b
      sec.topStock = {code: r.code, name: r.name, boards: b, firstSeal: hhmmOf(r.firstSeal)}
    }
  }

  if (opts.pool && datesCompatible(opts.targetDate, opts.pool.date)) {
    for (const r of opts.pool.zt) {
      addZtToTag(r.industry, r)
      // 涨停原因拆出的题材词（如「固态电池+储能」）同步归入概念板块爆发力统计
      if (r.reason) {
        for (const part of r.reason.split(/[+＋、/｜|]/)) {
          const token = part.trim()
          if (token && token !== r.industry) addZtToTag(token, r)
        }
      }
    }
    for (const r of opts.pool.zb) {
      const clean = cleanSectorName(r.industry)
      if (clean) ensure(clean).zbCount += 1
    }
  }

  if (opts.anchors?.length) {
    for (const a of opts.anchors) {
      if (opts.targetDate && !datesCompatible(opts.targetDate, a.time)) continue
      const clean = cleanSectorName(a.name)
      if (!clean) continue
      const sec = ensure(clean)
      if (!sec.pulse) {
        sec.pulse = {hm: hhmmOf(a.time) ?? '', dir: a.dir, count: 1}
      } else {
        sec.pulse.count += 1
      }
    }
  }

  return map
}

export function lookupSectorCross(
  map: ReadonlyMap<string, SectorCrossProfile>,
  sectorName: string | null | undefined,
): SectorCrossProfile | null {
  const clean = cleanSectorName(sectorName)
  return clean ? map.get(clean) ?? null : null
}

// ---------------- 3. 分时分钟轴跨源事件 ----------------

export interface UnifiedMinuteEvent {
  slot: number
  time: string
  label: string
  detail?: string
  kind: 'seal' | 'reopen' | 'sector' | 'anomaly'
  bull: boolean | null
}

export function mergeIntradayEvents(opts: {
  slotIndex: (hhmm: string) => number | null | undefined
  marks: readonly MinuteMark[]
  pool?: StockPoolIdentity | null
  sectorPulse?: {name: string; hm: string; dir: 'up' | 'down'} | null
}): UnifiedMinuteEvent[] {
  const out: UnifiedMinuteEvent[] = []
  const seen = new Set<string>()
  const push = (ev: UnifiedMinuteEvent) => {
    const k = `${ev.slot}|${ev.label}`
    if (seen.has(k)) return
    seen.add(k)
    out.push(ev)
  }

  for (const m of opts.marks) {
    push({slot: m.slot, time: m.time, label: m.label, kind: 'anomaly', bull: m.bull})
  }

  const p = opts.pool
  if (p) {
    if (p.firstSeal) {
      const idx = opts.slotIndex(p.firstSeal)
      if (idx != null) {
        push({
          slot: idx,
          time: p.firstSeal,
          label: p.kind === 'zb' ? '触板后炸' : `首封(${p.shortLabel})`,
          detail: p.reason ? `题材：${p.reason}` : undefined,
          kind: p.kind === 'zb' ? 'reopen' : 'seal',
          bull: p.kind !== 'dt',
        })
      }
    }
    if (p.lastSeal && p.lastSeal !== p.firstSeal) {
      const idx = opts.slotIndex(p.lastSeal)
      if (idx != null) {
        push({
          slot: idx,
          time: p.lastSeal,
          label: p.kind === 'dt' ? '封跌停' : `回封${p.breaks ? `(开${p.breaks}次)` : ''}`,
          kind: 'seal',
          bull: p.kind !== 'dt',
        })
      }
    }
  }

  if (opts.sectorPulse?.hm) {
    const idx = opts.slotIndex(opts.sectorPulse.hm)
    if (idx != null) {
      push({
        slot: idx,
        time: opts.sectorPulse.hm,
        label: `${opts.sectorPulse.name}${opts.sectorPulse.dir === 'down' ? '异动↓' : '异动↑'}`,
        detail: '财联社同刻板块盘面异动',
        kind: 'sector',
        bull: opts.sectorPulse.dir !== 'down',
      })
    }
  }

  return out.sort((a, b) => a.slot - b.slot)
}

// ---------------- 4. 期货跨市场对照（期现升贴水 / 风格差 / A股映射板块 / 60日区间分位） ----------------

export interface FuturesCrossSpec {
  variety: string
  /** 股指期货对应的现货指数 */
  spotIndex?: {code: string; name: string}
  /** 商品期货对应的 A 股行业板块名（与东财行业字典一致） */
  mappedSector?: {name: string; relation: string}
}

const FUTURES_CROSS_DICT: Record<string, FuturesCrossSpec> = {
  IF: {variety: 'IF', spotIndex: {code: 'sh000300', name: '沪深300'}},
  IH: {variety: 'IH', spotIndex: {code: 'sh000016', name: '上证50'}},
  IC: {variety: 'IC', spotIndex: {code: 'sh000905', name: '中证500'}},
  IM: {variety: 'IM', spotIndex: {code: 'sh000852', name: '中证1000'}},
  AU: {variety: 'AU', mappedSector: {name: '贵金属', relation: '避险/金价联动'}},
  CU: {variety: 'CU', mappedSector: {name: '有色金属', relation: '工业金属景气锚'}},
  RB: {variety: 'RB', mappedSector: {name: '钢铁行业', relation: '黑色建材需求锚'}},
  M: {variety: 'M', mappedSector: {name: '农牧饲渔', relation: '饲料养殖成本锚'}},
  SC: {variety: 'SC', mappedSector: {name: '石油行业', relation: '油气化工成本锚'}},
  TA: {variety: 'TA', mappedSector: {name: '化学制品', relation: '聚酯化纤景气锚'}},
  LC: {variety: 'LC', mappedSector: {name: '电池', relation: '锂电上游碳酸锂锚'}},
}

export function futuresCrossSpec(code: string): FuturesCrossSpec | null {
  const m = /^([A-Z]{1,2})(?:0|\d{4})$/i.exec(code.trim())
  if (!m) return null
  return FUTURES_CROSS_DICT[m[1].toUpperCase()] ?? null
}

/** 计算当前收盘在最近 N 根日 K 高低点区间中的位置（0–100%）。 */
export function calcRangePosition(
  bars: readonly {high: number; low: number; close: number}[],
  lookback = 60,
  targetClose?: number | null,
): {low: number; high: number; pct: number; samples: number} | null {
  if (!bars.length) return null
  const slice = bars.slice(-lookback)
  let low = Infinity
  let high = -Infinity
  for (const b of slice) {
    if (Number.isFinite(b.low) && b.low < low) low = b.low
    if (Number.isFinite(b.high) && b.high > high) high = b.high
  }
  const cur = targetClose ?? slice[slice.length - 1]?.close
  if (!Number.isFinite(low) || !Number.isFinite(high) || cur == null || !Number.isFinite(cur) || high <= low) {
    return null
  }
  const pct = Math.max(0, Math.min(100, Math.round(((cur - low) / (high - low)) * 100)))
  return {low, high, pct, samples: slice.length}
}
