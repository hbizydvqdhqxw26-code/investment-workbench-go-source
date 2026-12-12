import type {ReactNode} from 'react'
import {Check, Minus} from 'lucide-react'
import type {StepStatus} from './planGateModel'

// 步骤与过程行的共用画法（R-WB-197）：计划卡与消息区的「自取 / 工具 / 步骤」用同一份状态标记、
// 同一份「左标签 + 右值」结构，窄侧栏下标签不折、值自己换行。
// 只画状态，不判断状态——状态由 planGateModel.stepStatusOf 决定，这里不复制第二套口径。

const STATUS_LABEL: Record<StepStatus, string> = {
  done: '已完成',
  current: '执行中',
  todo: '待执行',
  skipped: '已跳过',
}

/** 单步状态标记：打勾 / 呼吸点 / 空心圈 / 短横。尺寸可变，颜色跟随主题语义色。 */
export function StepStatusMark({status, size = 16}: {status: StepStatus; size?: number}) {
  return (
    <span
      role="img"
      aria-label={STATUS_LABEL[status]}
      data-step-mark={status}
      className="grid flex-none place-items-center"
      style={{width: size, height: size}}
    >
      {status === 'done' ? <Check size={size - 4} className="text-up" strokeWidth={3} />
        : status === 'current' ? <span className="size-2 animate-pulse rounded-full bg-accent" />
          : status === 'skipped' ? <Minus size={size - 5} className="text-faint" />
            : <span className="size-2 rounded-full border border-line" />}
    </span>
  )
}

/** 过程行：左侧固定宽度的标签（引用 / 自取 / 工具 / 步骤 / 耗时 / 状态），右侧值可换行。
 *  空标签也占位，同一组里各行右侧对齐；标签自己不折行。 */
export function ProcRow({label, children}: {label: string; children: ReactNode}) {
  return (
    <div className="flex min-w-0 gap-1.5">
      <span className="w-11 flex-none text-[10.5px] leading-[1.6] text-faint">{label}</span>
      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{children}</span>
    </div>
  )
}

/** 过程分组标题：一小行说明下一组是什么（「过程」展开后按 自取 / 步骤 / 工具 分段）。
 *  计数带单位与「共」字（R-WB-249）：裸数字会被读成「步骤 4」这种序号，和行里的步骤号打架。 */
export function ProcGroup({title, count, unit = '', children}: {title: string; count?: number; unit?: string; children: ReactNode}) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <p className="flex items-center gap-1 text-[10.5px] text-faint">
        <span>{title}</span>
        {count != null && <span className="num">共 {count}{unit}</span>}
      </p>
      <div className="flex min-w-0 flex-col gap-0.5">{children}</div>
    </div>
  )
}
