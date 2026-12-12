import {z} from 'zod'
import {backend, FOLLOW_OK} from '../core/backend'
import {defineCommand} from '../core/commands'
import {normCode6, normalizeCode, shortError} from '../lib/format'
import {COLUMNS} from '../panels/watchlist/columns'
import {refreshWatchlist} from '../panels/watchlist/projection'
import {parseBatchTokens, toInternal} from '../panels/watchlist/batch'
import {patchPrefs, saveCustomPreset, setColumns as writeColumns, watchPrefs} from '../panels/watchlist/prefs'
import {
  runWatchlistRemove,
  runWatchlistRemoveFromGroup,
  undoWatchlistAdd,
  undoWatchlistAddToGroup,
  undoWatchlistBatchAdd,
  undoWatchlistRemove,
  undoWatchlistRemoveFromGroup,
} from './watchlistKeys'
import {applyWidths, checkColumns, nextSort} from './watchlistPrefs'

// 自选增删走 go-stock Follow / UnFollow；分组走 stock_groups / group_stock_info。
// 只有本次真正新增的，撤销时才取消关注；组归属变化单独记在返回里，能撤的撤、不能撤的写明。

/** Go 的分组写操作返回「添加成功 / 移除成功」；其他字符串是失败原因，原样抛出。 */
function okOrThrow(message: string, fallback: string): string {
  if (!/成功/.test(message)) throw new Error(message || fallback)
  return message
}

defineCommand({
  id: 'watchlist.add',
  title: '把证券加入自选（6 位代码自动补 sh/sz/bj 前缀）；给了 groupId 时一并加入该分组',
  params: z.object({
    code: z.string().min(1).describe('证券代码，如 600519 或 sh600519'),
    groupId: z.number().int().nonnegative().optional().describe('同时加入的分组 id；0/不传＝只加自选'),
  }),
  risk: 'edit',
  describe({code, groupId}) { return groupId ? `自选加入 ${normalizeCode(code)} 并加入分组 ${groupId}` : `自选加入 ${normalizeCode(code)}` },
  // 已经关注过（后端回「已经关注」）就没有变化，不记（R-WB-023）
  changed(_p: {code: string; groupId?: number}, r: {added: boolean}) { return r.added },
  async run({code, groupId}) {
    const c = normalizeCode(code)
    const message = await backend().Follow(c)
    const added = message === FOLLOW_OK
    if (!added && !message.includes('已经关注')) throw new Error(message || '关注失败')
    if (groupId) await backend().AddStockGroup(groupId, c)
    refreshWatchlist()
    return {code: c, added, groupId: groupId ?? 0, message}
  },
  async undo({code, added}) {
    if (!added) return
    try {
      await undoWatchlistAdd(backend(), code)
    } finally {
      refreshWatchlist()
    }
  },
})

defineCommand({
  id: 'watchlist.remove',
  title: '把证券移出自选。撤销只恢复关注，原分组、成本等附属信息不恢复，因此模型调用需用户确认',
  params: z.object({code: z.string().min(1), name: z.string().optional()}),
  risk: 'confirm',
  describe({code, name}) { return `自选移除 ${name ?? code.trim()}` },
  async run({code}) {
    const res = await runWatchlistRemove(backend(), code)
    refreshWatchlist()
    return res
  },
  async undo({code}) {
    try {
      await undoWatchlistRemove(backend(), code)
    } finally {
      refreshWatchlist()
    }
  },
})

