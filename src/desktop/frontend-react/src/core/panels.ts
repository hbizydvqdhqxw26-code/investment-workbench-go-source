import {createElement, type FC} from 'react'
import {fullAsOf} from '../lib/format'
import type {PanelInstance} from './appState'
import type {BlockSpec} from './tier'

// 组件声明（规范 v3 §2）。组件 = 展示 + 给模型的数据：View 和 snapshot() 读同一份投影。

/** 组件库分组：按盯盘到复盘的决策顺序归类（大盘与资金 → 板块与连板 → 行情 → 图表 → 资讯 → 研究与复盘） */
export type PanelGroup = '大盘与资金' | '板块与连板' | '行情' | '图表' | '资讯' | '研究与复盘' | '其他'

/** 包质量（契约 §4）：ok / empty（源正常回来、确实没有数据，data 非 null）/ partial（同包部分来源失败）/
 *  stale（本次失败、展示上一份）/ unavailable（从未取到，data 为 null，不用空数组冒充「真的没有」）。 */
export type PacketStatus = 'ok' | 'empty' | 'partial' | 'stale' | 'unavailable'

/** 同版快照（TS 内部驼峰）。未知、真实空、零在 data 里分开表达（未知为 null，空为 []，零为 0）。
 *  交给模型前用 toPacket() 转一次，键名与 Go 侧 wbPacket 相同。 */
export interface Snapshot<T = unknown> {
  type: string
  source: 'live' | 'frozen'
  /** 数据来源（东财、腾讯、新浪……，C05）；没记来源为 null，此时 note 必须说明原因 */
  provider?: string | null
  projection: string
  /** 实际入参（联动解析后的代码/板块/日期） */
  params: Record<string, unknown>
  /** 行情时点；取不到为 null */
  asOf: string | null
  /** 行情时点只有时刻时，源给的日期（YYYY-MM-DD）；没有就 null，不按本机日期补 */
  asOfDate?: string | null
  /** 本机取数时刻；没有行情时点时用来写「取于 HH:MM」 */
  fetchedAt: string | null
  status: PacketStatus
  /** 哪一路失败、原文（展示时用 briefError 收短） */
  errors: Record<string, string>
  /** 取不到/打折的原因，一句话说明 */
  note: string | null
  /** 数值字段的基本单位（C04）：键为字段名，值取自 units 词表 */
  units?: Record<string, string>
  data: T | null
}

/** 交给模型（引用置顶、panel.getSnapshot、ui.getState）的包：与 Go `wbPacket` 同一组键（契约 §4）。 */
export interface Packet<T = unknown> {
  /** 实时行情还是冻结发布（快照里的 source 出包后叫 layer，C06） */
  layer: 'live' | 'frozen'
  /** 数据来源（C05）；null 时 note 已写明原因 */
  provider: string | null
  projection: string
  params: Record<string, unknown>
  as_of: string | null
  fetched_at: string | null
  status: PacketStatus
  errors: Record<string, string>
  note: string | null
  /** 数值字段的基本单位（C04）；没有数值字段时为空对象 */
  units: Record<string, string>
  data: T | null
}
export function toPacket<T>(s: Snapshot<T>): Packet<T> {
  return {
    layer: s.source,
    provider: s.provider ?? null,
    projection: s.projection,
    params: s.params ?? {},
    as_of: fullAsOf(s.asOf, s.asOfDate),
    fetched_at: s.fetchedAt ?? null,
    status: s.status,
    errors: s.errors ?? {},
    note: s.note ?? null,
    units: s.units ?? {},
    data: s.data ?? null,
  }
}

export interface PanelProps {
  panel: PanelInstance
  /** 当前是否处于整窗放大（WB-PORT-10）；组件可据此调整自己的展示，不能据此改取数口径。
   *  放大不改 DOM 位置，同一个图表实例继续用 ResizeObserver 吃新尺寸。 */
  maximized?: boolean
}

