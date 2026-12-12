// 板块看板的固定拼法（《现有组件换画法》·板块与成分股）：不另写组件，用现有组件在展台拼出四区里的三区。
//   左上 分时：板块自身分时；
//   右上 资金流向：选中板块的主力资金分时，取左侧分时确认的交易日；没有同日采集时留缺；
//   下方 板块成分股：同组分时叠加，表格和小图留作明细。
// 纯数据，node --experimental-strip-types 可直接单测。

import {thsBoardID} from '../lib/contract.ts'

export interface BoardContextCell {
  type: string
  x: number
  y: number
  w: number
  h: number
  code?: string
  link?: '1' | '2' | '3' | '4' | 'none'
  params?: Record<string, unknown>
}

export function boardContextCells(bk: string, name: string, kind: 'industry' | 'concept'): BoardContextCell[] {
  const ths = thsBoardID(bk)
  if (ths) return [
    {type: 'minute', x: 0, y: 0, w: 6, h: 12, code: ths, link: '1'},
    {type: 'dayk', x: 6, y: 0, w: 6, h: 12, code: ths, link: '1', params: {klt: '101', adjust: 'none'}},
    {type: 'fundflow', x: 0, y: 12, w: 12, h: 12, link: '1', params: {tab: kind === 'concept' ? 'concept' : 'sector', sel: ths, selName: name}},
  ]
  return [
    {type: 'minute', x: 0, y: 0, w: 6, h: 10, code: bk, link: '1'},
    {type: 'fundflow', x: 6, y: 0, w: 6, h: 10, link: '1', params: {tab: kind === 'concept' ? 'concept' : 'sector', sel: bk, selName: name}},
    {type: 'constituents', x: 0, y: 10, w: 12, h: 14, link: '1', params: {bk, name, view: 'overlay'}},
  ]
}
