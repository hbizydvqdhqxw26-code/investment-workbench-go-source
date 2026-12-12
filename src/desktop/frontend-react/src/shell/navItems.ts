import {ChartCandlestick, ChartColumn, NotebookPen, Filter, LayoutGrid, Network, Settings, ShoppingBag, Sparkles, TrendingUp, type LucideIcon} from 'lucide-react'
import type {PageId} from '../core/appState'

// 导航条目（规范 v3 §3）：ready = MVP 已打通；其余进占位页，标「待开发」。

export interface NavItem {
  id: PageId
  label: string
  icon: LucideIcon
  ready: boolean
  /** 占位页的一句「以后做什么」 */
  todo?: string
}

export const NAV_GROUPS: {group: string; items: NavItem[]}[] = [
  {group: '看盘', items: [
    {id: 'board', label: '看盘画布', icon: LayoutGrid, ready: true},
    {id: 'review', label: '超级图表', icon: ChartCandlestick, ready: true},
    {id: 'fupan', label: '复盘', icon: NotebookPen, ready: true},
    {id: 'screener', label: '选股', icon: Filter, ready: true},
    {id: 'market', label: '市场行情', icon: TrendingUp, ready: false, todo: '全市场行情与排行的整页视图，不适合塞进容器的长列表放这里。'},
    {id: 'map', label: '产业地图', icon: Network, ready: false, todo: '产业链上下游与公司关系图，可从图上把公司发给画布或 AI。'},
  ]},
  {group: '研究', items: [
    {id: 'backtest', label: '回测', icon: ChartColumn, ready: false, todo: '用同一份历史数据回测做法与批次，结果可引用进研判。'},
    {id: 'store', label: '组件市场', icon: ShoppingBag, ready: false, todo: '浏览、安装和配置组件；组件即展示 + 给 AI 的数据。'},
  ]},
]

export const NAV_BOTTOM: NavItem[] = [
  {id: 'ai', label: 'AI 接入', icon: Sparkles, ready: true},
  {id: 'settings', label: '设置', icon: Settings, ready: true},
]

export const ALL_NAV: NavItem[] = [...NAV_GROUPS.flatMap(g => g.items), ...NAV_BOTTOM]
