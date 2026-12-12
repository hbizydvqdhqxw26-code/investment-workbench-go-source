import assert from 'node:assert/strict'
import {
  DEFAULT_SETTINGS, createSaveLoop, createSettingsDoc, parseSettings, serializeSettings, themeFromGo,
} from './settingsFile.ts'

// 运行：node --experimental-strip-types src/core/settings.test.mjs
// 对应 WB-PORT-SETTINGS-FE 验收：读档 / 写档 / 坏档 / 防抖 / 写失败重试（纯逻辑在 settingsFile.ts）。

let n = 0
function eq(actual, expected, msg) {
  assert.deepEqual(actual, expected, msg)
  n++
}

const sleep = ms => new Promise(r => setTimeout(r, ms))

function fakeStorage() {
  const map = new Map()
  const fail = new Set()
  const kv = {
    map,
    fail,
    getItem: k => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => {
      if (fail.has(k)) throw new Error('QuotaExceededError')
      map.set(k, String(v))
    },
  }
  return kv
}

// 1. 解析：空档 / 正常档 / 坏 JSON / 版本不认识 / 单字段不合法
eq(parseSettings(null).empty, true, '没有档 → empty')
eq(parseSettings(null).value, DEFAULT_SETTINGS, '空档取默认值')
eq(parseSettings('').empty, true, '空串也算没有档')

const good = {v: 1, theme: 'dark', upDown: 'green-up', density: 'compact', refreshMs: 10000, savedAt: '2026-11-09T04:00:00.000Z'}
const p1 = parseSettings(JSON.stringify(good))
eq(p1.broken, false, '正常档不算坏档')
eq(p1.repaired, false, '正常档不需要修')
eq(p1.value, {theme: 'dark', upDown: 'green-up', density: 'compact', refreshMs: 10000}, '四项都读出来')
eq(p1.savedAt, '2026-11-09T04:00:00.000Z', 'savedAt 读出来')

eq(parseSettings('{oops').broken, true, '坏 JSON → 坏档')
eq(parseSettings('[]').broken, true, '不是对象 → 坏档')
eq(parseSettings('{"v":9,"theme":"dark"}').broken, true, '版本不认识 → 坏档')

const p2 = parseSettings(JSON.stringify({v: 1, theme: 'neon', upDown: 'green-up', density: 'compact', refreshMs: 4000}))
eq(p2.broken, false, '单字段不合法不算整份坏档（不备份，回写即修）')
eq(p2.repaired, true, '标成已修')
eq(p2.value.theme, DEFAULT_SETTINGS.theme, '主题回默认')
eq(p2.value.refreshMs, DEFAULT_SETTINGS.refreshMs, '刷新间隔只认 3/5/10 秒，4000 回默认')
eq(p2.value.upDown, 'green-up', '合法字段保留')

// 2. 序列化 → 解析 往返、Go 主题初值
const line = serializeSettings({theme: 'system', upDown: 'red-up', density: 'standard', refreshMs: 5000}, 'T')
eq(parseSettings(line).value, {theme: 'system', upDown: 'red-up', density: 'standard', refreshMs: 5000}, '往返一致')
eq(JSON.parse(line).v, 1, '带上版本号')
eq(JSON.parse(line).savedAt, 'T', '带上 savedAt')
eq(themeFromGo(true), 'dark', 'Go darkTheme=true → 深色')
eq(themeFromGo(false), 'light', 'Go darkTheme=false → 浅色')
eq(themeFromGo(undefined), 'light', '读不到 → 浅色')

