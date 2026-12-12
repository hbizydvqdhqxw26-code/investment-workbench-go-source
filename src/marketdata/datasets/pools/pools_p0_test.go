package pools

import (
	"context"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func TestSettledTHSBackfillsZTAmountZBAndDTFieldsAndIndustry(t *testing.T) {
	restoreInd := market.ConfigureStockIndustryLookup(func() map[string]string {
		return map[string]string{
			"sh600001": "半导体",
			"sh600010": "机器人",
		}
	})
	t.Cleanup(restoreInd)

	f := newFixture(t, "2026-11-20 20:00")
	// Add TDX rows for both ZT (600001) and ZB (600010, 600011).
	for i, provider := range f.r.Providers {
		if ths, ok := provider.(thsProvider); ok {
			ths.fetchTDX = func(_ context.Context, date string) ([]market.TDXDailyRow, error) {
				return []market.TDXDailyRow{
					{Date: date, Market: "sh", Code: "600001", Name: "甲", Close: 11.00, PrevClose: 10.00, High: 11.00, Low: 10.20, Volume: 1000, AmountYuan: 108000000},
					{Date: date, Market: "sh", Code: "600010", Name: "炸1", Close: 10.50, PrevClose: 10.00, High: 11.00, Low: 10.00, Volume: 800, AmountYuan: 85000000},
				}, nil
			}
			f.r.Providers[i] = ths
		}
	}

	snap := Snapshot(context.Background(), "2026-11-20")
	if snap.Status != contract.StatusOK || len(snap.ZT) != 1 || len(snap.ZB) != 2 {
		t.Fatalf("unexpected settled snapshot: status=%s zt=%d zb=%d err=%v", snap.Status, len(snap.ZT), len(snap.ZB), snap.Errors)
	}
	// ZT keeps THS Price=11 & ChangePct=10, backfills missing Amount & Industry.
	zt := snap.ZT[0]
	if zt.Amount == nil || *zt.Amount != 108000000 || zt.Industry != "半导体" {
		t.Fatalf("ZT backfill failed: %+v", zt)
	}
	// ZB backfills Price, ChangePct, Amount, Amplitude & Industry from the shared TDX map.
	zb := snap.ZB[0]
	if zb.Price == nil || *zb.Price != 10.50 || zb.ChangePct == nil || *zb.ChangePct != 5.0 ||
		zb.Amount == nil || *zb.Amount != 85000000 || zb.Amplitude == nil || *zb.Amplitude != 10.0 ||
		zb.Industry != "机器人" {
		t.Fatalf("ZB backfill failed: %+v", zb)
	}

	// Verify offline recompute when an old-Basis finalized record exists: zero new THS network calls!
	callsBefore := f.web.count("data.10jqka.com.cn")
	f.r.ResetMemo()
	oldRec, ok, err := f.store.Get(context.Background(), resolve.Key{Dataset: DatasetID, Date: "2026-11-20"})
	if err != nil || !ok {
		t.Fatalf("expected stored record: ok=%v err=%v", ok, err)
	}
	oldRec.Basis = "old-basis-without-backfill"
	if err := f.store.Put(context.Background(), oldRec); err != nil {
		t.Fatal(err)
	}
	f.web.thsDown = true // prove zero online THS calls!
	recomputed := Snapshot(context.Background(), "2026-11-20")
	if recomputed.Status != contract.StatusOK || recomputed.Basis != Basis || recomputed.ZT[0].Amount == nil || *recomputed.ZT[0].Amount != 108000000 {
		t.Fatalf("offline recompute failed: status=%s basis=%q zt=%+v", recomputed.Status, recomputed.Basis, recomputed.ZT)
	}
	if f.web.count("data.10jqka.com.cn") != callsBefore {
		t.Fatalf("offline recompute hit THS network: before=%d after=%d", callsBefore, f.web.count("data.10jqka.com.cn"))
	}
}

func TestToSnapshotIndustryEnrichmentDoesNotOverwriteOrMutate(t *testing.T) {
	restoreInd := market.ConfigureStockIndustryLookup(func() map[string]string {
		return map[string]string{"sh600001": "新目录行业", "sh600002": "补全行业"}
	})
	t.Cleanup(restoreInd)

	env := resolve.Envelope[market.PoolSnapshot]{
		Status: contract.StatusOK,
		Layer:  resolve.LayerFrozen,
		Value: market.PoolSnapshot{
			Date: "20261120",
			ZT: []market.PoolStock{
				{Code: "600001", Name: "保留原行业", Industry: "历史行业"},
				{Code: "600002", Name: "补行业", Industry: ""},
			},
		},
	}
	snap := ToSnapshot(env, "20261120")
	if snap.ZT[0].Industry != "历史行业" || snap.ZT[1].Industry != "补全行业" {
		t.Fatalf("unexpected industry enrichment: %+v", snap.ZT)
	}
	if env.Value.ZT[1].Industry != "" {
		t.Fatalf("ToSnapshot must not mutate cached envelope slice")
	}
}

func TestLiveStaleQuotesDoNotProduceOKOrStalePromotion(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	f.web.emDown = true
	f.web.quotesPartial = true // 盘中名单算不了，走同花顺盘中三池那条路
	for i, provider := range f.r.Providers {
		if ths, ok := provider.(thsProvider); ok {
			ths.liveQuotes = func(context.Context) ([]market.MarketSnapshotRow, bool, error) {
				v := func(x float64) *float64 { return &x }
				return []market.MarketSnapshotRow{{
					Code: "sh600001", Name: "甲", Price: v(11.00), PreClose: v(10.00), LimitUp: v(11.00),
					Amount: v(999999), AsOf: "2026-11-20 09:45:00",
				}}, true, nil
			}
			f.r.Providers[i] = ths
		}
	}
	snap := Snapshot(context.Background(), "")
	if snap.Status != contract.StatusPartial {
		t.Fatalf("stale live quotes must produce partial status, got %s (%+v)", snap.Status, snap)
	}
	if snap.Errors["YZT"] == "" || len(snap.YZT) != 0 {
		t.Fatalf("stale live quotes must mark YZT error and omit stale promotion rows, got err=%q yzt=%+v", snap.Errors["YZT"], snap.YZT)
	}
	if len(snap.ZT) > 0 && snap.ZT[0].Amount != nil {
		t.Fatalf("stale live quotes must not backfill ZT amount with expired data: %+v", snap.ZT[0])
	}
}

func TestLiveRowWithStaleAsOfRejectedForPromotionAndBackfill(t *testing.T) {
	f := newFixture(t, "2026-11-20 10:30")
	f.web.emDown = true
	f.web.quotesPartial = true // 盘中名单算不了，走同花顺盘中三池那条路
	for i, provider := range f.r.Providers {
		if ths, ok := provider.(thsProvider); ok {
			ths.liveQuotes = func(context.Context) ([]market.MarketSnapshotRow, bool, error) {
				v := func(x float64) *float64 { return &x }
				// Stale=false on envelope, but row AsOf is 09:45 (45 trading mins behind 10:30).
				return []market.MarketSnapshotRow{{
					Code: "sh600001", Name: "甲", Price: v(11.00), PreClose: v(10.00), LimitUp: v(11.00),
					Amount: v(999999), AsOf: "2026-11-20 09:45:00",
				}}, false, nil
			}
			f.r.Providers[i] = ths
		}
	}
	snap := Snapshot(context.Background(), "")
	if snap.Status != contract.StatusPartial || snap.Errors["YZT"] == "" {
		t.Fatalf("lagging live row AsOf must fail YZT promotion and return partial: status=%s err=%v", snap.Status, snap.Errors)
	}
	if len(snap.ZT) > 0 && snap.ZT[0].Amount != nil {
		t.Fatalf("lagging live row must not backfill ZT amount: %+v", snap.ZT[0])
	}
}

func TestEastmoneySettledFallbackPreservesOldBasisFinalizedRecord(t *testing.T) {
	f := newFixture(t, "2026-11-20 17:00")
	// Seed an old-basis finalized record.
	key := resolve.Key{Dataset: DatasetID, Date: "2026-11-20"}
	if err := f.store.Put(context.Background(), resolve.Record{
		Key: key, Basis: "old-basis", Payload: []byte(`{"date":"20261120","provider":"old"}`),
		Status: contract.StatusOK, Provider: "old", Finalized: true,
	}); err != nil {
		t.Fatal(err)
	}
	f.web.thsDown = true
	snap := Snapshot(context.Background(), "20261120")
	if snap.Status != contract.StatusPartial || snap.Provider != market.ProviderEastmoney {
		t.Fatalf("expected usable partial Eastmoney fallback, got status=%s provider=%s", snap.Status, snap.Provider)
	}
	rec, ok, err := f.store.Get(context.Background(), key)
	if err != nil || !ok || rec.Basis != "old-basis" || !rec.Finalized {
		t.Fatalf("Eastmoney settled fallback must not overwrite old finalized record: %+v ok=%v err=%v", rec, ok, err)
	}
}
