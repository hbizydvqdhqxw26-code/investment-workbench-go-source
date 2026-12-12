import {useState} from 'react'
import {PanelBoxContext} from '../core/panelBox'
import {ScreenerView} from '../panels/screener/ScreenerView'
import {ScrollArea} from '../ui/ScrollArea'

export function ScreenerPage() {
  const [width, setWidth] = useState(0)

  return (
    <ScrollArea
      onWidthChange={w => setWidth(prev => (prev === w ? prev : w))}
      rootClassName="flex h-full min-h-0 min-w-0 flex-1 flex-col"
      className="flex h-full min-h-0 flex-col overflow-hidden"
    >
      <PanelBoxContext.Provider value={{w: width, h: 0}}>
        <ScreenerView mode="page" />
      </PanelBoxContext.Provider>
    </ScrollArea>
  )
}
