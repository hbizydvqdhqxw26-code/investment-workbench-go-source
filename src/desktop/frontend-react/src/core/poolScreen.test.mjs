import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {SCREEN_PRESETS, screenPool, sealHoldSeconds} from './poolScreen.ts'

// 运行：node --experimental-strip-types src/core/poolScreen.test.mjs
// 人机共用样例（R-WB-205/206 SC-04/SC-05）：Go 的 TestScreenPoolVectors 与这里的 mock 读同一个
// contracts/pool_screen_vectors.json，逐条比对 status、total 与命中代码顺序；预设清单与
// contracts/pool_presets.json 逐项一致（清单漂移当场红）。

const contract = name => JSON.parse(readFileSync(new URL(`../../../../marketdata/contracts/${name}`, import.meta.url), 'utf8'))
let n = 0
const ok = (cond, msg) => { assert.ok(cond, msg); n += 1 }
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }

// ===== 清单镜像：与契约逐项一致（改契约必须同时改 Go 注册表与这里）=====
{
  const c = contract('pool_presets.json')
  eq(SCREEN_PRESETS.presets, c.presets, '9 个预设的名字/批次/口径/依赖与契约一致')
  eq(SCREEN_PRESETS.fields, c.filter_fields, '可过滤字段、类型与单位与契约一致')
  eq(SCREEN_PRESETS.ops, c.ops, '运算符与契约一致')
  eq(SCREEN_PRESETS.theme_split, c.theme_grouping.split, '题材切分符与契约一致')
  eq(SCREEN_PRESETS.theme_fallback, c.theme_grouping.fallback, '题材兜底名与契约一致')
  eq(SCREEN_PRESETS.fields.length, 19, '19 个可过滤字段')
  ok(SCREEN_PRESETS.fields.every(f => f.unit !== '' || f.kind === 'time' || f.kind === 'text'), '数值字段都写了单位（C04 词表）')
}

// ===== 样例：从冻结快照造取数深口，与 Go 的 installScreenStub 同形 =====
const f = contract('pool_screen_vectors.json')
const days = Object.keys(f.snapshots).sort()
const base = f.base_date
const prev = days.filter(d => d < base).pop()
const recent = [...new Set([...days, ...f.ladder.days.map(day => day.date)])].filter(d => d <= base).sort().slice(-5)
const src = {
  today: base,
  prev,
  recent,
  snapshotFor: (date) => f.snapshots[date || base] ?? null,
  ladder: () => f.ladder,
  historyFor: (date) => f.snapshots[date] ?? null,
}
ok(days.includes(base) && prev === '20261110' && recent.length === 5, '样例快照覆盖基准日、前一交易日与近 3 个交易日')

eq(f.cases.length >= 15, true, '样例至少 15 条')
for (const c of f.cases) {
  const got = screenPool(c.query, src)
  const label = `${c.preset || '（结构化过滤）'}${c.note ? ` · ${c.note}` : ''}`
  eq(got.status, c.status, `${label}：status`)
  eq(got.total, c.total, `${label}：total`)
  eq(got.rows.map(r => r.code), c.codes, `${label}：命中代码与顺序`)
}

// ===== 命中依据：人机同一份 why（表格「依据」格与模型拿到的逐行一致）=====
{
  const yzt = screenPool({preset: '昨日涨停', date: '2026-11-11'}, src)
  eq(yzt.rows[0].why, {prev_board: 3}, '昨日涨停按昨板降序，第一行带昨板依据')
  const broken = screenPool({preset: '昨日断板', date: '2026-11-11'}, src)
  eq(broken.rows[0].why, {prev_board: 2, price: 10, limit_price: 10.5, change_pct: -2}, '断板行带价格与涨停价依据')
  const multi = screenPool({preset: '最近多板', date: '2026-11-11'}, src)
  eq(multi.rows[0].why, {max_boards: 3, hit_dates: ['20261110', '20261111']}, '最近多板带最高板与命中日期')
  const rotten = screenPool({preset: '昨日烂板', date: '2026-11-11'}, src)
  eq(rotten.rows[0].code, '000010', '烂板命中 J 股')
  eq(rotten.rows[0].why.seal_seconds, 7200, '烂板持续交易时长跨午休不计（10:00→13:30 = 7200 秒）')
}

// ===== 取不到与命中 0 家分开（SC-03）=====
{
  const none = screenPool({preset: '昨日炸板', date: '2026-11-11'}, {...src, historyFor: () => null})
  eq(none.status, 'unavailable', '历史取不到 = unavailable（不拿空名单冒充没有）')
  ok(!!none.reason && none.rows.length === 0, 'unavailable 带原因、没有命中行')
  const bad = screenPool({preset: '不存在的预设', date: '2026-11-11'}, src)
  eq(bad.status, 'unavailable', '清单里没有的预设 = unavailable')
  const empty = screenPool({preset: '昨日涨停', date: '2026-11-11', filters: [{field: 'change_pct', op: '>=', value: 999}]}, src)
  eq([empty.status, empty.total, empty.rows.length], ['empty', 3, 0], '命中 0 家 = empty，基数仍是 3')
  const badField = screenPool({preset: '昨日涨停', date: '2026-11-11', filters: [{field: 'nope', op: '>=', value: 1}]}, src)
  eq(badField.status, 'unavailable', '不认识的字段先校验、直接 unavailable')
}

// 多日条件只报告实际覆盖，部分取到而无命中仍属 partial。
{
  const partialLadder = {...f.ladder, days: f.ladder.days.filter(day => day.date !== base), errors: {[base]: '缺这一天'}}
  const partial = screenPool({preset: '最近多板', filters: [{field: 'price', op: '>=', value: 999}]},
    {...src, ladder: () => partialLadder})
  eq(partial.status, 'partial')
  eq(partial.rows.length, 0)
  eq(partial.errors[base], '缺这一天')
  eq(partial.date, '20261110')
}
// ===== 烂板时长口径：午休 11:30–13:00 不计 =====
{
  const cases = [
    ['09:30:00', '09:30:00', 0, '同一时刻 = 0 秒'],
    ['09:25:00', '09:30:00', 300, '五秒不跨段'],
    ['11:20:00', '11:40:00', 600, '跨午休 11:20→11:40：扣掉 11:30–11:40 的重叠，只剩 10 分钟'],
    ['10:00:00', '13:30:00', 7200, '10:00→13:30 扣掉午休 5400 秒'],
    ['11:00:00', '11:30:00', 1800, '正好停在午休起点'],
    ['13:00:00', '13:10:00', 600, '正好从午休结束起算'],
    ['', '09:30:00', null, '缺首封 = 未知'],
    ['09:30:00', '', null, '缺末封 = 未知'],
    ['10:00:00', '09:00:00', null, '末封早于首封 = 认不出'],
  ]
  for (const [a, b, want, msg] of cases) eq(sealHoldSeconds(a, b), want, msg)
}

console.log(`PASS poolScreen: ${n} 条断言全部通过（清单镜像 + ${f.cases.length} 条人机共用样例 + 依据/缺数/烂板口径）`)