defineCommand({
  id: 'watchlist.createGroup',
  title: '新建自选分组（与复盘版一致：排在已有分组之后；失败原因原样报出）',
  params: z.object({name: z.string().trim().min(1).describe('分组名')}),
  risk: 'edit',
  describe({name}) { return `新建自选分组「${name}」` },
  async run({name}) {
    const groups = await backend().GetGroupList()
    if (!Array.isArray(groups)) throw new Error('自选分组未返回')
    const message = okOrThrow(await backend().AddGroup({name, sort: groups.length + 1}), '新建分组失败')
    // 回读一次拿到新分组 id，界面建完直接切过去（与复盘版一致）；按「不在建前名单里」认新 id
    try {
      const after = await backend().GetGroupList()
      if (!Array.isArray(after)) throw new Error('自选分组未返回')
      const created = after.find(g => !groups.some(old => old.ID === g.ID))
      return {name, message, id: created?.ID}
    } catch (error) {
      return {name, message, warning: '分组已建立，回读失败：' + shortError(error, 120)}
    } finally {
      refreshWatchlist()
    }
  },
})

defineCommand({
  id: 'watchlist.removeGroup',
  title: '删除自选分组；组内股票仍保留在自选里。撤销不恢复分组与成员关系，模型调用需用户确认',
  params: z.object({groupId: z.number().int().positive(), name: z.string().optional()}),
  risk: 'edit',
  describe({groupId, name}) { return `删除分组 ${name ? `「${name}」` : groupId}` },
  async run({groupId}) {
    const message = okOrThrow(await backend().RemoveGroup(groupId), '删除分组失败')
    refreshWatchlist()
    return {groupId, message}
  },
})

defineCommand({
  id: 'watchlist.addToGroup',
  title: '把已有自选加入某个分组（不改变关注状态）',
  params: z.object({groupId: z.number().int().positive(), code: z.string().min(1), name: z.string().optional()}),
  risk: 'edit',
  describe({groupId, code, name}) { return `把 ${name ?? normalizeCode(code)} 加入分组 ${groupId}` },
  changed(_p: {groupId: number; code: string}, r: {added: boolean}) { return r.added },
  async run({groupId, code}) {
    const c = normalizeCode(code)
    const before = await backend().GetAllGroupStocks()
    if (!Array.isArray(before)) throw new Error('自选分组归属未返回')
    const was = before.some(m => m.groupId === groupId && String(m.stockCode).toLowerCase() === c)
    const message = okOrThrow(await backend().AddStockGroup(groupId, c), '加入分组失败')
    refreshWatchlist()
    return {code: c, groupId, added: !was, message}
  },
  async undo({code, groupId, added}) {
    if (!added) return
    try {
      await undoWatchlistAddToGroup(backend(), {groupId, code})
    } finally {
      refreshWatchlist()
    }
  },
})

defineCommand({
  id: 'watchlist.removeFromGroup',
  title: '把自选从某个分组移出（仍保留在自选）',
  params: z.object({groupId: z.number().int().positive(), code: z.string().min(1), name: z.string().optional()}),
  risk: 'edit',
  describe({groupId, code, name}) { return `把 ${name ?? normalizeCode(code)} 移出分组 ${groupId}` },
  async run({groupId, code, name}) {
    const res = await runWatchlistRemoveFromGroup(backend(), {groupId, code, name})
    refreshWatchlist()
    return res
  },
  async undo({code, groupId}) {
    try {
      await undoWatchlistRemoveFromGroup(backend(), {groupId, code})
    } finally {
      refreshWatchlist()
    }
  },
})

