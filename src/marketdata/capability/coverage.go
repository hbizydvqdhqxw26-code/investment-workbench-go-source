package capability

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type coverageState struct {
	MarketPositions *marketPositionCoverage    `json:"market_position_samples,omitempty"`
	PolicyNews      policyNewsCoverage         `json:"policy_news_archive"`
	FundFlow        fundFlowArchiveCoverage    `json:"fund_flow_history"`
	Futures         futuresArchiveCoverage     `json:"futures_history"`
	Bars            map[string]json.RawMessage `json:"historical_bars"`
	TDXDaily        []dailyArchiveCoverage     `json:"tdx_daily"`
	IndexDaily      []dailyArchiveCoverage     `json:"index_daily"`
	DailyQuery      map[string]any             `json:"daily_bars"`
	SnapshotQuery   map[string]any             `json:"historical_snapshot"`
	MarketState     map[string]string          `json:"market_state"`
	Pools           poolArchiveCoverage        `json:"pool_snapshot"`
	Anomalies       anomalyCoverage            `json:"anomaly_process"`
}

type poolArchiveCoverage struct {
	Status string            `json:"status"`
	Dates  []poolDayCoverage `json:"dates"`
}

type poolDayCoverage struct {
	Date               string                        `json:"date"`
	FetchedAt          *string                       `json:"fetched_at"`
	Status             string                        `json:"status"`
	Pools              map[string]poolSourceCoverage `json:"pools"`
	ObservedSecurities *int                          `json:"observed_securities"`
	Errors             map[string]string             `json:"errors,omitempty"`
}

type poolSourceCoverage struct {
	Status string `json:"status"`
	Rows   *int   `json:"rows"`
}

type anomalyCoverage struct {
	Status         string               `json:"status"`
	Dates          []anomalyDayCoverage `json:"dates"`
	Records        *int                 `json:"records"`
	InvalidRecords *int                 `json:"invalid_records"`
}

type anomalyDayCoverage struct {
	Date       string `json:"date"`
	Records    int    `json:"records"`
	Securities int    `json:"securities"`
}

