// 供命令面板 / 键盘精灵消费的面板能力接线（按 .dependency-cruiser.cjs 分层：commands 是允许向上接 panels 的接线层）
export {dynamicBoardsStore, openBoardInScreener, refreshDynamicBoards} from '../panels/screener/store'
export {useWatchlist} from '../panels/watchlist/projection'
