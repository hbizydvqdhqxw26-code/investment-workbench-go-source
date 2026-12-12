import assert from 'node:assert/strict'
import {
  cellsOf,
  planStage,
  planStageToLayout,
} from './stageModel.ts'

// 运行：node --experimental-strip-types src/core/stageModel.test.mjs
// 《AI展台》FR-02～FR-07 的纯逻辑：
//   · 展台落位复用 canvas.applyLayout 的 placeCells + planApplyLayout；
//   · 标注按 code+klt 挂到对应容器，对不上的如实报回；
//   · 「存为布局」换正式容器 id、不共享引用（撤销快照不会被就地改掉）；
//   · 画布保护三档只决定「要不要先问」，命令始终在。

let n = 0
const eq = (a, b, msg) => { assert.deepEqual(a, b, msg); n += 1 }
const ok = (c, msg) => { assert.ok(c, msg); n += 1 }

const knownTypes = ['dayk', 'minute', 'watchlist']
const defaults = type => ({dayk: {w: 6, h: 22}, minute: {w: 6, h: 14}, watchlist: {w: 4, h: 24}}[type])
let seq = 0
const makeId = () => `st_${++seq}`
const now = '2026-11-11 17:00:00'

function plan(input) {
  return planStage({
    base: null,
    stageId: 'sg1',
    title: '展台',
    cells: [],
    knownTypes,
    cols: 12,
    defaults,
    makeId,
    now,
    ...input,
  })
}

// 1. 打开：cells 自动摆位，容器 id 走 makeId（st_ 前缀由调用方给），不碰任何用户画布状态
const opened = plan({
  cells: [
    {type: 'minute', code: 'sh600000'},
    {type: 'dayk', code: 'sz300750'},
    {type: 'watchlist'},
  ],
})
ok(opened.ok, '打开成功')
eq(opened.stage.items.length, 3, '三格三容器')
eq(opened.stage.items.map(it => it.i), ['st_1', 'st_2', 'st_3'], '容器 id 全是新建的 st_ 前缀')
eq(opened.stage.panels.st_1.type, 'minute', '第一格是分时')
eq(opened.stage.panels.st_2.symbol.code, 'sz300750', '第二格固定了标的')
eq(opened.stage.panels.st_2.link, 'none', '展台容器恒为「不联动」：不读用户画布的联动组')
eq(opened.stage.panels.st_3.link, 'none', '没有 code 的容器也不跟着画布联动')
ok(opened.stage.items.every(it => Number.isInteger(it.x) && Number.isInteger(it.y)), '自动摆位给出整数坐标')
eq([opened.attached, opened.unmatched], [0, []], '没给标注时没有挂载也没有落单')

// 2. 标注：按 code + 周期挂到对应容器；对不上的不丢、不硬塞
const ann = (over) => ({
  id: 'a1', kind: 'range', from: '09:31', to: '09:45', by: 'ai', at: now, code: 'sh600000', klt: 'min', ...over,
})
const withAnn = plan({
  cells: [{type: 'minute', code: 'sh600000'}, {type: 'dayk', code: 'sz300750'}],
  annotations: [
    ann({id: 'a1'}),
    ann({id: 'a2', kind: 'level', price: 12.3, klt: '101', code: 'sz300750'}),
    ann({id: 'a3', code: 'sh600519', klt: 'min'}),
  ],
})
ok(withAnn.ok, '带标注打开成功')
eq(withAnn.attached, 2, '两条对得上')
eq(withAnn.unmatched.map(a => a.id), ['a3'], '对不上的按原样报回')
const [annMinuteId, annDaykId] = withAnn.stage.items.map(it => it.i)
eq(withAnn.stage.panels[annMinuteId].params.annotations.map(a => a.id), ['a1'], '分时容器拿到分时标注')
eq(withAnn.stage.panels[annDaykId].params.annotations.map(a => a.id), ['a2'], '日K容器拿到日K标注')

