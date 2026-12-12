import {activeLayout, app, panelSymbol, type AppState, type ChatRef} from '../core/appState'
import {getPanelDef, listPanelDefs} from '../core/panels'
import {panelHeading} from '../core/panelHeading'

// 从当前布局选定对象，或从组件库选定主题。

export interface RefCandidate {
  key: string
  title: string
  description: string
  keywords: string
  onCanvas: boolean
}

/** 沿用组件的标的声明，引用标题补齐证券代码。 */
function panelTitle(id: string, s: AppState): string | null {
  const p = s.panels[id]
  const def = p && getPanelDef(p.type)
  if (!p || !def) return null
  const heading = panelHeading(def, panelSymbol(p, s), !p.type)
  if (!heading) return null
  const {symbol} = heading
  return symbol?.name && symbol.code && symbol.code !== symbol.name
    ? heading.text + ' (' + symbol.code + ')'
    : heading.text
}

export function refCandidates(s: AppState = app.get()): RefCandidate[] {
  const on = activeLayout(s).items.flatMap<RefCandidate>(it => {
    const p = s.panels[it.i]
    const def = p && getPanelDef(p.type)
    if (!p || !def) return []
    return [{key: p.id, title: panelTitle(p.id, s)!, description: def.description, keywords: def.keywords ?? '', onCanvas: true}]
  })
  const lib = listPanelDefs().map<RefCandidate>(d => ({
    key: 'lib:' + d.type, title: d.title, description: d.description, keywords: d.keywords ?? '', onCanvas: false,
  }))
  return [...on, ...lib]
}

export function refExists(key: string, s: AppState = app.get()): boolean {
  if (key.startsWith('lib:')) return !!getPanelDef(key.slice(4))
  return !!s.panels[key] && !!getPanelDef(s.panels[key].type)
}

export function freezeRef(key: string, s: AppState = app.get()): ChatRef | null {
  if (!refExists(key, s)) return null
  return {key, title: refLabel(key, s), asOf: null, fetchedAt: null, snapshot: null}
}

export function refLabel(key: string, s: AppState = app.get()): string {
  if (key.startsWith('lib:')) return getPanelDef(key.slice(4))?.title ?? key
  return panelTitle(key, s) ?? key
}
