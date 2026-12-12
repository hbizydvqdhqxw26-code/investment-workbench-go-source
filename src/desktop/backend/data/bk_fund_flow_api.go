package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"

	"gorm.io/gorm"
)

// BKFundFlowApi 板块资金流向采集 API
type BKFundFlowApi struct{}

func NewBKFundFlowApi() *BKFundFlowApi {
	return &BKFundFlowApi{}
}

// FetchAndSave 留存统一资金观测的行业板块快照。
func (b *BKFundFlowApi) FetchAndSave() (int, error) {
	return collectBoardFunds(board.Funds, FundFlowBoardIndustry)
}

type boardFundsReader func(context.Context, string) resolve.Envelope[board.FundSnapshot]

type boardFundCollectState struct {
	failStreak int
	lastSig    string
}

type boardFundCollectLogger struct {
	mu     sync.Mutex
	states map[string]*boardFundCollectState
	warnf  func(string, ...any)
	infof  func(string, ...any)
}

const boardFundFailThrottleEvery = 5

var defaultBoardFundCollectLogger = &boardFundCollectLogger{
	states: map[string]*boardFundCollectState{},
}

func (l *boardFundCollectLogger) warn(format string, args ...any) {
	if l.warnf != nil {
		l.warnf(format, args...)
		return
	}
	if logger.SugaredLogger != nil {
		logger.SugaredLogger.Warnf(format, args...)
	}
}

func (l *boardFundCollectLogger) info(format string, args ...any) {
	if l.infof != nil {
		l.infof(format, args...)
		return
	}
	if logger.SugaredLogger != nil {
		logger.SugaredLogger.Infof(format, args...)
	}
}

func (l *boardFundCollectLogger) record(kind string, saved int, err error) {
	l.mu.Lock()
	if l.states == nil {
		l.states = map[string]*boardFundCollectState{}
	}
	st := l.states[kind]
	if st == nil {
		st = &boardFundCollectState{}
		l.states[kind] = st
	}
	if err == nil {
		prev := st.failStreak
		st.failStreak, st.lastSig = 0, ""
		l.mu.Unlock()
		if prev > 0 {
			l.info("板块资金采集 %s 已恢复（此前连续异常 %d 次，本次入库 %d 条）", kind, prev, saved)
		}
		return
	}
	sig := boardFundErrorSignature(err)
	changed := sig != st.lastSig
	st.failStreak++
	st.lastSig = sig
	streak := st.failStreak
	l.mu.Unlock()

	if streak == 1 || changed || streak%boardFundFailThrottleEvery == 0 {
		l.warn("板块资金采集 %s 异常（连续第 %d 次，本次入库 %d 条）：%v", kind, streak, saved, err)
	}
}

// boardFundError 带稳定节流签名（不含每次变化的 fetched_at/saved）和完整诊断文案。
type boardFundError struct {
	sig string
	msg string
}

func (e *boardFundError) Error() string { return e.msg }

func boardFundErrorSignature(err error) string {
	var bfe *boardFundError
	if errors.As(err, &bfe) && bfe.sig != "" {
		return bfe.sig
	}
	return err.Error()
}

// CollectBoardFundScheduled 执行一次定时板块/概念资金采集并带节流与恢复日志。
func CollectBoardFundScheduled(kind string) {
	var (
		saved int
		err   error
	)
	if kind == FundFlowBoardConcept {
		saved, err = NewConceptFundFlowApi().FetchAndSave()
	} else {
		saved, err = NewBKFundFlowApi().FetchAndSave()
	}
	defaultBoardFundCollectLogger.record(kind, saved, err)
}

