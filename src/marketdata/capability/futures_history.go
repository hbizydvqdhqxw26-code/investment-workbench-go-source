package capability

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"gorm.io/gorm"
)

const futuresHistoryTool = "futures_history"
const futuresHistoryMaxDays = 366
const futuresHistoryProvider = "东方财富 / 本机期指日归档"

var futuresContractCode = regexp.MustCompile(`^(IF|IH|IC|IM)[0-9]{2}(0[1-9]|1[0-2])$`)

var futuresSpotSymbols = map[string]string{
	"IF": "sh000300", "IH": "sh000016", "IC": "sh000905", "IM": "sh000852",
}

type FuturesHistoryInput struct {
	Contract  string `json:"contract" jsonschema:"Exact CFFEX equity-index futures contract, e.g. IF2612; no continuous main contract"`
	StartDate string `json:"start_date" jsonschema:"First Shanghai trade date YYYY-MM-DD inclusive"`
	EndDate   string `json:"end_date" jsonschema:"Last Shanghai trade date YYYY-MM-DD inclusive; at most 366 calendar days"`
	Before    string `json:"before,omitempty" jsonschema:"Exclusive date from params.window.continue_with.before"`
	PageDays  int    `json:"page_days,omitempty" jsonschema:"Calendar days per page, 1 to 366"`
}

type futuresHistoryRow struct {
	TradeDate      string   `json:"trade_date"`
	Source         *string  `json:"source"`
	SettlePrice    *float64 `json:"settle_price"`
	LongPosition   *int64   `json:"long_position"`
	LongChange     *int64   `json:"long_change"`
	ShortPosition  *int64   `json:"short_position"`
	ShortChange    *int64   `json:"short_change"`
	NetPosition    *int64   `json:"net_position"`
	IndexClose     *float64 `json:"index_close"`
	IndexChange    *float64 `json:"index_change"`
	IndexSource    *string  `json:"index_source,omitempty"`
	IndexFetchedAt *string  `json:"index_fetched_at,omitempty"`
	Basis          *float64 `json:"basis"`
	MainObserved   *bool    `json:"main_observed"`
	FirstSeenAt    *string  `json:"first_seen_at"`
	UpdatedAt      *string  `json:"updated_at"`
}

type futuresHistoryState struct {
	Contract                 string                     `json:"contract"`
	Variety                  string                     `json:"variety"`
	IndexCode                string                     `json:"index_code"`
	SpotMissingDates         []string                   `json:"spot_missing_dates"`
	Rows                     int                        `json:"rows"`
	ArchiveStart             *string                    `json:"archive_start"`
	ArchiveEnd               *string                    `json:"archive_end"`
	MissingDates             []string                   `json:"missing_dates"`
	CalendarUnknownDates     []string                   `json:"calendar_unknown_dates"`
	LatestPositionComparison *futuresPositionComparison `json:"latest_position_comparison,omitempty"`
}

type futuresPositionComparison struct {
	PreviousDate             string   `json:"previous_date"`
	CurrentDate              string   `json:"current_date"`
	NetPositionChange        *int64   `json:"net_position_change"`
	CurrentShortChange       *int64   `json:"current_short_change"`
	PreviousShortChange      *int64   `json:"previous_short_change"`
	ShortReductionToPriorAdd *float64 `json:"short_reduction_to_prior_add_pct"`
}

func (s AnomalySource) FuturesHistory(ctx context.Context, in FuturesHistoryInput) (Packet, error) {
	calendar := market.TradingDayAt
	if resolve.Offline(ctx) {
		calendar = market.LocalTradingDayAt
	}
	return s.readFuturesHistoryAt(ctx, in, calendar, resolve.SystemClock().Now(), readOnlineFuturesPosition)
}

