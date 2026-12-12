import assert from 'node:assert/strict'
import test from 'node:test'
import {
  cleanSymbolName,
  ensureSymbolName,
  isCodeLikeSymbolName,
  knownSymbolName,
  rememberSymbolName,
  rememberSymbolNames,
  resetSymbolNameCacheForTest,
  resolveSymbolDisplayName,
} from './symbolName.ts'

test('isCodeLikeSymbolName / cleanSymbolName rejects raw or formatted codes', () => {
  assert.equal(isCodeLikeSymbolName('', 'sh600410'), true)
  assert.equal(isCodeLikeSymbolName('sh600410', 'sh600410'), true)
  assert.equal(isCodeLikeSymbolName('SH600410', 'sh600410'), true)
  assert.equal(isCodeLikeSymbolName('600410', 'sh600410'), true)
  assert.equal(isCodeLikeSymbolName('600410.SH', 'sh600410'), true)
  assert.equal(isCodeLikeSymbolName('华胜天成', 'sh600410'), false)

  assert.equal(cleanSymbolName('sh600410', 'sh600410'), undefined)
  assert.equal(cleanSymbolName('  华胜天成  ', 'sh600410'), '华胜天成')
})

test('rememberSymbolNames and resolveSymbolDisplayName recover real name when symbol has code-like name', () => {
  resetSymbolNameCacheForTest()
  rememberSymbolNames([
    {code: 'sh600410', name: '华胜天成'},
    {code: 'sz000001', name: 'sz000001'},
  ])
  assert.equal(knownSymbolName('600410'), '华胜天成')
  assert.equal(knownSymbolName('SH600410'), '华胜天成')
  assert.equal(knownSymbolName('sz000001'), undefined)
  assert.equal(resolveSymbolDisplayName({code: 'sh600410', name: 'sh600410'}), '华胜天成')
  assert.equal(resolveSymbolDisplayName({code: 'sh600410'}), '华胜天成')
  assert.equal(resolveSymbolDisplayName({code: 'sz000001', name: '平安银行'}), '平安银行')
})

test('ensureSymbolName deduplicates lookups and distinguishes index vs stock with same 6 digits', async () => {
  resetSymbolNameCacheForTest()
  let calls = 0
  const search = async (q) => {
    calls++
    assert.equal(q, '000001')
    return [
      {ts_code: '000001.SZ', symbol: '000001', name: '平安银行'},
      {ts_code: '000001.SH', symbol: '000001', name: '上证指数'},
    ]
  }
  const [a, b] = await Promise.all([
    ensureSymbolName('sh000001', search),
    ensureSymbolName('SH000001', search),
  ])
  assert.equal(a, '上证指数')
  assert.equal(b, '上证指数')
  assert.equal(calls, 1)
  assert.equal(knownSymbolName('sh000001'), '上证指数')

  const stock = await ensureSymbolName('sz000001', search)
  assert.equal(stock, '平安银行')
  assert.equal(calls, 2)

  rememberSymbolName('sh600410', '华胜天成')
  const cached = await ensureSymbolName('sh600410', async () => {
    throw new Error('should not query when already cached')
  })
  assert.equal(cached, '华胜天成')
})

test('ensureSymbolName negative cache expires after TTL so catalog warmup recovers', async () => {
  resetSymbolNameCacheForTest()
  let now = 1_000
  let ready = false
  let calls = 0
  const search = async () => {
    calls++
    return ready ? [{ts_code: '600410.SH', name: '华胜天成'}] : []
  }
  assert.equal(await ensureSymbolName('sh600410', search, () => now), undefined)
  assert.equal(calls, 1)
  // TTL 内不重复打库
  now += 5_000
  assert.equal(await ensureSymbolName('sh600410', search, () => now), undefined)
  assert.equal(calls, 1)
  // TTL 过期且目录就绪后自动恢复
  ready = true
  now += 31_000
  assert.equal(await ensureSymbolName('sh600410', search, () => now), '华胜天成')
  assert.equal(calls, 2)
})
