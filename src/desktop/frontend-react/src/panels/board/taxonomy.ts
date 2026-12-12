import {useEffect} from 'react'
import {backend} from '../../core/backend'
import {createStore, useStore} from '../../core/store'
import {buildTree, type TaxNode, type TaxTree} from './tree'

// 行业板块目录的前端入口（R-WB-128）。**只有这一份**：筛选、展开、board.children 都读它
// （卡面第 7 条：前端不另建 name→level 映射）。
//
// 数据来自 Go 的 `GetBoardTaxonomy(code)`（WB-BOARD-TAXONOMY-GO 交付）：只读 embed 的目录、
// 不联网。它一次给「该节点 + 直接子级」，所以整棵树按层走一遍：'' → 一级（31）→ 每个一级的二级（128）
// → 每个二级的三级（337）。目录是静态的，走一次进程内缓存，之后筛选/展开/命令都是同步读。
//
// 旧 exe 没有这条绑定时（GetBoardTaxonomy 不在 App 上）：不假装有层级——回 error，界面显示
// 「未分类」、家数「—」，命令如实报错；未知与「目录说没有」不互换。

export interface TaxSnapshot {
  status: 'idle' | 'loading' | 'ready' | 'error'
  tree: TaxTree
  /** 目录构建时点（Go 的 built_at）；与行情 as_of 是两个时点，不混用 */
  builtAt: string | null
  /** 不可用的原因（旧 exe 没绑定 / 目录没构建 / 走链失败）；ready 时为 null */
  error: string | null
  /** 拿到了几个节点（诊断用） */
  nodes: number
}

const EMPTY: TaxSnapshot = {status: 'idle', tree: buildTree([]), builtAt: null, error: null, nodes: 0}

export const taxonomyState = createStore<TaxSnapshot>(EMPTY)

/** 一层取子级：拿到「节点 + 直接子级」，顺带把父节点本身的字段补全（root 那次只有子级）。 */
interface GoNode {
  code?: string
  name?: string
  rank?: number
  parent?: string | null
  stock_count?: number | null
}

function toNode(n: GoNode, fallbackRank?: number): TaxNode | null {
  const code = String(n?.code ?? '').trim().toUpperCase()
  if (!code) return null
  const rank = Number(n?.rank)
  const r = Number.isFinite(rank) && rank >= 1 ? rank : fallbackRank ?? 0
  if (!r) return null
  return {
    code,
    name: String(n?.name ?? code),
    rank: r,
    parent: n?.parent ? String(n.parent).toUpperCase() : null,
    stockCount: typeof n?.stock_count === 'number' ? n.stock_count : null,
  }
}

let cached: Promise<TaxSnapshot> | null = null

async function load(): Promise<TaxSnapshot> {
  const api = backend()
  const fn = api.GetBoardTaxonomy
  if (typeof fn !== 'function') {
    const error = '当前后端还没有板块目录接口（GetBoardTaxonomy）；层级与家数显示为「未分类 / —」，要让 Go 侧把绑定加上'
    const s: TaxSnapshot = {status: 'error', tree: buildTree([]), builtAt: null, error, nodes: 0}
    taxonomyState.set(s)
    return s
  }
  try {
    const root = await fn('')
    if (root?.error) {
      const why = root.error === 'catalog_unavailable' ? '目录还没构建（catalog_unavailable）' : root.error
      const s: TaxSnapshot = {status: 'error', tree: buildTree([]), builtAt: root.built_at ?? null, error: why, nodes: 0}
      taxonomyState.set(s)
      return s
    }
    const nodes = new Map<string, TaxNode>()
    const level1 = (root?.children ?? []).map(n => toNode(n)).filter((n): n is TaxNode => !!n)
    for (const n of level1) nodes.set(n.code, n)

    // 二级：每个一级查一次；三级：每个二级再查一次。并发 12 一批，别把 IPC 一次打满。
    const walk = async (codes: string[], fallbackRank: number): Promise<string[]> => {
      const out: string[] = []
      for (let i = 0; i < codes.length; i += 12) {
        const chunk = codes.slice(i, i + 12)
        const res = await Promise.all(chunk.map(c => fn(c).catch(() => null)))
        for (const r of res) {
          if (!r || r.error || !r.known) continue
          if (r.node) {
            const self = toNode(r.node, fallbackRank - 1)
            // 父节点自己的字段（家数/父）只在这里能拿全：以它为准
            if (self && nodes.has(self.code)) nodes.set(self.code, {...nodes.get(self.code)!, ...self})
          }
          for (const c of r.children ?? []) {
            const n = toNode(c, fallbackRank)
            if (!n || nodes.has(n.code)) continue
            nodes.set(n.code, n)
            out.push(n.code)
          }
        }
      }
      return out
    }

    const level2 = await walk(level1.map(n => n.code), 2)
    await walk(level2, 3)

    const all = [...nodes.values()]
    const s: TaxSnapshot = {
      status: 'ready',
      tree: buildTree(all),
      builtAt: root?.built_at ?? null,
      error: all.length ? null : '目录是空的（Go 侧说可用但没有任何节点）',
      nodes: all.length,
    }
    if (s.error) s.status = 'error'
    taxonomyState.set(s)
    return s
  } catch (e) {
    const s: TaxSnapshot = {
      status: 'error', tree: buildTree([]), builtAt: null,
      error: `板块目录取不到：${String((e as Error)?.message ?? e)}`, nodes: 0,
    }
    taxonomyState.set(s)
    return s
  }
}

/** 取一次并缓存（失败也缓存：目录是静态的，没必要每次重试；刷新目录要重开应用）。 */
export function loadTaxonomy(): Promise<TaxSnapshot> {
  if (!cached) {
    taxonomyState.set({...taxonomyState.get(), status: 'loading'})
    cached = load()
  }
  return cached
}

/** 同步读当前快照（面板的 snapshot() 用；还没加载完时 rank 全空，不假装有）。 */
export function peekTaxonomy(): TaxSnapshot {
  return taxonomyState.get()
}

/** 面板内部用：挂载时触发一次加载，返回当前快照。 */
export function useTaxonomy(): TaxSnapshot {
  const s = useStore(taxonomyState, x => x)
  useEffect(() => { void loadTaxonomy() }, [])
  return s
}
