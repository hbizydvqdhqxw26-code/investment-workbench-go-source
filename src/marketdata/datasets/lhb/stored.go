package lhb

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"strings"
)

// The pre-code-v2 record contains the same disclosed amounts and reasons.
// Replay only that known schema through the current code contract; other bases remain misses.
type storedCodeProvider struct{ store resolve.Store }

func (storedCodeProvider) Name() string { return "lhb-stored-code-v1" }
func (storedCodeProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	return resolve.Capability{Priority: 0, Timeout: Spec().Budget, OfflineCache: true}, req.Settlement == resolve.Settled && req.Key.Subject == ""
}
func (p storedCodeProvider) Fetch(ctx context.Context, req resolve.Request) (DailySnapshot, resolve.Meta, error) {
	if p.store == nil {
		return DailySnapshot{}, resolve.Meta{}, resolve.ErrNoStore
	}
	rec, ok, err := p.store.Get(ctx, resolve.Key{Dataset: DatasetID, Date: req.Key.Date})
	if err != nil {
		return DailySnapshot{}, resolve.Meta{}, err
	}
	if !ok || !rec.Finalized || rec.Basis != strings.TrimSuffix(Basis, "+code-v2") {
		return DailySnapshot{}, resolve.Meta{}, resolve.ErrNotCached
	}
	var snap DailySnapshot
	if err = json.Unmarshal(rec.Payload, &snap); err != nil {
		return snap, resolve.Meta{}, err
	}
	for i := range snap.Rows {
		code, ok := contract.NormalizeCode(snap.Rows[i].Code)
		if !ok {
			return snap, resolve.Meta{}, fmt.Errorf("invalid archived code %q", snap.Rows[i].Code)
		}
		snap.Rows[i].Code = code
	}
	return snap, resolve.Meta{Provider: rec.Provider, AsOf: rec.AsOf, FetchedAt: rec.FetchedAt}, nil
}
