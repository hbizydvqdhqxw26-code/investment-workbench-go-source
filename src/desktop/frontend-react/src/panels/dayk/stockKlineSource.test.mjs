import assert from 'node:assert/strict'
import test from 'node:test'
import {daykFeedKey, isTDXDailyHistorySource, sourceLabel, supportsLivePeriod} from './period.ts'
import {daykNoteTone, daykStatusMessage, fetchStockKline} from './stockKlineSource.ts'
import {priceDigits} from '../../lib/format.ts'

test('沪深北个股和交易所指数的日线共用入口，沿用调用方预热根数', async () => {
  const online = {source: 'tencent', adjustment: 'qfq', data: []}
  const legacy = {source: 'sina', adjustment: 'none', data: []}
  const calls = []
  const backend = {
    async GetStockDailyKLineWithActivity(...args) { calls.push(args); return online },
    async GetStockKLineWithFallback(...args) { calls.push(args); return legacy },
  }
  for (const [code, canonical, requested, effective] of [
    ['sh600519', 'sh600519', 'none', 'none'], ['300750.SZ', 'sz300750', 'qfq', 'qfq'],
    ['BJ920047', 'bj920047', 'hfq', 'hfq'], ['000001', 'sz000001', 'qfq', 'qfq'],
    ['000001.SH', 'sh000001', 'qfq', 'none'], ['sz399001', 'sz399001', 'hfq', 'none'],
    ['bj899050', 'bj899050', 'none', 'none'], ['510300.SH', 'sh510300', 'qfq', 'qfq'],
    ['sh563000', 'sh563000', 'none', 'none'], ['sh588000', 'sh588000', 'hfq', 'hfq'],
    ['sz159915', 'sz159915', 'none', 'none'],
  ]) {
    assert.equal(await fetchStockKline(backend, {code, name: '证券'}, '101', 1000, requested), online)
    assert.deepEqual(calls.pop(), [canonical, '证券', 1000, effective])
  }
  for (const [symbol, period, adjust] of [
    [{code: 'sz300750'}, '102', 'none'], [{code: 'sz300750'}, '5', 'none'],
    [{code: 'sz159915'}, '102', 'none'], [{code: 'sz161005'}, '101', 'none'],
    [{code: 'hk00700'}, '101', 'qfq'], [{code: 'bk0475', type: 'sector'}, '101', 'none'],
  ]) {
    assert.equal(await fetchStockKline(backend, symbol, period, 1000, adjust), legacy)
    assert.deepEqual(calls.pop(), [symbol.code, '', period, 1000, adjust])
  }
})

test('没有专用绑定的宿主继续完成通用取数', async () => {
  const empty = {source: 'sina', data: []}
  let calls = 0
  const backend = {
    async GetStockKLineWithFallback(...args) {
      calls++
      assert.deepEqual(args, ['sz300750', '宁德时代', '101', 1000, 'none'])
      return empty
    },
  }
  assert.equal(await fetchStockKline(backend, {code: 'sz300750', name: '宁德时代'}, '101', 1000, 'none'), empty)
  assert.equal(calls, 1)
})

test('同花顺板块日K使用原生代码和不复权，接口不可用时无需旧取数入口', async () => {
  const daily = {source: 'fuyao', adjustment: 'none', data: []}
  const calls = []
  const backend = {
    async GetStockDailyKLineWithActivity(...args) { calls.push(args); return daily },
    async GetStockKLineWithFallback() { assert.fail('同花顺原生板块不能走旧取数入口') },
  }
  const symbol = {code: ' 881121.ti ', name: '行业样本', type: 'sector'}
  assert.equal(await fetchStockKline(backend, symbol, '101', 400, 'qfq'), daily)
  assert.deepEqual(calls, [['881121.TI', '行业样本', 400, 'none']])
  await assert.rejects(fetchStockKline(backend, symbol, '102', 400, 'none'), /881121\.TI/)
  await assert.rejects(fetchStockKline({GetStockKLineWithFallback: backend.GetStockKLineWithFallback}, symbol, '101', 400, 'none'), /881121\.TI/)
  assert.equal(supportsLivePeriod(symbol.code, '101'), true)
  assert.equal(supportsLivePeriod(symbol.code, '102'), false)
  assert.equal(daykFeedKey(symbol.code, 'none'), daykFeedKey('881121.TI', 'none'))
  assert.equal(priceDigits(symbol.code), 3)
})

test('在线周月线传规范代码和请求复权，保留缺少行情的真实原因', async () => {
  const missing = {source: '', note: '没有同口径月线'}
  const backend = {
    async GetStockDailyKLineWithActivity() { assert.fail('月线不应调用日线接口') },
    async GetStockKLineWithFallback(...args) {
      assert.deepEqual(args, ['sz300750', '宁德时代', '103', 420, 'hfq'])
      return missing
    },
  }
  await assert.rejects(fetchStockKline(backend, {code: '300750.SZ', name: '宁德时代'}, '103', 420, 'hfq'), /没有同口径月线/)
})

test('两种通达信历史来源有独立显示名，并使用已收盘历史', () => {
  assert.equal(sourceLabel('tdx-cache'), '通达信本地日线')
  assert.equal(sourceLabel('tdx-online'), '通达信在线历史日线')
  assert.equal(isTDXDailyHistorySource('tdx-cache'), true)
  assert.equal(isTDXDailyHistorySource('tdx-online'), true)
  assert.equal(isTDXDailyHistorySource('tdx-mac'), false)
})

test('提示条等级仅按结构化 status 与 issues 决定，不靠文字猜', () => {
  assert.equal(daykNoteTone('ok', []), 'info')
  assert.equal(daykNoteTone('ok', [{code: 'kline_volume_adjusted', severity: 'info', detail: '复权量'}]), 'info')
  assert.equal(daykNoteTone('partial', []), 'partial')
  assert.equal(daykNoteTone('stale', []), 'partial')
  assert.equal(daykNoteTone('ok', [{code: 'kline_missing_amount', severity: 'warn', detail: '缺成交额'}]), 'partial')
})

test('仅存在结构化 issues 而旧 note 为空时仍生成状态条文案且不重复拼接', () => {
  assert.equal(
    daykStatusMessage('', [{code: 'kline_ex_dividend_intraday', severity: 'info', detail: '今日除权除息，盘中实时柱暂不拼接历史序列'}]),
    '今日除权除息，盘中实时柱暂不拼接历史序列',
  )
  assert.equal(
    daykStatusMessage('腾讯历史日线缺成交额', [{code: 'kline_missing_amount', severity: 'warn', detail: '腾讯历史日线缺成交额'}]),
    '腾讯历史日线缺成交额',
  )
  assert.equal(daykStatusMessage('', []), '')
})
