import assert from 'node:assert/strict'
import {
  buildTree, childrenOf, childrenResult, expandedOf, levelBadge, levelOf, stockCountText, viewRows,
} from './tree.ts'

// 运行：node --experimental-strip-types src/panels/board/tree.test.mjs
// R-WB-128：目录 → 层级/子级/家数；榜单行 → 视图行（全部不改行序、按档筛选、展开插入子级）。
// 目录样例照 Go embed 目录的真实形状：BK0486 传媒（一）→ BK1221 数字媒体（二）→ BK1296 视频媒体（三）。
// 银行：BK1283 银行（一，42）→ BK0475 银行Ⅱ（二，42）→ BK1611 国有大型银行Ⅲ（三，6）。

let n = 0
function eq(actual, expected, msg) {
  assert.equal(actual, expected, msg)
  n++
}
function ok(v, msg) {
  assert.ok(v, msg)
  n++
}

const NODES = [
  {code: 'BK0486', name: '传媒', rank: 1, parent: null, stockCount: 128},
  {code: 'BK1221', name: '数字媒体', rank: 2, parent: 'BK0486', stockCount: 15},
  {code: 'BK1296', name: '视频媒体', rank: 3, parent: 'BK1221', stockCount: 1},
  {code: 'BK1283', name: '银行', rank: 1, parent: null, stockCount: 42},
  {code: 'BK0475', name: '银行Ⅱ', rank: 2, parent: 'BK1283', stockCount: 42},
  {code: 'BK1611', name: '国有大型银行Ⅲ', rank: 3, parent: 'BK0475', stockCount: 6},
]

const tree = buildTree(NODES)

// 1. 目录索引：一级挂 ''，子级按 code 升序，父不在目录里的不挂（也不冒充一级）
eq(childrenOf(tree, '').map(n => n.code).join(','), 'BK0486,BK1283', '一级 = 空串，按 code 升序')
eq(childrenOf(tree, 'BK1221').map(n => n.code).join(','), 'BK1296', '二级取到三级')
eq(childrenOf(tree, 'BK1296').length, 0, '叶子没有子级')
eq(childrenOf(tree, 'BK9999').length, 0, '未知 code 给空数组（用 childrenResult 区分）')
{
  const orphan = buildTree([...NODES, {code: 'BK9000', name: '孤儿', rank: 2, parent: 'BK8000', stockCount: null}])
  eq(childrenOf(orphan, '').some(n => n.code === 'BK9000'), false, '父未知的二级不挂到空串下')
  eq(childrenOf(orphan, 'BK8000').length, 0, '父未知 → 谁都挂不上')
  ok(orphan.byCode.has('BK9000'), '但仍在 byCode 里（可按代码找到）')
}

// 2. 徽标与家数：不在目录里不猜层级；家数未知给「—」不写 0
eq(levelBadge(1) + levelBadge(2) + levelBadge(3), '一二三', '一/二/三级徽标')
eq(levelBadge(null), '', '未知层级不给徽标')
eq(levelBadge(0), '', '0 不是层级')
eq(stockCountText(1), '1 只', '家数带只')
eq(stockCountText(42), '42 只', '银行Ⅱ 42 只')
eq(stockCountText(null), '—', '家数未知给「—」')
eq(stockCountText(undefined), '—', '家数缺省给「—」')
eq(stockCountText(0), '0 只', '0 是真值，不能当未知')

// 3. 参数归一：筛选档 / 展开集合
eq(levelOf(undefined) + levelOf('') + levelOf(9) + levelOf(null), 0, '缺省/非法一律「全部」')
eq(levelOf(2), 2, '数字档')
eq(levelOf('3'), 3, '字符串档（select 的 value）')
eq(expandedOf(['BK0486', 'BK0486', '', ' BK1221 ']).join('|'), 'BK0486|BK1221', '展开集合去空去重去空白')
eq(expandedOf('BK0486').length, 0, '不是数组当空')

// 榜单样例：行业页「涨幅」榜序（这里只关心行序，行情数值取能区分的值）
const feed = [
  {code: 'BK1296', name: '视频媒体', changePct: 3.2},
  {code: 'BK9999', name: '某新板块', changePct: 2.1},
  {code: 'BK0486', name: '传媒', changePct: 1.5},
  {code: 'BK0475', name: '银行Ⅱ', changePct: -0.4},
  {code: 'BK1611', name: '国有大型银行Ⅲ', changePct: -1.1},
]

// 4. 全部档：行序与榜单完全一致、不插子级、不出展开器
{
  const v = viewRows(feed, tree, 0, ['BK0486', 'BK1221'])
  eq(v.rows.map(r => r.code).join(','), 'BK1296,BK9999,BK0486,BK0475,BK1611', '全部档行序原样')
  eq(v.rows.every(r => !r.expandable), true, '全部档不出展开器')
  eq(v.rows.every(r => r.depth === 0), true, '全部档不缩进')
  eq(v.unknown, 1, '全部档仍统计目录未覆盖的行（只用于说明，不删行）')
  eq(v.rows[0].stockCount, 1, '视频媒体 1 只')
  eq(levelBadge(v.rows[0].rank), '三', '视频媒体是三级')
  eq(v.rows[1].rank, null, '未覆盖板块 rank 为 null')
  eq(stockCountText(v.rows[1].stockCount), '—', '未覆盖板块家数「—」')
  eq(v.rows[3].stockCount, 42, '银行Ⅱ 42 只')
  eq(levelBadge(v.rows[3].rank), '二', '银行Ⅱ 是二级')
}

