import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {join} from 'node:path'
import {historicalComparison, historicalMembers} from './historicalResults.ts'
import {distributionDataset, formatCell, metricScale} from './resultModel.ts'

const snapshot = date => ({as_of: date + ' 15:00:00', timezone: 'Asia/Shanghai', mode: 'retrospective',
  source_file: date + '/facts.json', source_sha256: date, full_market: {value: null, reason: '固定样本'}})
function sample() {
  const side = {up_pct_including_flat: 0, median_return_pct: null, covered_amount_yuan: 100,
    return_bin_counts: {ge7: 0}}
  const coverage = {requested_symbols: 10, covered_symbols: 8, missing_symbols: 2}
  return {projection: 'market_snapshot.compare', provider: 'test', as_of: '2026-11-05 15:00:00',
    status: 'partial', errors: {sample: '测试缺口'}, note: '日涨幅变化不是持有期收益',
    data: {earlier_snapshot: snapshot('2026-11-04'), later_snapshot: snapshot('2026-11-05'),
      common_sample: {earlier: side, later: {...side, up_pct_including_flat: 25},
        return_coverage: coverage, amount_coverage: {...coverage, covered_symbols: 10, missing_symbols: 0},
        deltas: {up_pct_including_flat_delta: 25, median_return_pct_delta: null,
          covered_amount_yuan_delta: 0, return_bin_counts_delta: {ge7: 0}}}}}
}
test('零、缺数、百分点与独立样本范围在数据绑定后仍不同', () => {
  const packet = sample(), before = JSON.stringify(packet), doc = historicalComparison(packet)
  const rows = doc.blocks[0].rows
  assert.equal(formatCell(rows[0].before, rows[0].unit), '0.00%')
  assert.equal(rows[0].changeUnit, '百分点')
  assert.equal(formatCell(rows[2].after, rows[2].unit), '—')
  assert.match(rows[0].scope, /有效 8/)
  assert.match(rows[3].scope, /有效 10/)
  assert.equal(doc.status, 'partial')
  assert.ok(doc.notes.includes('测试缺口'))
  assert.equal(JSON.stringify(packet), before)
  const distribution = distributionDataset(doc.blocks[1].rows)
  assert.equal(distribution[0][1], null)
  assert.equal(distribution[8][1], 0)
})
test('不可用不回退到最新、错误类型不猜、非法数值不伪装成零', () => {
  const p = sample()
  assert.deepEqual(historicalComparison({...p, status: 'unavailable', data: null}).blocks, [])
  assert.throws(() => historicalComparison({...p, projection: 'market_state'}))
  p.data.common_sample.later.up_pct_including_flat = '25'
  assert.throws(() => historicalComparison(p))
})
test('同一模板换日期和数值无需修改渲染器', () => {
  const a = sample(), b = sample()
  b.data.earlier_snapshot = snapshot('2026-11-03')
  b.data.later_snapshot = snapshot('2026-11-04')
  b.data.common_sample.later.up_pct_including_flat = 50
  const one = historicalComparison(a), two = historicalComparison(b)
  assert.deepEqual(one.blocks.map(b => b.kind), two.blocks.map(b => b.kind))
  assert.notEqual(one.beforeLabel, two.beforeLabel)
  assert.equal(two.blocks[0].rows[0].after, 50)
})
test('真实两日结果与成员保持数值、版本和查询范围', {skip: !process.env.RESEARCH_ACCEPTANCE_DIR}, () => {
  const load = name => JSON.parse(readFileSync(join(process.env.RESEARCH_ACCEPTANCE_DIR, name), 'utf8').replace(/^\uFEFF/, ''))
  for (const file of ['compare-0304.json', 'compare-0405.json']) {
    const p = load(file), doc = historicalComparison(p), c = p.data.common_sample
    assert.equal(doc.blocks[0].rows[0].before, c.earlier.up_pct_including_flat)
    assert.equal(doc.blocks[0].rows[3].after, c.later.covered_amount_yuan)
    assert.equal(doc.blocks[1].rows[8].after, c.later.return_bin_counts.ge7)
    assert.equal(doc.blocks[0].rows[0].evidence[1].revision, p.data.later_snapshot.source_sha256)
  }
  const p = load('members-page1.json'), doc = historicalMembers(p)
  assert.equal(doc.blocks[0].rows.length, p.returned_rows)
  assert.equal(doc.blocks[0].rows[0].cells.after, p.data.rows[0].later.return_pct.value)
  assert.equal(doc.blocks[0].rows[0].cells.delta, p.data.rows[0].return_pct_delta)
})

test('图形保留零基线、固定百分比范围及负值；未知不变成零', () => {
  const doc = historicalComparison(sample()), row = doc.blocks[0].rows[0]
  const percent = metricScale(row)
  assert.equal(percent.min, 0); assert.equal(percent.max, 100)
  assert.equal(percent.position(25), 0.25)
  const signed = metricScale({before: -2, after: 3})
  assert.ok(signed.min <= -2 && signed.max >= 3)
  assert.ok(signed.position(-2) < signed.position(0) && signed.position(0) < signed.position(3))
  assert.equal(formatCell(null, '%'), '—')
  assert.equal(metricScale({before: 0, after: 0}).position(0), 0)
})
test('不可用消息去重，已知日期错误显示中文', () => {
  const message = 'Dates must be adjacent in both frozen source observation calendars.'
  const doc = historicalComparison({...sample(), status: 'unavailable', data: null, note: message, errors: {date: message}})
  assert.deepEqual(doc.notes, ['当前查询仅支持相邻快照，请使用两份快照对比模式。'])
})

test('整组涨跌幅缺失保持未知，不伪造零分布', () => {
  const p = sample(), c = p.data.common_sample
  c.earlier.return_bin_counts = null
  c.later.return_bin_counts = null
  c.deltas.return_bin_counts_delta = null
  const doc = historicalComparison(p)
  assert.equal(doc.blocks[0].rows[1].before, null)
  assert.equal(doc.blocks[0].rows[1].after, null)
  assert.ok(doc.blocks[1].rows.every(row => row.before === null && row.after === null && row.change === null))
})