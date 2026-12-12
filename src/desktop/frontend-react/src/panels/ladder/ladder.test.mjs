import assert from 'node:assert/strict'
import {normalizeAsOf} from '../../lib/contract.ts'
import {normalizeCode, shortDate} from '../../lib/format.ts'
import {
  boardLevels,
  breadthTier,
  cellOf,
  chipLimit,
  chipsOf,
  COL_MIN_W,
  downLevels,
  errorText,
  isRoomy,
  LABEL_W,
  labelWidth,
  ladderDataFrom,
  layoutFor,
  levelTier,
  linkArg,
  MATRIX_MIN_COLS,
  MATRIX_MIN_H,
  matrixMinWidth,
  maxBoardOf,
  maxBoardOfColumns,
  ROOMY_LABEL_W,
  SINGLE_MIN_H,
  SINGLE_MIN_W,
  singleDayOf,
  visibleDayCount,
} from './model.ts'

// 运行：node --experimental-strip-types src/panels/ladder/ladder.test.mjs
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// 输入故意乱序（05 在 06 前），验「最新在左」不依赖后端顺序；errors 里记一天没取到。
const raw = {
  days: [
    {
      date: '20261105',
      total: 40,
      steps: [
        {boards: 1, count: 32, names: ['首板A'], codes: ['300001']},
        {boards: 2, count: 10, names: ['连1', '连2', '连3', '连4', '连5'], codes: ['300002', '300003', '300004', '300005', '300006']},
        {boards: 3, count: 4, names: ['高1', '高2', '高3', '高4'], codes: ['300007', '300008', '300009', '300010']},
      ],
    },
    {
      date: '20261106',
      total: 50,
      steps: [
        {boards: 1, count: 30, names: ['甲', '乙'], codes: ['000001', '600519']},
        {boards: 2, count: 8, names: ['丙', '丁', '戊'], codes: ['600000', '600036', '000002']},
        {boards: 4, count: 2, names: ['己', '庚'], codes: ['600009', '600010']},
      ],
    },
  ],
  fetched_at: '15:01:00',
  errors: {'20261104': '模拟失败：该日涨停池没取到'},
}

// 1. 矩阵组装：最新在左、缺日补一列、缺日不补 0
const data = ladderDataFrom(raw)
eq(data.days.map(d => d.date), ['20261106', '20261105'], 'days 最新在前')
eq(data.columns.map(c => c.date), ['20261106', '20261105', '20261104'], '矩阵列最新在左，缺日也占一列')
ok(data.columns[2].missing, 'errors 里的日期标成缺日列')
eq(data.columns[2].day, null, '缺日没有 day，不能拿 0 家冒充')
eq(data.missing, ['20261104'], '缺日清单最新在前')
eq(data.days.length, 2, '缺日不进 days')
eq(data.fetchedAt, null, '历史汇总的裸时刻不能冒充各日采集时点')
const mixed = ladderDataFrom({days: [
  {date: '20261106', total: 0, layer: 'frozen', provider: 'eastmoney-push2ex', fetched_at: '2026-11-07 19:02:00'},
  {date: '20261109', total: 3, layer: 'live', provider: 'eastmoney-push2ex', fetched_at: '2026-11-09 15:01:00'},
], errors: {'20261105': '缺日'}})
eq(mixed.layer, null, '混合历史不冒充单一来源类型')
eq(mixed.days[1].layer, 'frozen')
eq(mixed.days[1].fetchedAt, '2026-11-07 19:02:00')
eq(mixed.days[1].total, 0, '真空日保留为 0')
eq(mixed.missing, ['20261105'])
eq(data.tradeDatesError, null, '没有交易历失败')
eq(data.errors, {'20261104': '模拟失败：该日涨停池没取到'}, 'errors 原样透传')

// 2. 最高板在上：板级降序，缺日不参与最高板
eq(maxBoardOfColumns(data.columns), 4, '缺日不参与最高板')
eq(boardLevels(data.columns), [4, 3, 2, 1], '最高板在上、首板在下')
eq(maxBoardOf(data.days[0]), 4)
eq(maxBoardOf(null), 0, '没有 steps 不是「1 板」')
eq(downLevels(0), [], '最高 0 板没有行')
eq(downLevels(3), [3, 2, 1])

