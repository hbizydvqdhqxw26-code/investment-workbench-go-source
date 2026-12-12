import assert from 'node:assert/strict'
import {CELL_PAD_X, MAIN_MIN_BOX, MAIN_MIN_CONTENT, planColumns} from './tableCols.ts'
import {CASES, runCases} from './columnCases.mjs'

// 运行：node --experimental-strip-types src/lib/tableCols.test.mjs
// 前端视图层规范 §4.1：阈值 = 主列底线 + 常驻列 + Σ(keep ≤ 该列 keep 的列宽)。
// 本文件是 C08 合并后的唯一用例文件：公共用例集（columnCases.mjs）跑留下的一套，
// 另加本套声明面（阈值、常驻、声明错误）的断言。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }
const ok = (v, msg) => { assert.ok(v, msg); n += 1 }
const throws = (fn, msg) => { assert.throws(fn, msg); n += 1 }

// 0. 公共用例集：五个面（主列底线 / 单调不减 / 常驻列 / 优先级 / 滚动口宽度）逐条跑
{
  const rows = runCases(({cols, mainMin}) => {
    const specs = cols.map((c, i) =>
      c.main ? {key: c.key, main: true} : {key: c.key, width: c.width, ...(c.always ? {always: true} : {keep: c.keep ?? i + 1})}
    )
    const plan = planColumns(specs, {mainMin})
    const order = cols.map(c => c.key)
    return {
      visibleAt: w => order.filter(k => plan.visibleAt(w).has(k)),
      mainWidthAt: w => plan.mainWidthAt(w),
    }
  })
  eq(rows.length, CASES.length, '公共用例集条数与用例表一致')
  const bad = rows.filter(r => !r.ok)
  eq(bad.map(r => `${r.id}：${r.fails.join('；')}`), [], '公共用例集全部通过')
}

eq(CELL_PAD_X, 18, '单元格左右内距合计 18（.tbl td 的 14+4）')
eq(MAIN_MIN_BOX, MAIN_MIN_CONTENT + CELL_PAD_X, '主列预算 = 内容 64 + 内距 18 = 82')
eq(planColumns([{key: 'name', main: true}]).mainMin, 82, '默认主列底线 82')
eq(planColumns([{key: 'name', main: true}], {mainMin: 76}).minWidth, 76, '窄面板可以在声明处把底线调到 76')
throws(() => planColumns([{key: 'name', main: true}], {mainMin: 0}), /mainMin 必须是正数/, '底线不是正数要报错')

// 1. 龙虎榜：主列 + 10 列可收（宽度与 model.ts 的声明一致）
const LHB = planColumns([
  {key: 'name', main: true},
  {key: 'net', width: 86, keep: 1},
  {key: 'change', width: 66, keep: 2},
  {key: 'code', width: 84, keep: 3},
  {key: 'close', width: 70, keep: 4},
  {key: 'turnover', width: 62, keep: 5},
  {key: 'mv', width: 82, keep: 6},
  {key: 'buy', width: 80, keep: 7},
  {key: 'sell', width: 80, keep: 8},
  {key: 'reason', width: 120, keep: 9},
  {key: 'deal', width: 84, keep: 10},
])
eq(LHB.minWidth, 82, '龙虎榜最窄 82（只有主列）')
eq(LHB.threshold('net'), 168, '净买额：82 + 86')
eq(LHB.threshold('change'), 234, '涨跌幅：82 + 86 + 66')
eq(LHB.threshold('code'), 318, '代码：+ 84')
eq(LHB.threshold('close'), 388, '收盘价：+ 70（旧手写 376 时主列只剩 70，扣内距 52）')
eq(LHB.threshold('deal'), 896, '成交额：82 + 全部十列 814')
eq(LHB.threshold('name'), null, '主列永不收起')
eq(LHB.widthOf('name'), null, '主列不给固定宽（吃剩余宽度）')
eq(LHB.widthOf('net'), 86, '可收列的固定宽 = 声明宽')
eq([...LHB.visibleAt(167)].join(','), 'name', '167 宽：只剩主列')
eq([...LHB.visibleAt(168)].join(','), 'name,net', '168 宽：净买额进来')
eq([...LHB.visibleAt(317)], ['name', 'net', 'change'], '317 宽：代码还没进来')
eq([...LHB.visibleAt(318)], ['name', 'net', 'change', 'code'], '318 宽：代码进来')
eq(LHB.visibleAt(3000).size, 11, '够宽时 11 列全在')
eq(LHB.visibleAt(Number.NaN).size, 1, '量不到宽（NaN/首帧）按最窄档处理，不炸')
eq(LHB.mainWidthAt(100), 100, '主列在只放主列时吃满容器宽')
eq(LHB.mainWidthAt(318), 318 - 86 - 66 - 84, '主列宽 = 容器宽 − 可见固定列合计')
eq(LHB.mainWidthAt(50), 82, '容器比底线还窄时主列宽按底线报，不报负数')