// 3. 更新：cells 是全集，没带上的容器删除；已有容器的参数保留
const base = opened.stage
const updated = plan({
  base,
  cells: [
    {i: 'st_1', x: 0, y: 0, w: 6, h: 14, type: 'minute', code: 'sh600000', params: {note: '留着'}},
    {type: 'watchlist'},
  ],
})
ok(updated.ok, '更新成功')
eq(updated.stage.items.length, 2, '少了一格')
eq(updated.stage.panels.st_3, undefined, '没带上的容器被删掉')
eq(updated.stage.panels.st_2.type, 'watchlist', '没给 i 的格子按顺序带入剩下的现有容器')
eq(updated.stage.panels.st_1.params.note, '留着', '显式给 params 的新值生效')
eq(updated.stage.id, 'sg1', '更新沿用展台 id')
eq(updated.stage.openedAt, now, '打开时刻不变')
eq(base.items.length, 3, 'base 展台本身没被就地改掉')

// 4. 失败整份不动：未注册组件、重叠、越界都明确失败
eq(plan({cells: [{type: 'nope'}]}).ok, false, '未注册组件被拒')
eq(plan({cells: [{x: 0, y: 0, w: 6, h: 4, type: 'minute'}, {x: 0, y: 0, w: 6, h: 4, type: 'dayk'}]}).ok, false, '重叠被拒')
eq(plan({cells: [{x: 8, y: 0, w: 6, h: 4, type: 'minute'}]}).ok, false, '越界被拒')
eq(plan({cells: []}).ok, false, '空 cells 被拒')

// 5. 存为布局：换正式容器 id、几何与联动组原样带走、容器是深拷贝（不与展台共享引用）
const st = withAnn.stage
const saved = planStageToLayout(st, {makePanelId: () => `wb${++seq}`, layoutId: 'ly9', title: '我的布局'})
eq(saved.layout.id, 'ly9', '布局 id 用调用方给的')
eq(saved.layout.title, '我的布局', '布局标题')
eq(saved.layout.items.map(it => it.i), Object.keys(saved.panels), '几何项的容器 id 与容器表一一对应')
ok(saved.layout.items.every(it => !it.i.startsWith('st_')), '新布局里没有 st_ 容器')
eq(Object.keys(saved.panels).every(id => id in saved.panels), true, '容器表按新 id 建好')
ok(Object.values(saved.panels).every(p => !p.id.startsWith('st_')), '容器实例 id 也换成正式 id')
const savedMinute = Object.values(saved.panels).find(p => p.type === 'minute')
ok(savedMinute.params.annotations !== st.panels[annMinuteId].params.annotations, '标注数组不与展台共用引用')
eq(savedMinute.params.annotations.length, 1, '标注原样带走')
ok(st.panels[annMinuteId].id === annMinuteId, '展台容器本身没被改 id')
eq(saved.layout.links, st.links, '联动组原样带走')


// 7. cellsOf：展台换算成 cells（几何 + 类型 + 标的 + 参数 + 展台独立联动组）
const cells = cellsOf(withAnn.stage)
eq(cells.length, 2, '两格')
eq(cells[0].i, annMinuteId, '带容器 id')
eq(cells[0].type, 'minute', '带类型')
eq(cells[0].code, 'sh600000', '带固定标的')
eq(cells[0].params.annotations.length, 1, '带参数（含标注）')

// 8. 展台独立联动组：显式指定 link 1–4 时保留并回填 cellsOf，stageLinks 同时承载 symbol + sector
const linked = plan({
  contextKind: 'stock',
  contextMeta: {code: 'sh603586', name: '金麒麟', bk: 'BK1711', sector: '汽车'},
  stageLinks: {'1': {symbol: {code: 'sh603586', name: '金麒麟', type: 'stock'}, sector: {bk: 'BK1711', name: '汽车'}}},
  cells: [
    {type: 'minute', link: '1'},
    {type: 'dayk', link: '1'},
  ],
})
ok(linked.ok, '独立联动展台打开成功')
eq(linked.stage.links['1'].symbol.code, 'sh603586', '展台组 1 持有标的')
eq(linked.stage.links['1'].sector.bk, 'BK1711', '展台组 1 持有板块')
eq(Object.values(linked.stage.panels).every(p => p.link === '1'), true, '显式指定的联动组保留在面板上')
eq(cellsOf(linked.stage).every(c => c.link === '1'), true, 'cellsOf 保留展台联动组，拖缩更新不丢')

console.log(`PASS stageModel: ${n} 条断言全部通过`)
