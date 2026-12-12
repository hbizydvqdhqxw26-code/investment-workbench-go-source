package quotes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type mainRankProvider struct {
	request market.MarketRankRequest
	clock   resolve.Clock
}

func (mainRankProvider) Name() string { return "eastmoney-clist" }
func (mainRankProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: market.MainFlowRankBudget}, req.Age <= 1
}
func (p mainRankProvider) Fetch(ctx context.Context, req resolve.Request) (market.MarketRankResult, resolve.Meta, error) {
	if resolve.Offline(ctx) {
		return market.MarketRankResult{}, resolve.Meta{}, resolve.ErrNotCached
	}
	rank, err := market.FetchMainFlowRank(ctx, market.SourceJSONGet, p.request)
	rank.FetchedAt = p.clock.Now().In(p.clock.Location).Format(time.DateTime)
	return rank, resolve.Meta{Provider: p.Name(), AsOf: rank.AsOf, FetchedAt: rank.FetchedAt}, err
}

// MainRank resolves the bounded main-flow page; callers retain MainFlow fallback.
func MainRank(ctx context.Context, req market.MarketRankRequest) (market.MarketRankResult, error) {
	clock := defaultResolver().Clock.ForContext(ctx)
	spec := resolve.DatasetSpec[market.MarketRankResult]{ID: "quotes.main_rank", Basis: "eastmoney-clist-main-flow-v1", FinalizeAfter: market.MarketQuotesCloseDelay, Budget: market.MainFlowRankBudget,
		Validate: func(r resolve.Request, result market.MarketRankResult) resolve.Verdict {
			valid := result.Rows != nil && strings.HasPrefix(result.AsOf, r.Key.Date)
			for _, row := range result.Rows {
				valid = valid && strings.HasPrefix(row.AsOf, r.Key.Date) && (r.Settlement != resolve.Settled || market.SnapshotRowPostCloseOf(row, r.Key.Date))
			}
			if !valid {
				return resolve.Verdict{Issues: []contract.Issue{{Code: "rank_wrong_day", Severity: contract.SeverityError, Detail: "main-flow rank has missing or mismatched source times"}}}
			}
			return resolve.Verdict{Usable: true, Complete: true}
		}}
	r := resolve.New(spec, clock, nil, 0, mainRankProvider{request: req, clock: clock})
	env := r.Resolve(ctx, resolve.Key{Date: clock.SessionDay(spec.FinalizeAfter)})
	if !env.HasValue() {
		return env.Value, fmt.Errorf("single-page main-flow rank: %s", resolve.IssueText(env.Issues))
	}
	return env.Value, nil
}
