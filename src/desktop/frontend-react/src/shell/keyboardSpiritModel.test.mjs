import test from 'node:test'
import assert from 'node:assert/strict'
import {
  pinyinInitials,
  searchKeyboardSpirit,
  shouldTriggerBlindTyping,
  toSpiritStock,
} from './keyboardSpiritModel.ts'

test('pinyinInitials extracts Chinese initials and preserves ASCII', () => {
  assert.equal(pinyinInitials('贵州茅台'), 'gzmt')
  assert.equal(pinyinInitials('宁德时代'), 'ndsd')
  assert.equal(pinyinInitials('平安银行'), 'payh')
  assert.equal(pinyinInitials('首板涨停'), 'sbzt')
})

test('shouldTriggerBlindTyping respects modifiers and editable fields', () => {
  assert.equal(shouldTriggerBlindTyping({key: '6'}), true)
  assert.equal(shouldTriggerBlindTyping({key: 'g'}), true)
  assert.equal(shouldTriggerBlindTyping({key: 'k', ctrlKey: true}), false)
  assert.equal(shouldTriggerBlindTyping({key: 'a', inEditable: true}), false)
  assert.equal(shouldTriggerBlindTyping({key: 'a', modalOpen: true}), false)
  assert.equal(shouldTriggerBlindTyping({key: 'Enter'}), false)
})

test('toSpiritStock uses the shared C02 exchange table for bare codes', () => {
  for (const [tsCode, code] of [
    ['900901', 'sh900901'],
    ['920001', 'bj920001'],
    ['430047', 'bj430047'],
    ['510300', 'sh510300'],
  ]) {
    const item = toSpiritStock({ts_code: tsCode, name: '样本'})
    assert.equal(item?.code, code, tsCode)
    assert.equal(item?.code6, tsCode, `${tsCode} code6`)
  }
})

test('toSpiritStock lets an explicit known market disambiguate a bare code', () => {
  assert.equal(toSpiritStock({ts_code: '000001', market: 'SH', name: '上证指数'})?.code, 'sh000001')
})

test('searchKeyboardSpirit matches code, pinyin, dynamic boards, quick codes, and > commands', () => {
  const stocks = [
    toSpiritStock({ts_code: '600519.SH', name: '贵州茅台', cnspell: 'GZMT'}),
    toSpiritStock({ts_code: '300750.SZ', name: '宁德时代'}),
  ].filter(Boolean)
  const src = {
    stocks,
    dynamicBoards: [
      {id: 'dyn_yzt', name: '昨日涨停', matchedCount: 33, avgChangePct: 2.15, pinyin: pinyinInitials('昨日涨停')},
    ],
    groups: [
      {id: 1, name: '核心龙头', count: 8, pinyin: pinyinInitials('核心龙头')},
    ],
    boards: [
      {code: 'BK0475', name: '银行', pinyin: pinyinInitials('银行')},
    ],
    commands: [
      {id: 'theme.set', description: '切换浅色或暗色主题', risk: 'read', undoable: false},
    ],
  }

  const byCode = searchKeyboardSpirit('600519', src)
  assert.equal(byCode[0]?.kind, 'stock')
  assert.equal(byCode[0]?.title, '贵州茅台')

  const byPy = searchKeyboardSpirit('ndsd', src)
  assert.equal(byPy[0]?.kind, 'stock')
  assert.equal(byPy[0]?.title, '宁德时代')

  const byQuick = searchKeyboardSpirit('xg', src)
  assert.equal(byQuick[0]?.kind, 'quick')
  assert.equal(byQuick[0]?.badge, 'XG')

  const byDyn = searchKeyboardSpirit('zrzt', src)
  assert.ok(byDyn.some(item => item.kind === 'dynamicBoard' && item.title === '昨日涨停'))

  const cmdOnly = searchKeyboardSpirit('>theme', src)
  assert.equal(cmdOnly.length, 1)
  assert.equal(cmdOnly[0]?.kind, 'command')
  assert.equal(cmdOnly[0]?.title, 'theme.set')
})
