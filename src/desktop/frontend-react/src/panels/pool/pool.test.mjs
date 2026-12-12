import assert from 'node:assert/strict'
import {fmtMoney, fmtRate, shortDate} from '../../lib/format.ts'
import {fitBlocks} from '../../core/tier.ts'
import {
  boardText,
  columnsAt,
  countText,
  daysText,
  defaultSort,
  derivedThemeGroups,
  filterRows,
  filterYztRows,
  firstTheme,
  formatScreenWhy,
  industryTop,
  isSortKey,
  ladderTopDown,
  POOL_COLUMNS,
  POOL_PLANS,
  POOL_TABS,
  poolTabOf,
  presetRouteOf,
  promoteText,
  rowFrom,
  SCREEN_COLUMNS,
  screenRowsToPoolRows,
  sealBuckets,
  sealStructure,
  segOf,
  SEAL_BUCKET_LABELS,
  snapshotFrom, poolCountsPacket, poolFootLabel, poolSourceLine, unknownPools,
  sortRows,
  tabColumns,
  themeGroups,
  timeText,
  viewOf,
  viewRows,
} from './model.ts'
import {BLOCKS} from '../sentiment/model.ts'
import {clearPoolScreen, loadPoolScreen, peekPoolScreen, poolScreenDate, poolScreenStatus} from './screenState.ts'
import {sentimentMetrics} from '../sentiment/metrics.ts'

// 运行：node --experimental-strip-types src/panels/pool/pool.test.mjs
// 覆盖卡面第 7 条要求：首板/连板筛选、缺值排序（缺值排末、真实 0 照常参与）、errors 透传（未知 ≠ 0）、窄格降列。
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// —— 造行：wire 形状（Go 的 *T 取不到就不下发 → 这里直接不写该键）——
const st = (patch = {}) => rowFrom({code: '600000', name: '浦发银行', ...patch})
const codes = rows => rows.map(r => r.code)

// ===== rowFrom / snapshotFrom：未知 → null，真实 0 → 0 =====
{
  const r = st({price: null, change_pct: '', turnover: '3.5', seal_breaks: 0})
  eq(r.price, null, 'null 价格 → null')
  eq(r.changePct, null, '空串涨幅 → null（不是 0）')
  eq(r.turnover, 3.5, '数字字符串按数字收')
  eq(r.sealBreaks, 0, '真实 0（当天没开过板）保留为 0')
  eq(r.industry, null, '空行业 → null')
  eq(r.firstSeal, '', '缺首封时间 → 空串')
  eq(r.code, '600000', '代码原样保留（不带前缀）')
}

{
  const d = snapshotFrom({
    date: '20261106',
    fetched_at: '15:00:05',
    dt: [], yzt: [],
    counts: {zt: 42, zb: 0, lian_ban: 7, seal_rate: 83.3, max_names: [' 某某 ', '']},
    ladder: [{boards: 5, count: 1, names: ['甲'], codes: ['300750']}, {boards: 0, count: 9}],
    zt: [{code: '300750', name: '宁德时代', board_count: 5}, {code: '600519', name: '贵州茅台', board_count: 1}],
    errors: {ZB: '炸板池没取到'},
  })
  eq(d.errors, {ZB: '炸板池没取到'}, 'errors 原样透传')
  eq(d.counts.zb, 0, 'Go 明确返回的数值由 errors 判定可信度')
  eq(d.counts.maxNames, ['某某'], '最高板名单去空白、丢空串')
  eq(d.ladder.length, 1, 'boards<=0 的天梯段丢掉')
  eq(d.zb, [], '缺的池子给空数组')
  eq(d.zt.length, 2, '涨停行全部保留（筛选在视图层做）')
  ok(d.counts.sealRate === 83.3, '封板率是百分数原值')

  const d2 = snapshotFrom({errors: {ZT: 'x'}})
  eq(d2.date, null, '无 date → null（不写空串）')
  d2.errors.ZT = '改过了'
  eq(snapshotFrom({errors: {ZT: 'x'}}).errors.ZT, 'x', '每次快照各自一份 errors（不共享引用）')
}

