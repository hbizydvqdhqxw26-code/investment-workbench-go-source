package board

import (
	"encoding/json"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestM3dBoardMembersOfflineReusesFinalized(t *testing.T) {
	const code, day, next = "BK0475", "2026-12-03", "2026-12-04"
	store := resolve.NewMemStore()
	ds := New(testkit.ResolveClock(testkit.At("2026-12-06 20:00"), testkit.Calendar{}), store, nil)
	snap := market.BKConstituentsFetch{Code: code, State: contract.StatusOK, Total: 1, Provider: "东财板块成分(getbkzj)",
		AsOf: day + " 15:00:00", FetchedAt: day + " 17:01:00",
		Rows: []market.BKConstituentStock{{Code: "600519", Name: "样本", Price: 12, ChangePercent: 4, Volume: 1, DealAmount: 1200}}}
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	key := resolve.Key{Dataset: ConstituentsDatasetID, Subject: code, Date: day}
	if err := store.Put(t.Context(), resolve.Record{Key: key, Basis: ConstituentsBasis, Payload: data, Finalized: true,
		Status: snap.State, Provider: snap.Provider, AsOf: snap.AsOf, FetchedAt: snap.FetchedAt}); err != nil {
		t.Fatal(err)
	}
	replay := func() market.BKConstituentsFetch { return ds.Constituents(resolve.WithOffline(t.Context()), code) }
	got := replay()
	if got.State != contract.StatusOK || got.Provider != snap.Provider || got.AsOf != snap.AsOf || got.FetchedAt != snap.FetchedAt ||
		len(got.Rows) != 1 || got.Rows[0] != snap.Rows[0] {
		t.Fatalf("same day lost finalized quote: %+v", got)
	}
	raw, err := json.Marshal([]market.TDXDailyRow{{Code: "600519", Market: "sh", Close: 13, PrevClose: 12, Volume: 200, AmountYuan: 2600}})
	if err != nil {
		t.Fatal(err)
	}
	cache := resolve.RawCache{Store: store}
	if err = cache.Keep(t.Context(), "tdx.day", next, "rows", raw); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sources.Use(store))
	got = replay()
	if got.State != contract.StatusPartial || got.AsOf != next || got.Errors["membership_date"] != day ||
		len(got.Rows) != 1 || got.Rows[0].Price != 13 {
		t.Fatalf("cross-day projection did not disclose old membership: %+v", got)
	}
}