func boardFundStableSig(kind, tag string, env resolve.Envelope[board.FundSnapshot]) string {
	var issueCodes []string
	for _, it := range env.Issues {
		if it.Code != "" {
			issueCodes = append(issueCodes, it.Code)
		}
	}
	var tried []string
	for _, a := range env.Tried {
		tried = append(tried, a.Provider+":"+a.Outcome)
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s", kind, tag, env.Status, strings.Join(issueCodes, ","), strings.Join(tried, ";"))
}

func newBoardFundError(kind, tag string, env resolve.Envelope[board.FundSnapshot], saved int, format string, args ...any) error {
	return &boardFundError{
		sig: boardFundStableSig(kind, tag, env),
		msg: fmt.Sprintf(format, args...) + "（" + formatBoardFundDiag(kind, env, saved) + "）",
	}
}

func formatBoardFundDiag(kind string, env resolve.Envelope[board.FundSnapshot], saved int) string {
	var issueCodes []string
	for _, it := range env.Issues {
		if it.Code != "" {
			issueCodes = append(issueCodes, it.Code)
		}
	}
	var tried []string
	for _, a := range env.Tried {
		item := a.Provider + ":" + a.Outcome
		if a.Detail != "" {
			item += "(" + a.Detail + ")"
		}
		tried = append(tried, item)
	}
	parts := []string{
		fmt.Sprintf("kind=%s", kind),
		fmt.Sprintf("date=%s", env.Key.Date),
		fmt.Sprintf("status=%s", env.Status),
		fmt.Sprintf("fetched_at=%s", env.FetchedAt),
		fmt.Sprintf("saved=%d", saved),
	}
	if len(issueCodes) > 0 {
		parts = append(parts, "issues=["+strings.Join(issueCodes, ",")+"]")
	}
	if len(tried) > 0 {
		parts = append(parts, "tried=["+strings.Join(tried, "; ")+"]")
	}
	return strings.Join(parts, " ")
}

func collectBoardFunds(read boardFundsReader, kind string) (int, error) {
	if db.Dao == nil {
		return 0, fmt.Errorf("资金采集数据库未打开")
	}
	return saveBoardFundObservation(kind, read(resolve.WithFresh(context.Background()), kind))
}

func saveBoardFundObservation(kind string, env resolve.Envelope[board.FundSnapshot]) (int, error) {
	obs, err := capability.ParseBoardFundObservation(env)
	var reject *capability.BoardFundObservationError
	if errors.As(err, &reject) {
		return 0, newBoardFundError(kind, reject.Tag, env, 0, "%s", reject.Msg)
	}
	if err != nil {
		return 0, err
	}
	if len(obs.Rows) == 0 {
		return 0, nil
	}
	table, err := capability.FundFlowSnapshotTable(kind)
	if err != nil {
		return 0, err
	}
	// 两个历史表的列一致，表名统一由 capability.FundFlowSnapshotTable 选取。
	rows := make([]models.BKFundFlow, 0, len(obs.Rows))
	for _, item := range obs.Rows {
		rows = append(rows, models.BKFundFlow{Code: item.Code, Name: item.Name, NetInflow: item.NetInflow, SnapTime: obs.SnapTime})
	}

	// 目录和采集可以命中同一次观测。用生产库的即时事务串行检查和写入同一批次。
	var saved int
	err = db.Dao.Transaction(func(tx *gorm.DB) error {
		var codes []string
		if err := tx.Table(table).Where("snap_time = ?", env.FetchedAt).Pluck("code", &codes).Error; err != nil {
			return err
		}
		existing := make(map[string]bool, len(codes))
		for _, code := range codes {
			existing[code] = true
		}
		pending := rows[:0]
		for _, row := range rows {
			if !existing[row.Code] {
				pending = append(pending, row)
				existing[row.Code] = true
			}
		}
		if len(pending) == 0 {
			return nil
		}
		if err := tx.Table(table).CreateInBatches(pending, 200).Error; err != nil {
			return err
		}
		saved = len(pending)
		return nil
	})
	if err != nil {
		logger.SugaredLogger.Errorf("板块资金快照 %s 写入失败（%s）：%v", kind, formatBoardFundDiag(kind, env, saved), err)
		return 0, err
	}
	if saved > 0 {
		logger.SugaredLogger.Infof("板块资金快照 %s：留存 %d 条于 %s", kind, saved, env.FetchedAt)
	}
	if len(rows) < len(env.Value.Rows) {
		return saved, newBoardFundError(kind, "partial_rows", env, saved, "板块资金观测部分缺失（%d/%d 条可留存）", len(rows), len(env.Value.Rows))
	}
	if env.Status == contract.StatusPartial {
		return saved, newBoardFundError(kind, "partial_env", env, saved, "板块资金观测不完整（返回 %d/%d 条）", len(env.Value.Rows), env.Value.Total)
	}
	return saved, nil
}

// fundFlowSnapDay 从 snap_time（YYYY-MM-DD HH:MM:SS）取日期段。
func fundFlowSnapDay(snap string) string {
	if len(snap) < len(time.DateOnly) {
		return ""
	}
	return snap[:len(time.DateOnly)]
}

// 盘中采集时段从连续竞价开始前一分钟算起，保留前端对开盘快照的容差。
// 窗口外的补采行不能充当当天的盘中数据。
var (
	fundFlowSessionFrom = minuteClock(minuteContinuousOpen - 1)
	fundFlowSessionTo   = minuteClock(minuteAfternoonClose)
)

// fundFlowSessionQuery 只保留盘中时段的 snap_time（substr(snap_time,12,5) 是 HH:MM）。
func fundFlowSessionQuery(q *gorm.DB) *gorm.DB {
	return q.Where("substr(snap_time, 12, 5) BETWEEN ? AND ?", fundFlowSessionFrom, fundFlowSessionTo)
}

// fundFlowLastSessionDay 表里最近一个"有盘中采集"的日期；空表或读失败返回 ""。
func fundFlowLastSessionDay(model any) string {
	if db.Dao == nil {
		return ""
	}
	var latest sql.NullString
	if err := fundFlowSessionQuery(db.Dao.Model(model).Select("MAX(snap_time)")).Scan(&latest).Error; err != nil || !latest.Valid {
		return ""
	}
	return fundFlowSnapDay(latest.String)
}

// fundFlowFallbackDay 请求的是上海今天、而今天还没有盘中采集时，回退到最近一个有盘中采集的交易日。
// 首次盘中采集前，或今天只有盘后补采行时，都走这条；
// 历史日期没有采集仍按空表返回，不拿别的日期冒充。
func fundFlowFallbackDay(requested string, model any) string {
	if requested != time.Now().In(TradingLocation).Format(time.DateOnly) {
		return ""
	}
	last := fundFlowLastSessionDay(model)
	if last == "" || last >= requested {
		return ""
	}
	return last
}

// GetBKFundFlowListByDate 按 SnapTime 的采集日期查询。源没有提供行情日期。
// 只取盘中时段；今天还没有盘中采集时回退到最近一个交易日（每个点自带 snap_time，调用方据此标实际日期）。
func (b *BKFundFlowApi) GetBKFundFlowListByDate(code, date string) ([]models.BKFundFlowPoint, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("资金历史数据库未打开")
	}
	load := func(day string) ([]models.BKFundFlowPoint, error) {
		points := []models.BKFundFlowPoint{}
		q := fundFlowSessionQuery(db.Dao.Model(&models.BKFundFlow{}).
			Select("snap_time, net_inflow").
			Where("code = ? AND snap_time LIKE ?", code, day+"%"))
		if err := q.Order("snap_time ASC").Find(&points).Error; err != nil {
			return nil, fmt.Errorf("读取板块资金历史：%w", err)
		}
		return points, nil
	}
	points, err := load(date)
	if err != nil || len(points) > 0 {
		return points, err
	}
	if day := fundFlowFallbackDay(date, &models.BKFundFlow{}); day != "" {
		return load(day)
	}
	return points, nil
}