{
  const archive = snapshotFrom({
    date: '20261106', requested_date: '20261109', layer: 'frozen',
    provider: 'eastmoney-push2ex', fetched_at: '2026-11-07 18:30:00',
    counts: {zt: 0, zb: 0, dt: 1, yzt: 0, seal_rate: 0},
    zt: [], zb: null, dt: [{code: '600000'}], yzt: [],
    errors: {THS: '增补缺失'},
  })
  eq(archive.date, '20261106', '保留真实数据日期，区别于请求日')
  eq(archive.requestedDate, '20261109')
  eq(archive.fetchedAt, '2026-11-07 18:30:00', '采集日和交易日独立')
  eq(unknownPools(archive), ['ZB'], '缺池不能冒充 0；增补错误不是池缺项')
  eq(poolCountsPacket(archive).zt, 0, '明确的空池仍是 0')
  eq(poolCountsPacket(archive).zb, null, '未知池传 null')
  eq(poolCountsPacket(archive).seal_rate, null, '缺炸板时封板率未知')
  ok(poolSourceLine(archive, archive.date).includes('归档 · 数据日 2026-11-06 · 东财'))
  ok(!poolSourceLine(archive, archive.date).includes('同花顺'), '不补未知供应商')
  eq(poolFootLabel(archive, archive.date), '东财 · 归档 2026-11-06', '页脚摘要带归档与数据日')
  const unsourced = snapshotFrom({date: '20261106', zt: [], zb: [], dt: [], yzt: []})
  eq(poolFootLabel(unsourced, unsourced.date), '2026-11-06 · 来源未记录', '缺来源时保留数据日在前，来源缺失合并成一句')
  eq(poolSourceLine(unsourced, unsourced.date), '数据日 2026-11-06 · 来源与采集时间未记录', '完整说明也不连写多个未知')
  eq(snapshotFrom({date: '20261106', fetched_at: '15:00:05'}).fetchedAt, null, '不拿交易日期补采集时间')
  eq(poolCountsPacket(snapshotFrom({zt: [], zb: [], dt: [], yzt: []})).zt, null, '省略的计数字段保持未知')
  const metrics = sentimentMetrics(archive, {trade_date: '20261109'})
  eq(metrics.find(row => row.id === 'zt_count')?.value, 0, '情绪取归档池的已确认零值')
  eq(metrics.find(row => row.id === 'zt_count')?.delta, null, '交易日错配不计算今昨对比')
  eq(metrics.find(row => row.id === 'zb_count')?.value, null, '情绪保持炸板池缺失')
}

// ===== 首板 / 连板筛选：未知不冒充任何一边 =====
{
  const rows = [
    st({code: 'A', board_count: 1}),
    st({code: 'B', board_count: 2}),
    st({code: 'C', board_count: 4}),
    st({code: 'D'}),                      // board_count 未知
    st({code: 'E', board_count: 0}),      // 0 是有效值，但不是首板也不是连板
  ]
  eq(codes(filterRows(rows, 'all')), ['A', 'B', 'C', 'D', 'E'], '全部不过滤')
  eq(codes(filterRows(rows, 'first')), ['A'], '首板 = board_count 恰好 1')
  eq(codes(filterRows(rows, 'lb')), ['B', 'C'], '连板 = board_count >= 2')
  ok(!filterRows(rows, 'first').some(r => r.boardCount == null), '未知板数不进首板')
  ok(!filterRows(rows, 'lb').some(r => r.boardCount == null), '未知板数不进连板')
  eq(filterRows(rows, 'lb').length + filterRows(rows, 'first').length, 3, '首板 + 连板 = 已知板数的分歧')
}

// ===== 排序：缺值排末（升降序都排末）、真实 0 照常参与 =====
{
  const rows = [
    st({code: 'N1', seal_breaks: 0, first_seal: '09:40:00'}),
    st({code: 'N2'}),                      // 未知
    st({code: 'N3', seal_breaks: 3, first_seal: '10:00:00'}),
    st({code: 'N4', seal_breaks: 0, first_seal: '09:31:00'}),
    st({code: 'N5', seal_breaks: 1, first_seal: '14:00:00'}),
  ]
  eq(codes(sortRows(rows, 'breaks', true)), ['N4', 'N1', 'N5', 'N3', 'N2'], '升序：0,0,1,3,未知在末')
  eq(codes(sortRows(rows, 'breaks', false)), ['N3', 'N5', 'N4', 'N1', 'N2'], '降序：未知仍在末（同值仍按首封升序）')
  const dflt = defaultSort('zt')
  eq(dflt, {key: 'board', asc: false}, '涨停池默认按连板降序')
  eq(defaultSort('zb'), {key: 'first', asc: true}, '炸板池默认按首封升序')

  // 同值按首封升序，再按代码，保证渲染顺序稳定
  const same = [
    st({code: '600002', board_count: 2, first_seal: '10:00:00'}),
    st({code: '600001', board_count: 2, first_seal: '10:00:00'}),
    st({code: '600003', board_count: 2, first_seal: '09:30:00'}),
  ]
  eq(codes(sortRows(same, 'board', false)), ['600003', '600001', '600002'], '同值：首封升序 → 代码升序')
  const noSeal = [st({code: 'X2', board_count: 3}), st({code: 'X1', board_count: 3})]
  eq(codes(sortRows(noSeal, 'board', false)), ['X1', 'X2'], '都没首封时间时退到代码排序')
  eq(codes(sortRows([st({code: 'M1', name: ''}), st({code: 'M2', name: '宁德时代'})], 'name', true)), ['M2', 'M1'], '按名称时空名排末')
}