defineCommand({
  id: 'watchlist.batchAddItems',
  title: '事务级批量加入自选与分组（可选同事务新建分组）；支持精确撤销，只撤本次新增，不碰原有自选和分组',
  params: z.object({
    items: z.array(z.object({
      code: z.string().min(1),
      name: z.string().optional(),
      price: z.number().optional(),
    })).min(1).describe('要加入的标的列表'),
    groupId: z.number().int().nonnegative().optional().describe('目标分组 ID；0/不传＝仅加自选'),
    createGroupName: z.string().trim().optional().describe('同事务新建分组名（非空时优先生效）'),
  }),
  risk: 'edit',
  describe({items, createGroupName, groupId}) {
    const target = createGroupName ? `新建分组「${createGroupName}」` : groupId ? `分组 ${groupId}` : '自选'
    return `批量加入${target}（${items.length} 只）`
  },
  changed(_p: unknown, r: {newlyFollowed: string[]; addedToGroupOnly: string[]; createdGroup?: boolean}) {
    return r.newlyFollowed.length > 0 || r.addedToGroupOnly.length > 0 || !!r.createdGroup
  },
  async run({items, groupId, createGroupName}) {
    const be = backend()
    if (be.BatchAddToWatchlistGroup) {
      const res = await be.BatchAddToWatchlistGroup({
        items: items.map(it => ({code: normalizeCode(it.code), name: it.name, price: it.price})),
        groupId: groupId ?? 0,
        createGroupName: createGroupName?.trim() || undefined,
      })
      if (!res.ok) throw new Error(res.message || '批量加入失败')
      refreshWatchlist()
      return res
    }
    // 旧宿主回退路径
    let targetGroupId = groupId ?? 0
    if (createGroupName?.trim()) {
      const before = await be.GetGroupList()
      await be.AddGroup({name: createGroupName.trim(), sort: before.length + 1})
      const after = await be.GetGroupList()
      targetGroupId = after.find(g => !before.some(o => o.ID === g.ID))?.ID ?? 0
    }
    const newlyFollowed: string[] = []
    const addedToGroupOnly: string[] = []
    const alreadyInGroup: string[] = []
    for (const it of items) {
      const c = normalizeCode(it.code)
      const msg = await be.Follow(c).catch(e => String(e))
      if (msg === FOLLOW_OK) newlyFollowed.push(c)
      if (targetGroupId > 0) {
        await be.AddStockGroup(targetGroupId, c)
        if (msg !== FOLLOW_OK) addedToGroupOnly.push(c)
      } else if (msg !== FOLLOW_OK) {
        alreadyInGroup.push(c)
      }
    }
    refreshWatchlist()
    return {
      ok: true,
      groupId: targetGroupId,
      groupName: createGroupName?.trim() ?? '',
      createdGroup: !!createGroupName?.trim(),
      newlyFollowed,
      addedToGroupOnly,
      alreadyInGroup,
      failed: [],
      totalInput: items.length,
      message: `已加入 ${newlyFollowed.length + addedToGroupOnly.length} 只`,
    }
  },
  async undo(r) {
    const be = backend()
    if (be.BatchUndoWatchlistAdd) {
      try {
        await undoWatchlistBatchAdd(
          {BatchUndoWatchlistAdd: req => be.BatchUndoWatchlistAdd!(req)},
          {
            groupId: r.groupId,
            createdGroup: r.createdGroup,
            newlyFollowed: r.newlyFollowed,
            addedToGroupOnly: r.addedToGroupOnly,
          },
        )
      } finally {
        refreshWatchlist()
      }
      return
    }
    for (const c of r.newlyFollowed ?? []) await be.UnFollow(c).catch(() => {})
    if (r.groupId > 0) {
      for (const c of [...(r.newlyFollowed ?? []), ...(r.addedToGroupOnly ?? [])]) {
        await be.RemoveStockGroup(c, '', r.groupId).catch(() => {})
      }
    }
    refreshWatchlist()
  },
})

