package capability

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const fundFlowHistoryMaxDays = 366

type FundFlowHistoryInput struct {
	Kind      string `json:"kind" jsonschema:"industry or concept"`
	Code      string `json:"code" jsonschema:"Eastmoney board code, such as BK0475"`
	StartDate string `json:"start_date" jsonschema:"First Shanghai date YYYY-MM-DD inclusive"`
	EndDate   string `json:"end_date" jsonschema:"Last Shanghai date YYYY-MM-DD inclusive; at most 366 calendar days"`
	Before    string `json:"before,omitempty" jsonschema:"Exclusive date from params.window.continue_with.before"`
	PageDays  int    `json:"page_days,omitempty" jsonschema:"Calendar days per page, 1 to 366"`
}

type FundFlowHistoryDay struct {
	Date      string  `json:"date"`
	Name      string  `json:"name"`
	NetInflow int64   `json:"net_inflow"`
	Complete  bool    `json:"complete"`
	FetchedAt *string `json:"fetched_at"`
}

type fundFlowHistoryState struct {
	Code                 string   `json:"code"`
	Kind                 string   `json:"kind"`
	Rows                 int      `json:"rows"`
	CompleteDays         int      `json:"complete_days"`
	PartialDays          int      `json:"partial_days"`
	MissingDates         []string `json:"missing_dates"`
	CalendarUnknownDates []string `json:"calendar_unknown_dates"`
	InvalidDates         []string `json:"invalid_dates"`
}

const fundFlowProvider = "东方财富 / 本机日归档"

func (s AnomalySource) FundFlowHistory(ctx context.Context, in FundFlowHistoryInput) (Packet, error) {
	if resolve.Offline(ctx) {
		return s.readFundFlowHistory(ctx, in, false, market.LocalTradingDayAt)
	}
	return s.readFundFlowHistory(ctx, in, false, market.TradingDayAt)
}

// BoardFundFlowHistory also resolves an omitted kind for the board context view,
// whose intraday source may be empty while an unambiguous archive still exists.
func (s AnomalySource) BoardFundFlowHistory(ctx context.Context, in FundFlowHistoryInput) (Packet, error) {
	if resolve.Offline(ctx) {
		return s.readFundFlowHistory(ctx, in, true, market.LocalTradingDayAt)
	}
	return s.readFundFlowHistory(ctx, in, true, market.TradingDayAt)
}