// ===== viewRows：页签取行 → 筛选 → 排序 =====
{
  const d = snapshotFrom({
    zt: [
      {code: '600001', name: '甲', board_count: 1},
      {code: '600002', name: '乙', board_count: 3},
      {code: '600003', name: '丙'},
    ],
    zb: [
      {code: '600009', name: '炸', first_seal: '10:30:00', board_count: 9},
      {code: '600008', name: '早', first_seal: '09:35:00', board_count: 1},
    ],
  })
  eq(codes(viewRows(d, 'zt', 'all', 'board', false)), ['600002', '600001', '600003'], '连板降序、未知在末')
  eq(codes(viewRows(d, 'zt', 'first', 'board', false)), ['600001'], '首板筛选')
  eq(codes(viewRows(d, 'zt', 'lb', 'board', false)), ['600002'], '连板筛选')
  eq(codes(viewRows(d, 'zb', 'lb', 'board', false)), ['600009', '600008'], '炸板页签不吃首板/连板筛选')
  eq(codes(viewRows(d, 'zb', 'all', 'first', true)), ['600008', '600009'], '炸板池按首封升序')
  eq(viewRows(null, 'zt', 'all', 'board', false), [], '没有快照 → 空表')
}

// ===== errors 透传：没取到显示「—」，不是 0 =====
{
  eq(countText(0, true), '—', '池子没取到：0 显示「—」，不写 0 家')
  eq(countText(0, false), '0', '真的 0 家照常写 0')
  eq(countText(1234, false), '1,234', '整数带千分位')
  ok(!isSortKey('industry'), '不可排序的列不是 SortKey')
  ok(isSortKey('seal') && isSortKey('board'), '可排序列收得进 params')
  eq(poolTabOf('zb'), 'zb', '页签参数')
  eq(poolTabOf('nope'), 'zt', '非法页签回落涨停池')
  eq(segOf('lb'), 'lb', '筛选参数')
  eq(segOf(undefined), 'all', '无筛选 = 全部')
}