// 3. 首板只记家数；≥2 板列名字；缺级返回 null
const day06 = data.days[0]
const first = cellOf(day06, 1)
ok(first?.first, '1 板标记为首板')
eq(first?.count, 30, '首板家数')
eq(first?.names, [], '首板不列名')
eq(first?.codes, [], '首板不给代码（不可点）')
eq(cellOf(day06, 2)?.names, ['丙', '丁', '戊'], '≥2 板列名字')
eq(cellOf(day06, 2)?.codes, ['600000', '600036', '000002'], '名称与代码一一对齐')
eq(cellOf(day06, 3), null, '缺该板级返回 null（不补 0 家）')
eq(cellOf(null, 2), null, '缺日返回 null')
eq(cellOf(day06, 0), null, '0 板不是合法板级')
eq(chipsOf(first, 4).chips, [], '首板 chips 为空')
eq(chipsOf(first, 4).more, 0, '首板没有隐藏家数')
const two = cellOf(day06, 2)
eq(chipsOf(two, 2).chips.length, 2, '限 2 枚就画 2 枚')
eq(chipsOf(two, 2).more, 6, '剩下的 6 只用 +N 表示')
eq(chipsOf(two, 99).chips.length, 3, '放大后列全')

// 4. chips 档位（自定）：放大列全 / 单日 6 / 矩阵 4
eq(chipLimit(true, false), 99)
eq(chipLimit(false, true), 6)
eq(chipLimit(false, false), 4)

// 5. 单日竖排取最近一个真实交易日（允许乱序传参）
eq(singleDayOf(data.days)?.date, '20261106')
eq(singleDayOf([...data.days].reverse())?.date, '20261106', '乱序也能取到最近一日')
eq(singleDayOf([]), null)

// 6. 短日期与标准日期
eq(shortDate('20261106'), '11-06')
eq(shortDate('2026-11-06'), '11-06')
eq(shortDate(''), '')
eq(normalizeAsOf('20261106'), '2026-11-06')
eq(normalizeAsOf(''), null)

// 7. 窄格切换（R-WB-149 第 7 条）：先按宽度截日，MATRIX_MIN_COLS 天放不下才改单日竖排
eq(COL_MIN_W, 84, '列最小宽 84：64px 一格放不下四个汉字')
eq(MATRIX_MIN_COLS, 5, '矩阵至少 5 天')
eq(matrixMinWidth(10, LABEL_W), 470, '10 日数据也只按 5 天算最小宽 = 38 + 420 + 12')
eq(matrixMinWidth(3, LABEL_W), 302, '3 天数据的门槛是 3 天')
eq(matrixMinWidth(10, ROOMY_LABEL_W), 478, '放大后左栏 46')
eq(layoutFor(10, 470, 300), 'matrix', '放得下 5 天就画矩阵（多出的日子不画）')
eq(layoutFor(10, 469, 300), 'single', '连 5 天都放不下改单日竖排')
eq(layoutFor(10, 900, MATRIX_MIN_H - 1), 'single', '高不够先退竖排')
eq(layoutFor(10, 900, SINGLE_MIN_H - 1), 'mini', '竖排也不够才退摘要')
eq(layoutFor(10, SINGLE_MIN_W - 1, 300), 'mini', '宽连竖排都不够')
eq(layoutFor(10, 1100, 300), 'matrix', '放大后按 46 左栏重算')

// 7b. 矩阵画几天：⌊(宽 − 左栏 − 内距) / 列最小宽⌋，夹在 0…日数
eq(visibleDayCount(470, LABEL_W, 10), 5, '470px 画 5 天')
eq(visibleDayCount(800, LABEL_W, 10), 8, '800px 画 8 天')
eq(visibleDayCount(1600, ROOMY_LABEL_W, 10), 10, '放得下就画满 10 天，不超过日数')
eq(visibleDayCount(300, LABEL_W, 10), 2, '再窄也只报实际放得下的天数')
eq(visibleDayCount(100, LABEL_W, 10), 0, '连一列都放不下报 0')

ok(isRoomy(1100, 100), 'w≥1100 算放大')
ok(isRoomy(900, 560), '整窗高且宽 ≥900 也算放大')
ok(!isRoomy(800, 600), '800×600 只高不宽，不算放大（否则一格只塞得下一个名字）')
ok(!isRoomy(1099, 559), '都不够不算放大')
eq(labelWidth(1100, 100), ROOMY_LABEL_W)
eq(labelWidth(800, 600), LABEL_W)

