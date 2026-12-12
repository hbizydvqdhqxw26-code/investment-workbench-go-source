package data

import (
	"database/sql"
	"fmt"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"gorm.io/gorm"
)

const (
	cleanupRename           = "rename"
	cleanupMerge            = "merge_delete"
	cleanupReplaceDeleted   = "replace_soft_deleted_target"
	cleanupReplacedByActive = "replaced_by_active_alias"
	cleanupDropDeleted      = "drop_soft_deleted_duplicate"
	cleanupDeleteDuplicate  = "delete_duplicate"
	cleanupSkipped          = "skipped"
	cleanupUnrecognized     = "unrecognized"
)

// WatchlistCleanupReport describes the plan and whether it committed.
type WatchlistCleanupReport struct {
	Mode            string                           `json:"mode"`
	Executed        bool                             `json:"executed"`
	DBPath          string                           `json:"db_path"`
	Summary         WatchlistCleanupSummary          `json:"summary"`
	FollowedActions []WatchlistCleanupFollowedAction `json:"followed_actions"`
	GroupActions    []WatchlistCleanupGroupAction    `json:"group_actions"`
}

type WatchlistCleanupSummary struct {
	FollowedTotal        int `json:"followed_total"`
	FollowedRename       int `json:"followed_rename"`
	FollowedMergeDelete  int `json:"followed_merge_delete"`
	FollowedSkipped      int `json:"followed_skipped"`
	FollowedUnrecognized int `json:"followed_unrecognized"`
	FollowedConflicts    int `json:"followed_conflicts"`
	GroupTotal           int `json:"group_total"`
	GroupRename          int `json:"group_rename"`
	GroupDeleteDuplicate int `json:"group_delete_duplicate"`
	GroupSkipped         int `json:"group_skipped"`
	GroupUnrecognized    int `json:"group_unrecognized"`
}

type WatchlistCleanupFollowedAction struct {
	Table             string              `json:"table"`
	RowID             int64               `json:"rowid"`
	FromCode          string              `json:"from_code"`
	ToCode            string              `json:"to_code"`
	Action            string              `json:"action"`
	MergeRule         string              `json:"merge_rule,omitempty"`
	ReplacedByRowID   int64               `json:"replaced_by_rowid,omitempty"`
	Before            followedCleanupRow  `json:"before"`
	DestinationBefore *followedCleanupRow `json:"destination_before,omitempty"`
	After             *followedCleanupRow `json:"after"`
	Conflict          bool                `json:"conflict"`
}

type WatchlistCleanupGroupAction struct {
	Table    string           `json:"table"`
	ID       int64            `json:"id"`
	GroupID  int              `json:"group_id"`
	FromCode string           `json:"from_code"`
	ToCode   string           `json:"to_code"`
	Action   string           `json:"action"`
	Before   groupCleanupRow  `json:"before"`
	After    *groupCleanupRow `json:"after"`
	Conflict bool             `json:"conflict"`
}

type followedCleanupRow struct {
	RowID              int64    `json:"rowid" gorm:"column:rowid"`
	StockCode          string   `json:"stock_code"`
	Name               string   `json:"name"`
	CostPrice          *float64 `json:"cost_price"`
	Volume             *int64   `json:"volume"`
	AlarmPrice         *float64 `json:"alarm_price"`
	AlarmChangePercent *float64 `json:"alarm_change_percent"`
	EntryPrice         *float64 `json:"entry_price"`
	TakeProfitPrice    *float64 `json:"take_profit_price"`
	StopLossPrice      *float64 `json:"stop_loss_price"`
	IsDel              *int     `json:"is_del"`
}

func (r followedCleanupRow) isActive() bool {
	return r.IsDel != nil && *r.IsDel == 0
}

func (r followedCleanupRow) isSoftDeleted() bool {
	return r.IsDel != nil && *r.IsDel != 0
}

func (r followedCleanupRow) isUnknownDel() bool {
	return r.IsDel == nil
}