// 3. 存档读写：写进去 → 读出来；坏档备份到 .broken；读不出来要报 error 而不是当成空档
{
  const kv = fakeStorage()
  const doc = createSettingsDoc(() => kv)
  eq(doc.read(), {raw: null, error: null}, '空存储：没有档、没有错')
  const w = doc.write({theme: 'dark', upDown: 'green-up', density: 'compact', refreshMs: 10000}, 'T1')
  eq(w.ok, true, '写成功')
  eq(doc.read().raw, serializeSettings({theme: 'dark', upDown: 'green-up', density: 'compact', refreshMs: 10000}, 'T1'), '读回来的就是写进去的')
  eq(doc.backup('{oops'), true, '原档备份成功')
  eq(kv.getItem(doc.backupKey), '{oops', '坏档落在 .broken 里')
  eq(kv.getItem(doc.key)?.includes('"dark"'), true, '备份不改原档')
  kv.fail.add(doc.key)
  eq(doc.write(DEFAULT_SETTINGS, 'T2').ok, false, '存储拒绝写 → ok:false 带 error')
}

// 4. 防抖：600ms 内的多次改动只落一次，且是最后一次的值
{
  const kv = fakeStorage()
  const doc = createSettingsDoc(() => kv)
  const states = []
  let value = {...DEFAULT_SETTINGS}
  const loop = createSaveLoop({
    write: () => doc.write(value, 'T'),
    debounceMs: 40,
    retryMs: 60,
    onState: s => states.push(s.status),
  })
  value = {...value, theme: 'dark'}; loop.markDirty()
  value = {...value, upDown: 'green-up'}; loop.markDirty()
  await sleep(15)
  eq(kv.getItem(doc.key), null, '防抖窗口内不写')
  await sleep(60)
  const saved = parseSettings(kv.getItem(doc.key))
  eq(saved.value.theme, 'dark', '到点后写入')
  eq(saved.value.upDown, 'green-up', '两次改动合并成一次写，后一次不丢')
  eq(states.includes('dirty'), true, '状态里有 dirty')
  eq(states.at(-1), 'saved', '最后是 saved')
}

// 5. 写失败：状态 error、保留 dirty；恢复后 writeNow 重试成功
{
  const kv = fakeStorage()
  const doc = createSettingsDoc(() => kv)
  let value = {...DEFAULT_SETTINGS, density: 'compact'}
  let state = null
  const loop = createSaveLoop({
    write: () => doc.write(value, 'T'),
    debounceMs: 20,
    retryMs: 5000,   // 手动重试，不靠定时
    onState: s => { state = s },
  })
  kv.fail.add(doc.key)
  loop.markDirty()
  await sleep(60)
  eq(state.status, 'error', '写失败 → error')
  eq(state.error.includes('QuotaExceededError'), true, 'error 带原因')
  kv.fail.delete(doc.key)
  eq(loop.writeNow(), true, '恢复后重试成功')
  eq(state.status, 'saved', '重试后回 saved')
  eq(parseSettings(kv.getItem(doc.key)).value.density, 'compact', '写进去的是内存里那一份')
  loop.stop()
}

// 6. 读不出来（getItem 抛错）：不写，状态里说明为免覆盖原档
{
  const kv = fakeStorage()
  const doc = createSettingsDoc(() => ({getItem: () => { throw new Error('denied') }, setItem: kv.setItem}))
  let state = null
  const loop = createSaveLoop({write: () => doc.write(DEFAULT_SETTINGS, 'T'), debounceMs: 10, onState: s => { state = s }})
  loop.block('denied')
  loop.markDirty()
  await sleep(40)
  eq(state.status, 'error', '读不到原档时写也停下')
  eq(state.error.includes('为避免覆盖原档'), true, '说明为免覆盖原档')
  loop.stop()
}

// 7. 设置存档与布局存档互不干扰
{
  const kv = fakeStorage()
  const doc = createSettingsDoc(() => kv)
  doc.write(DEFAULT_SETTINGS, 'T')
  eq(kv.getItem('wb-react.layouts.v1'), null, '设置写档不碰布局存档的 key')
  eq(doc.key, 'wb-react.settings.v1', '设置存档用自己的 key')
  eq(doc.backupKey, 'wb-react.settings.v1.broken', '坏档备份后缀与布局存档同形')
}

console.log(`PASS core.settings: ${n} 条断言全部通过`)
