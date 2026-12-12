/** 表格收列的公共用例集（R-WB-204 · C08）。
 *
 *  一份用例、一个被测面：`visibleAt(width)` 给这一档留哪些列，`mainWidthAt(width)` 给主列分到多宽。
 *  用例只描述期望，不绑定实现：谁被量就给谁套一个 adapter，结论直接可比；
 *  换实现时用例不改，也不允许为迁就某一套改期望值。
 *
 *  五个面按契约列：主列底线、单调不减、常驻列、优先级、滚动口宽度。
 *  坐标都是 border-box 的容器宽（px），与面板量到的宽度同义。
 */

const fmt = a => '[' + a.join(',') + ']'

/** @typedef {{visibleAt: (w: number) => string[], mainWidthAt: (w: number) => number}} ColApi */

function same(actual, expected, label) {
  if (actual.length === expected.length && actual.every((k, i) => k === expected[i])) return []
  return [`${label}：期望 ${fmt(expected)}，实际 ${fmt(actual)}`]
}

const range = (from, to, step = 1) => {
  const out = []
  for (let w = from; w <= to; w += step) out.push(w)
  return out
}

/** LHB 样：主列 + 三列按 1/2/3 依次保。阈值 168 / 234 / 318（主列底线 82）。 */
const LHB = {
  mainMin: 82,
  cols: [
    {key: 'name', main: true},
    {key: 'net', width: 86, keep: 1},
    {key: 'chg', width: 66, keep: 2},
    {key: 'code', width: 84, keep: 3},
  ],
}