// Coverage reads the same configured archive and event store as the detail tools.
func (s AnomalySource) Coverage(ctx context.Context) (Packet, error) {
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	ctx = resolve.WithOffline(ctx)
	p := Packet{
		Layer: "frozen", Projection: "data_coverage", Params: map[string]any{},
		Status: "ok", Errors: map[string]string{},
		Provider: text("pools.snapshot store + stock_change_history + fund_flow_daily + futures_position_daily + policy_news + TDX/index daily archives + TickFlow manifest"),
		Note:     text("四池覆盖指定稿库里最近 250 个交易日已入库的日子（不含在线现取），定稿可能晚于该日补采；异动覆盖指 SQLite 中可读取的封板、开板观察。market_state 仅提供最新行情。历史K线目录来自清单登记；冻结样本用 historical_bars 单券核实，常规个股和指数日线用 daily_bars。冻结历史快照的登记范围另见 historical_snapshot 的 coverage。"),
		Units: map[string]string{
			"rows": contract.UnitHouse, "observed_securities": contract.UnitHouse,
			"observed_trading_day_count": contract.UnitDay, "bars_requests": contract.UnitCall,
			"missing_response_entries": contract.UnitItem, "empty_response_entries": contract.UnitItem,
			"fund_flow_rows": contract.UnitRecord, "policy_news_rows": contract.UnitRecord, "complete_rows": contract.UnitRecord, "records": contract.UnitCall, "invalid_records": contract.UnitCall, "securities": contract.UnitHouse,
			"futures_rows": contract.UnitRecord,
		},
	}
	var pools poolArchiveCoverage
	var anomalies anomalyCoverage
	var fundFlow fundFlowArchiveCoverage
	var futures futuresArchiveCoverage
	var policyNews policyNewsCoverage
	var bars barsCoverage
	var tdxDaily, indexDaily []dailyArchiveCoverage
	var positions *marketPositionCoverage
	var poolErr, anomalyErr, flowErr, futuresErr, policyErr, dailyErr error
	var wg sync.WaitGroup
	wg.Go(func() { pools, poolErr = readPoolCoverage(ctx) })
	wg.Go(func() { anomalies, anomalyErr = readAnomalyCoverage(ctx, s.HistoryDB) })
	wg.Go(func() { fundFlow, flowErr = readFundFlowCoverage(ctx, s.HistoryDB) })
	wg.Go(func() { futures, futuresErr = readFuturesCoverage(ctx, s.HistoryDB) })
	wg.Go(func() { policyNews, policyErr = readPolicyNewsCoverage(ctx, s.HistoryDB) })
	wg.Go(func() { bars = readBarsCoverage(ctx) })
	wg.Go(func() { tdxDaily, indexDaily, dailyErr = readDailyArchiveCoverage(ctx, s.HistoryDB) })
	wg.Go(func() { positions = readMarketPositionCoverage(ctx) })
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	gaps := []string{}
	for _, period := range []string{"1d", "5m"} {
		if detail := bars.unreadable[period]; detail != "" {
			p.Errors["historical_bars."+period] = detail
			gaps = append(gaps, "历史 K 线清单读取失败："+period)
		}
	}
	if poolErr != nil {
		p.Errors["pool_snapshot"] = poolErr.Error()
		gaps = append(gaps, poolErr.Error())
	} else if pools.Status == "partial" {
		gaps = append(gaps, "部分归档日或池文件不可用，详见各日 errors。")
	}
	if anomalyErr != nil {
		p.Errors["anomaly_process"] = anomalyErr.Error()
		gaps = append(gaps, anomalyErr.Error())
	} else if anomalies.Status == "partial" {
		gaps = append(gaps, "异动库有无法按日期、时点或证券代码识别的记录，未纳入各日计数。")
	}
	if flowErr != nil {
		p.Errors["fund_flow_history"] = flowErr.Error()
		gaps = append(gaps, "资金流日度归档不可读。")
	} else if fundFlow.Status == "partial" {
		p.Errors["fund_flow_history"] = "资金归档含无效日期或缺少本地日历依据的记录，未纳入有效覆盖"
		gaps = append(gaps, p.Errors["fund_flow_history"])
	}
	if policyErr != nil {
		p.Errors["policy_news_archive"] = policyErr.Error()
		gaps = append(gaps, "政策新闻归档不可读。")
	}
	if futuresErr != nil {
		p.Errors[futuresHistoryTool] = futuresErr.Error()
		gaps = append(gaps, "期指日归档不可读。")
	}
	if dailyErr != nil {
		p.Errors[dailyBarsTool] = dailyErr.Error()
		gaps = append(gaps, "部分通达信或指数日线覆盖不可读。")
	}
	switch {
	case len(gaps) > 0:
		p.Status = "partial"
	case pools.Status == "empty" && anomalies.Status == "empty" && !bars.registered && len(tdxDaily) == 0 && len(indexDaily) == 0 && fundFlow.Status != "ok" && policyNews.Status != "ok" && futures.Status != "ok":
		p.Status = "empty"
	}
	p.Data = &Result{
		CurrentState: coverageState{
			MarketPositions: positions,
			MarketState:     map[string]string{"mode": "latest_only", "historical_dates": "unsupported", "availability": "not_checked"},
			Pools:           pools, Anomalies: anomalies, Bars: bars.periods, FundFlow: fundFlow, PolicyNews: policyNews, Futures: futures,
			TDXDaily: tdxDaily, IndexDaily: indexDaily,
			DailyQuery:    map[string]any{"tool": dailyBarsTool, "args": map[string]any{"code": "sh000001", "limit": 60}},
			SnapshotQuery: map[string]any{"tool": "historical_snapshot", "args": map[string]string{"action": "coverage"}},
		},
		Evidence: map[string]string{
			"daily_bars":          "本地日线覆盖是各归档来源的首尾和样本数，同日可重叠。具体标的或区间请用 daily_bars 核实。",
			"fund_flow_history":   "覆盖只统计本机归档实际留存的行。请按板块类型、代码及日期查询逐日缺口。",
			"futures_history":     "只统计已归档合约和实际日期首尾。通过 futures_history 按确切合约查询，不表示连续主力或已完整覆盖。",
			"policy_news_archive": "只统计本机已归档新闻条目，正文与历史当时的信息集未知。",
			"historical_snapshot": "另用 historical_snapshot 的 coverage 查询已登记的冻结快照日期与时刻。",
			"pool_snapshot":       "已验证的归档清单和池文件，日期按清单交易日。",
			"anomaly_process":     "stock_change_history 中 change_type 为 4 或 16 的记录。零条表示库内无此类可用观察，市场过程仍未知。",
		},
		Gaps: gaps,
	}
	return p, nil
}

