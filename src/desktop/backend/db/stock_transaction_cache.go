package db

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"go-stock/backend/models"
	"time"

	"gorm.io/gorm"
)

// 缓存有效期：交易时段内 5 分钟，避免频繁请求 gotdx 接口
const TransactionCacheTTL = 5 * time.Minute

// ClearExpiredStockTransactionCache 清理过期缓存（保留最近 1 天，避免数据库无限增长）。
func ClearExpiredStockTransactionCache() error {
	return clearExpiredTransactionsAt(Dao, time.Now())
}

func clearExpiredTransactionsAt(dao *gorm.DB, now time.Time) error {
	threshold := now.In(market.TradingLocation).AddDate(0, 0, -1).Format(time.DateOnly)
	return dao.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("trade_date < ?", threshold).
			Delete(&models.StockTransactionCache{}).Error; err != nil {
			return err
		}
		return tx.Where("trade_date < ?", threshold).
			Delete(&models.StockTransactionCacheMeta{}).Error
	})
}