// ===== 窄格先挤压与降列（R-WB-195 / R-WB-196）：名称列先保可读宽度，次要列先压窄、压到底才整列收起 =====
{
  const plan = (w, tab = 'zt') => columnsAt(w, tab)
  const keys = (w, tab) => plan(w, tab).cols.map(c => c.key)
  const widthsAt = (w, tab = 'zt') => POOL_PLANS[tab].widthsAt(w)

  eq(keys(0), ['name'], '极窄时只剩名称列')
  eq(plan(0).flexW, 124, '名称列至少留住 4 个汉字 + ★/榜 徽章 + 内边距')
  // 涨停页签列序：优先保住核心对比数字（名称 涨幅 连板 首封 现价 封单 成交额 流通市值 换手），空间紧时先收次要列（振幅/形态/原因/行业）
  eq(keys(310), ['name', 'change_pct', 'board', 'first'], '310 宽：名称 + 涨幅 + 连板 + 首封')
  eq(POOL_PLANS.zt.threshold('change_pct'), 190, '涨幅 190 进来')
  eq(POOL_PLANS.zt.threshold('board'), 256, '连板 256 进来')
  eq(POOL_PLANS.zt.threshold('first'), 304, '首封 304 进来')
  eq(POOL_PLANS.zt.threshold('price'), 368, '现价 368 进来')
  eq(widthsAt(368).width.get('price'), 64, '现价以最小可读宽 64 进来')
  eq(widthsAt(368).mainWidth, 124, '现价出现时名称列正好压在底线 124')
  eq(POOL_PLANS.zt.threshold('seal'), 442, '封单 442 进来')
  eq(POOL_PLANS.zt.threshold('amount'), 514, '成交额 514 进来')
  eq(POOL_PLANS.zt.threshold('float_mv'), 596, '流通市值 596 进来')
  eq(POOL_PLANS.zt.threshold('board_type'), 940, '形态在次要位置 940 才进来')
  eq(POOL_PLANS.zt.threshold('amplitude'), 998, '振幅排最末 998 才进来')

  // 判据 A：任何一档名称列都不小于最小可读宽度；可见列数随宽度单调不减；已显示的列位置不动
  let prev = []
  for (let w = 0; w <= 1200; w += 5) {
    const p = plan(w)
    const lay = widthsAt(w)
    ok(p.flexW >= 124, `宽度 ${w}：名称列只剩 ${p.flexW}px`)
    ok(p.cols[0].key === 'name', `宽度 ${w}：名称列在第一位`)
    ok(p.cols.length >= prev.length, `宽度 ${w}：列数不减`)
    eq(p.cols.map(c => c.key).slice(0, prev.length), prev, `宽度 ${w}：已显示的列位置不动`)
    // 每列都落在 [最小可读宽, 声明宽] 之间，且这一档总宽不超容器（主列分完正好铺满）
    let sum = p.flexW
    for (const c of p.cols) {
      if (c.key === 'name') continue
      const got = lay.width.get(c.key)
      const floor = c.min ?? c.width
      ok(got >= floor && got <= c.width, `宽度 ${w}：${c.label} 实际 ${got} 在 [${floor}, ${c.width}]`)
      sum += got
    }
    // 比最窄一档还窄时主列按底线兜住（表格交给外层横滑，R-WB-167），只在这一档以上校验铺满
    if (w >= POOL_COLUMNS.find(c => c.mainMin != null).mainMin) ok(sum <= w, `宽度 ${w}：可见列 + 主列合计 ${sum} 不超容器`)
    prev = p.cols.map(c => c.key)
  }
  // 可见集合不变时，同一列的实际宽随容器宽单调不减（只有某列出现/消失那一档会换位一次）
  for (const key of ['change_pct', 'board', 'amount', 'reason']) {
    let last = 0
    let lastCount = -1
    for (let w = 0; w <= 1200; w += 5) {
      const lay = widthsAt(w)
      const got = lay.width.get(key) ?? 0
      if (lay.visible.size === lastCount) ok(got >= last, `${key} 在 ${w} 宽时不小于上一档（${last} → ${got}）`)
      last = got
      lastCount = lay.visible.size
    }
  }

  // 判据 B：600 宽时核心对比数字（首封/连板/现价/封单/成交额/流通市值）全部完整保留，次要列（形态/振幅/原因）先让位
  const k600 = keys(600)
  ok(k600.includes('first') && k600.includes('board') && k600.includes('price'), '600 宽时首封/连板/现价在')
  ok(k600.includes('seal') && k600.includes('amount') && k600.includes('float_mv'), '600 宽时封单/成交额/流通市值完整保留')
  ok(!k600.includes('board_type') && !k600.includes('amplitude') && !k600.includes('reason'), '600 宽时形态/振幅/涨停原因已先收起')
  ok(keys(1200).length === tabColumns('zt').length, '够宽时涨停页签列全开')

  // hidden 与 visible 互补且覆盖当前页签的全部列
  const at = plan(360)
  eq([...at.cols.map(c => c.key), ...at.hidden].sort(), tabColumns('zt').map(c => c.key).sort(), '可见 + 收起 = 涨停页签的全部列')
  eq(at.hidden.filter(k => at.cols.some(c => c.key === k)), [], '一列不会同时可见又收起')

  // 各页签的列集合（FR-01/FR-02）
  eq([...POOL_TABS], ['zt', 'zb', 'yzt', 'dt'], '四个池子页签')
  const zbAll = keys(9999, 'zb')
  ok(!zbAll.includes('board') && !zbAll.includes('reason'), '炸板页签不显示连板/原因')
  ok(!zbAll.includes('prev_board') && !zbAll.includes('promote'), '炸板页签不显示昨板/晋级')
  ok(!zbAll.includes('board_type') && !zbAll.includes('seal'), '炸板页签不显示形态/封单')
  eq(zbAll.length, POOL_COLUMNS.length - 6, '炸板页签其余列照常')
  const yztAll = keys(9999, 'yzt')
  ok(yztAll.includes('prev_board') && yztAll.includes('promote'), '昨涨停页签有昨板/晋级')
  ok(yztAll.includes('first') && yztAll.includes('last') && yztAll.includes('amplitude'), '昨涨停页签有首末封/振幅')
  ok(!yztAll.includes('board') && !yztAll.includes('board_type') && !yztAll.includes('seal') && !yztAll.includes('breaks'), '昨涨停页签不显示连板/形态/封单/炸板')
  eq(yztAll.length, POOL_COLUMNS.length - 5, '昨涨停页签其余列照常')
  const dtAll = keys(9999, 'dt')
  ok(dtAll.includes('last') && dtAll.includes('seal') && dtAll.includes('amplitude'), '跌停页签有末封/封单/振幅')
  ok(!dtAll.includes('first') && !dtAll.includes('breaks') && !dtAll.includes('reason'), '跌停页签不显示首封/炸板/原因')
  eq(dtAll.length, POOL_COLUMNS.length - 7, '跌停页签其余列照常')

  // 命名筛选结果列（含「依据」）：窄档仍先保名称，「依据」排在列尾
  const screenAt = (w) => columnsAt(w, 'zt', true)
  const sc320 = screenAt(320)
  ok(sc320.cols[0].key === 'name' && sc320.flexW >= 80, '筛选结果 320 宽：名称列仍守底线')
  ok(sc320.cols.some(c => c.key === 'why'), '筛选结果 320 宽：依据列已在')
  eq(screenAt(9999).cols.length, SCREEN_COLUMNS.length, '够宽时筛选结果列全开')
  eq([...screenAt(600).cols.map(c => c.key), ...screenAt(600).hidden].sort(), SCREEN_COLUMNS.map(c => c.key).sort(), '筛选结果可见 + 收起 = 全部列')
  const wide = screenAt(9999).cols.map(c => c.key)
  ok(wide.includes('why') && wide[wide.length - 1] === 'why', '依据列排在列尾')

  // 每个可排序列的 key 都是合法 SortKey（表头点了能进 params）
  for (const c of POOL_COLUMNS) {
    if (c.sort) ok(isSortKey(c.sort), `${c.label} 的排序键合法`)
  }
  // 恰好一个主列（名称）；其余列都写了固定宽度，声明了最小可读宽的都在 (0, 声明宽] 内
  eq(POOL_COLUMNS.filter(c => c.mainMin != null).map(c => c.key), ['name'], '只有名称列是主列')
  for (const c of POOL_COLUMNS) {
    if (c.mainMin != null) continue
    ok(typeof c.width === 'number' && c.width > 0, `${c.label} 有固定列宽`)
    if (c.min != null) ok(c.min > 0 && c.min <= c.width, `${c.label} 的最小可读宽在 (0, 声明宽] 内`)
  }
}

