package breadth

import (
	"context"
	"fmt"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	SourceTDX = "tdx-daily-package"

	tdxBreadthStart = "2022-05-06"
)

// tdxProvider uses the official package exposed by a-stock-data-pro as tdx_daily_package.
type tdxProvider struct {
	fetch func(context.Context, string) ([]market.TDXDailyRow, error)
}

func (tdxProvider) Name() string { return SourceTDX }

func (tdxProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	cap := resolve.Capability{Priority: 10, Timeout: 32 * time.Second, Pace: backfillPace}
	return cap, supportsTDX(req)
}

func supportsTDX(req resolve.Request) bool {
	return req.Settlement == resolve.Settled && req.Age >= 0 && req.Age <= tdxBreadthDepth && req.Key.Date >= tdxBreadthStart
}

func (p tdxProvider) Fetch(ctx context.Context, req resolve.Request) (market.BreadthHistoryDay, resolve.Meta, error) {
	rows, err := p.fetch(ctx, req.Key.Date)
	if err != nil {
		return market.BreadthHistoryDay{}, resolve.Meta{}, err
	}
	day := market.BreadthFromTDXRows(req.Key.Date, rows)
	day.Source = SourceTDX
	return day, resolve.Meta{Provider: SourceTDX, AsOf: day.AsOf, FetchedAt: day.FetchedAt}, nil
}

// ProbeResult reports one source's capability and direct result; no row is written.
type ProbeResult struct {
	Source   string                   `json:"source"`
	Supports bool                     `json:"supports"`
	Age      int                      `json:"trading_age"`
	Status   string                   `json:"status,omitempty"`
	Data     market.BreadthHistoryDay `json:"data"`
	Issues   []contract.Issue         `json:"issues,omitempty"`
	Error    string                   `json:"error,omitempty"`
}

// Probe checks the selected source directly, optionally ignoring its declared capability.
func Probe(ctx context.Context, date, source string, force bool) ([]ProbeResult, error) {
	r := configuredResolver()
	t, err := r.Clock.ParseDay(date)
	if err != nil {
		return nil, err
	}
	date = t.Format(resolve.DateLayout)
	settlement, _ := r.Clock.SettlementOf(date, r.Spec.FinalizeAfter)
	req := resolve.Request{Key: resolve.Key{Dataset: DatasetID, Date: date}, Settlement: settlement, Age: r.Clock.TradingAge(date)}
	var results []ProbeResult
	for _, p := range r.Providers {
		if source != "" && p.Name() != source {
			continue
		}
		capability, supported := p.Supports(req)
		result := ProbeResult{Source: p.Name(), Supports: supported, Age: req.Age}
		if supported || force {
			timeout := capability.Timeout
			if timeout <= 0 {
				timeout = r.Spec.Budget
			}
			fetchCtx, cancel := context.WithTimeout(ctx, timeout)
			day, meta, err := p.Fetch(fetchCtx, req)
			cancel()
			if err != nil {
				result.Status, result.Error = contract.StatusUnavailable, err.Error()
			} else {
				verdict := r.Spec.Validate(req, day)
				result.Data = day
				result.Issues = append(meta.Issues, verdict.Issues...)
				switch {
				case !verdict.Usable:
					result.Status = contract.StatusUnavailable
				case verdict.Complete:
					result.Status = contract.StatusOK
				default:
					result.Status = contract.StatusPartial
				}
			}
		}
		results = append(results, result)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("未知的广度来源 %q", source)
	}
	return results, nil
}