// 2. 基金排行：操作列常驻 104，名称 196 宽时不再被挤到 14
const FUND = planColumns([
  {key: 'name', main: true},
  {key: 'ops', width: 104, always: true},
  {key: 'nav', width: 78, keep: 1},
  {key: 'daily', width: 70, keep: 2},
  {key: 'type', width: 72, keep: 3},
])
eq(FUND.minWidth, 186, '最窄 82 + 常驻操作 104')
eq(FUND.threshold('nav'), 264, '单位净值：186 + 78（旧手写 196 时名称只剩 14）')
eq(FUND.threshold('daily'), 334, '日涨幅：+ 70')
eq(FUND.threshold('type'), 406, '类型：+ 72')
eq(FUND.threshold('ops'), null, '常驻列永不收起')
eq(FUND.widthOf('ops'), 104, '常驻列只给宽，阈值恒为 null')
eq(FUND.visibleAt(263).has('nav'), false, '263 宽：净值还没进来')
eq(FUND.visibleAt(264).size, 3, '264 宽：名称 + 常驻操作 + 净值')
eq([...FUND.visibleAt(264)].join(','), 'name,ops,nav', '常驻列从最窄一档就在')

// 3. 恒等式本身：任一列出现时，主列正好拿到 82
{
  const specs = LHB
  const widths = [86, 66, 84, 70, 62, 82, 80, 80, 120, 84]
  const keys = ['net', 'change', 'code', 'close', 'turnover', 'mv', 'buy', 'sell', 'reason', 'deal']
  let bad = 0
  for (let i = 0; i < keys.length; i++) {
    const t = specs.threshold(keys[i])
    const shown = widths.slice(0, i + 1).reduce((s, w) => s + w, 0)
    if (t - shown !== MAIN_MIN_BOX) bad += 1
  }
  eq(bad, 0, '每一档：阈值 − 已显示列宽合计 === 主列 82（内容 64）')
}

// 4. 阈值随声明走：同一列加宽 10px，它和后面每一档的阈值都 +10
{
  const base = planColumns([{key: 'name', main: true}, {key: 'a', width: 60, keep: 1}, {key: 'b', width: 50, keep: 2}])
  const wider = planColumns([{key: 'name', main: true}, {key: 'a', width: 70, keep: 1}, {key: 'b', width: 50, keep: 2}])
  eq([base.threshold('a'), base.threshold('b')], [142, 192], '基线：82+60 / +50')
  eq([wider.threshold('a'), wider.threshold('b')], [152, 202], '加宽后两档都跟着 +10，不用手改断点')
}

// 5. 声明错误直接抛（宁可启动就炸，不要静默算出错误断点）
throws(() => planColumns([{key: 'a', width: 60, keep: 1}]), /主列必须恰好一列/, '没有主列要报错')
throws(() => planColumns([{key: 'a', main: true}, {key: 'b', main: true}]), /主列必须恰好一列/, '两个主列要报错')
throws(() => planColumns([{key: 'a', main: true}, {key: 'b', keep: 1}]), /必须给固定宽度/, '可收列没给宽要报错')
throws(() => planColumns([{key: 'a', main: true}, {key: 'b', width: 60}]), /要么常驻、要么给正整数的 keep/, '既非常驻也无优先级要报错')
throws(() => planColumns([{key: 'a', main: true}, {key: 'b', width: 60, always: true, keep: 2}]), /不能既是常驻又带收起优先级/, '常驻 + 优先级要报错')
throws(() => planColumns([{key: 'a', main: true}, {key: 'a', width: 60, keep: 1}]), /列键重复/, '键重复要报错')
throws(() => planColumns([{key: 'a', main: true, width: 80}]), /主列 a 不该再声明宽度/, '主列不能带宽度')

