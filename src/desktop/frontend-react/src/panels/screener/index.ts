import {createElement} from 'react'
import {definePanel} from '../../core/panels'
import {ScreenerView} from './ScreenerView'
import {screenerWorkspace} from './store'

definePanel({
  type: 'screener',
  title: '选股筛选器',
  description: '实时全市场选股筛选器与动态板块工作台，支持分布快筛、条件胶囊与批量加自选',
  keywords: 'xg xuangu shaixuan dongtai 选股 筛选器 动态板块 糖葫芦',
  group: '研究与复盘',
  projection: 'screener',
  headerSymbol: false,
  commands: ['watchlist.batchAddItems'],
  minPxW: 360,
  minPxH: 240,
  defaultW: 8,
  defaultH: 16,
  snapshot(panel) {
    const ws = screenerWorkspace.get()
    const res = ws.result
    return {
      type: 'screener',
      source: 'live',
      provider: res?.provider ?? null,
      projection: 'screener',
      params: panel?.params ?? {},
      asOf: res?.asOf ?? null,
      fetchedAt: res?.fetchedAt ?? null,
      status: res ? (res.matchedCount ? 'ok' : 'empty') : 'unavailable',
      errors: (ws.error ? {screener: ws.error} : {}) as Record<string, string>,
      note: ws.error,
      data: res
        ? {
            name: res.spec.name,
            matchedCount: res.matchedCount,
            scopeCount: res.scopeCount,
            universeCount: res.universeCount,
            avgChangePct: res.summary.avgChangePct,
            topRows: res.rows.slice(0, 20),
          }
        : null,
    }
  },
  View: ({panel}) => createElement(ScreenerView, {mode: 'panel', panel}),
})
