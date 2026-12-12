import {useState} from 'react'
import {Segmented} from '../../ui/Segmented'
import {BoardDetailTable} from './BoardDetailTable'
import {BoardRelationshipChart} from './BoardRelationshipChart'

const MODES = [{value: 'relationship', label: '关系'}, {value: 'table', label: '明细'}] as const

const ROWS = [
  {code: 'example-battery', name: '电池', quote: {changePct: 2.7, mainPct: -6.5, mainNet: -1.16e8, upCount: 23, downCount: 7}},
  {code: 'example-coal', name: '煤炭', quote: {changePct: -3.1, mainPct: -7.7, mainNet: -0.68e8, upCount: 3, downCount: 21}},
  {code: 'example-semiconductor', name: '半导体', quote: {changePct: 3.6, mainPct: 7.9, mainNet: 4.92e8, upCount: 54, downCount: 12}},
  {code: 'example-steel', name: '钢铁', quote: {changePct: -2.2, mainPct: 2.8, mainNet: 0.32e8, upCount: 6, downCount: 19}},
  {code: 'example-health', name: '医药', quote: {changePct: 0, mainPct: 0, mainNet: 0, upCount: 8, downCount: 8}},
  {code: 'example-software', name: '软件服务', quote: {changePct: 0.9, mainPct: null, mainNet: null, upCount: 29, downCount: 11}},
]

export function BoardPanelExample() {
  const [mode, setMode] = useState<(typeof MODES)[number]['value']>('relationship')
  const [selected, select] = useState(ROWS[0].code)
  return (
    <div className="min-w-0 space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-[12px] text-muted">合成样例 · 涨幅与主力净占比</p>
        <Segmented ariaLabel="板块样例视图" options={MODES} value={mode} onChange={setMode} />
      </div>
      {mode === 'relationship'
        ? <BoardRelationshipChart rows={ROWS} selected={selected} onSelect={select} />
        : <BoardDetailTable rows={ROWS} selected={selected} onSelect={select} />}
    </div>
  )
}
