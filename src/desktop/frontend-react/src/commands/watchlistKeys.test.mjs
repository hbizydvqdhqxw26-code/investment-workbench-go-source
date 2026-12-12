import assert from 'node:assert/strict'
import test from 'node:test'
import {
  runWatchlistRemove,
  runWatchlistRemoveFromGroup,
  undoWatchlistAdd,
  undoWatchlistAddToGroup,
  undoWatchlistBatchAdd,
  undoWatchlistRemove,
  undoWatchlistRemoveFromGroup,
} from './watchlistKeys.ts'

test('runWatchlistRemove 透传原始存储键且校验成功回执', async () => {
  const seen = []
  const res = await runWatchlistRemove({
    async UnFollow(code) {
      seen.push(code)
      return '取消关注成功'
    },
  }, ' hk700 ')
  assert.deepEqual(seen, ['hk700'])
  assert.deepEqual(res, {code: 'hk700', message: '取消关注成功'})

  await assert.rejects(
    () => runWatchlistRemove({async UnFollow() { return '取消关注失败：未找到对应自选记录' }}, 'hk700'),
    /未找到对应自选记录/,
  )
})

test('runWatchlistRemoveFromGroup 透传原始存储键且失败时抛错', async () => {
  const calls = []
  const res = await runWatchlistRemoveFromGroup({
    async RemoveStockGroup(code, name, groupId) {
      calls.push([code, name, groupId])
      return '移除成功'
    },
  }, {groupId: 3, code: ' hk700 ', name: '腾讯控股'})
  assert.deepEqual(calls, [['hk700', '腾讯控股', 3]])
  assert.deepEqual(res, {code: 'hk700', groupId: 3, message: '移除成功'})

  await assert.rejects(
    () => runWatchlistRemoveFromGroup({async RemoveStockGroup() { return '移除失败' }}, {groupId: 3, code: 'hk700'}),
    /移除失败/,
  )
})

test('undoWatchlistRemove 只接受「关注成功」，「已经关注了」或失败必须抛错', async () => {
  assert.equal(await undoWatchlistRemove({async Follow() { return '关注成功' }}, 'sh600519'), '关注成功')
  await assert.rejects(
    () => undoWatchlistRemove({async Follow() { return '已经关注了' }}, 'hk700'),
    /已经关注了/,
  )
  await assert.rejects(
    () => undoWatchlistRemove({async Follow() { return '关注失败' }}, 'hk700'),
    /关注失败/,
  )
})

test('undoWatchlistRemoveFromGroup / Add / AddToGroup / BatchAdd 均校验失败回执并抛错', async () => {
  assert.equal(
    await undoWatchlistRemoveFromGroup({async AddStockGroup() { return '添加成功' }}, {groupId: 2, code: 'sh600519'}),
    '添加成功',
  )
  await assert.rejects(
    () => undoWatchlistRemoveFromGroup({async AddStockGroup() { return '添加失败' }}, {groupId: 2, code: 'hk700'}),
    /添加失败/,
  )
  await assert.rejects(
    () => undoWatchlistAdd({async UnFollow() { return '取消关注失败：未找到对应自选记录' }}, 'sh600519'),
    /未找到对应自选记录/,
  )
  await assert.rejects(
    () => undoWatchlistAddToGroup({async RemoveStockGroup() { return '移除失败' }}, {groupId: 2, code: 'sh600519'}),
    /移除失败/,
  )
  await assert.rejects(
    () => undoWatchlistBatchAdd(
      {async BatchUndoWatchlistAdd() { return '撤销失败：db closed' }},
      {groupId: 2, createdGroup: false, newlyFollowed: ['sh600519'], addedToGroupOnly: []},
    ),
    /撤销失败/,
  )
})
