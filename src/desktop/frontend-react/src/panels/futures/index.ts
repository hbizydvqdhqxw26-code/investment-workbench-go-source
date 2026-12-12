import {definePanel} from '../../core/panels'
import {FuturesView} from './FuturesView'
import {FUTURES_DAILY, futuresSnapshot, selectedFuturesCode} from './projection'

export const futuresPanel = definePanel({
  type: 'futures',
  title: '期货',
  description: '选择股指或商品期货，查看日 K 走势',
  keywords: 'qizhi futures 股指期货 商品期货 日K IF IH IC IM',
  group: '行情',
  projection: FUTURES_DAILY,
  headerSymbol: false,
  snapshot: panel => futuresSnapshot(selectedFuturesCode(panel?.params)),
  commands: ['panel.setParams', 'canvas.removePanel', 'ai.ref.add'],
  minPxW: 360,
  minPxH: 230,
  defaultW: 7,
  defaultH: 12,
  View: FuturesView,
})
