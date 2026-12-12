package minute

import (
	"context"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const SourceTHSBoard = "ths-board-minute"

type thsBoardProvider struct{ provider }

func newTHSBoardProvider(clock resolve.Clock) resolve.Provider[market.MinuteSeries] {
	return thsBoardProvider{provider{name: SourceTHSBoard, prio: 1, clock: clock, fetch: market.FetchTHSBoardMinutes}}
}

func (p thsBoardProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	_, board := contract.ParseTHSBoardCode(req.Key.Subject)
	return resolve.Capability{Priority: p.prio, Timeout: providerTimeout, OfflineCache: true},
		board && (req.Key.Date == SessionDay(p.clock) || req.Settlement == resolve.Settled)
}

func (p thsBoardProvider) Fetch(ctx context.Context, req resolve.Request) (market.MinuteSeries, resolve.Meta, error) {
	// The public endpoint returns the latest session only. A prior date may
	// reuse its own raw response, but must never make the latest session's request.
	if req.Key.Date != SessionDay(p.clock) {
		ctx = resolve.WithOffline(ctx)
	}
	return p.provider.Fetch(ctx, req)
}
