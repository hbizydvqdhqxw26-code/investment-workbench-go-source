import test from 'node:test'
import assert from 'node:assert/strict'
import {klineActivityOf} from './activity.ts'

test('日 K 同口径成交均价与未知字段', () => {
  const bar = {volume: '20000', volumeUnit: 'shares', amount: '400000', turnoverRate: '0.88', preClose: '19'}
  const adjusted = klineActivityOf(bar, 'eastmoney', 'sz300750', 'qfq')
  assert.equal(adjusted.volume, 200)
  assert.equal(adjusted.avgPrice, null)
  assert.equal(adjusted.preClose, null)
  assert.equal(klineActivityOf({...bar, avgPrice: '18.5'}, 'sample-aligned', 'sz300750', 'qfq').avgPrice, 18.5)
  assert.equal(klineActivityOf(bar, 'eastmoney', 'sz300750', 'none').avgPrice, 20)
  assert.equal(klineActivityOf({...bar, amount: '0'}, 'sina', 'sz300750', 'none').amount, null)
  assert.equal(klineActivityOf(bar, 'tdx-mac', 'sz300750', 'qfq').turnover, null)
  assert.equal(klineActivityOf(bar, 'sample-minute-simulated', 'sz300750', 'none').avgPrice, null)
})

test('通达信历史接受逐日换手，只用数据源验证过的成交均价', () => {
  const bar = {volume: '37386231', amount: '8805734400', turnoverRate: '0.87748393'}
  for (const source of ['tdx-cache', 'tdx-online']) {
    const withFields = klineActivityOf({...bar, avgPrice: '235.534'}, source, 'sz300750', 'none')
    assert.equal(withFields.volume, 373862.31)
    assert.equal(withFields.turnover, 0.87748393)
    assert.equal(withFields.avgPrice, 235.534)
    assert.equal(klineActivityOf(bar, source, 'sz300750', 'none').avgPrice, null)
    assert.equal(klineActivityOf({...bar, turnoverRate: ''}, source, 'sz300750', 'none').turnover, null)
  }
})

test('在线入口只用明确单位，指数和 ETF 保留量额', () => {
  const row = {volume: '1234500', amount: '5467000', turnoverRate: '0.8', avgPrice: '4.428'}
  assert.equal(klineActivityOf(row, 'tickflow', 'sh510300', 'none', true).volume, null)
  const etf = klineActivityOf({...row, volumeUnit: 'shares'}, 'tickflow', '510300.SH', 'none', true)
  assert.equal(etf.volume, 12345)
  assert.equal(etf.amount, 5467000)
  assert.equal(etf.turnover, null)
  const index = klineActivityOf({...row, volumeUnit: 'hands'}, 'fuyao', 'sh000001', 'none', true)
  assert.equal(index.volume, 1234500)
  assert.equal(index.amount, 5467000)
  assert.equal(index.turnover, null)
  assert.equal(index.avgPrice, null)
})

test('扶摇复权成交量不进入原量指标，保留独立真实成交额', () => {
  const primary = {
    volume: '20770128', volumeUnit: 'shares', volumeAdjusted: true,
    amount: '8805734827', turnoverRate: '0.88', avgPrice: '235.53',
  }
  const waiting = klineActivityOf(primary, 'fuyao', 'sz300750', 'hfq', true)
  assert.equal(waiting.volume, null)
  assert.equal(waiting.turnover, null)
  assert.equal(waiting.avgPrice, null)
  assert.equal(waiting.amount, 8805734827)
  const verified = klineActivityOf({...primary, volume: '37386231', volumeAdjusted: false, avgPriceEstimated: true},
    'fuyao', 'sz300750', 'hfq', true)
  assert.equal(verified.volume, 373862.31)
  assert.equal(verified.turnover, 0.88)
  assert.equal(verified.avgPrice, 235.53)
  assert.equal(verified.avgPriceEstimated, true)
})
