package data

import (
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	marketmodels "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/models"

	"gorm.io/gorm"
)

// MaintainStorage is shared by desktop scheduled maintenance and compact-db.
// Calendar failure or failed rollup aborts before deleting any retained input.
func MaintainStorage(dao *gorm.DB, clock resolve.Clock) (map[string]int64, error) {
	removed := make(map[string]int64)
	session := clock.SessionDay(0)
	days, err := clock.TradingDaysBack(session, 15)
	if err != nil {
		return nil, err
	}
	if len(days) != 15 {
		return nil, fmt.Errorf("insufficient trading calendar for retention")
	}
	cutoff := clock.Now().In(clock.Location).AddDate(0, 0, -29).Format(resolve.DateLayout)
	err = dao.Transaction(func(tx *gorm.DB) error {
		for _, kind := range []string{FundFlowBoardIndustry, FundFlowBoardConcept} {
			table, _ := capability.FundFlowSnapshotTable(kind)
			if !tx.Migrator().HasTable(table) {
				continue
			}
			if !tx.Migrator().HasTable(&marketmodels.FundFlowDaily{}) {
				if err := tx.AutoMigrate(&marketmodels.FundFlowDaily{}); err != nil {
					return err
				}
			}
			if _, err := rollupFundFlowDailyWithDB(tx, kind, clock); err != nil {
				return err
			}
			fundCutoff, err := fundFlowRetentionCutoff(tx, table, clock, 1)
			if err != nil {
				return err
			}
			res := tx.Table(table).Where("snap_time < ?", fundCutoff).Delete(map[string]any{})
			if res.Error != nil {
				return res.Error
			}
			removed[table] = res.RowsAffected
		}
		// Only a known closed session authorizes deletion; an uncached day is retained.
		for _, entry := range []struct{ table, date string }{
			{"fund_flow_daily", "trade_date"}, {"stock_change_history", "change_date"},
		} {
			if !tx.Migrator().HasTable(entry.table) {
				continue
			}
			var dates []string
			if err := tx.Table(entry.table).Distinct(entry.date).Pluck(entry.date, &dates).Error; err != nil {
				return err
			}
			for _, date := range dates {
				if trading, known := clock.IsTradingDay(date); known && !trading {
					res := tx.Table(entry.table).Where(entry.date+" = ?", date).Delete(map[string]any{})
					if res.Error != nil {
						return res.Error
					}
					removed[entry.table+".non_trading"] += res.RowsAffected
				}
			}
		}
		if tx.Migrator().HasTable(&models.StockChangeHistory{}) {
			res := tx.Where("change_date < ?", days[14]).Delete(&models.StockChangeHistory{})
			if res.Error != nil {
				return res.Error
			}
			removed["stock_change_history"] = res.RowsAffected
		}
		if tx.Migrator().HasTable("resolve_records") {
			res := tx.Exec("DELETE FROM resolve_records WHERE dataset IN ('minute.day','quotes.market') AND date < ?", cutoff)
			if res.Error != nil {
				return res.Error
			}
			removed["minute.day/quotes.market"] = res.RowsAffected
			res = tx.Exec(`DELETE FROM resolve_records AS old WHERE dataset='raw.tdx.gbbq' AND date <
				(SELECT MAX(date) FROM resolve_records AS latest WHERE latest.dataset=old.dataset AND latest.subject=old.subject AND latest.params=old.params AND latest.finalized=1)`)
			if res.Error != nil {
				return res.Error
			}
			removed["raw.tdx.gbbq"] = res.RowsAffected
			res = tx.Exec("DELETE FROM resolve_records WHERE dataset = ?", "raw.state_engine.report")
			if res.Error != nil {
				return res.Error
			}
			removed["raw.state_engine.report"] = res.RowsAffected
		}
		return nil
	})
	return removed, err
}