type groupCleanupRow struct {
	ID        int64   `json:"id"`
	StockCode string  `json:"stock_code"`
	GroupID   int     `json:"group_id"`
	DeletedAt *string `json:"deleted_at"`
}

// PlanWatchlistCleanup reads both tables in one snapshot and makes no changes.
func PlanWatchlistCleanup(dao *gorm.DB) (WatchlistCleanupReport, error) {
	var report WatchlistCleanupReport
	err := dao.Transaction(func(tx *gorm.DB) error {
		var err error
		report, err = planWatchlistCleanup(tx)
		return err
	}, &sql.TxOptions{ReadOnly: true})
	return report, err
}

// ExecuteWatchlistCleanup plans and applies both tables in the same transaction.
func ExecuteWatchlistCleanup(dao *gorm.DB) (WatchlistCleanupReport, error) {
	var report WatchlistCleanupReport
	err := dao.Transaction(func(tx *gorm.DB) error {
		var err error
		report, err = planWatchlistCleanup(tx)
		if err != nil {
			return err
		}
		return applyWatchlistCleanup(tx, report)
	})
	if err != nil {
		return WatchlistCleanupReport{}, err
	}
	report.Mode, report.Executed = "execute", true
	return report, nil
}

func planWatchlistCleanup(tx *gorm.DB) (WatchlistCleanupReport, error) {
	var followed []followedCleanupRow
	if err := tx.Raw(`SELECT rowid, stock_code, name, cost_price, volume, alarm_price, alarm_change_percent,
		entry_price, take_profit_price, stop_loss_price, is_del FROM followed_stock ORDER BY rowid ASC`).Scan(&followed).Error; err != nil {
		return WatchlistCleanupReport{}, fmt.Errorf("read followed_stock: %w", err)
	}
	var groups []groupCleanupRow
	if err := tx.Raw("SELECT id, stock_code, group_id, deleted_at FROM group_stock_info ORDER BY id ASC").Scan(&groups).Error; err != nil {
		return WatchlistCleanupReport{}, fmt.Errorf("read group_stock_info: %w", err)
	}
	report := WatchlistCleanupReport{Mode: "dry_run"}
	report.FollowedActions = planFollowedCleanup(followed, &report.Summary)
	report.GroupActions = planGroupCleanup(groups, &report.Summary)
	return report, nil
}

func planFollowedCleanup(rows []followedCleanupRow, summary *WatchlistCleanupSummary) []WatchlistCleanupFollowedAction {
	actions := make([]WatchlistCleanupFollowedAction, len(rows))
	owners := make(map[string]*followedCleanupRow, len(rows))
	ownerIdx := make(map[string]int, len(rows))
	summary.FollowedTotal = len(rows)
	// Seed known canonical rows before processing aliases, excluding rows with NULL is_del.
	for i := range rows {
		src := &rows[i]
		target, recognized := contract.NormalizeQuoteCode(src.StockCode)
		action := WatchlistCleanupFollowedAction{
			Table: "followed_stock", RowID: src.RowID, FromCode: src.StockCode, ToCode: target,
			Before: *src, After: src,
		}
		switch {
		case !recognized:
			action.Action = cleanupUnrecognized
			summary.FollowedUnrecognized++
		case src.isUnknownDel():
			action.Action = cleanupSkipped
			summary.FollowedSkipped++
		case target == src.StockCode:
			action.Action = cleanupSkipped
			summary.FollowedSkipped++
			if dst := owners[target]; dst == nil || (dst.isSoftDeleted() && src.isActive()) {
				owners[target] = src
				ownerIdx[target] = i
			}
		}
		actions[i] = action
	}

	for i := range actions {
		action := &actions[i]
		if action.Action != "" {
			continue
		}
		src := action.Before
		target := action.ToCode
		dst := owners[target]
		action.DestinationBefore = dst

		switch {
		case dst == nil:
			src.StockCode = target
			action.Action, action.After = cleanupRename, &src
			owners[target] = &src
			ownerIdx[target] = i
			summary.FollowedRename++
		case src.isSoftDeleted():
			action.Action, action.After = cleanupDropDeleted, dst
			summary.FollowedMergeDelete++
		case dst.isSoftDeleted():
			src.StockCode = target
			action.Action, action.After = cleanupReplaceDeleted, &src
			if prevIdx, hasOwner := ownerIdx[target]; hasOwner {
				orig := actions[prevIdx].Before
				action.DestinationBefore = &orig
				switch actions[prevIdx].Action {
				case cleanupSkipped:
					summary.FollowedSkipped--
				case cleanupRename:
					summary.FollowedRename--
				}
				actions[prevIdx].Action = cleanupReplacedByActive
				actions[prevIdx].After = nil
				actions[prevIdx].ReplacedByRowID = src.RowID
				summary.FollowedMergeDelete++
			}
			owners[target] = &src
			ownerIdx[target] = i
			summary.FollowedRename++
		default:
			merged := mergeFollowedCleanup(*dst, src)
			action.Action, action.After = cleanupMerge, &merged
			action.MergeRule = "fill_zero_only"
			action.Conflict = watchlistValueConflict(dst.CostPrice, src.CostPrice) || watchlistValueConflict(dst.Volume, src.Volume)
			if action.Conflict {
				action.MergeRule = "keep_dst_conflict_recorded"
				summary.FollowedConflicts++
			}
			owners[target] = &merged
			summary.FollowedMergeDelete++
		}
	}
	return actions
}

