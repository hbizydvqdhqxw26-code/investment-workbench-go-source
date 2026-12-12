package minute

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const SourceTickFlow = "tickflow-index-minute"

type tickFlowProvider struct{ provider }

func newTickFlowProvider(clock resolve.Clock) resolve.Provider[market.MinuteSeries] {
	return tickFlowProvider{provider{name: SourceTickFlow, prio: 2, clock: clock}}
}

func (p tickFlowProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	index := isTrendIndex(req.Key.Subject) || isTurnoverIndex(req.Key.Subject)
	// Closed sessions can still be read from the original response after the Key is removed.
	return resolve.Capability{Priority: p.prio, Timeout: providerTimeout, OfflineCache: true},
		index && (req.Settlement == resolve.Settled || req.Age <= 1 && market.ProviderAPIKey(market.ProviderKeyTickFlow) != "")
}

func (p tickFlowProvider) Fetch(ctx context.Context, req resolve.Request) (market.MinuteSeries, resolve.Meta, error) {
	tradingDays, err := p.clock.TradingDaysBack(req.Key.Date, days)
	if err != nil {
		return market.MinuteSeries{}, resolve.Meta{}, err
	}
	p.fetch = func(ctx context.Context, code string, _ int) (market.MinuteSeries, error) {
		return market.FetchTickFlowIndexMinutes(ctx, code, tradingDays)
	}
	return p.provider.Fetch(ctx, req)
}