// 6. 池子样（原 columnFit 用例）：主列按 64 起算，窄档先让位、主列不被压到 64 以下
const POOL = planColumns([
  {key: 'name', main: true},
  {key: 'change_pct', width: 66, keep: 1},
  {key: 'first', width: 52, keep: 2},
  {key: 'board', width: 78, keep: 3},
  {key: 'price', width: 62, keep: 4},
  {key: 'seal', width: 70, keep: 5},
], {mainMin: 64})
{
  eq([...POOL.visibleAt(200)].join(','), 'name,change_pct,first', '200 宽：涨幅、首封在，连板还没进来')
  eq(POOL.mainWidthAt(200), 200 - 66 - 52, '200 宽：主列分到 82（每档都不小于 64）')
  let bad = 0
  for (let w = 200; w <= 900; w++) if (POOL.mainWidthAt(w) < 64) bad += 1
  eq(bad, 0, '200→900 每一像素：主列都不小于 64')
}

// 7. keep 决定谁先让位（成分股形：先收现价，涨幅留得久）
const CONS = planColumns([
  {key: 'name', main: true},
  {key: 'price', width: 100, keep: 3},
  {key: 'change', width: 68, keep: 1},
  {key: 'inflow', width: 84, keep: 2},
], {mainMin: 96})
{
  ok(CONS.visibleAt(240).has('change'), '涨幅应当比现价留得久')
  ok(!CONS.visibleAt(240).has('price'), '现价应当先被收掉')
  ok(!CONS.visibleAt(240).has('inflow'), '主力净流入按 keep 2 排在现价之前，240 宽还放不下')
  ok(CONS.visibleAt(260).has('inflow'), '260 宽：主力净流入先于现价回来')
  ok(!CONS.visibleAt(260).has('price'), '260 宽：现价仍然收着')
  eq([...CONS.visibleAt(260)].join(','), 'name,change,inflow', '可见列按声明顺序排，不按 keep 排')
}

