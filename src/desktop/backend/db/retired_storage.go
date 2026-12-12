package db

import "gorm.io/gorm"

// DropRetiredStorage is the complete allowlist of retired objects. Empty tables
// still owned by AutoMigrate are deliberately outside this list.
func DropRetiredStorage(dao *gorm.DB) error {
	return dao.Transaction(func(tx *gorm.DB) error {
		for _, statement := range []string{
			"DROP INDEX IF EXISTS idx_telegraph_list_content",
			"DROP TABLE IF EXISTS resolve_record_history",
			"DROP TABLE IF EXISTS market_daily_bars",
			"DROP TABLE IF EXISTS market_daily_meta",
			"DROP TABLE IF EXISTS market_daily_pools",
		} {
			if err := tx.Exec(statement).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