// ===== 短线情绪的窄格降列（core/tier 的 fitBlocks）=====
{
  const mode = (w, h) => {
    const f = fitBlocks(BLOCKS, {w, h})
    return {heat: f.mode('heat'), pair: f.mode('pair'), grid: f.mode('grid3'), foot: f.mode('foot'), heatVar: f.variant('heat'), pairVar: f.variant('pair'), gridVar: f.variant('grid3')}
  }
  const wide = mode(760, 520)
  eq([wide.heat, wide.pair, wide.grid, wide.foot], ['full', 'full', 'full', 'full'], '宽格四块全显示')
  eq([wide.pairVar, wide.gridVar], [null, null], '宽格用并排原形')

  const mid = mode(280, 300)
  eq(mid.heat, 'full', '核心数保留')
  eq(mid.pairVar, 'stack', '200–299 宽：两块改上下叠')
  eq(mid.grid, 'omit', '高度不够时三小块先让位')

  const wide340 = mode(340, 520)
  eq(wide340.pairVar, null, '>=300 宽用并排原形')

  const narrow = mode(200, 420)
  eq(narrow.heat, 'full', '最小宽 200 时核心四数仍在（四数折行）')
  eq(narrow.pair, 'full', '连板结构/晋级还在')
  eq(narrow.pairVar, 'stack', '窄格用上下叠')
  eq(narrow.grid, 'omit', '窄格先收三小块')

  const short = mode(760, 100)
  eq(short.heat, 'full', '矮格只留核心数')
  eq(short.heatVar, 'lean', '矮格放不下分位行：核心数照留，不画分位')
  eq(short.pair, 'omit', '矮格收掉连环两块')
  eq(short.grid, 'omit', '矮格收掉三小块')

  eq(SEAL_BUCKET_LABELS.length, 4, '首封四段')
}

// ===== 显示文本 =====
{
  eq(boardText(1), '首板', '1 板写首板')
  eq(boardText(5), '5 板', '多板写 N 板')
  eq(boardText(null), '—', '未知板数写「—」')
  eq(daysText(st({days: 3, boards: 2})), '3天2板', '几天几板摘要')
  eq(daysText(st({days: 2, boards: 2})), '', '天数等于板数不写')
  eq(daysText(st({days: 3})), '', '缺一不写')
  eq(timeText('09:31:12'), '09:31', '时间截到分')
  eq(timeText(''), '—', '没有时间写「—」')
  eq(fmtMoney(123456789), '1.23亿', '亿级两位小数')
  eq(fmtMoney(123456), '12.35万', '万级两位小数')
  eq(fmtMoney(2345), '2345', '小金额原样取整')
  eq(fmtMoney(null), '—', '未知金额「—」')
  eq(fmtRate(0), '0.00%', '真实 0% 照常写')
  eq(fmtRate(null), '—', '未知百分比「—」')
  eq(shortDate('20261106'), '11-06', '日期转 MM-DD')
  eq(shortDate(''), '', '没有日期给空串')
}

