package kline

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/exrights"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline/raw"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type Period string

const (
	Day   Period = "day"
	Week  Period = "week"
	Month Period = "month"
)

type DailyRequest struct {
	Code, Adjust, Through string
	OnlySource            string
	AdjustmentThrough     string // Keeps the anchor stable when paging a forward-adjusted chart.
	Count                 int
	Period                Period
	IncludeProvisional    bool
	OmitTurnover          bool // Legacy consumers that only need price and trading activity.
	Repair                bool
}

type dailyReaders struct {
	history func(context.Context, raw.HistoryRequest) (resolve.Envelope[Series], bool)
	events  func(context.Context, string, string) resolve.Envelope[exrights.Events]
	shares  func(context.Context, string, string) (sources.ShareHistory, error)
	quote   func(context.Context, string, string) (Bar, bool)
}

// Daily is the shared consumer entry. Only the raw closed bars and event
// dataset can be finalized. Turnover, adjustments and periods are projections.
func Daily(ctx context.Context, req DailyRequest) resolve.Envelope[Series] {
	return daily(ctx, req, resolve.SystemClock().ForContext(ctx), dailyReaders{
		history: raw.History, events: exrights.Through, shares: dailyShareHistory, quote: provisionalQuote,
	})
}

func daily(ctx context.Context, req DailyRequest, clock resolve.Clock, readers dailyReaders) resolve.Envelope[Series] {
	code, kind, valid := contract.ClassifyCode(req.Code)
	_, nativeBoard := contract.ParseTHSBoardCode(code)
	adjust := req.Adjust
	if adjust == "" {
		adjust = "none"
	}
	period := req.Period
	if period == "" {
		period = Day
	}
	today := clock.Today()
	out := resolve.Envelope[Series]{Status: contract.StatusUnavailable, Key: resolve.Key{Dataset: DatasetID, Subject: code, Date: req.Through}}
	if !valid || kind == contract.KindBoard && !nativeBoard || req.Count < 1 || req.Count > MaxCount ||
		(adjust != "none" && adjust != "qfq" && adjust != "hfq") ||
		(period != Day && period != Week && period != Month) {
		out.Issues = append(out.Issues, contract.Issue{Code: "kline_invalid_request", Severity: contract.SeverityError, Detail: "证券、复权、周期或根数无效"})
		return out
	}
	through := req.Through
	if through == "" {
		through = today
	}
	if _, err := clock.ParseDay(through); err != nil || through > today {
		out.Issues = append(out.Issues, contract.Issue{Code: "kline_invalid_date", Severity: contract.SeverityError, Detail: "截至日必须为有效且不晚于今天的上海日期"})
		return out
	}
	anchor := through
	if adjust == "qfq" && req.AdjustmentThrough != "" {
		if _, err := clock.ParseDay(req.AdjustmentThrough); err != nil || req.AdjustmentThrough < through || req.AdjustmentThrough > today {
			out.Issues = append(out.Issues, contract.Issue{Code: "kline_invalid_date", Severity: contract.SeverityError, Detail: "前复权基准日须不早于截至日且不晚于今天"})
			return out
		}
		anchor = req.AdjustmentThrough
	}
	phase := clock.PhaseAt(0)
	allowQuote := !nativeBoard && !resolve.Offline(ctx) && anchor == today && req.IncludeProvisional && phase == resolve.PhaseContinuous
	closedThrough := anchor
	state, _ := clock.SettlementOf(anchor, 0)
	if state == resolve.NoSession || anchor == today && phase != resolve.PhaseClosed {
		if day, err := clock.PrevTradingDay(anchor); err == nil {
			closedThrough = day
		} else if anchor == today && phase != resolve.PhaseClosed {
			at, _ := clock.ParseDay(anchor)
			closedThrough = at.AddDate(0, 0, -1).Format(time.DateOnly)
		}
	}
	unsupported := kind != contract.KindStock && adjust != "none"
	if unsupported {
		adjust = "none"
	}
	days := req.Count
	switch period {
	case Week:
		days = req.Count*5 + 5
	case Month:
		days = req.Count*23 + 23
	}
	if closedThrough > through {
		end, _ := time.Parse(time.DateOnly, closedThrough)
		start, _ := time.Parse(time.DateOnly, through)
		days += int(end.Sub(start) / (24 * time.Hour))
	}
	out, atListing := readers.history(ctx, raw.HistoryRequest{Code: code, Through: closedThrough, Count: days, OnlySource: req.OnlySource,
		FromListing: adjust == "hfq", Repair: req.Repair})
	bars := slices.Clone(out.Value.Bars)
	if !out.HasValue() || len(bars) == 0 {
		return out
	}
	for i := range bars {
		if bars[i].Source == "" {
			bars[i].Source = out.Provider
		}
		if bars[i].RawClose == "" {
			bar := &bars[i]
			bar.RawOpen, bar.RawHigh, bar.RawLow, bar.RawClose = bar.Open, bar.High, bar.Low, bar.Close
		}
	}
	if unsupported {
		out.Issues = append(out.Issues, contract.Issue{Code: "exrights_stock_only", Severity: contract.SeverityWarn, Detail: "复权事件覆盖 A 股个股，当前标的使用实际成交价或指数点位"})
	}
	last := bars[len(bars)-1].Day
	// The provisional bar uses raw prices. QFQ anchors at the latest available
	// bar, so include today's terms if the bar participates in the projection.
	if allowQuote {
		if quote, ok := readers.quote(ctx, code, today); ok && quote.Day > last {
			bars = append(bars, quote)
			last = quote.Day
		}
	}
	if kind == contract.KindStock && !req.OmitTurnover {
		history, _ := readers.shares(ctx, code, through)
		bars = dailyTurnover(bars, history, &out)
	}
	if adjust != "none" {
		events := readers.events(ctx, code, last)
		out.Tried = append(out.Tried, events.Tried...)
		out.Issues = append(out.Issues, events.Issues...)
		bars = adjustDailyBars(&out, bars, adjust, events, atListing)
		if events.Provider != "" {
			out.Provider += "+" + events.Provider
		}
		if events.Status != contract.StatusOK {
			out.Status = contract.StatusPartial
		}
	}
	if anchor > through {
		if next := slices.IndexFunc(bars, func(b Bar) bool { return b.Day > through }); next >= 0 {
			bars = bars[:next]
		}
	}
	bars = aggregateDaily(bars, period)
	if len(bars) > req.Count {
		bars = bars[len(bars)-req.Count:]
		out.Value.HistoryExhausted = false
	}
	out.Value.Code, out.Value.Adjustment, out.Value.Bars = code, adjust, bars
	out.Value.OriginalQFQ = adjust == "qfq" && out.Basis == exrights.ForwardBasis
	if len(bars) > 0 {
		last := bars[len(bars)-1]
		out.AsOf, out.Value.Provisional = last.Day, last.Provisional
	} else {
		out.Status = contract.StatusUnavailable
	}
	return out
}