func (s AnomalySource) readFundFlowHistory(ctx context.Context, in FundFlowHistoryInput, resolveKind bool, calendar func(time.Time) market.TradingDayVerdict) (Packet, error) {
	code, valid := contract.NormalizeBoardCode(in.Code)
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	window, windowErr := historyPage(in.StartDate, in.EndDate, in.Before, in.PageDays, fundFlowHistoryMaxDays, market.TradingLocation)
	p := Packet{
		Layer: "frozen", Provider: text(fundFlowProvider), Projection: "fund_flow_history", Status: "unavailable",
		Params: map[string]any{"code": code, "kind": kind, "start_date": in.StartDate, "end_date": in.EndDate},
		Errors: map[string]string{},
		Note:   text("净额是归档所用最后一次快照的当日累计。收盘后采集标记表示归档采用了收盘后的采集；源未给快照行情钟点。"),
		Units:  map[string]string{"net_inflow": contract.UnitYuan, "rows": contract.UnitRecord, "complete_days": contract.UnitDay, "partial_days": contract.UnitDay},
	}
	p.Params["window"] = window
	switch {
	case !valid:
		p.Errors["code"] = "需要东财板块代码，格式如 BK0475"
	case kind != "industry" && kind != "concept" && !(resolveKind && kind == ""):
		p.Errors["kind"] = "kind 须为 industry 或 concept"
	case windowErr != nil:
		p.Errors["date_range"] = windowErr.Error()
	}
	if len(p.Errors) != 0 {
		return p, nil
	}
	in.StartDate, in.EndDate = window.Page.StartDate, window.Page.EndDate
	start, _ := time.ParseInLocation(time.DateOnly, in.StartDate, market.TradingLocation)
	end, _ := time.ParseInLocation(time.DateOnly, in.EndDate, market.TradingLocation)
	db, err := openArchiveSQLite(s.HistoryDB)
	if err != nil {
		p.Errors["fund_flow_daily"] = err.Error()
		return p, nil
	}
	defer db.Close()

	query := "SELECT board_type, trade_date, name, net_inflow, last_snap_time, complete FROM fund_flow_daily WHERE code = ? AND trade_date BETWEEN ? AND ?"
	args := []any{code, in.StartDate, in.EndDate}
	if kind != "" {
		query += " AND board_type = ?"
		args = append(args, kind)
	} else {
		query += " AND board_type IN ('industry','concept')"
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY trade_date", args...)
	if err != nil {
		if ctx.Err() != nil {
			return Packet{}, ctx.Err()
		}
		p.Errors["fund_flow_daily"] = err.Error()
		return p, nil
	}
	defer rows.Close()
	daysByKind := make(map[string][]FundFlowHistoryDay)
	invalidDates := []string{}
	readRows := 0
	for rows.Next() {
		readRows++
		var d FundFlowHistoryDay
		var rowKind string
		var rawAt, name sql.NullString
		if err := rows.Scan(&rowKind, &d.Date, &name, &d.NetInflow, &rawAt, &d.Complete); err != nil {
			p.Errors["fund_flow_daily"] = err.Error()
			return p, nil
		}
		day, dateErr := time.ParseInLocation(time.DateOnly, d.Date, market.TradingLocation)
		if dateErr != nil {
			p.Errors["fund_flow_daily"] = "归档含无法识别的交易日期：" + d.Date
			return p, nil
		}
		verdict := calendar(day)
		if verdict.Known && !verdict.IsTrading {
			invalidDates = append(invalidDates, d.Date)
			continue
		}
		if !verdict.Known {
			p.Errors["calendar"] = "部分已有归档日期的交易日状态未知"
		}
		d.Name = name.String
		d.FetchedAt = normalizedTime(rawAt.String, d.Date)
		if d.FetchedAt == nil || len(*d.FetchedAt) != len(time.DateTime) || !strings.HasPrefix(*d.FetchedAt, d.Date+" ") {
			d.FetchedAt = nil
			p.Errors[d.Date] = fmt.Sprintf("未识别采集时点：%q", rawAt.String)
		}
		daysByKind[rowKind] = append(daysByKind[rowKind], d)
	}
	if err := rows.Err(); err != nil {
		if ctx.Err() != nil {
			return Packet{}, ctx.Err()
		}
		p.Errors["fund_flow_daily"] = err.Error()
		return p, nil
	}
	if kind == "" && len(daysByKind) > 1 {
		p.Errors["kind"] = "归档中同一代码存在多个板块类型，请指定 kind"
		return p, nil
	}
	for observedKind := range daysByKind {
		kind = observedKind
	}
	p.Params["kind"] = kind
	days := daysByKind[kind]
	if days == nil {
		days = []FundFlowHistoryDay{}
	}
	state := fundFlowHistoryState{
		Code: code, Kind: kind, Rows: len(days), MissingDates: []string{}, CalendarUnknownDates: []string{}, InvalidDates: invalidDates,
	}
	observed := make(map[string]bool, len(days))
	for _, row := range days {
		window.observe(row.Date)
		observed[row.Date] = true
		p.AsOf = text(row.Date)
		if row.FetchedAt != nil && (p.FetchedAt == nil || *row.FetchedAt > *p.FetchedAt) {
			p.FetchedAt = row.FetchedAt
		}
		if row.Complete {
			state.CompleteDays++
		} else {
			state.PartialDays++
		}
	}
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		if err := ctx.Err(); err != nil {
			return Packet{}, err
		}
		date := day.Format(time.DateOnly)
		if observed[date] {
			continue
		}
		verdict := calendar(day)
		switch {
		case !verdict.Known:
			state.CalendarUnknownDates = append(state.CalendarUnknownDates, date)
		case verdict.IsTrading:
			state.MissingDates = append(state.MissingDates, date)
		}
	}
	p.Status = "ok"
	gaps := []string{}
	if len(state.MissingDates) > 0 {
		p.Errors["missing_dates"] = "请求范围内有交易日没有该板块的资金流归档"
		gaps = append(gaps, p.Errors["missing_dates"])
	}
	if len(state.CalendarUnknownDates) > 0 {
		p.Errors["calendar"] = "部分无记录日期的交易日历状态未知"
		gaps = append(gaps, p.Errors["calendar"])
	}
	if state.PartialDays > 0 {
		p.Errors["complete"] = "部分日期仅留有盘中快照"
		gaps = append(gaps, p.Errors["complete"])
	}
	if len(invalidDates) > 0 {
		p.Errors["invalid_dates"] = "归档含已知非交易日记录，未纳入有效序列"
		gaps = append(gaps, p.Errors["invalid_dates"])
	}
	if len(days) == 0 && readRows > 0 && len(p.Errors) > 0 {
		p.Status = "unavailable"
		return p, nil
	}
	if len(days) == 0 {
		p.Status = "empty"
		gaps = append(gaps, "指定范围的本机归档没有匹配记录")
	} else if len(p.Errors) > 0 {
		p.Status = "partial"
	}
	window.Rows, window.MissingDates, window.CalendarUnknownDates = len(days), state.MissingDates, state.CalendarUnknownDates
	window.Complete = len(p.Errors) == 0 && window.coversRequest()
	p.Data = &Result{CurrentState: state, Process: days, Evidence: map[string]string{"table": "fund_flow_daily"}, Gaps: gaps}
	return p, nil
}

