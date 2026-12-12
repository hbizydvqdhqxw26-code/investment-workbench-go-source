package lhb

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// Finalize validates a supplied observation and archives it synchronously.
// The caller owns scheduling and acquisition; this entry performs no network I/O.
func Finalize(ctx context.Context, clock resolve.Clock, store resolve.Store, value DailySnapshot, meta resolve.Meta) error {
	if store == nil {
		return resolve.ErrNoStore
	}
	spec := Spec()
	key := resolve.Key{Dataset: spec.ID, Date: value.Date}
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
