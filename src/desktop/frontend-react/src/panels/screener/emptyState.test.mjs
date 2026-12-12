import test from 'node:test'
import assert from 'node:assert/strict'
import {watchlistEmptyMessage, screenerEmptyMessage, screenerPendingSummary} from './emptyState.ts'

test('固定分组与尚无自选保持各自空态，不受动态板块旧加载状态影响', () => {
  assert.equal(watchlistEmptyMessage('', '', false, true), '这个分组还没有股票。右键行「加入分组」，或在上方搜索后加入本组。')
  assert.equal(watchlistEmptyMessage('', '', true, false), '还没有自选。在上方搜索代码或名称，点「+自选」加入。')
})

test('动态板块加载中优先显示计算状态，不误报分组为空', () => {
  for (const hasWatchlistRows of [true, false]) {
    assert.equal(watchlistEmptyMessage('board-1', '放量突破', true, hasWatchlistRows), '正在计算动态板块「放量突破」…')
  }
})

test('动态板块计算完成真零命中不混用自选文案', () => {
  for (const hasWatchlistRows of [true, false]) {
    assert.equal(watchlistEmptyMessage('board-1', '放量突破', false, hasWatchlistRows), '动态板块「放量突破」当前命中 0 只标的')
  }
})

test('选股器加载中覆盖零命中和旧瓶颈提示', () => {
  assert.equal(screenerEmptyMessage(true), '正在筛选，请稍候…')
  assert.equal(screenerEmptyMessage(true, '量比'), '正在筛选，请稍候…')
})

test('选股器完成后才显示真零命中或瓶颈', () => {
  assert.equal(screenerEmptyMessage(false), '当前条件下命中 0 只标的')
  assert.equal(screenerEmptyMessage(false, '量比'), '0 命中 · 瓶颈条件：量比')
})

test('首轮筛选无结果时统计显示筛选中，有旧结果时保留统计', () => {
  assert.equal(screenerPendingSummary(true, false), '筛选中…')
  assert.equal(screenerPendingSummary(true, true), null)
  assert.equal(screenerPendingSummary(false, false), null)
  assert.equal(screenerPendingSummary(false, true), null)
})