// 5. 一级档：只留一级（榜单序），未覆盖行排除并计数；有下级的给展开器
{
  const v = viewRows(feed, tree, 1, [])
  eq(v.rows.map(r => r.code).join(','), 'BK0486', '一级档只留一级（榜单里只有传媒是一级）')
  eq(v.unknown, 1, '一级档把未覆盖行计出来')
  eq(v.rows[0].expandable, true, '传媒有二级 → 可展开')
  eq(v.rows[0].expanded, false, '未在展开集合里')
  eq(v.rows[0].quote.changePct, 1.5, '行情跟着行走')
}

// 6. 一级档 + 展开：子级就地插在父行后面；榜单里有行情的用行情，没有的 quote=null 显示「—」
{
  const v = viewRows(feed, tree, 1, ['BK0486'])
  eq(v.rows.map(r => r.code).join(','), 'BK0486,BK1221', '展开后插入二级（银行Ⅱ 是二级，一级档里本来就是它自己那一档的事）')
  eq(v.rows[1].depth, 1, '子级缩进一层')
  eq(v.rows[1].quote, null, '数字媒体不在榜单里 → 没有行情（不编数）')
  eq(stockCountText(v.rows[1].stockCount), '15 只', '目录里仍有家数')
  eq(v.rows[1].expandable, true, '二级还有三级 → 可继续展开')
  eq(v.rows[1].expanded, false, '二级没在展开集合里')

  const v2 = viewRows(feed, tree, 1, ['BK0486', 'BK1221'])
  eq(v2.rows.map(r => r.code).join(','), 'BK0486,BK1221,BK1296', '再展开二级得到三级')
  eq(v2.rows[2].depth, 2, '三级缩进两层')
  eq(v2.rows[2].quote.changePct, 3.2, '视频媒体在榜单里 → 合并回行情')
  eq(v2.rows[2].expandable, false, '三级没有更深一级')
}

// 7. 二级档：只留二级；展开得到三级；行情缺的仍列出来
{
  const v = viewRows(feed, tree, 2, ['BK0475'])
  eq(v.rows.map(r => r.code).join(','), 'BK0475,BK1611', '二级档 + 展开银行Ⅱ')
  eq(v.rows[1].depth, 1, '三级缩进一层（顶层是二级）')
  eq(v.rows[1].quote.changePct, -1.1, '国有大型银行Ⅲ 的行情从榜单合并')
}

// 8. 三级档：只筛选、不展开（展开集合里写着也不展开）
{
  const v = viewRows(feed, tree, 3, ['BK0486', 'BK1221', 'BK0475'])
  eq(v.rows.map(r => r.code).join(','), 'BK1296,BK1611', '三级档只留三级')
  eq(v.rows.every(r => !r.expandable), true, '三级档不出展开器')
  eq(v.unknown, 1, '未覆盖行仍计数')
}

// 9. 展开状态存在 params 里：换档不丢，回来后照旧展开（纯函数：同一 expanded 换个 level 仍生效）
{
  const expanded = expandedOf(['BK0486'])
  eq(viewRows(feed, tree, 1, expanded).rows.filter(r => r.depth === 1).length, 1, '一级档按展开集合展开')
  eq(viewRows(feed, tree, 3, expanded).rows.some(r => r.depth > 0), false, '三级档忽略展开集合')
  eq(viewRows(feed, tree, 0, expanded).rows.some(r => r.depth > 0), false, '全部档忽略展开集合')
  eq(viewRows(feed, tree, 1, expanded).rows.filter(r => r.depth === 1).length, 1, '切回来仍展开（状态没有被抹掉）')
}

// 10. board.children 语义（与 Go GetBoardTaxonomy 一致）
{
  const root = childrenResult(tree, '')
  eq(root.known, true, '空 code 是已知的')
  eq(root.code, '', '空 code 原样回')
  eq(root.children.map(c => c.code).join(','), 'BK0486,BK1283', '空 code 给全部一级')
  eq(root.children[0].stock_count, 128, '一级带家数')
  ok(!('parent' in root.children[0]), '打包的节点不带内部字段（与 Go 返回同形）')

  const hit = childrenResult(tree, 'bk1221')
  eq(hit.known, true, '小写 code 也能命中')
  eq(hit.code, 'BK1221', 'code 归一成大写')
  eq(hit.node.name, '数字媒体', '命中时带节点自身')
  eq(hit.node.rank, 2, '节点带层级')
  eq(hit.children.map(c => c.code).join(','), 'BK1296', '直接子级')

  const leaf = childrenResult(tree, 'BK1296')
  eq(leaf.known, true, '叶子是已知的')
  eq(leaf.children.length, 0, '叶子没有子级（known 区分「没有」和「不知道」）')

  const miss = childrenResult(tree, 'BK9999')
  eq(miss.known, false, '不在目录里 → 不装作已知')
  eq(miss.error, 'not_found', '错误码与 Go 同义')
  eq(childrenResult(tree, '  ').code, '', '全空白按空 code 处理')
}

console.log(`board/tree: ${n} 条断言通过`)
