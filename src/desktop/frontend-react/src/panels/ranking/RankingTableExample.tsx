import {useState} from 'react'
import {RankingTable, type RankingTableRow} from './RankingTable'

const EXAMPLE_ROWS: readonly RankingTableRow[] = [
  {code: 'sz300101', name: '示例甲', price: 23.60, changePct: 6.25},
  {code: 'sh510301', name: '示例 ETF', price: 4.123, changePct: 0},
  {code: 'sh600101', name: '示例乙', price: 17.08, changePct: -2.4},
  {code: 'sz000101', name: '示例丙', price: null, changePct: null},
]

export function RankingTableExample() {
  const [order, setOrder] = useState<{field: 'price' | 'change_pct'; ascending: boolean}>({field: 'change_pct', ascending: false})
  const [selectedCode, setSelectedCode] = useState<string | null>(null)
  const valueKey = order.field === 'price' ? 'price' : 'changePct'
  const rows = [...EXAMPLE_ROWS].sort((a, b) => {
    const first = a[valueKey]
    const second = b[valueKey]
    if (first == null) return second == null ? 0 : 1
    if (second == null) return -1
    return order.ascending ? first - second : second - first
  })

  return (
    <RankingTable
      rows={rows}
      order={{...order, onChange: field => {
        if (field === 'price' || field === 'change_pct') {
          setOrder(current => ({field, ascending: current.field === field && !current.ascending}))
        }
      }}}
      selectedCode={selectedCode}
      onSelect={row => setSelectedCode(row.code)}
    />
  )
}
