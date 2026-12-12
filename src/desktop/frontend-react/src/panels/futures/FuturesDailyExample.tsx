import {useState} from 'react'
import {Segmented} from '../../ui/Segmented'
import {FuturesDailyChart} from './FuturesDailyChart'

const DATES = [
  '2026-11-02', '2026-11-03', '2026-11-04', '2026-11-05', '2026-11-06',
  '2026-11-09', '2026-11-10', '2026-11-11', '2026-11-12', '2026-11-13',
  '2026-11-16', '2026-11-17', '2026-11-18', '2026-11-19', '2026-11-20',
]

function sampleBars(base: number, step: number) {
  return DATES.map((date, index) => {
    const open = base + index * step + (index % 3) * 7
    const close = open + (index % 3 === 0 ? -9 : 14)
    return {date, open, high: Math.max(open, close) + 6, low: Math.min(open, close) - 5, close}
  })
}

const OPTIONS = [
  {value: 'IF0', label: '股指样例'},
  {value: 'RB0', label: '商品样例'},
  {value: 'empty', label: '无日线'},
] as const

const SAMPLES = {
  IF0: {code: 'IF0', name: '沪深300', bars: sampleBars(3880, 8)},
  RB0: {code: 'RB0', name: '螺纹钢', bars: sampleBars(3360, 3)},
  empty: {code: 'RB2612', name: '螺纹钢', bars: []},
} as const

export function FuturesDailyExample() {
  const [value, setValue] = useState<keyof typeof SAMPLES>('IF0')
  return (
    <>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <span className="text-[12px] text-muted">合成样例 · 悬停查看日线读数</span>
        <Segmented ariaLabel="期货日 K 样例" value={value} options={OPTIONS} onChange={setValue} />
      </div>
      <FuturesDailyChart key={value} {...SAMPLES[value]} />
    </>
  )
}