// GetBKFundFlowTopListByDate 取指定采集日最近一次记录，包含净流入与净流出。
// 今天还没有采集时回退到最近一个交易日的最后一份（行内 snapTime 即实际采集时点）。
func (b *BKFundFlowApi) GetBKFundFlowTopListByDate(date string, topN int) ([]models.BKFundFlow, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("资金历史数据库未打开")
	}
	if topN <= 0 {
		topN = 20
	}
	load := func(dateFilter, dateParam string) ([]models.BKFundFlow, error) {
		latest := fundFlowSessionQuery(db.Dao.Model(&models.BKFundFlow{}).Select("MAX(snap_time)")).
			Where(dateFilter, dateParam)
		list := []models.BKFundFlow{}
		if err := db.Dao.Where("snap_time = (?)", latest).Order("net_inflow DESC").
			Limit(topN).Find(&list).Error; err != nil {
			return nil, fmt.Errorf("读取板块资金排名：%w", err)
		}
		return list, nil
	}
	list, err := load("snap_time LIKE ?", date+"%")
	if err != nil || len(list) > 0 || date != time.Now().In(TradingLocation).Format(time.DateOnly) {
		return list, err
	}
	return load("snap_time < ?", date)
}

// GetBKFundFlowRankListByDate 获取指定采集日最后一次采集的板块资金排名
// direction: "inflow" 净流入降序（流入榜，仅净流入>0）；"outflow" 净流入升序（流出榜，仅净流入<0）
func (b *BKFundFlowApi) GetBKFundFlowRankListByDate(date string, topN int, direction string) ([]models.BKFundFlow, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("资金历史数据库未打开")
	}
	if topN <= 0 {
		topN = 20
	}
	order, condition := "net_inflow DESC", "net_inflow > 0"
	if direction == "outflow" {
		order, condition = "net_inflow ASC", "net_inflow < 0"
	}
	latest := db.Dao.Model(&models.BKFundFlow{}).Select("MAX(snap_time)")
	if date != "" {
		latest = latest.Where("snap_time LIKE ?", date+"%")
	}
	list := []models.BKFundFlow{}
	if err := db.Dao.Where("snap_time = (?)", latest).Where(condition).
		Order(order).Limit(topN).Find(&list).Error; err != nil {
		return nil, fmt.Errorf("读取板块资金排名：%w", err)
	}
	return list, nil
}

