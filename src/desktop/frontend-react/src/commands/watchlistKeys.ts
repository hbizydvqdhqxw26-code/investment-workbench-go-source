export interface WatchlistRemoveBackend {
  UnFollow(code: string): Promise<string>
}

export interface WatchlistRemoveGroupBackend {
  RemoveStockGroup(code: string, name: string, groupId: number): Promise<string>
}

export interface WatchlistUndoRemoveBackend {
  Follow(code: string): Promise<string>
}

export interface WatchlistUndoRemoveGroupBackend {
  AddStockGroup(groupId: number, stockCode: string): Promise<string>
}

export interface WatchlistUndoBatchBackend {
  BatchUndoWatchlistAdd(req: {
    groupId: number
    createdGroup?: boolean
    newlyFollowed: string[]
    addedToGroupOnly: string[]
  }): Promise<string>
}

function okOrThrow(message: string, fallback: string): string {
  if (!/成功/.test(message)) throw new Error(message || fallback)
  return message
}

/** 保留自选行原始存储键（仅去首尾空白，不改写 legacy hk700 等别名），防止删错并存别名行。 */
export function trimWatchlistCode(code: string): string {
  const raw = code.trim()
  if (!raw) throw new Error('证券代码不能为空')
  return raw
}

export async function runWatchlistRemove(
  be: WatchlistRemoveBackend,
  code: string,
): Promise<{code: string; message: string}> {
  const raw = trimWatchlistCode(code)
  const message = okOrThrow(await be.UnFollow(raw), '取消关注失败')
  return {code: raw, message}
}

export async function runWatchlistRemoveFromGroup(
  be: WatchlistRemoveGroupBackend,
  params: {groupId: number; code: string; name?: string},
): Promise<{code: string; groupId: number; message: string}> {
  const raw = trimWatchlistCode(params.code)
  const message = okOrThrow(
    await be.RemoveStockGroup(raw, params.name ?? '', params.groupId),
    '移出分组失败',
  )
  return {code: raw, groupId: params.groupId, message}
}

export async function undoWatchlistRemove(be: WatchlistUndoRemoveBackend, code: string): Promise<string> {
  const message = await be.Follow(code)
  if (message !== '关注成功') throw new Error(message || '恢复自选失败')
  return message
}

export async function undoWatchlistRemoveFromGroup(
  be: WatchlistUndoRemoveGroupBackend,
  params: {groupId: number; code: string},
): Promise<string> {
  return okOrThrow(await be.AddStockGroup(params.groupId, params.code), '恢复分组失败')
}

export async function undoWatchlistAdd(be: WatchlistRemoveBackend, code: string): Promise<string> {
  return okOrThrow(await be.UnFollow(code), '撤销加入自选失败')
}

export async function undoWatchlistAddToGroup(
  be: WatchlistRemoveGroupBackend,
  params: {groupId: number; code: string},
): Promise<string> {
  return okOrThrow(await be.RemoveStockGroup(params.code, '', params.groupId), '撤销加入分组失败')
}

export async function undoWatchlistBatchAdd(
  be: WatchlistUndoBatchBackend,
  req: {groupId: number; createdGroup?: boolean; newlyFollowed: string[]; addedToGroupOnly: string[]},
): Promise<string> {
  return okOrThrow(await be.BatchUndoWatchlistAdd(req), '撤销批量加入失败')
}
