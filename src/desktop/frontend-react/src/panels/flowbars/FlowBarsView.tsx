import type {PanelProps} from '../../core/panels'
import {FundFlowView} from '../fundflow/FundFlowView'

// 兼容既有布局与复盘基线中的 flowbars（资金方向）容器类型，统一渲染合并后的资金流向双极/轨迹/热力视图。
export function FlowBarsView(props: PanelProps) {
  return <FundFlowView {...props} />
}