type fundFlowArchiveCoverage struct {
	Status                 string                 `json:"status"`
	Tool                   string                 `json:"tool"`
	Kinds                  []fundFlowKindCoverage `json:"kinds"`
	InvalidDates           []string               `json:"invalid_dates"`
	IgnoredNonTradingDates []string               `json:"ignored_non_trading_dates"`
	CalendarUnknownDates   []string               `json:"calendar_unknown_dates"`
	RequiredArgs           []string               `json:"required_args"`
}

type fundFlowKindCoverage struct {
	Kind                    string `json:"kind"`
	StartDate               string `json:"start_date"`
	EndDate                 string `json:"end_date"`
	Rows                    int    `json:"fund_flow_rows"`
	CompleteDaysRows        int    `json:"complete_rows"`
	ObservedTradingDayCount int    `json:"observed_trading_day_count"`
}

func readFundFlowCoverage(ctx context.Context, path string) (fundFlowArchiveCoverage, error) {
	result := fundFlowArchiveCoverage{
		Status: "unavailable", Tool: "fund_flow_history", Kinds: []fundFlowKindCoverage{},
		InvalidDates: []string{}, CalendarUnknownDates: []string{}, IgnoredNonTradingDates: []string{},
		RequiredArgs: []string{"kind", "code", "start_date", "end_date"},
	}
	if path == "" {
		result.Status = "unconfigured"
		return result, nil
	}
	db, err := openArchiveSQLite(path)
	if err != nil {
		return result, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT board_type, trade_date, COUNT(*),
		SUM(CASE WHEN complete = 1 THEN 1 ELSE 0 END)
		FROM fund_flow_daily WHERE board_type IN ('industry','concept')
		GROUP BY board_type, trade_date ORDER BY board_type, trade_date`)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	byKind := map[string]int{}
	invalid, unknown, nonTrading := map[string]bool{}, map[string]bool{}, map[string]bool{}
	verdicts := map[string]market.TradingDayVerdict{}
	for rows.Next() {
		var kindName, date string
		var count, complete int
		if err := rows.Scan(&kindName, &date, &count, &complete); err != nil {
			return result, err
		}
		verdict, checked := verdicts[date]
		if !checked {
			day, dateErr := time.ParseInLocation(time.DateOnly, date, market.TradingLocation)
			if dateErr != nil {
				invalid[date] = true
				continue
			}
			verdict = market.LocalTradingDayAt(day)
			verdicts[date] = verdict
		}
		if !verdict.Known {
			unknown[date] = true
			continue
		}
		if !verdict.IsTrading {
			nonTrading[date] = true
			continue
		}
		index, ok := byKind[kindName]
		if !ok {
			index = len(result.Kinds)
			byKind[kindName] = index
			result.Kinds = append(result.Kinds, fundFlowKindCoverage{Kind: kindName, StartDate: date})
		}
		kind := &result.Kinds[index]
		kind.EndDate = date
		kind.Rows += count
		kind.CompleteDaysRows += complete
		kind.ObservedTradingDayCount++
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	for date := range invalid {
		result.InvalidDates = append(result.InvalidDates, date)
	}
	for date := range unknown {
		result.CalendarUnknownDates = append(result.CalendarUnknownDates, date)
	}
	for date := range nonTrading {
		result.IgnoredNonTradingDates = append(result.IgnoredNonTradingDates, date)
	}
	slices.Sort(result.IgnoredNonTradingDates)
	slices.Sort(result.InvalidDates)
	slices.Sort(result.CalendarUnknownDates)
	result.Status = "empty"
	if len(result.Kinds) != 0 {
		result.Status = "ok"
	}
	if len(result.InvalidDates) != 0 || len(result.CalendarUnknownDates) != 0 {
		result.Status = "partial"
	}
	return result, nil
}
