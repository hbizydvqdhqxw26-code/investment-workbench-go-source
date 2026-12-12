import {createRoot} from 'react-dom/client'
import '../styles/base.css'
import {HistoricalExplorer} from './HistoricalExplorer'
createRoot(document.getElementById('root')!).render(<main className="h-screen overflow-auto"><HistoricalExplorer/></main>)