// ===== 首封时段 / 行业 / 封板质量 / 天梯 =====
{
  eq(sealBuckets([st({}), st({code: '2'})]), null, '没有一家有首封时间 → null（不是四段全 0）')
  const b = sealBuckets([
    st({code: 'a', first_seal: '09:25:00'}),
    st({code: 'b', first_seal: '09:35:00'}),
    st({code: 'c', first_seal: '09:36:00'}),
    st({code: 'd', first_seal: '10:30:00'}),
    st({code: 'e', first_seal: '10:31:00'}),
    st({code: 'f', first_seal: '13:00:00'}),
    st({code: 'g', first_seal: '13:01:00'}),
    st({code: 'h'}),
  ])
  eq(b, [2, 2, 2, 1], '首封分段边界（09:35/10:30/13:00 含在上一段，缺时间不计）')

  eq(industryTop([]), null, '没有行 → null')
  const ind = industryTop([
    st({code: '1', industry: '电池'}), st({code: '2', industry: '电池'}),
    st({code: '3', industry: '白酒'}), st({code: '4'}),
  ], 2)
  eq(ind, [{name: '电池', count: 2}, {name: '白酒', count: 1}], '行业取家数 top、缺行业不混入未知桶')
  eq(industryTop([st({}), st({code: '2'})], 5), null, '全缺行业时返回 null（绝不伪造「未知」档）')

  const s = sealStructure([
    st({code: '1', seal_breaks: 0}), st({code: '2', seal_breaks: 0}),
    st({code: '3', seal_breaks: 2}), st({code: '4'}),
  ], [st({code: 'z1'}), st({code: 'z2'}), st({code: 'z3'})])
  eq([s.open, s.back, s.broken, s.unknown, s.known], [2, 1, 3, 1, 6], '封板质量：未开板/回封/未封/未知分开算')
  const s2 = sealStructure([st({seal_breaks: 0})], null)
  eq([s2.broken, s2.known], [null, 1], '炸板池没取到 → 未封是 null（不是 0），不进分母')

  const ladder = ladderTopDown([
    {boards: 1, count: 12, names: [], codes: []},
    {boards: 5, count: 1, names: ['甲'], codes: ['300750']},
    {boards: 3, count: 2, names: [], codes: []},
  ])
  eq(ladder.map(s => s.boards), [5, 3, 1], '天梯最高板在上')
}

// ===== 四页签默认排序与「晋级」（FR-02）=====
{
  eq(defaultSort('zt'), {key: 'board', asc: false}, '涨停默认连板降序')
  eq(defaultSort('zb'), {key: 'first', asc: true}, '炸板默认首封升序')
  eq(defaultSort('yzt'), {key: 'change_pct', asc: false}, '昨涨停默认今日涨幅降序')
  eq(defaultSort('dt'), {key: 'change_pct', asc: true}, '跌停默认跌幅降序（最惨在上）')
  eq(poolTabOf('yzt'), 'yzt', '昨涨停页签参数')
  eq(poolTabOf('dt'), 'dt', '跌停页签参数')
  eq(viewOf('theme'), 'theme', '题材视图参数')
  eq(viewOf('nope'), 'list', '非法视图回落列表')

  eq(promoteText(st({price: 11, limit_price: 11})), '晋级', '现价到涨停价 = 晋级')
  eq(promoteText(st({price: 11.0004, limit_price: 11})), '晋级', '浮点误差内仍算封住')
  eq(promoteText(st({price: 10.99, limit_price: 11})), '断板', '没到涨停价 = 断板')
  eq(promoteText(st({price: null, limit_price: 11})), '—', '缺现价不猜')
  eq(promoteText(st({price: 11, limit_price: null})), '—', '缺涨停价不猜')
}

// ===== 振幅：wire → 视图行（新字段，未知仍为 null）=====
{
  eq(st({amplitude: 6.5}).amplitude, 6.5, '振幅按数字收')
  eq(st({amplitude: ''}).amplitude, null, '空振幅 → null')
  eq(snapshotFrom({zt: [{code: '1', amplitude: 3.2}]}).zt[0].amplitude, 3.2, '快照里的振幅落到视图行')
}

