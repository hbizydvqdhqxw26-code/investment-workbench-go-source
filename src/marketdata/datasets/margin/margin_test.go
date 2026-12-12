package margin

import (
	"context"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestMarginRespectsTPlus1DisclosureAndRejectsDuplicatePages(t *testing.T) {
	store := resolve.NewMemStore()
	defer sources.Use(store)()

	// Even when 2026-11-24 data ALREADY exists upstream (e.g. historical backtest run on a later date),
	// LatestForEval(ctx, "2026-11-24") MUST NOT return 2026-11-24 because exchanges disclose T margin before open on T+1!
	day23 := []byte(`{"success":true,"result":{"pages":1,"count":2,"data":[
		{"SCODE":"000001","SECNAME":"平安银行","DATE":"2026-11-23 00:00:00","RZYE":3800132497,"RZJME":-79180768,"RZMRE":174008872,"RZCHE":253189640},
		{"SCODE":"510300","SECNAME":"沪深300ETF","DATE":"2026-11-23 00:00:00","RZYE":1000000,"RZJME":1000,"RZMRE":2000,"RZCHE":1000}
	]}}`)
	day24 := []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[
		{"SCODE":"000001","SECNAME":"平安银行","DATE":"2026-11-24 00:00:00","RZYE":9999999999,"RZJME":99999999}
	]}}`)

	clk := testkit.ResolveClock(testkit.At("2026-11-26 14:00"), testkit.Calendar{})
	r := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		if strings.Contains(endpoint, "2026-11-23") {
			return day23, nil
		}
		if strings.Contains(endpoint, "2026-11-24") {
			return day24, nil
		}
		return []byte(`{"success":false,"result":null}`), nil
	}, 0)
	defer Use(r)()

	snap, ok := LatestForEval(context.Background(), "2026-11-24")
	if !ok || snap.Date != "2026-11-23" || snap.AvailableDate != "2026-11-24" || len(snap.Rows) != 1 {
		t.Fatalf("expected T-1 (2026-11-23, available 2026-11-24), got ok=%v date=%s avail=%s rows=%d",
			ok, snap.Date, snap.AvailableDate, len(snap.Rows))
	}
	if snap.Rows[0].Code != "sz000001" || *snap.Rows[0].MarginBalance != 3800132497 {
		t.Fatalf("unexpected margin row: %+v", snap.Rows[0])
	}

	// Duplicate page 2 must be rejected and MUST NOT be persisted to RawCache!
	dupPage := []byte(`{"success":true,"result":{"pages":2,"count":2,"data":[
		{"SCODE":"000001","SECNAME":"平安银行","DATE":"2026-11-20 00:00:00","RZYE":100,"RZJME":10}
	]}}`)
	rDup := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return dupPage, nil
	}, 0)
	defer Use(rDup)()
	_, envDup := Daily(context.Background(), "2026-11-20")
	if envDup.Status == contract.StatusOK || envDup.Status == contract.StatusPartial {
		t.Fatalf("expected duplicate page 2 to fail, got status=%s", envDup.Status)
	}
	// Offline retry must NOT find any poisoned raw cache from the failed duplicate round
	if _, ok := SettledOn(context.Background(), "2026-11-20"); ok {
		t.Fatalf("expected no cached snapshot after duplicate page failure")
	}
}
