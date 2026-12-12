package capability

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// 板块日资金流（fund_flow_daily）：每个交易日每个板块留一行主力净流入，取当天最后一次有效观测，
// 收盘后采到的标为终值。桌面由盘中快照表汇总，独立产品收盘后直接观测一次，两边经同一个写入实现。

// FundFlowDailyRow fund_flow_daily 的一行。
type FundFlowDailyRow struct {
	BoardType string
	Code      string
	Name      string
	TradeDate string
	NetInflow int64
	SnapTime  string
	Complete  bool
}

// ArchiveExec 是 *sql.DB、*sql.Tx 与 gorm 连接池共有的执行接口，供桌面在自己的事务里写入。
type ArchiveExec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// SaveFundFlowDaily 写入日度值：只有更晚的观测才覆盖已有行，重复执行不改动。返回写入或更新的行数。
func SaveFundFlowDaily(ctx context.Context, db ArchiveExec, rows []FundFlowDailyRow, now time.Time) (int64, error) {
	if db == nil {
		return 0, errors.New("归档库未打开")
	}
	updated := now.Format(time.RFC3339)
	var total int64
	for _, r := range rows {
		res, err := db.ExecContext(ctx, `INSERT INTO fund_flow_daily
			(board_type, code, name, trade_date, net_inflow, last_snap_time, complete, updated_at)
			VALUES (?,?,?,?,?,?,?,?)
			ON CONFLICT(board_type, code, trade_date) DO UPDATE SET
			 name = excluded.name, net_inflow = excluded.net_inflow, last_snap_time = excluded.last_snap_time,
			 complete = excluded.complete, updated_at = excluded.updated_at
			WHERE excluded.last_snap_time > fund_flow_daily.last_snap_time`,
			r.BoardType, r.Code, r.Name, r.TradeDate, r.NetInflow, r.SnapTime, r.Complete, updated)
		if err != nil {
			return total, fmt.Errorf("写入 %s %s %s 的日度资金：%w", r.BoardType, r.Code, r.TradeDate, err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// BoardFundValue 一次观测里一个板块的主力净流入（元）。
type BoardFundValue struct {
	Code      string
	Name      string
	NetInflow int64
}

// BoardFundObservation 板块资金一次观测中可留存的部分。
type BoardFundObservation struct {
	Date      string
	SnapTime  string
	PostClose bool
	Rows      []BoardFundValue
}

// BoardFundObservationError 观测不能留存的原因；Tag 供调用方按类别限流日志。
type BoardFundObservationError struct{ Tag, Msg string }

func (e *BoardFundObservationError) Error() string { return e.Msg }

// ParseBoardFundObservation 从 board.funds 的一次结果里挑出可留存的行：采集时刻必须属于请求交易日，
// 行情时点不属于该日的行剔除；收盘后的观测只收收盘后的行情时点，日度汇总据此标终值。
// 源确实为空时返回零行、不报错。
func ParseBoardFundObservation(env resolve.Envelope[board.FundSnapshot]) (BoardFundObservation, error) {
	obs := BoardFundObservation{Date: env.Key.Date, SnapTime: env.FetchedAt}
	switch env.Status {
	case contract.StatusEmpty:
		return obs, nil
	case contract.StatusOK, contract.StatusPartial:
	default:
		return obs, &BoardFundObservationError{"status", "板块资金采集未取得可写入的观测"}
	}
	if _, err := time.ParseInLocation(time.DateTime, env.FetchedAt, market.TradingLocation); err != nil ||
		market.SnapshotTradeDate(env.FetchedAt) != env.Key.Date {
		return obs, &BoardFundObservationError{"trade_day", "板块资金采集时刻不属于交易日 " + env.Key.Date}
	}
	obs.PostClose = market.SnapshotIsPostClose(env.FetchedAt)
	for _, item := range env.Value.Rows {
		if item.MainNet == nil {
			continue
		}
		if (item.AsOf != "" && market.SnapshotTradeDate(item.AsOf) != env.Key.Date) ||
			(obs.PostClose && (len(item.AsOf) != len(time.DateTime) || !market.SnapshotIsPostClose(item.AsOf))) {
			continue
		}
		obs.Rows = append(obs.Rows, BoardFundValue{Code: item.Code, Name: item.Name, NetInflow: int64(*item.MainNet)})
	}
	if len(obs.Rows) == 0 {
		return obs, &BoardFundObservationError{"no_valid_rows", "板块资金观测没有可留存的数值"}
	}
	return obs, nil
}

// FundFlowCollectResult 一次日资金留存，按板块类别分列。
type FundFlowCollectResult struct {
	Date     string            `json:"date"`
	Rows     map[string]int64  `json:"rows"`
	Complete map[string]bool   `json:"complete"`
	Errors   map[string]string `json:"errors"`
}

// CollectFundFlowDaily 行业、概念各观测一次板块资金，并把当天的值写进 fund_flow_daily。
// 收盘后采到的是终值；盘中运行写入的值不标终值，之后更晚的观测会覆盖。
func CollectFundFlowDaily(ctx context.Context, db *sql.DB, now time.Time) FundFlowCollectResult {
	result := FundFlowCollectResult{Rows: map[string]int64{}, Complete: map[string]bool{}, Errors: map[string]string{}}
	for _, kind := range []string{FundFlowBoardIndustry, FundFlowBoardConcept} {
		obs, err := ParseBoardFundObservation(board.Funds(resolve.WithFresh(ctx), kind))
		if err != nil {
			result.Errors[kind] = err.Error()
			continue
		}
		result.Date = obs.Date
		rows := make([]FundFlowDailyRow, len(obs.Rows))
		for i, v := range obs.Rows {
			rows[i] = FundFlowDailyRow{BoardType: kind, Code: v.Code, Name: v.Name, TradeDate: obs.Date,
				NetInflow: v.NetInflow, SnapTime: obs.SnapTime, Complete: obs.PostClose}
		}
		n, err := SaveFundFlowDaily(ctx, db, rows, now)
		if err != nil {
			result.Errors[kind] = err.Error()
			continue
		}
		result.Rows[kind] = n
		result.Complete[kind] = obs.PostClose && len(rows) > 0
	}
	return result
}
