package minute

import (
	"context"
	"fmt"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// HistorySeries is one session of native intraday facts.
type HistorySeries[T any] struct {
	Rows     []T
	AsOf     string
	Complete bool
}

type historyProvider[T any] struct {
	name       string
	cache      resolve.RawCache
	closedOnly bool
	fetch      func(context.Context, string, string) ([]byte, error)
	decode     func([]byte, string, string) (HistorySeries[T], error)
}

// NewHistoryResolver gives the two native intraday datasets the same finalized raw input and replay rules.
func NewHistoryResolver[T any](clock resolve.Clock, store resolve.Store, dataset, basis, source string, closedOnly bool,
	fetch func(context.Context, string, string) ([]byte, error),
	decode func([]byte, string, string) (HistorySeries[T], error),
) *resolve.Resolver[HistorySeries[T]] {
	spec := resolve.DatasetSpec[HistorySeries[T]]{
		ID: dataset, Basis: basis, FinalizeAfter: finalizeAfter, Budget: providerTimeout,
		Validate: func(_ resolve.Request, value HistorySeries[T]) resolve.Verdict {
			verdict := resolve.Verdict{Usable: len(value.Rows) > 0, Complete: value.Complete}
			if verdict.Usable && !verdict.Complete {
				verdict.Issues = []contract.Issue{{Code: "intraday_gap", Severity: contract.SeverityWarn, Detail: "原生分钟行情未覆盖完整交易时段"}}
			}
			return verdict
		},
	}
	provider := historyProvider[T]{name: source, cache: resolve.RawCache{Store: store, Now: clock.Now},
		closedOnly: closedOnly, fetch: fetch, decode: decode}
	return resolve.New(spec, clock, store, 0, provider)
}

func (p historyProvider[T]) Name() string { return p.name }

func (p historyProvider[T]) Supports(_ resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 1, Timeout: providerTimeout, OfflineCache: true}, true
}

func (p historyProvider[T]) Fetch(ctx context.Context, req resolve.Request) (HistorySeries[T], resolve.Meta, error) {
	settled := req.Settlement == resolve.Settled
	if p.closedOnly && !settled {
		return HistorySeries[T]{}, resolve.Meta{}, fmt.Errorf("无时间戳的历史分时须等当日收盘定稿后查询")
	}
	ctx, fetched := resolve.WithFetchRecord(ctx)
	code, day := req.Key.Subject, req.Key.Date
	read := func(ctx context.Context) ([]byte, error) { return p.fetch(ctx, code, day) }
	body, cached, err := p.cache.GetVerified(ctx, p.name, day, code, settled, read)
	if err != nil {
		return HistorySeries[T]{}, resolve.Meta{}, err
	}
	value, err := p.decode(body, code, day)
	if cached && !resolve.Offline(ctx) && (err != nil || !value.Complete) {
		body, _, err = p.cache.GetVerified(ctx, p.name, day, code, false, read)
		if err == nil {
			value, err = p.decode(body, code, day)
		}
		cached = false
	}
	if err != nil {
		return HistorySeries[T]{}, resolve.Meta{}, err
	}
	if settled && value.Complete && !cached {
		_ = p.cache.Keep(ctx, p.name, day, code, body)
	}
	return value, resolve.Meta{Provider: p.name, AsOf: value.AsOf, FetchedAt: fetched.Latest()}, nil
}
