package capability

import (
	"context"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	rawkline "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

const dailyBarsTool = "daily_bars"

// closedDailyBars projects the shared bars into the existing unadjusted contract.
var closedDailyBars = sharedUnadjustedBars

func sharedUnadjustedBars(ctx context.Context, code, through string, count int) resolve.Envelope[kline.Series] {
	return kline.Daily(ctx, kline.DailyRequest{Code: code, Through: through, Count: count, OmitTurnover: true})
}

// storedIndexBars uses the shared daily-bar cache key without attaching live providers.
func storedIndexBars(ctx context.Context, code, through string, count int) resolve.Envelope[kline.Series] {
	clock := resolve.OfflineSystemClock()
	end, err := clock.ParseDay(through)
	if err != nil {
		return resolve.Envelope[kline.Series]{Status: contract.StatusUnavailable}
	}
	asked := min(count+1, rawkline.MaxCount)
	q := rawkline.Query{Code: code, Adjust: "none", Count: count, Asked: asked,
		Before: end.AddDate(0, 0, 1).Format(time.DateOnly), ClosedDay: through, UpperDay: through}
	r := resolve.New(rawkline.Spec(), clock, sources.Cache().Store, 0)
	return rawkline.ResolveDay(ctx, r, q, through)
}

type DailyBarsInput struct {
	Code      string `json:"code" jsonschema:"A-share stock or exchange-qualified index, e.g. sz300308, sh000001, bj899050"`
	StartDate string `json:"start_date,omitempty" jsonschema:"Inclusive Shanghai date YYYY-MM-DD"`
	EndDate   string `json:"end_date,omitempty" jsonschema:"Inclusive Shanghai date YYYY-MM-DD; defaults to the latest closed trade date"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Latest trading days within the interval, 1 to 260 (default 60)"`
	Adjust    string `json:"adjust,omitempty" jsonschema:"Price adjustment: none (default), qfq (forward), or hfq (backward)"`
}

type dailyBar struct {
	Date      string   `json:"date"`
	Open      *float64 `json:"open"`
	High      *float64 `json:"high"`
	Low       *float64 `json:"low"`
	Close     float64  `json:"close"`
	Volume    *float64 `json:"volume"`
	Amount    *float64 `json:"amount"`
	VWAP      *float64 `json:"vwap,omitempty"`
	Provider  string   `json:"provider"`
	FetchedAt string   `json:"fetched_at,omitempty"`
	prevClose float64
}

// dailyVWAP converts optional quote fields to the shared calculation.
func dailyVWAP(amountYuan, volumeHands, low, high *float64) *float64 {
	if amountYuan == nil || volumeHands == nil || low == nil || high == nil {
		return nil
	}
	if value, ok := screener.CalcDailyVWAP(*amountYuan, *volumeHands, *low, *high); ok {
		return &value
	}
	return nil
}

type dailyBarsState struct {
	Code         string            `json:"code"`
	Kind         contract.CodeKind `json:"kind"`
	Adjustment   string            `json:"adjustment"`
	Rows         []dailyBar        `json:"rows"`
	MissingDates []string          `json:"missing_dates"`
}

func (s AnomalySource) DailyBars(ctx context.Context, in DailyBarsInput) (Packet, error) {
	return s.dailyBars(ctx, in, resolve.SystemClock())
}

func (s AnomalySource) dailyBars(ctx context.Context, in DailyBarsInput, clock resolve.Clock) (Packet, error) {
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	code, kind, valid := contract.ClassifyCode(in.Code)
	if !valid || (kind != contract.KindStock && kind != contract.KindIndex) {
		return Packet{}, fmt.Errorf("须指定沪深京 A 股代码或带交易所前缀的指数代码")
	}
	if in.Limit == 0 {
		in.Limit = 60
	}
	if in.Limit < 1 || in.Limit > index.DefaultHistoryDepth {
		return Packet{}, fmt.Errorf("limit 须在 1 至 %d 之间", index.DefaultHistoryDepth)
	}
	if in.Adjust != "" && in.Adjust != "none" && in.Adjust != "qfq" && in.Adjust != "hfq" {
		return Packet{}, fmt.Errorf("adjust 须为 none、qfq 或 hfq")
	}
	clock = clock.ForContext(ctx)
	now := clock.Now().In(market.TradingLocation)
	today := now.Format(time.DateOnly)
	closed := now
	if now.Hour()*60+now.Minute() <= market.TradingSessionBounds().Close {
		closed = closed.AddDate(0, 0, -1)
	}
	end, first := in.EndDate, in.StartDate
	if end == "" {
		end = closed.Format(time.DateOnly)
	}
	if !validDay(end) || end > today || first != "" && (!validDay(first) || first > end) {
		return Packet{}, fmt.Errorf("起止日期须为有效上海日期，且区间不能超过今天")
	}

	dates, calErr := dailyBarsTradingDates(clock, first, end, in.Limit)
	if len(dates) > 0 {
		if calErr == nil {
			first = dates[len(dates)-1]
		}
		if in.EndDate == "" {
			end = dates[0]
		}
	}
	if first == "" {
		at, _ := clock.ParseDay(end)
		first = at.AddDate(0, 0, -(in.Limit*2 + 30)).Format(time.DateOnly)
	}
	lastClosed := min(end, closed.Format(time.DateOnly))
	p := Packet{
		Layer: "frozen", Projection: dailyBarsTool, Status: contract.StatusUnavailable,
		Params: map[string]any{"code": code, "start_date": in.StartDate, "end_date": in.EndDate, "limit": in.Limit,
			"window": map[string]any{"start_date": first, "end_date": end}},
		Errors: map[string]string{},
		Note:   text("上海交易日，未复权。优先保留本地收盘日线，成交量或成交额未给出时留空。"),
		Units:  map[string]string{"open": "元", "high": "元", "low": "元", "close": "元", "volume": contract.UnitLot, "amount": contract.UnitYuan},
	}
	if kind == contract.KindIndex {
		for _, field := range []string{"open", "high", "low", "close"} {
			p.Units[field] = contract.UnitPoint
		}
	} else {
		p.Units["vwap"] = "元（当日成交额/成交股数，成本均价）"
	}
	if calErr != nil {
		p.Errors["calendar"] = calErr.Error()
	}
	if in.Adjust != "" {
		p.Params["adjust"] = in.Adjust
	}
	if in.Adjust == "qfq" || in.Adjust == "hfq" {
		return adjustedDailyBars(ctx, p, code, kind, in, first, lastClosed, dates)
	}
	state := dailyBarsState{Code: code, Kind: kind, Adjustment: "none", Rows: []dailyBar{}, MissingDates: []string{}}
	evidence := map[string]any{"online_fill_dates": []string{}, "calendar_known": calErr == nil}
	p.Data = &Result{CurrentState: &state, Evidence: evidence, Gaps: []string{}}
	if calErr == nil && len(dates) == 0 {
		p.Status = contract.StatusEmpty
		return p, nil
	}

	expected := make(map[string]bool, len(dates))
	for _, day := range dates {
		expected[day] = true
	}
	rows := make(map[string]dailyBar)
	add := func(row dailyBar) bool {
		if row.Date >= first && row.Date <= lastClosed && (calErr != nil || expected[row.Date]) &&
			row.Close > 0 && !math.IsInf(row.Close, 0) && row.Provider != "" {
			prior, present := rows[row.Date]
			if !present || !prior.hasOHLC() && row.hasOHLC() ||
				prior.samePrices(row) && (prior.Volume == nil || prior.Amount == nil) && row.Volume != nil && row.Amount != nil {
				rows[row.Date] = row
				return true
			}
		}
		return false
	}
	if kind == contract.KindIndex {
		for _, item := range index.StoredDays(ctx, code, dates) {
			if item.HasValue() {
				bar := item.Value
				add(dailyBar{Date: bar.Date, Open: positiveDailyNumber(bar.Open), High: positiveDailyNumber(bar.High),
					Low: positiveDailyNumber(bar.Low), Close: bar.Close, Amount: positiveDailyNumber(bar.AmountYuan),
					Volume: bar.VolumeHands, Provider: item.Provider, FetchedAt: item.FetchedAt})
			}
		}
	}
	if s.HistoryDB != "" {
		for _, path := range []string{s.HistoryDB, filepath.Join(filepath.Dir(s.HistoryDB), "tdx-daily.sqlite")} {
			if info, err := os.Stat(path); err != nil || info.IsDir() {
				continue
			}
			if err := readDailyBarsSQLite(ctx, path, code, kind, first, lastClosed, in.Limit, func(row dailyBar) { add(row) }); err != nil &&
				!strings.Contains(err.Error(), "no such table") {
				p.Errors["tdx_archive"] = err.Error()
			}
		}
	}
	cache := sources.Cache()
	if cache.Store != nil {
		for _, day := range dates {
			if ctx.Err() != nil {
				return Packet{}, ctx.Err()
			}
			prior := rows[day]
			if prior.hasOHLC() && prior.Volume != nil && prior.Amount != nil || day > lastClosed {
				continue
			}
			add(readDailyTDXDay(ctx, cache, day, code, kind))
		}
	}
	missingClosed := func() bool {
		for _, day := range dates {
			row := rows[day]
			if day <= lastClosed && !row.hasOHLC() {
				return true
			}
		}
		return false
	}
	online := []string{}
	if first <= lastClosed && (!resolve.Offline(ctx) || cache.Store != nil) && (missingClosed() || calErr != nil && len(rows) < in.Limit) {
		fetch := closedDailyBars
		if resolve.Offline(ctx) {
			fetch = sharedUnadjustedBars
			if kind == contract.KindIndex {
				fetch = storedIndexBars
			}
		}
		if env := fetch(ctx, code, lastClosed, in.Limit); env.HasValue() && env.Value.Adjustment == "none" {
			series := env.Value
			fetched := clock.Now().In(market.TradingLocation).Format(time.DateTime)
			if resolve.Offline(ctx) {
				fetched = env.FetchedAt
			}
			for _, bar := range series.Bars {
				volume := dailyBarNumber(bar.Volume)
				switch bar.VolumeUnit {
				case "shares":
					if volume != nil {
						*volume /= 100
					}
				case "hands":
				default:
					volume = nil
				}
				if bar.VolumeAdjusted {
					volume = nil
				}
				if add(dailyBar{Date: bar.Day, Open: positiveDailyNumberFromText(bar.Open), High: positiveDailyNumberFromText(bar.High),
					Low: positiveDailyNumberFromText(bar.Low), Close: numberOrZero(bar.Close),
					Volume: volume, Amount: dailyBarNumber(bar.Amount), Provider: series.Source, FetchedAt: fetched}) && !resolve.Offline(ctx) {
					online = append(online, bar.Day)
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Packet{}, err
	}
	slices.Sort(online)
	evidence["online_fill_dates"] = online
	if len(online) > 0 {
		p.Layer = "live"
	}
	for _, day := range dates {
		row := rows[day]
		if !row.hasOHLC() {
			state.MissingDates = append(state.MissingDates, day)
		}
	}
	slices.Sort(state.MissingDates)
	days := slices.Sorted(maps.Keys(rows))
	if len(days) > in.Limit {
		days = days[len(days)-in.Limit:]
	}
	providers := make(map[string]bool)
	for _, day := range days {
		row := rows[day]
		if kind == contract.KindStock {
			row.VWAP = dailyVWAP(row.Amount, row.Volume, row.Low, row.High)
		}
		state.Rows = append(state.Rows, row)
		providers[row.Provider] = true
		p.AsOf = text(row.Date)
		if row.FetchedAt != "" && (p.FetchedAt == nil || row.FetchedAt > *p.FetchedAt) {
			p.FetchedAt = text(row.FetchedAt)
		}
	}
	p.Provider = text(strings.Join(slices.Sorted(maps.Keys(providers)), " + "))
	if len(state.MissingDates) > 0 {
		p.Errors["missing_dates"] = fmt.Sprintf("%d 个交易日缺少完整 OHLC，详见 missing_dates", len(state.MissingDates))
	}
	if len(state.Rows) > 0 {
		p.Status = contract.StatusOK
		if calErr != nil || len(state.MissingDates) > 0 {
			p.Status = contract.StatusPartial
		}
	}
	if p.Status == contract.StatusUnavailable {
		// C06：unavailable 不带 data，原因写在 errors。
		p.Data = nil
		delete(p.Errors, "missing_dates") // 指向的 data.missing_dates 已不存在
		p.Errors["daily_bars"] = "本地归档与在线来源均未给出该区间的已收盘日线"
		return p, nil
	}
	for _, key := range slices.Sorted(maps.Keys(p.Errors)) {
		p.Data.Gaps = append(p.Data.Gaps, p.Errors[key])
	}
	return p, nil
}

func dailyBarsTradingDates(clock resolve.Clock, first, last string, limit int) ([]string, error) {
	if first == "" {
		return clock.TradingDaysBack(last, limit)
	}
	end, err := clock.ParseDay(last)
	if err != nil {
		return nil, err
	}
	dates := make([]string, 0, limit)
	for at := end; len(dates) < limit; at = at.AddDate(0, 0, -1) {
		day := at.Format(time.DateOnly)
		if day < first {
			break
		}
		trading, known := clock.Calendar.IsTradingDay(at)
		if !known {
			return dates, fmt.Errorf("%s 的交易日历不可用", day)
		}
		if trading {
			dates = append(dates, day)
		}
	}
	return dates, nil
}

func readDailyTDXDay(ctx context.Context, cache resolve.RawCache, day, code string, kind contract.CodeKind) dailyBar {
	ctx, receipt := resolve.WithFetchRecord(resolve.WithOffline(ctx))
	var bars []market.TDXDailyRow
	postSplitIndices := false
	if kind == contract.KindIndex {
		bars, _ = sources.ReadTDXIndexDay(ctx, cache, day)
	}
	for _, bar := range bars {
		if bar.Market+bar.Code == "sh000300" {
			postSplitIndices = true
		}
		if bar.Date == day && bar.Market+bar.Code == code && bar.Close > 0 {
			return dailyBar{Date: day, Open: positiveDailyNumber(bar.Open), High: positiveDailyNumber(bar.High),
				Low: positiveDailyNumber(bar.Low), Close: bar.Close, Amount: bar.TradeAmount(),
				Provider: "tdx.daily", FetchedAt: receipt.Latest(), prevClose: bar.PrevClose}
		}
	}
	// Legacy tdx.day/rows archives (<= 2026-11-30) also carried sh000* broad indices before
	// ReadTDXIndexDay expanded to 10 indices; sz399* (except sz399106), bj899*, and ETFs
	// never live in the stock partition.
	legacySHIndex := kind == contract.KindIndex && strings.HasPrefix(code, "sh000") && !postSplitIndices
	if kind != contract.KindStock && code != "sh000001" && code != "sz399106" && !legacySHIndex {
		return dailyBar{}
	}
	bars, _ = sources.ReadTDXDay(ctx, cache, day, true)
	for _, bar := range bars {
		if bar.Date != day || bar.Market+bar.Code != code || bar.Close <= 0 {
			continue
		}
		row := dailyBar{Date: day, Open: positiveDailyNumber(bar.Open), High: positiveDailyNumber(bar.High),
			Low: positiveDailyNumber(bar.Low), Close: bar.Close, Amount: bar.TradeAmount(),
			Provider: "tdx.daily", FetchedAt: receipt.Latest(), prevClose: bar.PrevClose}
		if kind == contract.KindStock {
			volume := float64(bar.Volume) / 100
			row.Volume = &volume
		}
		return row
	}
	return dailyBar{}
}

func readDailyBarsSQLite(ctx context.Context, path, code string, kind contract.CodeKind, first, last string, limit int, add func(dailyBar)) error {
	db, err := openArchiveSQLite(path)
	if err != nil {
		return err
	}
	defer db.Close()
	var query string
	var args []any
	var provider string
	if kind == contract.KindIndex {
		query = `SELECT trade_date, open, high, low, close, volume_hands, amount_yuan
			FROM tdx_index_daily WHERE symbol = ? AND trade_date BETWEEN ? AND ? ORDER BY trade_date DESC LIMIT ?`
		args = []any{code, first, last, limit}
		provider = "tdx-index-cache"
	} else {
		query = `SELECT trade_date, open, high, low, close, volume_shares / 100.0, amount_yuan
			FROM tdx_daily_bars WHERE market = ? AND code = ? AND trade_date BETWEEN ? AND ? ORDER BY trade_date DESC LIMIT ?`
		args = []any{code[:2], code[2:], first, last, limit}
		provider = "tdx-cache"
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		row := dailyBar{Provider: provider}
		if err := rows.Scan(&row.Date, &row.Open, &row.High, &row.Low, &row.Close, &row.Volume, &row.Amount); err != nil {
			return err
		}
		if validDay(row.Date) {
			for _, field := range []**float64{&row.Open, &row.High, &row.Low} {
				if *field != nil {
					*field = positiveDailyNumber(**field)
				}
			}
			add(row)
		}
	}
	return rows.Err()
}

func (b dailyBar) hasOHLC() bool {
	return b.Open != nil && b.High != nil && b.Low != nil && *b.Low <= min(*b.Open, b.Close) && *b.High >= max(*b.Open, b.Close)
}

func (b dailyBar) samePrices(other dailyBar) bool {
	return b.hasOHLC() && other.hasOHLC() && b.Close == other.Close &&
		*b.Open == *other.Open && *b.High == *other.High && *b.Low == *other.Low
}

func dailyBarNumber(raw string) *float64 {
	value, ok := contract.Num(raw)
	if !ok || value < 0 {
		return nil
	}
	return &value
}

func numberOrZero(raw string) float64 {
	value, _ := contract.Num(raw)
	return value
}

func positiveDailyNumber(value float64) *float64 {
	if value <= 0 || math.IsInf(value, 0) || math.IsNaN(value) {
		return nil
	}
	return &value
}

func positiveDailyNumberFromText(raw string) *float64 {
	return positiveDailyNumber(numberOrZero(raw))
}