func mergeFollowedCleanup(dst, src followedCleanupRow) followedCleanupRow {
	dst.CostPrice = fillWatchlistZero(dst.CostPrice, src.CostPrice)
	dst.Volume = fillWatchlistZero(dst.Volume, src.Volume)
	dst.AlarmPrice = fillWatchlistZero(dst.AlarmPrice, src.AlarmPrice)
	dst.AlarmChangePercent = fillWatchlistSignedZero(dst.AlarmChangePercent, src.AlarmChangePercent)
	dst.EntryPrice = fillWatchlistZero(dst.EntryPrice, src.EntryPrice)
	dst.TakeProfitPrice = fillWatchlistZero(dst.TakeProfitPrice, src.TakeProfitPrice)
	dst.StopLossPrice = fillWatchlistZero(dst.StopLossPrice, src.StopLossPrice)
	return dst
}

func fillWatchlistZero[T float64 | int64](dst, src *T) *T {
	if (dst == nil || *dst == 0) && src != nil && *src > 0 {
		return src
	}
	return dst
}

func fillWatchlistSignedZero(dst, src *float64) *float64 {
	if (dst == nil || *dst == 0) && src != nil && *src != 0 {
		return src
	}
	return dst
}

func watchlistValueConflict[T float64 | int64](dst, src *T) bool {
	return dst != nil && src != nil && *dst != 0 && *src != 0 && *dst != *src
}

func planGroupCleanup(rows []groupCleanupRow, summary *WatchlistCleanupSummary) []WatchlistCleanupGroupAction {
	type groupKey struct {
		groupID int
		code    string
	}
	actions := make([]WatchlistCleanupGroupAction, len(rows))
	owners := make(map[groupKey]*groupCleanupRow, len(rows))
	summary.GroupTotal = len(rows)
	for i := range rows {
		src := &rows[i]
		target, recognized := contract.NormalizeQuoteCode(src.StockCode)
		action := WatchlistCleanupGroupAction{
			Table: "group_stock_info", ID: src.ID, GroupID: src.GroupID, FromCode: src.StockCode, ToCode: target,
			Before: *src, After: src,
		}
		switch {
		case !recognized:
			action.Action = cleanupUnrecognized
			summary.GroupUnrecognized++
		case target == src.StockCode:
			action.Action = cleanupSkipped
			summary.GroupSkipped++
			key := groupKey{src.GroupID, target}
			if dst := owners[key]; dst == nil || (dst.DeletedAt != nil && src.DeletedAt == nil) {
				owners[key] = src
			}
		}
		actions[i] = action
	}
	for i := range actions {
		action := &actions[i]
		if action.Action != "" {
			continue
		}
		src := action.Before
		key := groupKey{src.GroupID, action.ToCode}
		dst := owners[key]

		switch {
		case dst != nil && src.DeletedAt != nil:
			action.Action, action.After = cleanupDropDeleted, dst
			summary.GroupDeleteDuplicate++
		case dst != nil && dst.DeletedAt == nil:
			action.Action, action.After = cleanupDeleteDuplicate, dst
			summary.GroupDeleteDuplicate++
		default:
			src.StockCode = action.ToCode
			action.Action, action.After = cleanupRename, &src
			owners[key] = &src
			summary.GroupRename++
		}
	}
	return actions
}