defineCommand({
  id: 'watchlist.batchAdd',
  title: '批量加入自选：粘贴代码或名称（每行一个，也认逗号/空格、同花顺整行），可一并加入分组',
  params: z.object({
    text: z.string().min(1).describe('粘贴的文本：代码、名称或整行'),
    groupId: z.number().int().nonnegative().optional().describe('同时加入的分组 id；0/不传＝只加自选'),
  }),
  risk: 'edit',
  describe({text}) { return `自选批量加入（${parseBatchTokens(text).length} 个）` },
  // 一个都没加进去就不记（后端回「已经关注了」但组没变时 added 仍计 0 的情况见返回）
  changed(_p: {text: string; groupId?: number}, r: {added: number}) { return r.added > 0 },
  async run({text, groupId}) {
    const tokens = parseBatchTokens(text)
    if (!tokens.length) throw new Error('先粘贴代码或名称')
    // 先解析整批名称，检索失败时没有已经写入一半的自选名单。
    const codes: string[] = []
    for (const token of tokens) {
      let code = normCode6(token)
      if (!code) {
        const rows = await backend().GetStockList(token)
        if (!Array.isArray(rows)) throw new Error('证券搜索没有返回列表')
        const hit = rows.find(stock => stock.name === token) ?? rows[0]
        code = hit?.ts_code ? toInternal(String(hit.ts_code)) : ''
      }
      if (code) codes.push(code)
    }
    let ok = 0
    let fail = tokens.length - codes.length
    let groupFailed = 0
    for (const code of codes) {
      const message = await backend().Follow(code).catch(e => String(e))
      if (message === FOLLOW_OK || message === '已经关注了') {
        ok++
        if (groupId) {
          const groupMessage = await backend().AddStockGroup(groupId, code).catch(error => String(error))
          if (!/成功/.test(groupMessage)) groupFailed++
        }
      } else fail++
    }
    refreshWatchlist()
    return {added: ok, failed: fail, groupFailed, total: tokens.length}
  },
})

// ── 偏好类：表头、我的预设、排序、分组栏、列宽（WB-AGENT-COMMAND-CEILING-FE）──────────────
// 这五项原先只写在界面的点击/拖动处理里（列设置浮层在 ColumnSettings.tsx，排序/分组栏/列宽在
// WatchlistView.tsx），命令表里没有，模型做不到。现在界面与模型走同一条命令：
//   改的是持久偏好（wb-watchlist.prefs.v1）→ 注册成命令，不再直接写 store。
// 表头/预设会改动可复用的东西（列集、命名的预设），记一条并给 undo；
// 排序/分组栏/列宽只改这一次看的样子（与 canvas.setLibrary、panel.setParams 同一档），view 不占操作页。

defineCommand({
  id: 'watchlist.setColumns',
  title: `设置自选表头：按顺序给出要显示的列，至少一列。列 key 可用：${COLUMNS.map(c => c.key).join('、')}。表头是全局偏好（所有自选容器共用一份），因此不带 panelId`,
  params: z.object({
    columns: z.array(z.string()).min(1).describe('要显示的列 key，按显示顺序；重复的忽略'),
    preset: z.string().optional().describe("预设 id：'p0'＝工作台默认、'user:…'＝我的预设、''/不传＝自定义"),
  }),
  risk: 'edit',
  notice: true,
  describe({columns, preset}: {columns: string[]; preset?: string}) {
    return `自选表头改为 ${columns.length} 列${preset === 'p0' ? '（工作台默认预设）' : preset ? `（预设 ${preset}）` : ''}`
  },
  changed(_p: unknown, r: {prev: {cols: string[]; preset: string}; next: {cols: string[]; preset: string}}) {
    return r.prev.cols.join(',') !== r.next.cols.join(',') || r.prev.preset !== r.next.preset
  },
  run({columns, preset}) {
    const {ok, unknown} = checkColumns(columns, COLUMNS.map(c => c.key))
    if (unknown.length) throw new Error(`不认识的列：${unknown.join('、')}`)
    if (!ok.length) throw new Error('至少要留一列')
    const cur = watchPrefs.get()
    const prev = {cols: cur.cols, preset: cur.preset, sortKey: cur.sortKey}
    writeColumns(ok, preset ?? '')
    const next = watchPrefs.get()
    return {prev, next: {cols: next.cols, preset: next.preset, sortKey: next.sortKey}}
  },
  undo({prev}) { patchPrefs(prev) },
})

