import assert from 'node:assert/strict'
import {test} from 'node:test'
import {okState} from '../../core/feedState.ts'

test('a successful refresh clears details from the previous failed attempt', () => {
  const previous = {
    data: null, asOf: null, fetchedAt: null, quality: 'error', error: '暂未取得板块榜单',
    errorCause: new Error('上一轮取数失败'),
  }
  assert.equal(okState(previous, {data: []}, 'now').errorCause, undefined)
})

test('structured partial keeps zero, unknowns and individual attempts', async () => {
  const {projectBoardRank} = await import('./rankPacket.ts')
  const issues = [{code: 'fallback', severity: 'warn', detail: '东财报价暂不可用'}]
  const tried = [{provider: 'eastmoney-clist', outcome: 'skipped:breaker', ms: 0}]
  const result = projectBoardRank({
    status: 'partial', error: '原有的长错误文本', issues, tried,
    rows: [{code: 'BK0001', name: '样例板块', main_net: 0}],
    as_of_from_rows: false, as_of: '2026-11-24 10:24:32',
  })
  assert.equal(result.data.status, 'partial')
  assert.equal(result.data.rows[0].mainNet, 0)
  assert.equal(result.data.rows[0].mainPct, null)
  assert.equal(result.data.rows[0].leader, null)
  assert.equal(result.data.total, null)
  assert.equal(result.asOf, null)
  assert.deepEqual(result.data.issues, issues)
  assert.deepEqual(result.data.tried, tried)
  assert.equal(result.data.legacyError, null)
  assert.equal(result.partial, '仅显示已取得的板块数据')
  assert.equal(result.retryError, null)
})

test('unavailable retains structured failure details while stale retains the supplied rows', async () => {
  const {BoardRankUnavailable, projectBoardRank} = await import('./rankPacket.ts')
  const tried = [{provider: 'eastmoney-clist', outcome: 'error', detail: 'HTTP 502', ms: 20}]
  assert.throws(() => projectBoardRank({status: 'unavailable', tried}), error => {
    assert.ok(error instanceof BoardRankUnavailable)
    assert.equal(error.message, '暂未取得板块榜单')
    assert.deepEqual(error.source.tried, tried)
    return true
  })
  const cached = projectBoardRank({
    status: 'stale', rows: [{code: 'BK0001', name: '样例板块'}],
    as_of_from_rows: true, as_of: '2026-11-23 15:00:00',
  })
  assert.equal(cached.stale, true)
  assert.equal(cached.data.rows.length, 1)
  assert.equal(cached.asOf, '2026-11-23 15:00:00')
  assert.equal(cached.retryError, '沿用上次取得的板块数据')
})

test('legacy warning text is available only in source details', async () => {
  const {BoardRankUnavailable, projectBoardRank} = await import('./rankPacket.ts')
  const result = projectBoardRank({error: '旧版来源错误', rows: [{code: 'BK0001', name: '样例'}]})
  assert.equal(result.data.status, 'partial')
  assert.equal(result.data.legacyError, '旧版来源错误')
  assert.notEqual(result.partial, '旧版来源错误')
  assert.throws(() => projectBoardRank({error: '旧版来源错误'}), error => {
    assert.ok(error instanceof BoardRankUnavailable)
    assert.equal(error.source.legacyError, '旧版来源错误')
    return true
  })
})
