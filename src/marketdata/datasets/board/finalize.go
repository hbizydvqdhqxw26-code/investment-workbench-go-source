package board

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"strings"
)

// Finalize validates a supplied observation and archives it synchronously.
// The caller owns scheduling and acquisition; this entry performs no network I/O.
func Finalize(ctx context.Context, clock resolve.Clock, store resolve.Store, value market.BKConstituentsFetch, meta resolve.Meta) error {
	if store == nil {
		return resolve.ErrNoStore
	}
	spec := newConstituentsResolver(clock, store).Spec
	key := resolve.Key{Dataset: spec.ID, Subject: value.Code, Date: strings.Split(value.AsOf, " ")[0]}
	settlement, known := clock.SettlementOf(key.Date, spec.FinalizeAfter)
	if !known || settlement != resolve.Settled {
		return fmt.Errorf("observation date is not settled: %s", key.Date)
	}
	verdict := spec.Validate(resolve.Request{Key: key, Settlement: settlement}, value)
	if !verdict.Usable || !verdict.Complete {
		return fmt.Errorf("incomplete observation: %v", verdict.Issues)
	}
	if meta.Provider == "" || meta.AsOf == "" || meta.FetchedAt == "" {
		return fmt.Errorf("observation provenance is required")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return store.Put(ctx, resolve.Record{Key: key, Payload: raw, Status: contract.StatusOK, Provider: meta.Provider, Basis: spec.Basis, AsOf: meta.AsOf, FetchedAt: meta.FetchedAt, Issues: meta.Issues, Finalized: true})
}