type barsCoverage struct {
	periods    map[string]json.RawMessage
	registered bool
	unreadable map[string]string
}

func readBarsCoverage(ctx context.Context) barsCoverage {
	result := barsCoverage{periods: make(map[string]json.RawMessage), unreadable: make(map[string]string)}
	link, configErr := readHistoricalLink()
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, period := range []string{"1d", "5m"} {
		wg.Go(func() {
			status, detail := "unconfigured", "对应周期未配置本地原料"
			root := link.barsRoot(period)
			switch {
			case errors.Is(configErr, fs.ErrNotExist):
				detail = "本地历史原料配置文件未登记"
			case configErr != nil:
				status, detail = "unreadable", configErr.Error()
			case root == "" || link.BarsReader == "":
			case !snapshotFileExists(link.BarsReader):
				status, detail = "unreadable", "已配置的历史 K 线读取脚本不可用"
			default:
				raw, err := link.runBarsReader(ctx, root, "--coverage", period)
				var directory struct {
					Updates struct {
						Entries []struct {
							Date   string
							Kind   string
							Status string
							Reason string
						}
					}
				}
				if err == nil && json.Unmarshal(raw, &directory) == nil {
					mu.Lock()
					defer mu.Unlock()
					for _, entry := range directory.Updates.Entries {
						if entry.Kind == "day" && entry.Status == "unreadable" {
							result.unreadable[period] = "有已发布日期的修订不可读取，详见 updates.entries"
							break
						}
					}
					result.periods[period] = raw
					result.registered = true
					return
				}
				status, detail = "unreadable", "无法从计划和清单取得有效目录"
				if err != nil {
					detail = err.Error()
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if status == "unreadable" {
				result.unreadable[period] = detail
			}
			raw, _ := json.Marshal(map[string]string{"status": status, "period": period, "source": "tickflow", "reason": detail})
			result.periods[period] = raw
		})
	}
	wg.Wait()
	return result
}

// poolStoredFn 四池定稿库盘点（只读，不发网络请求）。
var poolStoredFn = pools.StoredSnapshots

// poolCoverageWindow 盘点最近多少个交易日（与分位窗口一致）。
const poolCoverageWindow = 250

func readPoolCoverage(ctx context.Context) (poolArchiveCoverage, error) {
	dates, got, err := poolStoredFn(ctx, poolCoverageWindow)
	if err != nil {
		return poolArchiveCoverage{Status: "unavailable"}, fmt.Errorf("四池定稿库不可读：%w", err)
	}
	coverage := poolArchiveCoverage{Status: "ok", Dates: make([]poolDayCoverage, 0, len(got))}
	if len(got) == 0 {
		coverage.Status = "empty"
	}
	for _, day := range dates {
		snap, ok := got[day]
		if !ok {
			continue
		}
		entry := readPoolDayCoverage(day, snap)
		coverage.Dates = append(coverage.Dates, entry)
		if entry.Status == "partial" || entry.Status == "unavailable" {
			coverage.Status = "partial"
		}
	}
	return coverage, nil
}

func readPoolDayCoverage(day string, snap market.PoolSnapshot) poolDayCoverage {
	entry := poolDayCoverage{
		Date: day, FetchedAt: normalizedTime(snap.FetchedAt, ""),
		Status: "ok", Errors: snap.Errors, Pools: map[string]poolSourceCoverage{},
	}
	observed := map[string]bool{}
	available, records := 0, 0
	for _, part := range []struct {
		key  string
		rows []market.PoolStock
	}{
		{"zt", snap.ZT}, {"zb", snap.ZB}, {"dt", snap.DT}, {"yzt", snap.YZT},
	} {
		source := poolSourceCoverage{Status: "unavailable"}
		if part.rows != nil {
			available++
			n := len(part.rows)
			records += n
			source.Rows = &n
			source.Status = "ok"
			if n == 0 {
				source.Status = "empty"
			}
			for _, row := range part.rows {
				if code, ok := contract.NormalizeCode(row.Code); ok {
					observed[code] = true
				}
			}
		}
		entry.Pools[part.key] = source
	}
	if available > 0 {
		n := len(observed)
		entry.ObservedSecurities = &n
	}
	switch {
	case available == 0:
		entry.Status = "unavailable"
	case len(entry.Errors) > 0:
		entry.Status = "partial"
	case records == 0:
		entry.Status = "empty"
	}
	return entry
}

func readAnomalyCoverage(ctx context.Context, path string) (anomalyCoverage, error) {
	if path == "" {
		return anomalyCoverage{Status: "unconfigured"}, fmt.Errorf("未配置异动 SQLite 路径")
	}
	db, err := openArchiveSQLite(path)
	if err != nil {
		return anomalyCoverage{Status: "unavailable"}, err
	}
	defer db.Close()
	coverage, err := queryAnomalyCoverage(ctx, db)
	if err != nil {
		return anomalyCoverage{Status: "unavailable"}, fmt.Errorf("读取 stock_change_history 覆盖：%w", err)
	}
	return coverage, nil
}

func queryAnomalyCoverage(ctx context.Context, db *sql.DB) (anomalyCoverage, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT change_date, change_time, stock_code
		FROM stock_change_history
		WHERE `+anomalyEventTypes+`
		ORDER BY change_date DESC`)
	if err != nil {
		return anomalyCoverage{}, err
	}
	defer rows.Close()

	dates := []anomalyDayCoverage{}
	var securities map[string]bool
	total, invalid := 0, 0
	for rows.Next() {
		var day, clock, rawCode sql.NullString
		if err := rows.Scan(&day, &clock, &rawCode); err != nil {
			return anomalyCoverage{}, err
		}
		if date, err := time.ParseInLocation(time.DateOnly, day.String, market.TradingLocation); err == nil {
			if verdict := market.LocalTradingDayAt(date); verdict.Known && !verdict.IsTrading {
				continue
			}
		}
		code, validCode := contract.NormalizeCode(rawCode.String)
		if !validCode || anomalyTime(day.String, clock.String) == nil {
			invalid++
			continue
		}
		if len(dates) == 0 || dates[len(dates)-1].Date != day.String {
			dates = append(dates, anomalyDayCoverage{Date: day.String})
			securities = map[string]bool{}
		}
		entry := &dates[len(dates)-1]
		entry.Records++
		securities[code] = true
		entry.Securities = len(securities)
		total++
	}
	if err := rows.Err(); err != nil {
		return anomalyCoverage{}, err
	}
	status := "ok"
	switch {
	case invalid > 0:
		status = "partial"
	case total == 0:
		status = "empty"
	}
	return anomalyCoverage{Status: status, Dates: dates, Records: &total, InvalidRecords: &invalid}, nil
}