// ===== 题材分组（FR-03）：reason 首词、缺原因隔离不伪造「其他」、消费后端 PoolDerived.themes =====
{
  eq(firstTheme('锂电池+储能'), '锂电池', '按 + 取第一个词')
  eq(firstTheme('固态电池、储能'), '固态电池', '按 、取第一个词')
  eq(firstTheme('算力＋机器人'), '算力', '全角 ＋ 也切')
  eq(firstTheme('低空经济|无人机'), '低空经济', '竖线 | 也切（与 Go PrimaryThemeSplitters 一致）')
  eq(firstTheme('核聚变；超导'), '核聚变', '中文分号 ； 也切')
  eq(firstTheme('芯片;光刻机'), '芯片', '英文分号 ; 也切')
  eq(firstTheme(''), '', '空原因返回空串（绝不伪造其他）')
  eq(firstTheme(null), '', '缺原因返回空串（绝不伪造其他）')
  eq(firstTheme('+储能'), '', '首字符就是分隔符时第一个词为空 → 空串')
  eq(firstTheme('robot', [], '未分类'), 'robot', '自定义 fallback 不影响有原因的')

  const rows = [
    st({code: 'A', name: '甲', reason: '锂电池+储能', board_count: 2, amount: 100}),
    st({code: 'B', name: '乙', reason: '锂电池', board_count: 1, amount: 50}),
    st({code: 'C', name: '丙', reason: '储能', board_count: 3}),
    st({code: 'D', name: '丁', reason: '', amount: 200}),
    st({code: 'E', name: '戊'}),
  ]
  const g = themeGroups(rows)
  eq(g.map(x => x.name), ['锂电池', '储能'], '缺原因的股票被隔离，绝不进「其他」排榜')
  eq(g.map(x => x.rows.length), [2, 1], '真实题材组内家数')
  eq(codes(g[0].rows), ['A', 'B'], '组内按板数降序、首封升序')
  eq([g[0].maxBoard, g[0].amount], [2, 150], '组头：最高板与合计成交额（只加有值的行）')
  eq(g[1].amount, null, '全组都没有成交额 → null（不是 0）')
  eq(themeGroups([]), [], '没有行 → 空分组')

  // 后端 PoolDerived 透传 + derivedThemeGroups 投影
  const snapWithDerived = snapshotFrom({
    date: '20261201',
    counts: {zt: 2, first_board: 1, lian_ban: 1, yzt_promoted: 1, yzt_broken: 1},
    zt: [
      {code: 'A', name: '甲', board_count: 2, amount: 100, reason: '算力+AI'},
      {code: 'B', name: '乙', board_count: 1, amount: 50, reason: '算力'},
    ],
    zb: [],
    dt: [],
    yzt: [
      {code: 'A', name: '甲', promoted: true, price: 11, limit_price: 11},
      {code: 'X', name: '创大涨', promoted: false, price: 22.1, limit_price: 24, change_pct: 10.5},
    ],
    derived: {
      themes: [{name: '算力', count: 2, share_pct: 100, max_board: 2, amount: 150, leader_code: 'A', leader_name: '甲', codes: ['A', 'B']}],
      top3_theme_share_pct: 100,
      theme_missing_count: 0,
      theme_unavailable: false,
    },
  })
  eq(snapWithDerived.counts.firstBoard, 1, '后端 first_board 透传')
  eq([snapWithDerived.counts.yztPromoted, snapWithDerived.counts.yztBroken], [1, 1], '后端 yzt_promoted / yzt_broken 透传')
  eq(promoteText(snapWithDerived.yzt[0]), '晋级', 'promoteText 优先消费后端 promoted=true')
  eq(promoteText(snapWithDerived.yzt[1]), '断板', 'promoteText 优先消费后端 promoted=false（20cm +10.5% 不误算连板）')
  eq(codes(filterYztRows(snapWithDerived.yzt, 'promoted')), ['A'], 'filterYztRows 优先消费后端 promoted')
  const dg = derivedThemeGroups(snapWithDerived, snapWithDerived.zt)
  eq(dg.length, 1, 'derivedThemeGroups 复用后端主线题材分组')
  eq([dg[0].name, dg[0].rows.length, dg[0].amount], ['算力', 2, 150], 'derivedThemeGroups 保留组头统计')

  // THS 缺失时：themes 为空、themeUnavailable=true、top3ThemeSharePct=null
  const snapThsMissing = snapshotFrom({
    date: '20261201',
    zt: [{code: '002197', name: '证通电子', board_count: 5}],
    zb: [], dt: [], yzt: [],
    errors: {THS: 'data.10jqka.com.cn/dataapi/limit_up/limit_up_pool: context deadline exceeded'},
    derived: {themes: [], top3_theme_share_pct: null, theme_missing_count: 1, theme_unavailable: true},
  })
  eq(snapThsMissing.derived?.themeUnavailable, true, 'THS 缺失透传 themeUnavailable=true')
  eq(snapThsMissing.derived?.top3ThemeSharePct, null, 'THS 缺失时 top3ThemeSharePct 为 null（不是 100%）')
  eq(derivedThemeGroups(snapThsMissing, snapThsMissing.zt), [], 'THS 缺失时 derivedThemeGroups 为空')
}

