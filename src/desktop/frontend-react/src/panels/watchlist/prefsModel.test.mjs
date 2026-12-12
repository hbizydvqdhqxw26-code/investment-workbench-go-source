import assert from 'node:assert/strict'
import {COLUMNS, DEFAULT_KEYS} from './columns.ts'
import {defaultPrefs, normalizePrefs, readPrefs} from './prefsModel.ts'

// 运行：node --experimental-strip-types src/panels/watchlist/prefsModel.test.mjs
// 旧版 prefs 只有四项；load 必须回落默认表头，且保留列宽/排序/分组栏。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}
function same(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

const opts = {knownKeys: COLUMNS.map(c => c.key), fallbackKeys: [...DEFAULT_KEYS]}

// 1. 没有数据/坏 JSON/非对象 -> 默认
same(defaultPrefs(opts.fallbackKeys), {
  widths: {}, sortKey: '', sortDir: 1, sidebar: true,
  cols: [...DEFAULT_KEYS], preset: '', customPresets: [],
}, '默认偏好')
same(readPrefs(null, opts), defaultPrefs(opts.fallbackKeys), 'null 用默认')
same(readPrefs('{bad', opts), defaultPrefs(opts.fallbackKeys), '坏 JSON 用默认')
same(normalizePrefs(null, opts), defaultPrefs(opts.fallbackKeys), 'null 归一')
same(normalizePrefs([], opts), defaultPrefs(opts.fallbackKeys), '数组归一为默认')

// 2. 旧版四项：保留 widths/排序/分组栏，cols 回落默认
const old = normalizePrefs({
  widths: {name: 120, price: 80, nope: 40, pct: -1, amount: '70'},
  sortKey: 'pct',
  sortDir: -1,
  sidebar: false,
}, opts)
same(old.widths, {name: 120, price: 80}, '旧列宽保留已知正数')
eq(old.sortKey, 'pct', '旧排序键')
eq(old.sortDir, -1, '旧排序方向')
eq(old.sidebar, false, '旧分组栏开合')
same(old.cols, [...DEFAULT_KEYS], '旧数据回落默认表头')
eq(old.preset, '', '旧数据无预设')
same(old.customPresets, [], '旧数据无我的预设')

// 3. 未知排序键 / 排序键已不在表头 -> 回落原始顺序
eq(normalizePrefs({sortKey: 'date'}, opts).sortKey, '', '排序键不在默认表头')
eq(normalizePrefs({cols: ['date'], sortKey: 'date'}, opts).sortKey, 'date', '排序键在表头保留')
eq(normalizePrefs({sortKey: 'nope'}, opts).sortKey, '', '未知排序键')

// 4. cols 过滤/去重/空回落；至少一列（prefs 层归一）
same(normalizePrefs({cols: ['price', 'name', 'nope', 'price']}, opts).cols, ['price', 'name'], 'cols 过滤未知/去重')
same(normalizePrefs({cols: []}, opts).cols, [...DEFAULT_KEYS], '空表头回落默认')
same(normalizePrefs({cols: ['nope', 'p2']}, opts).cols, [...DEFAULT_KEYS], '全不可用回落默认')
same(normalizePrefs({cols: ['date']}, opts).cols, ['date'], '只剩一列保留')

// 5. 隐藏列宽度保留；未知列宽丢弃
const hidden = normalizePrefs({cols: ['name'], widths: {name: 120, price: 88, nope: 50}}, opts)
same(hidden.cols, ['name'], '当前只剩名称')
same(hidden.widths, {name: 120, price: 88}, '隐藏列 price 的宽度仍保留')

// 6. 我的预设：非法项丢弃，预设 id 必须存在
const custom = normalizePrefs({
  customPresets: [
    {id: 'user:1', name: ' 短线 ', cols: ['name', 'price', 'nope']},
    {id: 'user:2', name: '', cols: ['name']},
    {id: 'user:1', name: '重复', cols: ['pct']},
    {id: 'user:3', name: '全无', cols: ['nope']},
    {id: 'user:4', name: '空', cols: []},
    {id: 'user:5', name: '元信息', cols: ['date', 'provider']},
  ],
  preset: 'user:1',
  cols: ['name', 'price'],
}, opts)
same(custom.customPresets, [
  {id: 'user:1', name: '短线', cols: ['name', 'price', 'nope']},
  {id: 'user:3', name: '全无', cols: ['nope']},
  {id: 'user:5', name: '元信息', cols: ['date', 'provider']},
], '预设保留待接入列，过滤空名/空列/重复 id')
eq(custom.preset, 'user:1', '当前预设存在')
eq(normalizePrefs({preset: 'user:3', customPresets: custom.customPresets}, opts).preset, 'user:3', '全不可用的预设也保留 id')
eq(normalizePrefs({preset: 'user:9', customPresets: []}, opts).preset, '', '不存在预设回落自定义')
eq(normalizePrefs({preset: 'p0'}, opts).preset, 'p0', '默认预设')
eq(normalizePrefs({preset: 'nope'}, opts).preset, '', '未知预设')

// 7. sidebar/sortDir 也按旧口径归一
eq(normalizePrefs({sortDir: 0}, opts).sortDir, 1, 'sortDir 只认 -1')
eq(normalizePrefs({sortDir: 1}, opts).sortDir, 1, 'sortDir 升序')
eq(normalizePrefs({sidebar: 0}, opts).sidebar, true, 'sidebar 只认 false')
eq(normalizePrefs({sidebar: false}, opts).sidebar, false, 'sidebar 关')

// 8. readPrefs 正常 JSON
const parsed = readPrefs(JSON.stringify({cols: ['name', 'pct'], sortKey: 'pct', sortDir: -1}), opts)
same(parsed.cols, ['name', 'pct'], 'readPrefs 读 cols')
eq(parsed.sortKey, 'pct', 'readPrefs 读排序')
eq(parsed.sortDir, -1, 'readPrefs 读方向')

console.log(`PASS watchlist.prefsModel: ${n} 条断言全部通过`)