// 8. 点名字联动入参：code 用 normalizeCode 补前缀，name 去空白
eq(linkArg('600519', '贵州茅台', normalizeCode), {code: 'sh600519', name: '贵州茅台'})
eq(linkArg('000001', ' 平安银行 ', normalizeCode), {code: 'sz000001', name: '平安银行'})
eq(linkArg('920007', '北交所样本', normalizeCode).code, 'bj920007')
eq(linkArg('sh600519', '已带前缀', normalizeCode).code, 'sh600519')
eq(linkArg('', '没有代码', normalizeCode).code, '', '没有代码不硬编前缀')

// 9. 错误文案：缺日与交易日历分开写
eq(errorText({trade_dates: '超时', '20261104': '失败'}), '交易日历：超时；11-04：失败')

// 10. 坏/空数据：未知保持未知，不补 0
const empty = ladderDataFrom(null)
eq(empty.days.length, 0)
eq(empty.columns.length, 0)
eq(empty.errors, {})
eq(empty.fetchedAt, null)
eq(empty.missing, [])
const noTotal = ladderDataFrom({days: [{date: '20261101', steps: []}]})
eq(noTotal.days[0].total, null, '源没给总数 = 未知，不是 0 家')
// 同一板级重复只留第一条；0 板坏数据过滤
const dedup = ladderDataFrom({days: [{date: '20261101', total: 5, steps: [{boards: 2, count: 3}, {boards: 2, count: 9}, {boards: 0, count: 1}]}]})
eq(dedup.days[0].steps.length, 1, '同一板级只留一行')
eq(dedup.days[0].steps[0].count, 3, '保留第一条')
// names 比 codes 长时按较长一侧补齐空串，下标不串位
const mis = ladderDataFrom({days: [{date: '20261101', total: 1, steps: [{boards: 2, count: 1, names: ['X'], codes: []}]}]})
eq(cellOf(mis.days[0], 2)?.names, ['X'])
eq(cellOf(mis.days[0], 2)?.codes, [''], '缺 code 补空串，不把名字挪到别的代码上')
// errors 里的非日期键不占矩阵列；与真实日同名的错误也不重复占列
const dup = ladderDataFrom({days: [{date: '20261101', total: 1, steps: []}], errors: {'20261101': '同一天也报错', ZT: '整路失败'}})
eq(dup.columns.length, 1, '与真实日同名的 error 不重复占列')
eq(dup.missing.length, 0, '真实日不算缺日')
const nonDate = ladderDataFrom({days: [], errors: {ZT: '四池没取到'}})
eq(nonDate.columns.length, 0, '非日期键不占矩阵列')
eq(nonDate.missing.length, 0)
ok(nonDate.tradeDatesError == null, '非 trade_dates 不冒充交易历失败')

// —— 颜色档（WB-LADDER-COLOR）：高度三档、家数比重三档；未知不猜 ——
eq([levelTier(1), levelTier(2)], [0, 0], '1–2 板不上色（保持中性底）')
eq([levelTier(3), levelTier(4), levelTier(5), levelTier(9)], [1, 2, 3, 3], '3/4/5+ 板逐级加浓，5 板以上同档')
eq(levelTier(0), 0, '0 板（坏数据）不上色')
eq(levelTier(Number.NaN), 0, 'NaN 不上色')
eq(breadthTier(120, [120, 80, 40]), 2, '最重的一天（≥85%）最重档')
eq(breadthTier(102, [120, 80, 40]), 2, '≥85% 都算最重档（差 15% 以内）')
eq(breadthTier(100, [120, 80, 40]), 1, '83%（不足 85%）落到次重档')
eq(breadthTier(80, [120, 80, 40]), 1, '过半（≥50%）次重档')
eq(breadthTier(40, [120, 80, 40]), 0, '其余用次墨')
eq(breadthTier(null, [120, 80]), -1, '没取到家数 = 未知，不给档')
eq(breadthTier(0, [120, 80]), 0, '0 家（真的空）给最轻档，不是未知')
eq(breadthTier(5, [null, null]), -1, '可见各日都没有家数时不猜比例')
eq(breadthTier(5, [5, null]), 2, '缺日不进分母（null 不拉低比例）')

console.log(`PASS ladder: ${n} 条断言全部通过`)
