import {z} from 'zod'
import {defineCommand} from '../core/commands'
import {loadTaxonomy} from '../panels/board/taxonomy'
import {childrenResult} from '../panels/board/tree'

// 板块目录的模型入口（R-WB-128）：问「传媒的二级子板块」时不必先看榜单再猜。
// 读的是与面板筛选、展开**同一份**目录（panels/board/taxonomy.ts 的进程内缓存），
// 离线、瞬时，不依赖当前页签/筛选/页面上看得见的行。
//
// 与 Go `GetBoardTaxonomy(code)` 同语义：code 为空给一级；命中给「节点 + 直接子级」；
// 不在目录里如实报错（并说出目录时点），不返回空当成功。

defineCommand({
  id: 'board.children',
  title: '查行业板块目录的直接子级：code 为空给全部一级板块；给了板块代码给它的下级（含层级 rank、父板块、成分股家数）。读同一份目录，离线瞬时，不依赖当前筛选',
  params: z.object({
    code: z.string().optional().describe("板块代码，如 BK0486（传媒）；空/不传＝列全部一级板块"),
  }),
  risk: 'read',
  describe({code}: {code?: string}) {
    return code ? `查板块 ${code.toUpperCase()} 的子级` : '列出全部一级行业板块'
  },
  async run({code}) {
    const snap = await loadTaxonomy()
    if (snap.status !== 'ready') throw new Error(snap.error ?? '板块目录不可用')
    const res = childrenResult(snap.tree, code ?? '')
    if (!res.known) {
      throw new Error(`${res.code} 不在板块目录里${snap.builtAt ? `（目录建于 ${snap.builtAt}，可能需要刷新目录）` : ''}`)
    }
    return {
      code: res.code,
      rank: res.node?.rank ?? null,
      name: res.node?.name ?? null,
      children: res.children,
      taxonomy_built_at: snap.builtAt,
      taxonomy_nodes: snap.nodes,
    }
  },
})
