package screener

import (
	"context"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/financials"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// financialLookbackTradingDays matches financials.LatestStored's 10-trading-day
// freshness window so stale archived financials beyond the window stay Unknown
// instead of silently triggering hits or dynamic-board entries.
const financialLookbackTradingDays = 10

// FinancialRowsOn selects the newest observable report for each candidate
// within the 10-trading-day lookback window ending on the evaluation day.
// Historical scans only read complete finalized snapshots whose own date is at
// or before the evaluation day; an undisclosed row is skipped so an earlier
// in-window snapshot can still supply a known report for that stock.
func FinancialRowsOn(ctx context.Context, day, sessionDay string, codes []string) (map[string]financials.Row, []string, string) {
	if _, err := time.Parse(time.DateOnly, day); err != nil || len(codes) == 0 {
		return nil, nil, ""
	}
	wanted := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		wanted[code] = struct{}{}
	}
	rows := make(map[string]financials.Row)
	var providers []string
	var warning string
	add := func(snap financials.MarketSnapshot, provider string) {
		asOf := market.SnapshotTradeDate(snap.AsOf)
		if asOf == "" || asOf > day {
			return
		}
		before := len(rows)
		for _, row := range snap.Rows {
			code, ok := contract.NormalizeCode(row.Code)
			if _, needed := wanted[code]; !ok || !needed {
				continue
			}
			notice, report := market.SnapshotTradeDate(row.NoticeDate), market.SnapshotTradeDate(row.ReportDate)
			if notice > day || report > day || (notice == "" && row.NoticeDate != "") || (report == "" && row.ReportDate != "") {
				continue
			}
			rows[code] = row
			delete(wanted, code)
		}
		if len(rows) > before {
			if provider == "" {
				provider = snap.Provider
			}
			if provider != "" && (len(providers) == 0 || providers[len(providers)-1] != provider) {
				providers = append(providers, provider)
			}
		}
	}
	if day == sessionDay && !resolve.Offline(ctx) {
		snap, env := financials.AsOf(ctx, day)
		if snap.AsOf == day && (env.Status == contract.StatusOK || env.Status == contract.StatusPartial) {
			add(snap, env.Provider)
		} else {
			var reasons []string
			for _, attempt := range env.Tried {
				if attempt.Detail != "" {
					reasons = append(reasons, attempt.Provider+" "+attempt.Detail)
				}
			}
			if len(reasons) == 0 {
				reasons = append(reasons, resolve.IssueText(env.Issues))
			}
			warning = strings.Join(reasons, "；")
		}
	}
	if len(wanted) == 0 {
		return rows, providers, ""
	}
	local := resolve.WithOffline(ctx)
	clk := ScanClock(ctx).ForContext(local)
	dates, err := clk.TradingDaysBack(day, financialLookbackTradingDays)
	if err != nil && len(dates) == 0 {
		return rows, providers, warning
	}
	archive := resolve.New(financials.Spec(), clk, sources.Cache().Store, 0)
	stored, _ := archive.Stored(local, dates)
	for _, date := range dates {
		if len(wanted) == 0 || local.Err() != nil {
			break
		}
		env, ok := stored[date]
		if !ok || env.Layer != resolve.LayerFrozen || env.Status != contract.StatusOK {
			continue
		}
		record, found, readErr := archive.Store.Get(local, env.Key)
		if readErr != nil || !found || !record.Finalized {
			continue
		}
		v := archive.Spec.Validate(resolve.Request{Key: env.Key}, env.Value)
		if !v.Usable || !v.Complete {
			continue
		}
		add(env.Value, env.Provider)
	}
	if len(wanted) == 0 {
		warning = ""
	}
	return rows, providers, warning
}
