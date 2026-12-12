import test from 'node:test'
import assert from 'node:assert/strict'
import {realSampleKline} from './sampleRealQuotes.ts'

const PRICE_FIELDS = ['open', 'high', 'low', 'close']

test('宁德时代同一交易日的价、量、额和均价保留档案口径，并用展示区前历史预热', () => {
  const adjusted = realSampleKline('sz300750')
  const unadjusted = realSampleKline('sz300750', 'none')
  assert.equal(adjusted.length, 989)
  assert.equal(adjusted.at(-1).day, '2026-11-05')
  const index = adjusted.findIndex(row => row.day === '2025-06-27')
  assert.ok(index >= 0)
  assert.equal(unadjusted[index].day, adjusted[index].day)
  assert.deepEqual(PRICE_FIELDS.map(field => adjusted[index][field]), ['247.19', '248.14', '240.8', '241.68'])
  assert.deepEqual(PRICE_FIELDS.map(field => unadjusted[index][field]), ['256.5', '257.45', '250.11', '250.99'])
  assert.equal(adjusted[index].preClose, '252.79')
  assert.equal(adjusted[index].volume, '236200.67')
  assert.equal(adjusted[index].amount, '5985026676')
  assert.equal(adjusted[index].turnoverRate, '0.61')
  assert.equal(adjusted[index].avgPrice, '243.9884449')
  assert.equal(unadjusted[index].avgPrice, '253.3873708')
})

test('博纳影业固定档案保留连续成交额检验段', () => {
  const rows = realSampleKline('sz001330')
  const index = rows.findIndex(row => row.day === '2026-10-13')
  assert.ok(index >= 250, '需包含 250 根以上前置预热历史')
  for (let i = index - 250; i <= index + 3; i++) {
    assert.ok(Number(rows[i].amount) > 0, `bar ${i} (${rows[i].day}) 成交额须有效`)
  }
})
