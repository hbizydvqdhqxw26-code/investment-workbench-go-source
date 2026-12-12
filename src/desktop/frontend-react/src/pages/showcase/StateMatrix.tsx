import type {ReactNode} from 'react'
import {cn} from '../../lib/cn'

export const DEFAULT_PREVIEW_STATES = ['default', 'hover', 'focus', 'active', 'disabled'] as const
export type PreviewStateName = (typeof DEFAULT_PREVIEW_STATES)[number]

const STATE_LABEL: Record<string, string> = {
  default: '默认 default',
  hover: '悬停 hover',
  focus: '聚焦 focus',
  active: '按下 active',
  disabled: '禁用 disabled',
}

export function previewState(state: string): {'data-preview'?: string; disabled?: boolean} {
  if (state === 'disabled') return {disabled: true}
  if (state === 'hover' || state === 'focus' || state === 'active') return {'data-preview': state}
  return {}
}

export function StateMatrix<Row extends string>({
  rows,
  rowLabels,
  states = DEFAULT_PREVIEW_STATES,
  render,
  className,
}: {
  rows: readonly Row[]
  rowLabels?: Partial<Record<Row, string>>
  states?: readonly string[]
  render: (row: Row, state: string) => ReactNode
  className?: string
}) {
  return (
    <div className={cn('w-full overflow-x-auto', className)}>
      <table className="w-full min-w-[520px] border-separate border-spacing-x-2 border-spacing-y-2.5 text-left">
        <thead>
          <tr>
            <th className="w-[104px] text-[11px] font-medium text-faint">变体 / 状态</th>
            {states.map(state => (
              <th key={state} scope="col" className="text-[11px] font-normal text-faint">
                {STATE_LABEL[state] ?? state}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map(row => (
            <tr key={row}>
              <th scope="row" className="pr-2 text-[11.5px] font-medium text-muted">
                {rowLabels?.[row] ?? row}
              </th>
              {states.map(state => (
                <td key={state} className="align-middle">
                  {render(row, state)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