// ===== 命名筛选结果 → 视图行：why 落成「依据」文本 =====
{
  const rows = screenRowsToPoolRows([
    {code: '000002', name: 'B股', price: 11, limit_price: 11, prev_board: 3, why: {prev_board: 3, price: 11}},
    {code: '000001', name: 'A股', why: null},
  ])
  eq(rows[0].why, 'prev_board=3；price=11', '依据按字段名排序、分号分隔')
  eq(rows[0].whyDisplay, '昨 3 板 · 现价 11', '人话版依据列不再裸露英文键名')
  eq(rows[1].why, '', '没有依据时为空串（表格显示「—」）')
  eq(rows[0].prevBoard, 3, '筛选行仍走 rowFrom（未知/真实 0 口径一致）')
  eq(rows[0].price, 11, '价格照常收进视图行')

  eq(formatScreenWhy({prev_board: 4}), '昨 4 板', '昨日涨停依据转中文')
  eq(formatScreenWhy({prev_board: 1}), '昨首板', '昨首板依据转中文')
  eq(formatScreenWhy({max_boards: 5, hit_dates: ['20261105', '20261106']}), '最高 5 板（11-05、11-06）', '最近多板依据转中文')
  eq(formatScreenWhy({date: '20261105', seal_breaks: 2, seal_seconds: 7200}), '11-05 开板 2 次 · 封板耗时 120 分钟', '昨日烂板依据转中文')

  // 预设分类与按源配列：单日同义池对齐原生页签，跨日专题熄灭四池滑块并裁剪无效列
  eq(presetRouteOf('昨日断板'), {source: 'yzt', crossDay: false, impliedTab: 'yzt', impliedYztSeg: 'broken'}, '昨日断板归属昨涨停')
  eq(presetRouteOf('今日炸板')?.impliedTab, 'zb', '今日炸板归属炸板')
  eq(presetRouteOf('最近多板'), {source: 'ladder', crossDay: true, impliedTab: null, impliedYztSeg: 'all'}, '最近多板属于跨日专题')
  const yztScreenCols = columnsAt(999, 'zt', true, '昨日断板').cols.map(c => c.key)
  ok(yztScreenCols.includes('prev_board') && yztScreenCols.includes('promote') && yztScreenCols.includes('why'), '昨涨停类预设展示昨板/晋级/依据')
  ok(!yztScreenCols.includes('board') && !yztScreenCols.includes('seal') && !yztScreenCols.includes('breaks'), '昨涨停类预设不画今日涨停专属空列')
  eq(columnsAt(999, 'zt', true, '最近多板').cols.map(c => c.key), ['name', 'why'], '纯天梯跨日名单只画真实拥有的名称与依据列')

  // 昨涨停池内细分：晋级 / 断板互斥且不吞缺值行
  const yztSample = [
    st({code: 'P1', price: 11, limit_price: 11, prev_board: 2}),
    st({code: 'B1', price: 10.5, limit_price: 11, prev_board: 1}),
    st({code: 'U1', price: null, limit_price: 11}),
  ]
  eq(codes(filterYztRows(yztSample, 'promoted')), ['P1'], '晋级只收封住涨停价的行')
  eq(codes(filterYztRows(yztSample, 'broken')), ['B1'], '断板只收现价低于涨停价的行')
  eq(codes(filterYztRows(yztSample, 'first')), ['B1'], '昨首板细分')
  eq(codes(filterYztRows(yztSample, 'lb')), ['P1'], '昨连板细分')
}

// 命令和面板共享同一次筛选，刷新失败仅保留同一个预设的旧结果。
{
  const panel = 'screen-test'
  const preset = '昨日炸板'
  const first = {name: preset, status: 'ok', date: '20261110', as_of: '2026-11-10',
    fetched_at: '08:15:00', rows: [{code: '600000', name: '甲'}], total: 20, filters: '昨日炸板'}
  let calls = 0
  let finish
  const command = loadPoolScreen(panel, preset, () => {
    calls += 1
    return new Promise(resolve => { finish = resolve })
  })
  const view = loadPoolScreen(panel, preset, () => { throw Error('页面不应再请求') })
  eq(command, view, '命令和页面共用在途请求')
  await Promise.resolve()
  finish(first)
  await command
  eq(calls, 1)
  eq(poolScreenStatus(peekPoolScreen(panel, preset)), 'ok')
  eq(await loadPoolScreen(panel, preset, () => { throw Error('结果已完成，页面直接复用') }), first)
  eq(poolScreenDate(first), '2026-11-10')

  const failed = {...first, status: 'unavailable', date: '20261113', as_of: '2026-11-13', rows: [],
    reason: '该日缺归档'}
  await loadPoolScreen(panel, preset, async () => failed, true)
  const stale = peekPoolScreen(panel, preset)
  eq(poolScreenStatus(stale), 'stale', '刷新失败且有旧结果')
  eq(stale.error, '该日缺归档')
  eq(poolScreenDate(stale.result), '2026-11-10', '失败响应的请求日不覆盖旧结果的实际数据日')
  eq(stale.result.rows, first.rows)
  eq(peekPoolScreen(panel, '今日炸板'), null, '不能跨预设复用旧结果')

  await loadPoolScreen(panel, preset, async () => ({...first, status: 'empty', rows: []}), true)
  eq(poolScreenStatus(peekPoolScreen(panel, preset)), 'empty', '成功确认零命中')
  clearPoolScreen(panel)
  await loadPoolScreen(panel, preset, async () => failed)
  eq(poolScreenStatus(peekPoolScreen(panel, preset)), 'unavailable', '首次筛选失败')
  eq(peekPoolScreen(panel, preset).result, null)
  clearPoolScreen(panel)

  let oldDone
  const old = loadPoolScreen(panel, preset, () => new Promise(resolve => { oldDone = resolve }))
  await loadPoolScreen(panel, '今日炸板', async () => ({...first, name: '今日炸板', status: 'empty', rows: []}))
  oldDone(first)
  await old
  eq(peekPoolScreen(panel, preset), null, '切预设后迟到的请求不能覆盖当前筛选')
  eq(poolScreenStatus(peekPoolScreen(panel, '今日炸板')), 'empty')
  clearPoolScreen(panel)
}

console.log(`PASS pool: ${n} 条断言全部通过`)