defineCommand({
  id: 'watchlist.savePreset',
  title: '把当前表头（或给定的列）存为「我的预设」并切换过去；重名自动加序号，撤销摘掉这份预设',
  params: z.object({
    name: z.string().trim().min(1).describe('预设名'),
    columns: z.array(z.string()).optional().describe('要存的列；不传＝用当前表头'),
  }),
  risk: 'edit',
  notice: true,
  describe({name}: {name: string}) { return `自选表头存为预设「${name}」` },
  run({name, columns}) {
    const cur = watchPrefs.get()
    const cols = columns ?? cur.cols
    const {ok, unknown} = checkColumns(cols, COLUMNS.map(c => c.key))
    if (unknown.length) throw new Error(`不认识的列：${unknown.join('、')}`)
    if (!ok.length) throw new Error('至少要留一列再存预设')
    const prev = {customPresets: cur.customPresets, preset: cur.preset}
    const saved = saveCustomPreset(name, ok)
    return {prev, id: saved.id, name: saved.name}
  },
  undo({prev}) { patchPrefs({customPresets: prev.customPresets, preset: prev.preset}) },
})

defineCommand({
  id: 'watchlist.setSort',
  title: '自选排序：与点表头一样——同一列再点一次反向，换列从升序起；给 dir 可直接指定升/降序；key 传空串回到自选原始顺序',
  params: z.object({
    key: z.string().describe('排序字段 key；空串＝自选原始顺序'),
    dir: z.union([z.literal(1), z.literal(-1)]).optional().describe('1 升序、-1 降序；不传＝像点表头那样切换'),
  }),
  risk: 'read',
  view: true,
  log: false,
  notice: true,
  describe({key, dir}: {key: string; dir?: 1 | -1}) {
    const col = COLUMNS.find(c => c.key === key)
    if (!key) return '自选恢复原始顺序'
    return `自选按${col?.title ?? key}${dir === -1 ? '降序' : dir === 1 ? '升序' : '排序'}`
  },
  changed(_p: unknown, r: {prev: {sortKey: string; sortDir: number}; next: {sortKey: string; sortDir: number}}) {
    return r.prev.sortKey !== r.next.sortKey || r.prev.sortDir !== r.next.sortDir
  },
  run({key, dir}) {
    if (key && !COLUMNS.some(c => c.key === key)) throw new Error(`不认识的排序字段：${key}`)
    const cur = watchPrefs.get()
    const prev = {sortKey: cur.sortKey, sortDir: cur.sortDir}
    const next = nextSort({sortKey: cur.sortKey, sortDir: cur.sortDir}, key, dir)
    patchPrefs(next)
    return {prev, next}
  },
})

defineCommand({
  id: 'watchlist.setSidebar',
  title: '自选左侧分组栏显示/收起（随偏好存档；窄面板挑了分组会自动收起）',
  params: z.object({open: z.boolean().describe('true＝显示分组栏，false＝收起')}),
  risk: 'read',
  view: true,
  log: false,
  describe({open}: {open: boolean}) { return open ? '自选显示分组栏' : '自选收起分组栏' },
  changed(_p: unknown, r: {next: boolean}) { return r.next },
  run({open}) {
    const prev = watchPrefs.get().sidebar
    if (prev !== open) patchPrefs({sidebar: open})
    return {prev, next: open}
  },
})

defineCommand({
  id: 'watchlist.setWidth',
  title: '改自选列宽（像素，夹在 40–420；传 null 恢复该列默认宽）。与拖动列分隔线、双击恢复同一套规则',
  params: z.object({
    widths: z.record(z.string(), z.number().nullable()).describe('列 key → 宽度像素；null＝恢复默认'),
  }),
  risk: 'read',
  view: true,
  log: false,
  notice: true,
  describe({widths}: {widths: Record<string, number | null>}) {
    const n = Object.keys(widths).length
    return `自选调 ${n} 列的列宽`
  },
  changed(_p: unknown, r: {changed: boolean}) { return r.changed },
  run({widths}) {
    const cur = watchPrefs.get().widths
    const r = applyWidths(cur, widths, COLUMNS.map(c => c.key))
    if (r.unknown.length) throw new Error(`不认识的列：${r.unknown.join('、')}`)
    if (r.changed) patchPrefs({widths: r.next})
    return r
  },
})