func adjustDailyBars(out *resolve.Envelope[Series], bars []Bar, adjust string,
	events resolve.Envelope[exrights.Events], atListing bool) []Bar {
	var projected []Bar
	var issues []contract.Issue
	if !events.HasValue() || adjust == "hfq" && !atListing {
		out.Status = contract.StatusPartial
		issues = append(issues, contract.Issue{Code: "exrights_basis_unavailable", Severity: contract.SeverityWarn,
			Detail: "缺少除权事件或上市起点行情，复权价留空"})
	} else if adjust == "qfq" {
		out.Basis = exrights.ForwardBasis
		projected, issues = exrights.Forward(bars, events.Value.Events)
	} else {
		out.Basis = exrights.BackwardBasis
		projected, issues = exrights.Backward(bars, events.Value.Events)
	}
	out.Issues = append(out.Issues, issues...)
	if len(issues) > 0 {
		out.Status = contract.StatusPartial
	}
	// Forward preserves its existing truncation contract. The shared entry
	// also returns raw OHLC for the truncated prefix.
	missing := len(bars) - len(projected)
	for i := range bars[:missing] {
		bar := &bars[i]
		if bar.RawClose == "" {
			bar.RawOpen, bar.RawHigh, bar.RawLow, bar.RawClose = bar.Open, bar.High, bar.Low, bar.Close
		}
		bar.Open, bar.High, bar.Low, bar.Close = "", "", "", ""
	}
	return append(bars[:missing], projected...)
}

func dailyShareHistory(ctx context.Context, code, through string) (sources.ShareHistory, error) {
	archive, err := sources.LoadShareArchive(ctx)
	if err != nil {
		return sources.ShareHistory{}, err
	}
	return archive.Stock(code, min(through, archive.Through))
}

func dailyTurnover(bars []Bar, capital sources.ShareHistory, out *resolve.Envelope[Series]) []Bar {
	missing := 0
	for i := range bars {
		bar := &bars[i]
		shares := capital.On(bar.Day)
		volume, ok := dailyNumber(bar.Volume)
		if bar.VolumeUnit == "hands" {
			volume *= 100
		}
		bar.TurnoverRate, bar.TurnoverSource = "", ""
		if !shares.Valid || !ok || bar.VolumeAdjusted || bar.VolumeUnit != "hands" && bar.VolumeUnit != "shares" {
			missing++
			continue
		}
		bar.TurnoverRate = decimal(100 * volume / float64(shares.Int64))
		bar.TurnoverSource = exrights.SourceGBBQ
	}
	if missing > 0 {
		out.Issues = append(out.Issues, contract.Issue{Code: "kline_turnover_unavailable", Severity: contract.SeverityWarn,
			Detail: fmt.Sprintf("%d 根日线缺当日流通股本或成交股数，换手率留空", missing)})
	}
	return bars
}

func provisionalQuote(ctx context.Context, code, day string) (Bar, bool) {
	batch := market.ReadSecurityQuotes(ctx, nil, []string{code})
	for _, quote := range batch.Rows {
		fields := quote.Fields
		bar := Bar{Day: day, Source: quote.Provider, Provisional: true,
			Open: fields["今日开盘价"], High: fields["今日最高价"], Low: fields["今日最低价"], Close: fields["当前价格"],
			Volume: fields["成交的股票数"], VolumeUnit: "shares", Amount: fields["成交金额"], PreClose: fields["昨日收盘价"]}
		o, oo := dailyNumber(bar.Open)
		h, ho := dailyNumber(bar.High)
		l, lo := dailyNumber(bar.Low)
		c, co := dailyNumber(bar.Close)
		if quote.Code == code && fields["日期"] == day && oo && ho && lo && co && l > 0 && l <= min(o, c) && h >= max(o, c) {
			bar.RawOpen, bar.RawHigh, bar.RawLow, bar.RawClose = bar.Open, bar.High, bar.Low, bar.Close
			return bar, true
		}
	}
	return Bar{}, false
}

func dailyNumber(s string) (float64, bool) {
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && n >= 0 && !math.IsInf(n, 0)
}

func decimal(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }
