import assert from 'node:assert/strict'
import test from 'node:test'
import {resolveStockDblClickTarget} from './target.ts'

// 构造最小 DOM 树桩，覆盖全局双击路由的所有真实场景（不依赖 jsdom）：
// 1. 涨停池行任意列（6 位裸码）；2. 连板天梯 <button data-superchart-code> 芯片；
// 3. 涨停梯队 <td data-superchart-code><button>名称</button></td>；4. 普通表头按钮 / 输入框不误触。

class FakeEl {
  constructor(tag, attrs = {}, parent = null) {
    this.tag = tag.toLowerCase()
    this.attrs = attrs
    this.parent = parent
    this.children = []
    if (parent) parent.children.push(this)
  }
  getAttribute(name) {
    return this.attrs[name] ?? null
  }
  matches(sel) {
    return sel.split(',').map(s => s.trim()).some(part => {
      if (part.startsWith('[') && part.endsWith(']')) {
        const attr = part.slice(1, -1)
        return this.attrs[attr] != null
      }
      return this.tag === part.toLowerCase()
    })
  }
  closest(sel) {
    let cur = this
    while (cur) {
      if (cur.matches(sel)) return cur
      cur = cur.parent
    }
    return null
  }
  querySelector(sel) {
    for (const c of this.children) {
      if (c.matches(sel)) return c
      const deep = c.querySelector(sel)
      if (deep) return deep
    }
    return null
  }
}

const prevElement = globalThis.Element
globalThis.Element = FakeEl

test('resolveStockDblClickTarget: 涨停池裸码行、连板天梯按钮芯片、涨停梯队名称按钮与普通按钮隔离', () => {
  try {
    // 1. 涨停池：双击行内其他 <td>，从同行 <td data-superchart-code="002579"> 归一成 sz002579
    const poolRow = new FakeEl('tr')
    new FakeEl('td', {'data-superchart-code': '002579', 'data-superchart-name': '中京电子'}, poolRow)
    const priceTd = new FakeEl('td', {}, poolRow)
    assert.deepEqual(resolveStockDblClickTarget(priceTd), {code: 'sz002579', name: '中京电子'})

    // 2. 连板天梯：双击 <button data-superchart-code="603030"> 内的 <span>
    const chipBtn = new FakeEl('button', {'data-superchart-code': '603030', 'data-superchart-name': '全筑股份'})
    const chipText = new FakeEl('span', {}, chipBtn)
    assert.deepEqual(resolveStockDblClickTarget(chipText), {code: 'sh603030', name: '全筑股份'})

    // 3. 涨停梯队：双击 <td data-superchart-code="002242"> 内的 <button>名称</button>
    const upRow = new FakeEl('tr')
    const upNameTd = new FakeEl('td', {'data-superchart-code': '002242', 'data-superchart-name': '九阳股份'}, upRow)
    const upBtn = new FakeEl('button', {}, upNameTd)
    assert.deepEqual(resolveStockDblClickTarget(upBtn), {code: 'sz002242', name: '九阳股份'})

    // 4. 北交所 6 位码与已带前缀码
    const bjEl = new FakeEl('div', {'data-superchart-code': '920007', 'data-superchart-name': '北交所样本'})
    assert.deepEqual(resolveStockDblClickTarget(bjEl), {code: 'bj920007', name: '北交所样本'})
    const prefixed = new FakeEl('div', {'data-superchart-code': 'SH600519', 'data-superchart-name': '贵州茅台'})
    assert.deepEqual(resolveStockDblClickTarget(prefixed), {code: 'sh600519', name: '贵州茅台'})

    // 5. 普通操作按钮（如表头排序按钮、同行“更多”按钮）不得误触个股上下文
    const rowWithAction = new FakeEl('tr')
    new FakeEl('td', {'data-superchart-code': '002579', 'data-superchart-name': '中京电子'}, rowWithAction)
    const actionTd = new FakeEl('td', {}, rowWithAction)
    const plainBtn = new FakeEl('button', {}, actionTd)
    assert.equal(resolveStockDblClickTarget(plainBtn), null)

    // 6. 输入框与 data-no-stock-dblclick 明确屏蔽
    const noWrap = new FakeEl('div', {'data-superchart-code': '002579', 'data-no-stock-dblclick': ''})
    assert.equal(resolveStockDblClickTarget(noWrap), null)
    const input = new FakeEl('input', {}, upNameTd)
    assert.equal(resolveStockDblClickTarget(input), null)
  } finally {
    globalThis.Element = prevElement
  }
})