export const CASES = [
  {
    id: 'main-floor-lhb',
    facet: '主列底线',
    note: '最窄档只剩主列，且每档主列都不低于 82',
    ...LHB,
    check(api) {
      const fails = []
      for (const w of [82, 90, 167, 168, 234, 318, 384, 640, 1200]) {
        const main = api.mainWidthAt(w)
        if (!(main >= 82)) fails.push(`宽 ${w}：主列分到 ${main}，低于底线 82`)
      }
      fails.push(...same(api.visibleAt(82), ['name'], '宽 82'))
      fails.push(...same(api.visibleAt(167), ['name'], '宽 167（差 1 到第一列）'))
      fails.push(...same(api.visibleAt(168), ['name', 'net'], '宽 168'))
      return fails
    },
  },
  {
    id: 'main-floor-pool',
    facet: '主列底线',
    note: '池子样：底线 76（4 个汉字 + 内距），8 个固定列都放不下时主列仍守 76',
    mainMin: 76,
    cols: [
      {key: 'name', main: true},
      {key: 'price', width: 64, keep: 1},
      {key: 'chg', width: 64, keep: 2},
      {key: 'first', width: 64, keep: 3},
      {key: 'boards', width: 56, keep: 4},
      {key: 'seal', width: 64, keep: 5},
      {key: 'broken', width: 64, keep: 6},
      {key: 'turnover', width: 64, keep: 7},
      {key: 'amount', width: 76, keep: 8},
    ],
    check(api) {
      const fails = []
      for (const w of [76, 120, 300, 520, 900]) {
        const main = api.mainWidthAt(w)
        if (!(main >= 76)) fails.push(`宽 ${w}：主列分到 ${main}，低于底线 76`)
      }
      fails.push(...same(api.visibleAt(76), ['name'], '宽 76'))
      return fails
    },
  },
  {
    id: 'monotone-lhb',
    facet: '单调不减',
    note: '60→1000 逐像素扫：可见列只增不减，且后一档是前一档的超集',
    ...LHB,
    check(api) {
      const fails = []
      let prev = []
      for (const w of range(60, 1000)) {
        const now = api.visibleAt(w)
        const missing = prev.filter(k => !now.includes(k))
        if (missing.length) fails.push(`宽 ${w}：比宽 ${w - 1} 少了 ${fmt(missing)}`)
        if (now.length < prev.length) fails.push(`宽 ${w}：可见列从 ${prev.length} 降到 ${now.length}`)
        prev = now
        if (fails.length > 6) break
      }
      return fails
    },
  },
  {
    id: 'monotone-mixed-keep',
    facet: '单调不减',
    note: '优先级与数组顺序不一致时（b → c → a）仍然只增不减',
    mainMin: 82,
    cols: [
      {key: 'name', main: true},
      {key: 'a', width: 100, keep: 3},
      {key: 'b', width: 60, keep: 1},
      {key: 'c', width: 80, keep: 2},
    ],
    check(api) {
      const fails = []
      let prev = []
      for (const w of range(60, 700)) {
        const now = api.visibleAt(w)
        const missing = prev.filter(k => !now.includes(k))
        if (missing.length) fails.push(`宽 ${w}：比宽 ${w - 1} 少了 ${fmt(missing)}`)
        prev = now
        if (fails.length > 6) break
      }
      return fails
    },
  },
  {
    id: 'always-ops',
    facet: '常驻列',
    note: '基金样：操作列从最窄一档起常驻，任何宽度都不收',
    mainMin: 82,
    cols: [
      {key: 'name', main: true},
      {key: 'nav', width: 66, keep: 1},
      {key: 'month', width: 64, keep: 2},
      {key: 'ops', width: 104, always: true},
    ],
    check(api) {
      const fails = []
      for (const w of [0, 40, 82, 100, 186, 250, 400, 900]) {
        const now = api.visibleAt(w)
        if (!now.includes('ops')) fails.push(`宽 ${w}：常驻列 ops 被收起（可见 ${fmt(now)}）`)
      }
      return fails
    },
  },
  {
    id: 'priority-lhb',
    facet: '优先级',
    note: 'keep 小的先保：net 先于 chg 先于 code，逐档出现不回头',
    ...LHB,
    check(api) {
      const fails = []
      fails.push(...same(api.visibleAt(168), ['name', 'net'], '宽 168'))
      fails.push(...same(api.visibleAt(233), ['name', 'net'], '宽 233'))
      fails.push(...same(api.visibleAt(234), ['name', 'net', 'chg'], '宽 234'))
      fails.push(...same(api.visibleAt(317), ['name', 'net', 'chg'], '宽 317'))
      fails.push(...same(api.visibleAt(318), ['name', 'net', 'chg', 'code'], '宽 318'))
      return fails
    },
  },
  {
    id: 'priority-fund',
    facet: '优先级',
    note: '基金样：主列 + 常驻操作列之上，今年来 → 近1月 → 近3月 依次出现',
    mainMin: 82,
    cols: [
      {key: 'name', main: true},
      {key: 'ops', width: 104, always: true},
      {key: 'ytd', width: 64, keep: 1},
      {key: 'm1', width: 64, keep: 2},
      {key: 'm3', width: 64, keep: 3},
    ],
    check(api) {
      const fails = []
      fails.push(...same(api.visibleAt(186), ['name', 'ops'], '宽 186'))
      fails.push(...same(api.visibleAt(250), ['name', 'ops', 'ytd'], '宽 250'))
      fails.push(...same(api.visibleAt(314), ['name', 'ops', 'ytd', 'm1'], '宽 314'))
      fails.push(...same(api.visibleAt(378), ['name', 'ops', 'ytd', 'm1', 'm3'], '宽 378'))
      return fails
    },
  },
  {
    id: 'scrollport-width',
    facet: '滚动口宽度',
    note: '传进来的宽度就是滚动口宽度，按它原样判档（阈值 380）：379 收、380 出',
    mainMin: 82,
    cols: [
      {key: 'name', main: true},
      {key: 'a', width: 130, keep: 1},
      {key: 'b', width: 84, keep: 2},
      {key: 'c', width: 84, keep: 3},
    ],
    check(api) {
      const fails = []
      fails.push(...same(api.visibleAt(370), ['name', 'a', 'b'], '宽 370'))
      fails.push(...same(api.visibleAt(379), ['name', 'a', 'b'], '宽 379'))
      fails.push(...same(api.visibleAt(380), ['name', 'a', 'b', 'c'], '宽 380'))
      fails.push(...same(api.visibleAt(384), ['name', 'a', 'b', 'c'], '宽 384'))
      const main = api.mainWidthAt(500)
      if (main !== 500 - 298) fails.push(`宽 500：主列分到 ${main}，期望 ${500 - 298}（500 − 固定列 298）`)
      return fails
    },
  },
]

/** 跑一份用例集，返回逐条结果。adapter(case) 把用例的列声明翻成实现的入参面。 */
export function runCases(adapter) {
  return CASES.map(c => {
    let fails
    try {
      fails = c.check(adapter(c))
    } catch (e) {
      fails = [`抛错：${e && e.message ? e.message : String(e)}`]
    }
    return {id: c.id, facet: c.facet, note: c.note, ok: fails.length === 0, fails}
  })
}