func (s AnomalySource) readFuturesHistoryAt(ctx context.Context, in FuturesHistoryInput, calendar func(time.Time) market.TradingDayVerdict,
	now time.Time, online func(context.Context, string) ([]market.FuturesNetPosition, error)) (Packet, error) {
	in.Contract = strings.ToUpper(strings.TrimSpace(in.Contract))
	p := Packet{
		Layer: "frozen", Provider: text(futuresHistoryProvider), Projection: futuresHistoryTool, Status: "unavailable",
		Params: map[string]any{"contract": in.Contract, "start_date": in.StartDate, "end_date": in.EndDate},
		Errors: make(map[string]string),
		Note:   text("按指定合约读取本机归档。多空持仓是多头榜与空头榜各自前 20 名的合计，净持仓为多减空。多空增减沿用源报的榜单增减，净持仓变动按相邻交易日的净持仓差计算。现货按对应指数匹配同日通达信盘后日线，IF 缺盘后指数日线时可用东财的沪深300。已收盘当日缺档时可按确切合约在线补读，见 evidence.online_fill。基差为现货收盘减期指结算（点），正值表示期货结算价低于现货收盘。主力标记仅代表采集时的观察，不能拼作连续主力。"),
		Units: map[string]string{
			"settle_price": contract.UnitPoint, "index_close": contract.UnitPoint, "index_change": contract.UnitPoint, "basis": contract.UnitPoint,
			"long_position": contract.UnitLot, "long_change": contract.UnitLot, "short_position": contract.UnitLot,
			"short_change": contract.UnitLot, "net_position": contract.UnitLot, "rows": contract.UnitRecord,
			"net_position_change": contract.UnitLot, "current_short_change": contract.UnitLot,
			"previous_short_change": contract.UnitLot, "short_reduction_to_prior_add_pct": contract.UnitPercent,
		},
	}
	window, windowErr := historyPage(in.StartDate, in.EndDate, in.Before, in.PageDays, futuresHistoryMaxDays, market.TradingLocation)
	p.Params["window"] = window
	switch {
	case !futuresContractCode.MatchString(in.Contract):
		p.Errors["contract"] = "须指定 IF、IH、IC 或 IM 的确切合约，例如 IF2612"
	case windowErr != nil:
		p.Errors["date_range"] = windowErr.Error()
	}
	if len(p.Errors) > 0 {
		return p, nil
	}
	in.StartDate, in.EndDate = window.Page.StartDate, window.Page.EndDate
	start, _ := time.ParseInLocation(time.DateOnly, in.StartDate, market.TradingLocation)
	end, _ := time.ParseInLocation(time.DateOnly, in.EndDate, market.TradingLocation)
	state := futuresHistoryState{
		Contract: in.Contract, Variety: in.Contract[:2], MissingDates: []string{}, CalendarUnknownDates: []string{},
		IndexCode: futuresSpotSymbols[in.Contract[:2]], SpotMissingDates: []string{},
	}
	if s.Standalone {
		p.Note = text(*p.Note + " 独立 CLI 也可补读早于今天、且与源最新日报同日的确切合约记录。")
	}
	days, archiveEmpty, err := readFuturesArchive(ctx, s.HistoryDB, in, &state, p.Errors, s.Standalone)
	if err != nil {
		if ctx.Err() != nil {
			return Packet{}, ctx.Err()
		}
		p.Errors["futures_position_daily"] = err.Error()
	}
	shanghai := now.In(market.TradingLocation)
	today := shanghai.Format(time.DateOnly)
	onlineDate, onlineFetched := "", ""
	persisted := false
	candidate := today
	if s.Standalone && in.EndDate < today {
		candidate = in.EndDate
	}
	closed := candidate < today || shanghai.Hour()*60+shanghai.Minute() > market.TradingSessionBounds().Close
	eligible := candidate >= in.StartDate && candidate <= in.EndDate && closed && !resolve.Offline(ctx)
	if eligible && (len(days) == 0 || days[len(days)-1].TradeDate < candidate) {
		candidateDate, _ := time.ParseInLocation(time.DateOnly, candidate, market.TradingLocation)
		verdict := calendar(candidateDate)
		if verdict.Known && verdict.IsTrading {
			positions, fetchErr := online(ctx, in.Contract)
			if ctx.Err() != nil {
				return Packet{}, ctx.Err()
			}
			if fetchErr != nil {
				p.Errors["online_fill"] = fetchErr.Error()
			}
			for _, r := range positions {
				if r.TradeDate != candidate {
					continue
				}
				onlineDate = candidate
				onlineFetched = shanghai.Format(time.DateTime)
				days = append(days, futuresHistoryRow{
					TradeDate: candidate, Source: text("eastmoney"), SettlePrice: r.SettlePrice,
					LongPosition: r.LongPosition, LongChange: r.LongChange, ShortPosition: r.ShortPosition,
					ShortChange: r.ShortChange, NetPosition: r.NetPosition, IndexClose: r.IndexClose, IndexChange: r.IndexChange,
					FirstSeenAt: text(onlineFetched), UpdatedAt: text(onlineFetched),
				})
				p.Layer = "live"
				if s.Standalone && s.HistoryDB == "" {
					delete(p.Errors, "futures_position_daily")
				}
				break
			}
			if onlineDate == "" && fetchErr == nil {
				p.Errors["online_fill"] = "东财返回的该合约最新日报未覆盖请求日"
			}
		}
	}
	if err != nil && len(days) == 0 {
		return p, nil
	}
	if len(days) > 0 {
		state.SpotMissingDates = s.populateFuturesSpot(ctx, state.IndexCode, onlineDate, days)
		if err := ctx.Err(); err != nil {
			return Packet{}, err
		}
		if len(state.SpotMissingDates) > 0 {
			p.Errors["spot_index"] = fmt.Sprintf("缺少 %s 的 %d 个同日指数收盘；对应现货和基差留空", state.IndexCode, len(state.SpotMissingDates))
		}
		if onlineDate != "" && s.ArchiveDB != nil && !resolve.Offline(ctx) {
			row := days[len(days)-1]
			if writeErr := s.saveFuturesDay(ctx, in.Contract, row, shanghai); writeErr != nil {
				p.Errors["archive_write"] = "本次期指日档未持久化：" + writeErr.Error()
			} else {
				persisted = true
				if state.ArchiveStart == nil || *state.ArchiveStart > onlineDate {
					state.ArchiveStart = text(onlineDate)
				}
				if state.ArchiveEnd == nil || *state.ArchiveEnd < onlineDate {
					state.ArchiveEnd = text(onlineDate)
				}
			}
		}
	}
	seen := make(map[string]bool, len(days))
	for _, row := range days {
		window.observe(row.TradeDate)
		seen[row.TradeDate] = true
		p.AsOf = text(row.TradeDate)
		if row.UpdatedAt != nil && (p.FetchedAt == nil || *row.UpdatedAt > *p.FetchedAt) {
			p.FetchedAt = row.UpdatedAt
		}
		if row.IndexFetchedAt != nil && (p.FetchedAt == nil || *row.IndexFetchedAt > *p.FetchedAt) {
			p.FetchedAt = row.IndexFetchedAt
		}
	}
	state.Rows = len(days)
	if len(days) >= 2 {
		state.LatestPositionComparison = compareFuturesPositions(days[len(days)-2], days[len(days)-1], calendar)
	}
	if state.ArchiveStart != nil && state.ArchiveEnd != nil {
		coveredEnd := max(*state.ArchiveEnd, onlineDate)
		if in.StartDate < *state.ArchiveStart || in.EndDate > coveredEnd {
			p.Errors["archive_window"] = "请求超出该合约已归档首尾日期，期指市场数据和合约有效期未知"
		}
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			if err := ctx.Err(); err != nil {
				return Packet{}, err
			}
			date := day.Format(time.DateOnly)
			if seen[date] || date < *state.ArchiveStart || date > coveredEnd {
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
	}
	if onlineDate != "" && state.ArchiveStart == nil && in.StartDate < onlineDate {
		p.Errors["archive_window"] = "本机无该合约归档，仅补读已收盘当日"
	}
	if onlineFetched != "" && (p.FetchedAt == nil || onlineFetched > *p.FetchedAt) {
		p.FetchedAt = text(onlineFetched)
	}
	if len(state.MissingDates) > 0 {
		p.Errors["missing_dates"] = "已归档首尾范围内部分交易日无该合约记录"
	}
	if len(state.CalendarUnknownDates) > 0 {
		p.Errors["calendar"] = "已归档首尾范围内部分无记录日期的交易日历状态未知"
	}
	gaps := make([]string, 0, len(p.Errors)+1)
	for _, message := range p.Errors {
		gaps = append(gaps, message)
	}
	sort.Strings(gaps)
	switch {
	case len(days) == 0:
		p.Status = contract.StatusEmpty
		if p.Errors["online_fill"] != "" {
			p.Status = contract.StatusUnavailable
		}
		if archiveEmpty {
			gaps = append(gaps, "本机期指归档表为空")
		} else {
			gaps = append(gaps, "本机期指归档暂无该合约及区间的匹配记录")
		}
	case len(p.Errors) > 0:
		p.Status = "partial"
	default:
		p.Status = "ok"
	}
	window.Rows, window.MissingDates, window.CalendarUnknownDates = len(days), state.MissingDates, state.CalendarUnknownDates
	window.Complete = p.Status == "ok" && window.coversRequest()
	evidence := map[string]any{
		"table": "futures_position_daily", "basis_direction": "index_close - settle_price",
		"version": "当前存储值；first_seen_at 为本机首次采集该行的时刻，updated_at 为现存记录的最近写入时刻",
	}
	if onlineDate != "" {
		basis := "按确切合约在线补读，未写入日归档"
		if persisted {
			basis = "按确切合约在线补读并写入独立日归档"
		}
		evidence["online_fill"] = map[string]string{
			"provider": "eastmoney", "trade_date": onlineDate, "fetched_at": onlineFetched,
			"basis": basis,
		}
	}
	p.Data = &Result{CurrentState: state, Process: days, Gaps: gaps, Evidence: evidence}
	return p, nil
}

func (s AnomalySource) saveFuturesDay(ctx context.Context, code string, row futuresHistoryRow, fetched time.Time) error {
	at := fetched.Format(time.RFC3339)
	_, err := s.ArchiveDB.ExecContext(ctx, `INSERT INTO futures_position_daily
		(variety, contract, trade_date, source, settle_price, long_position, long_change, short_position, short_change,
		 net_position, index_close, index_change, basis, first_seen_at, updated_at, index_source, index_fetched_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(contract, trade_date) DO NOTHING`,
		code[:2], code, row.TradeDate, row.Source, row.SettlePrice, row.LongPosition, row.LongChange, row.ShortPosition,
		row.ShortChange, row.NetPosition, row.IndexClose, row.IndexChange, row.Basis, at, at,
		row.IndexSource, row.IndexFetchedAt)
	return err
}

func readOnlineFuturesPosition(ctx context.Context, contract string) ([]market.FuturesNetPosition, error) {
	body, err := market.FetchEastMoneyNetPositionBody(ctx, contract, 1)
	if err != nil {
		return nil, err
	}
	return market.ParseEastMoneyNetPosition(body)
}

func (s AnomalySource) populateFuturesSpot(ctx context.Context, indexCode, onlineDay string, days []futuresHistoryRow) []string {
	path := s.HistoryDB
	dao, closeDB, err := OpenHistoryReadOnly(path)
	defer closeDB()
	if err != nil {
		dao = nil
	}
	cache := resolve.RawCache{Store: resolve.NewReadOnlyGormStore(func() *gorm.DB { return dao })}
	offline := resolve.WithOffline(ctx)
	dates := make([]string, len(days))
	for i := range days {
		dates[i] = days[i].TradeDate
	}
	stored := index.StoredDays(offline, indexCode, dates)
	archived := make(map[string]dailyBar)
	if path != "" {
		for _, filename := range []string{path, filepath.Join(filepath.Dir(path), "tdx-daily.sqlite")} {
			_ = readDailyBarsSQLite(offline, filename, indexCode, contract.KindIndex, dates[0], dates[len(dates)-1], futuresHistoryMaxDays, func(bar dailyBar) {
				if _, exists := archived[bar.Date]; !exists {
					archived[bar.Date] = bar
				}
			})
		}
	}
	missing := make([]string, 0)
	for i := range days {
		row := &days[i]
		if ctx.Err() != nil {
			break
		}
		// The Eastmoney report compares net positions with CSI 300 for every variety.
		if row.IndexSource == nil {
			if indexCode != futuresSpotSymbols["IF"] || row.Source == nil || *row.Source != "eastmoney" {
				row.IndexClose, row.IndexChange, row.Basis = nil, nil, nil
			} else if row.IndexClose != nil && *row.IndexClose > 0 {
				row.IndexSource, row.IndexFetchedAt = row.Source, row.UpdatedAt
			}
		}
		if item, ok := stored[row.TradeDate]; ok && item.HasValue() && item.Value.Close > 0 {
			row.setIndexClose(item.Value.Close, item.Value.PrevClose, item.Provider, item.FetchedAt)
		} else {
			bar := archived[row.TradeDate]
			if bar.Close <= 0 {
				bar = readDailyTDXDay(offline, cache, row.TradeDate, indexCode, contract.KindIndex)
			}
			if bar.Close > 0 {
				row.setIndexClose(bar.Close, bar.prevClose, bar.Provider, bar.FetchedAt)
			}
		}
		if row.IndexClose == nil && row.TradeDate == onlineDay && !resolve.Offline(ctx) {
			series := closedDailyBars(ctx, indexCode, onlineDay, 1).Value
			for _, bar := range series.Bars {
				if close := numberOrZero(bar.Close); series.Adjustment == "none" && bar.Day == onlineDay && close > 0 {
					fetched := resolve.SystemClock().Now().In(market.TradingLocation).Format(time.DateTime)
					row.setIndexClose(close, numberOrZero(bar.PreClose), series.Source, fetched)
					break
				}
			}
		}
		row.Basis = nil
		if row.IndexClose == nil || *row.IndexClose <= 0 {
			row.IndexClose, row.IndexChange = nil, nil
			missing = append(missing, row.TradeDate)
		} else if row.SettlePrice != nil && *row.SettlePrice > 0 {
			basis := math.Round((*row.IndexClose-*row.SettlePrice)*1e4) / 1e4
			row.Basis = &basis
		}
	}
	return missing
}

func (row *futuresHistoryRow) setIndexClose(close, previous float64, provider, fetched string) {
	row.IndexClose, row.IndexSource, row.IndexFetchedAt = &close, text(provider), text(fetched)
	row.IndexChange = nil
	if previous > 0 {
		change := math.Round((close-previous)*1e4) / 1e4
		row.IndexChange = &change
	}
}

func compareFuturesPositions(previous, current futuresHistoryRow, calendar func(time.Time) market.TradingDayVerdict) *futuresPositionComparison {
	if previous.Source == nil || current.Source == nil || *previous.Source == "" || *previous.Source != *current.Source {
		return nil
	}
	start, startErr := time.ParseInLocation(time.DateOnly, previous.TradeDate, market.TradingLocation)
	end, endErr := time.ParseInLocation(time.DateOnly, current.TradeDate, market.TradingLocation)
	if startErr != nil || endErr != nil || !start.Before(end) {
		return nil
	}
	// The two archive rows establish the endpoints. Only intervening days need
	// calendar confirmation to rule out a missing trading session.
	for day := start.AddDate(0, 0, 1); day.Before(end); day = day.AddDate(0, 0, 1) {
		verdict := calendar(day)
		if !verdict.Known || verdict.IsTrading {
			return nil
		}
	}
	result := &futuresPositionComparison{
		PreviousDate: previous.TradeDate, CurrentDate: current.TradeDate,
		CurrentShortChange: current.ShortChange, PreviousShortChange: previous.ShortChange,
	}
	if previous.NetPosition != nil && current.NetPosition != nil {
		change := *current.NetPosition - *previous.NetPosition
		result.NetPositionChange = &change
	}
	if previous.ShortChange != nil && *previous.ShortChange > 0 && current.ShortChange != nil && *current.ShortChange < 0 {
		ratio := -float64(*current.ShortChange) * 100 / float64(*previous.ShortChange)
		result.ShortReductionToPriorAdd = &ratio
	}
	return result
}

func readFuturesArchive(ctx context.Context, path string, in FuturesHistoryInput, state *futuresHistoryState, issues map[string]string, standalone bool) ([]futuresHistoryRow, bool, error) {
	db, err := openArchiveSQLite(path)
	if err != nil {
		return nil, false, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var archiveHasRows bool
	err = tx.QueryRowContext(ctx, `SELECT MIN(trade_date), MAX(trade_date),
		EXISTS(SELECT 1 FROM futures_position_daily) FROM futures_position_daily WHERE contract = ?`, in.Contract).
		Scan(&state.ArchiveStart, &state.ArchiveEnd, &archiveHasRows)
	if err != nil {
		return nil, false, err
	}
	spotMetadata := "NULL, NULL"
	if standalone {
		spotMetadata = "index_source, index_fetched_at"
	}
	rows, err := tx.QueryContext(ctx, `SELECT trade_date, source, settle_price, long_position, long_change, short_position,
		short_change, net_position, index_close, index_change, basis, main_observed,
		CAST(first_seen_at AS TEXT), CAST(updated_at AS TEXT), `+spotMetadata+`
		FROM futures_position_daily WHERE contract = ? AND trade_date BETWEEN ? AND ? ORDER BY trade_date`,
		in.Contract, in.StartDate, in.EndDate)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	days := []futuresHistoryRow{}
	for rows.Next() {
		var row futuresHistoryRow
		var first, updated sql.NullString
		if err := rows.Scan(&row.TradeDate, &row.Source, &row.SettlePrice, &row.LongPosition, &row.LongChange,
			&row.ShortPosition, &row.ShortChange, &row.NetPosition, &row.IndexClose, &row.IndexChange,
			&row.Basis, &row.MainObserved, &first, &updated, &row.IndexSource, &row.IndexFetchedAt); err != nil {
			return nil, false, err
		}
		if !validDay(row.TradeDate) {
			issues["date."+row.TradeDate] = fmt.Sprintf("跳过无效交易日期 %q", row.TradeDate)
			continue
		}
		row.FirstSeenAt = futuresTimestamp(first, "first_seen_at", row.TradeDate, issues)
		row.UpdatedAt = futuresTimestamp(updated, "updated_at", row.TradeDate, issues)
		days = append(days, row)
	}
	return days, !archiveHasRows, rows.Err()
}

func futuresTimestamp(raw sql.NullString, field, day string, issues map[string]string) *string {
	if value, ok := normalizeArchiveTimestamp(raw.String, market.TradingLocation); ok {
		return text(value)
	}
	if raw.Valid && raw.String != "" {
		issues[field+"."+day] = fmt.Sprintf("未识别%s采集时点 %q", field, raw.String)
	}
	return nil
}

type futuresArchiveCoverage struct {
	Status    string                    `json:"status"`
	Tool      string                    `json:"tool"`
	Contracts []futuresContractCoverage `json:"contracts"`
}

func (s AnomalySource) FuturesCoverage(ctx context.Context) (Packet, error) {
	state, err := readFuturesCoverage(ctx, s.HistoryDB)
	if ctx.Err() != nil {
		return Packet{}, ctx.Err()
	}
	p := Packet{Layer: "live", Provider: text(futuresHistoryProvider), Projection: "futures_coverage",
		Params: map[string]any{}, Errors: map[string]string{}, Status: state.Status}
	if err != nil {
		p.Status, p.Errors["futures_history"] = "unavailable", err.Error()
		return p, nil
	}
	p.Data = &Result{CurrentState: state, Gaps: []string{}}
	return p, nil
}

type futuresContractCoverage struct {
	Variety   string              `json:"variety"`
	Contract  string              `json:"contract"`
	StartDate string              `json:"start_date"`
	EndDate   string              `json:"end_date"`
	Rows      int                 `json:"futures_rows"`
	Example   FuturesHistoryInput `json:"query_example"`
}

func readFuturesCoverage(ctx context.Context, path string) (futuresArchiveCoverage, error) {
	state := futuresArchiveCoverage{Status: "unreadable", Tool: futuresHistoryTool, Contracts: []futuresContractCoverage{}}
	db, err := openArchiveSQLite(path)
	if err != nil {
		return state, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT variety, contract, MIN(trade_date), MAX(trade_date), COUNT(*)
		FROM futures_position_daily GROUP BY variety, contract ORDER BY variety, contract`)
	if err != nil {
		return state, err
	}
	defer rows.Close()
	for rows.Next() {
		var item futuresContractCoverage
		if err := rows.Scan(&item.Variety, &item.Contract, &item.StartDate, &item.EndDate, &item.Rows); err != nil {
			return state, err
		}
		if !futuresContractCode.MatchString(item.Contract) || item.Variety != item.Contract[:2] ||
			!validDay(item.StartDate) || !validDay(item.EndDate) {
			return state, fmt.Errorf("期指归档的合约或日期字段无法识别")
		}
		item.Example = FuturesHistoryInput{Contract: item.Contract, StartDate: item.EndDate, EndDate: item.EndDate}
		state.Contracts = append(state.Contracts, item)
	}
	if err := rows.Err(); err != nil {
		return state, err
	}
	state.Status = "ok"
	if len(state.Contracts) == 0 {
		state.Status = "empty"
	}
	return state, nil
}