export interface PanelDef {
  type: string
  title: string
  /** 一句说明，「＋」菜单与命令面板里显示 */
  description: string
  /** 拼音缩写等检索词，@ 与命令面板筛选用 */
  keywords?: string
  group: PanelGroup
  /** 取哪份投影；字段含义以原数据契约为准 */
  projection: string
  /** 实例的同版快照；panel 为空表示组件库里尚未放上画布 */
  snapshot(panel?: PanelInstance): Snapshot
  /** 本组件提供的命令 id */
  commands: string[]
  /** 缩放下限按像素给（自定）：列宽行高随窗口变，格数下限写死会让大窗上缩不动。
   *  Canvas 按当前列宽/行高换成格数，任何窗口下最小尺寸都是这个像素量级。 */
  minPxW: number
  minPxH: number
  defaultW: number
  defaultH: number
  /** 内容块清单（规范 v2.1 §7.2，R-WB-070）：按优先级声明「有哪些块、每块最小可用尺寸、
   *  放不下时先缩小/换排版成什么形态、再不行退成什么摘要」。声明是给组件自己用
   *  `core/tier.ts` 的 usePanelFits 消费的；不写 = 该组件还没接契约（按单块处理，行为不变），
   *  迁移时再补。 */
  blocks?: readonly BlockSpec[]
  /** 标题是否跟随组内标的（默认 true）。全市场统计、板块/榜单/成分股这类组件声明 false：
   *  标题只留组件名，不挂联动组标的，也不挂容器自己的固定标的（R-WB-116；WB-PORT-17 把原先
   *  `PanelFrame` 里按 type 的硬编码收口成组件自己的声明，新组件不用再回来改渲染层）。 */
  headerSymbol?: boolean
  /** 容器头按钮组里的组件自有开关（R-WB-057：日K 的「拖动平移」）。
   *  只画按钮，不动标题、通用按钮与显示规则；状态由组件自己管。 */
  HeaderTools?: FC<{panel: PanelInstance}>
  /** 兼容旧布局的别名组件（如已合入资金流向的 flowbars）：继续可渲染，但不出现在组件库与添加菜单中 */
  hidden?: boolean
  View: FC<PanelProps>
}

const defs = new Map<string, PanelDef>()

export function definePanel(def: PanelDef): PanelDef {
  defs.set(def.type, def)
  return def
}

/** 空白容器（type 为空）的占位定义：**不进组件库**（listPanelDefs / panelTypes 都不含它），
 *  只让画布这一格显示成「空的容器」而不是「未注册的组件」——未知与真实空不能互换（WB-030）。
 *  它没有投影：snapshot 恒为 unavailable，data 为 null（未知，不是空数组）。 */
const BlankView: FC<PanelProps> = () =>
  createElement(
    'div',
    {className: 'flex h-full min-h-0 items-start p-3.5 text-[12.5px] text-faint'},
    '空白容器：还没有放组件。',
  )

const BLANK_DEF: PanelDef = {
  type: '',
  title: '空白容器',
  description: '还没有组件的空容器；填充组件后 id、联动组与固定标的都不变',
  group: '其他',
  projection: '',
  snapshot: () => ({
    type: '',
    source: 'live',
    projection: '',
    params: {},
    asOf: null,
    fetchedAt: null,
    status: 'unavailable',
    errors: {},
    note: '空白容器：还没放组件，没有可取的投影',
    data: null,
  }),
  commands: [],
  // 自定：空白容器本身不显示数据，下限只保证拖缩时不会小到点不到
  minPxW: 120,
  minPxH: 90,
  defaultW: 4,
  defaultH: 8,
  View: BlankView,
}

/** 按类型查组件定义。空 type（null/空串）= 空白容器，返回占位定义（isBlank 可判）；
 *  非空但查不到 = 未注册的类型，返回 undefined，渲染层按坏格处理。 */
export function getPanelDef(type: string | null | undefined): PanelDef | undefined {
  if (!type) return BLANK_DEF
  return defs.get(type)
}

export function listPanelDefs(): PanelDef[] {
  return [...defs.values()].filter(d => !d.hidden)
}

export function panelTypes(): [string, ...string[]] {
  const t = [...defs.keys()]
  return (t.length ? t : ['none']) as [string, ...string[]]
}
