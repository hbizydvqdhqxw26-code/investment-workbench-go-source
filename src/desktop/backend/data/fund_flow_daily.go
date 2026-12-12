package data

import (
	"context"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"

	"gorm.io/gorm"
)

// 板块/概念资金的日度留存。
//
// 盘中每 300 秒一次的快照保留 1 交易日，但日度序列长期保留，
// 研究框架里的主线、条件分布都要用。所以清理之前先把每个交易日每个板块的最后一次快照
// 写进 fund_flow_daily；汇总失败就不清理，保证盘中数据在留下日度值之前不会被删。

const (
	FundFlowBoardIndustry = capability.FundFlowBoardIndustry
	FundFlowBoardConcept  = capability.FundFlowBoardConcept
)

var (
	// 连续竞价开始之前的快照是上一交易日的累计值（启动时会无条件采一次），不能算进当天。
	fundFlowDayOpen = sessionClock(market.MinuteContinuousOpen)
	// 采集时刻在下午收盘之后，才把这一天的值标为终值。
	fundFlowDayClose = sessionClock(market.MinuteAfternoonClose)
)

// sessionClock 把交易日历的分钟常量写成 HH:MM:SS，用来与 snap_time 按字符串比较。
func sessionClock(minutes int) string {
	return fmt.Sprintf("%02d:%02d:00", minutes/60, minutes%60)
}

// RollupFundFlowDaily 把盘中快照表里所有交易日汇总进 fund_flow_daily，返回写入或更新的行数。
// 可重复执行：已有的日度行只会被更晚的快照覆盖。非交易日（周末、节假日启动时采到的快照）跳过。
func RollupFundFlowDaily(boardType string) (int64, error) {
	return rollupFundFlowDailyWithDB(db.Dao, boardType, resolve.SystemClock())
}

func rollupFundFlowDailyWithDB(dao *gorm.DB, boardType string, clock resolve.Clock) (int64, error) {
	table, err := capability.FundFlowSnapshotTable(boardType)
	if err != nil {
		return 0, err
	}
	if dao == nil {
		return 0, fmt.Errorf("资金数据库未打开")
	}
	var bounds struct {
		First string
		Last  string
	}
	if err := dao.Raw(fmt.Sprintf("SELECT MIN(snap_time) AS first, MAX(snap_time) AS last FROM %s", table)).
		Scan(&bounds).Error; err != nil {
		return 0, fmt.Errorf("读取 %s 日期范围：%w", table, err)
	}
	if bounds.First == "" || bounds.Last == "" {
		return 0, nil
	}
	first, err := time.ParseInLocation(time.DateOnly, bounds.First[:min(10, len(bounds.First))], TradingLocation)
	if err != nil {
		return 0, fmt.Errorf("%s 的快照时间无法解析：%q", table, bounds.First)
	}
	last, err := time.ParseInLocation(time.DateOnly, bounds.Last[:min(10, len(bounds.Last))], TradingLocation)
	if err != nil {
		return 0, fmt.Errorf("%s 的快照时间无法解析：%q", table, bounds.Last)
	}

	// 每个交易日取各板块连续竞价开始后的最后一次快照，经 capability 的同一个写入实现落日度值。
	lastSnaps := fmt.Sprintf(`SELECT t.code, t.name, t.net_inflow, t.snap_time
FROM %[1]s t
JOIN (SELECT code, MAX(snap_time) AS last_snap FROM %[1]s
      WHERE snap_time >= ? AND snap_time <= ? GROUP BY code) l
  ON t.code = l.code AND t.snap_time = l.last_snap`, table)

	var total int64
	now := clock.Now()
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		trading, known := clock.Calendar.IsTradingDay(day)
		if !known {
			return total, fmt.Errorf("资金日度汇总交易日历不可用：%s", day.Format(time.DateOnly))
		}
		if !trading {
			continue
		}
		date := day.Format(time.DateOnly)
		var snaps []struct {
			Code, Name string
			NetInflow  int64
			SnapTime   string
		}
		if err := dao.Raw(lastSnaps, date+" "+fundFlowDayOpen, date+" 23:59:59").Scan(&snaps).Error; err != nil {
			return total, fmt.Errorf("读取 %s %s 的末次快照：%w", table, date, err)
		}
		rows := make([]capability.FundFlowDailyRow, len(snaps))
		for i, snap := range snaps {
			rows[i] = capability.FundFlowDailyRow{BoardType: boardType, Code: snap.Code, Name: snap.Name, TradeDate: date,
				NetInflow: snap.NetInflow, SnapTime: snap.SnapTime, Complete: snap.SnapTime >= date+" "+fundFlowDayClose}
		}
		n, err := capability.SaveFundFlowDaily(context.Background(), dao.Statement.ConnPool, rows, now)
		total += n
		if err != nil {
			return total, fmt.Errorf("汇总 %s %s 的日度资金：%w", table, date, err)
		}
	}
	return total, nil
}