// GetAllBKCodes 读取统一资金观测的行业板块目录。
func (b *BKFundFlowApi) GetAllBKCodes() []map[string]string {
	return boardFundCodes(board.Funds, FundFlowBoardIndustry)
}

func boardFundCodes(read boardFundsReader, kind string) []map[string]string {
	env := read(context.Background(), kind)
	results := make([]map[string]string, 0, len(env.Value.Rows))
	for _, item := range env.Value.Rows {
		results = append(results, map[string]string{"code": item.Code, "name": item.Name})
	}
	return results
}

// deleteOldRowsInBatches 分批删除大表的历史数据。
// 单条 DELETE 一次删掉上百万行会长时间持有写锁并产生超大 WAL，期间其他读写全部卡住；
// 这里限制每批行数，批间让出短暂间隔，把阻塞摊平。
// table/column 均为代码内常量，不涉及外部输入。
func deleteOldRowsInBatches(table, column, cutoff string) int64 {
	const batchSize = 20000
	var total int64
	for {
		res := db.Dao.Exec(fmt.Sprintf(
			"DELETE FROM %s WHERE id IN (SELECT id FROM %s WHERE %s < ? LIMIT %d)",
			table, table, column, batchSize), cutoff)
		if res.Error != nil {
			logger.SugaredLogger.Errorf("clean %s error: %v", table, res.Error)
			break
		}
		total += res.RowsAffected
		if res.RowsAffected == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return total
}

// CleanOldData 先把盘中快照汇总进日度表（fund_flow_daily，永久保留），
// 汇总成功后再删除 days 天前的盘中快照；汇总失败则不删。
func (b *BKFundFlowApi) CleanOldData(days int) int64 {
	return cleanFundFlowSnapshots(FundFlowBoardIndustry, days)
}
