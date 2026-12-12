package main

import "go-stock/backend/data"

// BatchAddToWatchlistGroup 事务级批量加入自选与分组（可选同事务新建分组），与同步行情拉取解耦。
func (a *App) BatchAddToWatchlistGroup(req data.BatchWatchlistRequest) data.BatchWatchlistResult {
	return data.BatchAddToWatchlistGroup(req)
}

// BatchUndoWatchlistAdd 精确撤销一次批量加自选/分组（只移出本次新增项，不碰原有自选和分组）。
func (a *App) BatchUndoWatchlistAdd(req data.BatchWatchlistUndoRequest) string {
	return data.BatchUndoWatchlistAdd(req)
}