// 8. 可压缩列（R-WB-196）：空间不足先按优先级压窄到最小可读宽，压到底才收列
{
  const SQ = planColumns([
    {key: 'name', main: true},
    {key: 'a', width: 100, min: 60, keep: 1},
    {key: 'b', width: 80, min: 50, keep: 2},
    {key: 'c', width: 60, min: 40, keep: 3},
  ], {mainMin: 82})
  eq(SQ.minWidth, 82, '压缩表的最窄宽仍是主列底线（常驻列没有）')
  eq(SQ.threshold('a'), 142, 'a 出现于 82 + 60（用最小可读宽算，不用期望宽）')
  eq(SQ.threshold('b'), 192, 'b 出现于 + 50')
  eq(SQ.threshold('c'), 232, 'c 出现于 + 40')
  eq([...SQ.visibleAt(141)], ['name'], '141 宽：a 还差 1 像素')
  eq([...SQ.visibleAt(142)].join(','), 'name,a', '142 宽：a 以最小可读宽进来')
  eq(SQ.widthAt('a', 142), 60, 'a 刚出现时就是最小可读宽 60')
  eq(SQ.widthAt('a', 200), 68, '200 宽：只剩 8px 余量，先给最要紧的 a（60 → 68）')
  eq(SQ.widthAt('b', 200), 50, '200 宽：b 还在最小可读宽')
  eq(SQ.mainWidthAt(200), 82, '200 宽：主列守住底线 82')
  eq([...SQ.widthsAt(200).width].join(','), 'a,68,b,50', 'widthsAt 一次给全可见固定列的实际宽')
  eq(SQ.widthsAt(232).width.get('c'), 40, '232 宽：c 以最小可读宽进来，三列都在')
  eq(SQ.mainWidthAt(400), 400 - 100 - 80 - 60, '400 宽：列拿满期望宽后，余下都给主列')
  eq(SQ.widthAt('a'), 100, '不传宽度时 widthAt 返回期望宽（兼容不压缩的视图）')
  eq(SQ.widthAt('name', 400), null, '主列没有固定宽')
  eq(SQ.widthsAt(Number.NaN).mainWidth, 82, '量不到宽（NaN/首帧）按最窄档处理')

  // 相邻两档之间（可见集合不变时）每列的实际宽只增不减；主列任何一档都不低于底线
  let badInner = 0
  let badFloor = 0
  let prevLay = SQ.widthsAt(0)
  for (let w = 1; w <= 600; w++) {
    const lay = SQ.widthsAt(w)
    if (lay.mainWidth < 82) badFloor += 1
    const sameSet = lay.visible.size === prevLay.visible.size
    if (sameSet) {
      for (const k of ['a', 'b', 'c']) {
        const before = prevLay.width.get(k)
        const now = lay.width.get(k)
        if (before != null && now != null && now < before) badInner += 1
      }
    }
    prevLay = lay
  }
  eq(badInner, 0, '可见集合不变时 0→600 逐像素：列宽不回退（窄时不抖）')
  eq(badFloor, 0, '0→600 逐像素：主列都不低于 82')

  // 某一列出现的那一档，其余可见列正好都压到最小可读宽（换列的落差最小：新列按最小宽进来，别人不多让）
  for (const [key, t] of [['b', SQ.threshold('b')], ['c', SQ.threshold('c')]]) {
    const lay = SQ.widthsAt(t)
    ok(lay.visible.has(key), `${key} 在阈值 ${t} 出现`)
    let allMin = true
    for (const s of [{key: 'a', min: 60}, {key: 'b', min: 50}, {key: 'c', min: 40}]) {
      const got = lay.width.get(s.key)
      if (got != null && got !== s.min) allMin = false
    }
    ok(allMin, `${key} 出现这一档：其余列都压在最小可读宽（${t}）`)
  }

  // 隐藏顺序固定：keep 大的先收（c → b → a），收列前一刻已压到最小可读宽
  eq([...SQ.visibleAt(231)].join(','), 'name,a,b', '231 宽：c 收起（keep 3 先让位）')
  eq(SQ.widthAt('c', 231), 40, '看不看的见只由阈值决定；收起列按最小宽报，不报负数')
  eq([...SQ.visibleAt(191)].join(','), 'name,a', '191 宽：b 也收起')
  eq([...SQ.visibleAt(141)].join(','), 'name', '141 宽：a 收起，只剩主列')
}
{
  // 常驻列声明 min：可以压窄，但永不收起
  const AL = planColumns([
    {key: 'name', main: true},
    {key: 'ops', width: 104, min: 80, always: true},
    {key: 'x', width: 60, min: 40, keep: 1},
  ], {mainMin: 82})
  eq(AL.minWidth, 162, '最窄宽 = 主列 82 + 常驻列最小宽 80')
  eq([...AL.visibleAt(0)].join(','), 'name,ops', '再窄常驻列也在')
  eq(AL.widthAt('ops', 0), 80, '极窄时常驻列压到最小可读宽')
  eq(AL.widthAt('ops', 300), 104, '够宽时常驻列回到声明宽')
  eq(AL.threshold('x'), 202, 'x 出现于 162 + 40')
}

// 9. 最小可读宽的声明错误：宁可启动就炸，也不要静默算出压不动的列
throws(() => planColumns([{key: 'name', main: true}, {key: 'a', width: 60, min: 70, keep: 1}]), /不能大于声明宽/, '最小宽大于声明宽要报错')
throws(() => planColumns([{key: 'name', main: true}, {key: 'a', width: 60, min: 0, keep: 1}]), /最小可读宽必须是正数/, '最小宽为 0 要报错')
throws(() => planColumns([{key: 'name', main: true, min: 60}]), /不该再声明宽度\/最小宽/, '主列不能声明最小宽（底线用 mainMin）')

console.log(`PASS tableCols: ${n} 条断言全部通过`)
