import {backend, type Backend} from './backend'

export interface BoardCatalogEntry {
  bk: string
  name: string
  kind: 'industry' | 'concept'
}

type BoardKind = BoardCatalogEntry['kind']
type BoardRow = {code: string; name: string}
type BoardRequests = Partial<Record<BoardKind, Promise<BoardRow[] | null>>>

/** 复盘版 norm：去掉罗马数字与空白再比（「银行Ⅱ」与「银行」算同一个）。 */
export const normBoardName = (s: string) => String(s || '').replace(/[ⅠⅡⅢ\s]/g, '')

const requestsByBackend = new WeakMap<Backend, BoardRequests>()

function loadBoardRows(api: Backend, kind: BoardKind): Promise<BoardRow[] | null> {
  let requests = requestsByBackend.get(api)
  if (!requests) {
    requests = {}
    requestsByBackend.set(api, requests)
  }
  const pending = requests[kind]
  if (pending) return pending

  const cache = requests
  const request = Promise.resolve()
    .then(() => kind === 'industry' ? api.GetAllBKCodes() : api.GetAllConceptCodes())
    .then(rows => rows?.filter((row): row is BoardRow => !!row?.code?.trim() && !!row?.name?.trim()) ?? [])
    .catch(() => [])
    .then(rows => {
      // Go 侧请求失败也会回空列表，只保留取到目录的那一路。
      if (rows.length) return rows
      delete cache[kind]
      return null
    })
  cache[kind] = request
  return request
}

function loadBoardLists(api = backend()) {
  return Promise.all([loadBoardRows(api, 'industry'), loadBoardRows(api, 'concept')])
}

/** 供板块选择器使用，保留来源名称和类别，按代码去重。 */
export async function loadBoardCatalog(): Promise<{entries: BoardCatalogEntry[]; incomplete: boolean}> {
  const api = backend()
  const [industries, concepts] = await loadBoardLists(api)
  const byCode = new Map<string, BoardCatalogEntry>()
  for (const [kind, rows] of [['industry', industries], ['concept', concepts]] as const) {
    for (const {code, name} of rows ?? []) {
      const bk = code.trim().toUpperCase()
      byCode.set(bk, {bk, name, kind})
    }
  }
  return {entries: [...byCode.values()], incomplete: !api.minuteArchive && (industries === null || concepts === null)}
}

/** 板块名称映射保留两个目录的原始顺序，同名时概念覆盖行业。 */
export async function bkDict(): Promise<Record<string, string>> {
  const [industries, concepts] = await loadBoardLists()
  const dict: Record<string, string> = {}
  for (const {code, name} of [...(industries ?? []), ...(concepts ?? [])]) {
    dict[normBoardName(name)] = code
  }
  return dict
}

/** 复盘版 anchorBk：原名 → 原名+「概念」 → 去掉结尾「概念」。找不到返回 ''（异动行置灰）。 */
export function lookupBk(m: Record<string, string>, name: string): string {
  const n = normBoardName(name)
  return m[n] || m[n + '概念'] || m[n.replace(/概念$/, '')] || ''
}