func applyWatchlistCleanup(tx *gorm.DB, report WatchlistCleanupReport) error {
	for _, action := range report.FollowedActions {
		switch action.Action {
		case cleanupReplaceDeleted:
			if err := execWatchlistCleanupRow(tx, "DELETE FROM followed_stock WHERE rowid = ?", action.DestinationBefore.RowID); err != nil {
				return err
			}
			fallthrough
		case cleanupRename:
			if err := execWatchlistCleanupRow(tx, "UPDATE followed_stock SET stock_code = ? WHERE rowid = ?", action.ToCode, action.RowID); err != nil {
				return err
			}
		case cleanupMerge:
			dst := action.After
			if followedMergeFieldsChanged(*action.DestinationBefore, *dst) {
				if err := execWatchlistCleanupRow(tx, `UPDATE followed_stock SET
					cost_price = ?, volume = ?, alarm_price = ?, alarm_change_percent = ?, entry_price = ?,
					take_profit_price = ?, stop_loss_price = ? WHERE rowid = ?`,
					dst.CostPrice, dst.Volume, dst.AlarmPrice, dst.AlarmChangePercent, dst.EntryPrice,
					dst.TakeProfitPrice, dst.StopLossPrice, dst.RowID); err != nil {
					return err
				}
			}
			fallthrough
		case cleanupDropDeleted:
			if err := execWatchlistCleanupRow(tx, "DELETE FROM followed_stock WHERE rowid = ?", action.RowID); err != nil {
				return err
			}
		}
	}
	for _, action := range report.GroupActions {
		switch action.Action {
		case cleanupRename:
			if err := execWatchlistCleanupRow(tx, "UPDATE group_stock_info SET stock_code = ? WHERE id = ?", action.ToCode, action.ID); err != nil {
				return err
			}
		case cleanupDeleteDuplicate, cleanupDropDeleted:
			if err := execWatchlistCleanupRow(tx, "DELETE FROM group_stock_info WHERE id = ?", action.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func followedMergeFieldsChanged(before, after followedCleanupRow) bool {
	return watchlistPtrChanged(before.CostPrice, after.CostPrice) ||
		watchlistPtrChanged(before.Volume, after.Volume) ||
		watchlistPtrChanged(before.AlarmPrice, after.AlarmPrice) ||
		watchlistPtrChanged(before.AlarmChangePercent, after.AlarmChangePercent) ||
		watchlistPtrChanged(before.EntryPrice, after.EntryPrice) ||
		watchlistPtrChanged(before.TakeProfitPrice, after.TakeProfitPrice) ||
		watchlistPtrChanged(before.StopLossPrice, after.StopLossPrice)
}

func watchlistPtrChanged[T comparable](a, b *T) bool {
	if (a == nil) != (b == nil) {
		return true
	}
	return a != nil && *a != *b
}

// Each cleanup mutation targets one row, identified by its final SQL argument.
func execWatchlistCleanupRow(tx *gorm.DB, query string, args ...any) error {
	res := tx.Exec(query, args...)
	if res.Error != nil {
		return fmt.Errorf("%s (row %v): %w", query, args[len(args)-1], res.Error)
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("%s (row %v): affected %d rows, want 1", query, args[len(args)-1], res.RowsAffected)
	}
	return nil
}
