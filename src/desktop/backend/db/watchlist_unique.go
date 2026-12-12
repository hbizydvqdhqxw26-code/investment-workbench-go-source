package db

import (
	"fmt"
	"reflect"

	"gorm.io/gorm"
)

// MigrateWatchlistUnique merges exact storage keys before installing the unique
// constraint. Group memberships reference the code, so rowid removal keeps them.
// The transaction preserves the highest-priority row and fills its missing user
// fields from lower-priority rows; nonzero holdings and negative alarms survive.
func MigrateWatchlistUnique(dao *gorm.DB) error {
	if !dao.Migrator().HasTable("followed_stock") {
		return nil
	}
	if dao.Migrator().HasIndex("followed_stock", "idx_followed_stock_code") {
		return nil
	}
	return dao.Transaction(func(tx *gorm.DB) error {
		var codes []string
		if err := tx.Raw("SELECT stock_code FROM followed_stock GROUP BY stock_code HAVING count(*) > 1").Scan(&codes).Error; err != nil {
			return err
		}
		for _, code := range codes {
			var rows []map[string]any
			if err := tx.Raw(`SELECT rowid AS merge_rowid, * FROM followed_stock WHERE stock_code = ?
				ORDER BY (COALESCE(is_del,0)=0) DESC, (COALESCE(volume,0)<>0 OR COALESCE(cost_price,0)<>0) DESC, COALESCE(sort,0) DESC, rowid DESC`, code).Scan(&rows).Error; err != nil {
				return err
			}
			if len(rows) < 2 {
				continue
			}
			keep := rows[0]["merge_rowid"]
			merged := rows[0]
			delete(merged, "merge_rowid")
			for _, row := range rows[1:] {
				keepVol, keepCost, keepHas := holdingValues(merged)
				rowVol, rowCost, rowHas := holdingValues(row)
				if keepHas && rowHas && (keepVol != rowVol || keepCost != rowCost) {
					return fmt.Errorf("watchlist merge conflict on %s: conflicting holdings (volume=%v, cost_price=%v) vs (volume=%v, cost_price=%v)", code, keepVol, keepCost, rowVol, rowCost)
				}
				if !keepHas && rowHas {
					merged["volume"] = row["volume"]
					merged["cost_price"] = row["cost_price"]
				}
				for key, value := range row {
					if key == "merge_rowid" || key == "stock_code" || key == "is_del" || key == "sort" || key == "volume" || key == "cost_price" {
						continue
					}
					if missingWatchlistValue(merged[key]) && !missingWatchlistValue(value) {
						merged[key] = value
					}
				}
				res := tx.Exec("DELETE FROM followed_stock WHERE rowid = ?", row["merge_rowid"])
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != 1 {
					return fmt.Errorf("watchlist merge lost row %v", row["merge_rowid"])
				}
			}
			if merged["is_del"] == nil {
				merged["is_del"] = 0
			}
			res := tx.Table("followed_stock").Where("rowid = ?", keep).Updates(merged)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return fmt.Errorf("watchlist merge lost survivor %v", keep)
			}
		}
		if err := tx.Exec("UPDATE followed_stock SET is_del=0 WHERE is_del IS NULL").Error; err != nil {
			return err
		}
		return tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_followed_stock_code ON followed_stock(stock_code)").Error
	})
}

func missingWatchlistValue(v any) bool {
	if v == nil {
		return true
	}
	return reflect.ValueOf(v).IsZero()
}

func holdingValues(row map[string]any) (vol float64, cost float64, hasHolding bool) {
	vol = numericWatchlistValue(row["volume"])
	cost = numericWatchlistValue(row["cost_price"])
	return vol, cost, vol != 0 || cost != 0
}

func numericWatchlistValue(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case int32:
		return float64(x)
	case uint64:
		return float64(x)
	case float64:
		return x
	case float32:
		return float64(x)
	default:
		return 0
	}
}