// fundFlowRetentionCutoff 以该表连续竞价快照的到达为换日依据；盘前采样不能挤掉昨日分时。
func fundFlowRetentionCutoff(tx *gorm.DB, table string, clock resolve.Clock, days int) (string, error) {
	if days <= 0 {
		days = 1
	}
	anchor := clock.SessionDay(0)
	var arrived int64
	if err := tx.Table(table).Where("snap_time >= ?", anchor+" "+fundFlowDayOpen).Count(&arrived).Error; err != nil {
		return "", err
	}
	if arrived == 0 {
		prev, err := clock.PrevTradingDay(anchor)
		if err != nil {
			return "", err
		}
		anchor = prev
	}
	keep, err := clock.TradingDaysBack(anchor, days)
	if err != nil {
		return "", err
	}
	if len(keep) != days {
		return "", fmt.Errorf("insufficient trading calendar for fund flow retention")
	}
	return keep[len(keep)-1] + " 00:00:00", nil
}

// cleanFundFlowSnapshots 先汇总日度值，成功后按数据到达锚点保留 days 个交易日的盘中快照。
func cleanFundFlowSnapshots(boardType string, days int) int64 {
	return cleanFundFlowSnapshotsWithClock(boardType, days, resolve.SystemClock())
}

func cleanFundFlowSnapshotsWithClock(boardType string, days int, clock resolve.Clock) int64 {
	table, err := capability.FundFlowSnapshotTable(boardType)
	if err != nil {
		logger.SugaredLogger.Errorf("资金快照清理：%v", err)
		return 0
	}
	if db.Dao == nil {
		return 0
	}
	rolled, err := rollupFundFlowDailyWithDB(db.Dao, boardType, clock)
	if err != nil {
		logger.SugaredLogger.Errorf("%s 日度汇总失败，本次不清理盘中快照：%v", table, err)
		return 0
	}
	cutoff, err := fundFlowRetentionCutoff(db.Dao, table, clock, days)
	if err != nil {
		return 0
	}
	deleted := deleteOldRowsInBatches(table, "snap_time", cutoff)
	if logger.SugaredLogger != nil {
		logger.SugaredLogger.Infof("%s：日度汇总 %d 行；删除 %s 之前的盘中快照 %d 行", table, rolled, cutoff, deleted)
	}
	return deleted
}

// ShouldCatchUpFundFlowDaily 当前是否为交易日收盘之后，需要启动补采与汇总当日收盘终值。
func ShouldCatchUpFundFlowDaily(clock resolve.Clock) bool {
	return clock.PhaseAt(0) == resolve.PhaseClosed
}

// RunFundFlowDailyRollup 先按行业、概念分别采集一次收盘观测，再各自汇总进 fund_flow_daily。
// 定时任务与盘后重启补跑共用交易日收盘门控（工作日法定休市不触发）；两类互不阻塞。
func RunFundFlowDailyRollup() {
	collectAndRollupFundFlowDaily(resolve.SystemClock(), board.Funds, defaultBoardFundCollectLogger)
}

func collectAndRollupFundFlowDaily(clock resolve.Clock, read boardFundsReader, clog *boardFundCollectLogger) {
	if !ShouldCatchUpFundFlowDaily(clock) {
		return
	}
	if clog == nil {
		clog = defaultBoardFundCollectLogger
	}
	for _, kind := range []string{FundFlowBoardIndustry, FundFlowBoardConcept} {
		saved, err := collectBoardFunds(read, kind)
		clog.record(kind, saved, err)

		n, rerr := RollupFundFlowDaily(kind)
		if rerr != nil {
			if logger.SugaredLogger != nil {
				logger.SugaredLogger.Errorf("资金日度汇总 %s 失败：%v", kind, rerr)
			}
			continue
		}
		if logger.SugaredLogger != nil {
			logger.SugaredLogger.Infof("资金日度汇总 %s：%d 行", kind, n)
		}
	}
}
