package quotes

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestM3bQuotesSuspendedRank(t *testing.T) {
	const day = "2026-11-20"
	ptr := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		name string
		row  market.MarketSnapshotRow
		want string
	}{
		{"confirmed suspension", market.MarketSnapshotRow{
			Suspended: true, Price: ptr(10), PreClose: ptr(10), Volume: ptr(0), Amount: ptr(0),
			AsOf: day + " 14:30:00",
		}, contract.StatusOK},
		{"active intraday row", market.MarketSnapshotRow{
			Price: ptr(11), Open: ptr(10), High: ptr(11), Low: ptr(10), PreClose: ptr(10),
			ChangePct: ptr(10), Volume: ptr(1), Amount: ptr(1100), Turnover: ptr(2), FloatMV: ptr(1e8), TotalMV: ptr(2e8),
			AsOf: day + " 14:30:00",
		}, contract.StatusPartial},
		{"contradictory suspension flag", market.MarketSnapshotRow{
			Suspended: true, Price: ptr(11), PreClose: ptr(10), ChangePct: ptr(10), Volume: ptr(0),
			Amount: ptr(1100), AsOf: day + " 14:30:00",
		}, contract.StatusPartial},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := resolve.NewMemStore()
			t.Cleanup(sources.Use(store))
			t.Cleanup(sources.UseShareCapitalOn(nil))
			oldTDX := sources.TDXFetch
			t.Cleanup(func() { sources.TDXFetch = oldTDX })
			sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
				return nil, errors.New("fixture does not publish a daily package")
			}
			q := quotesOn(day)
			active := &q.Rows[0]
			active.Price, active.PreClose, active.Open, active.High, active.Low = ptr(11), ptr(10), ptr(10), ptr(11), ptr(10)
			active.Volume, active.Amount, active.Turnover, active.FloatMV, active.TotalMV = ptr(1), ptr(1100), ptr(1), ptr(1e8), ptr(2e8)
			tc.row.Code = "sh600001"
			q.Rows = append(q.Rows, tc.row)
			q.Universe = 2
			online := func(context.Context) (market.MarketQuotes, error) { return q, nil }
			noSource := func(context.Context) (market.MarketQuotes, error) {
				return market.MarketQuotes{}, errors.New("no quote response")
			}
			setup(t, day+" 18:00", fake{tencent: online, eastmoney: noSource}, store)
			assertRank := func(ctx context.Context) {
				t.Helper()
				got, state := Get(ctx)
				rank := market.RankFrom(got, state, market.MarketRankRequest{Field: "change_pct"})
				if len(rank.Rows) == 0 || state.Stale || state.Partial != (tc.want == contract.StatusPartial) ||
					(rank.Error != "") != (tc.want == contract.StatusPartial) {
					t.Fatalf("rank status for %s: state=%+v rank=%+v", tc.want, state, rank)
				}
				if len(rank.Rows) != 1 || rank.Rows[0].Code != active.Code {
					t.Fatalf("anomaly reached the rank: %+v", rank.Rows)
				}
			}
			assertRank(t.Context())
			rec, found, err := store.Get(t.Context(), resolve.Key{Dataset: DatasetID, Date: day})
			if err != nil || !found || rec.Finalized != (tc.want == contract.StatusOK) || rec.Status != tc.want {
				t.Fatalf("record finalized=%t status=%s found=%t err=%v", rec.Finalized, rec.Status, found, err)
			}
			setup(t, day+" 18:00", fake{tencent: noSource, eastmoney: noSource}, store)
			assertRank(resolve.WithOffline(t.Context()))
		})
	}
}

func TestM3bQuotesRebuildOfflineFromDailyPackage(t *testing.T) {
	const day = "2026-11-20"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	oldTDX := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldTDX })
	sources.TDXFetch = func(_ context.Context, date string) ([]market.TDXDailyRow, error) {
		rows := []market.TDXDailyRow{{Date: date, Market: "sh", Code: "600000", Name: "样本",
			Open: 10, High: 11, Low: 10, Close: 11, PrevClose: 10, Volume: 100, AmountYuan: 1100}}
		for _, code := range market.TrendIndexCodes() {
			rows = append(rows, market.TDXDailyRow{Date: date, Market: code[:2], Code: code[2:],
				Close: 101, PrevClose: 100, AmountYuan: 2e9})
		}
		return rows, nil
	}
	if _, err := sources.TDXDay(t.Context(), day, true); err != nil {
		t.Fatal(err)
	}
	if _, err := sources.TDXIndexDay(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		t.Error("offline rebuild attempted to download the daily package")
		return nil, resolve.ErrNotCached
	}
	t.Cleanup(sources.UseShareCapitalOn(func(ctx context.Context, date string) (map[string]market.ShareCapital, error) {
		if !resolve.Offline(ctx) || date != day {
			t.Errorf("share capital must be read locally for %s: %s", day, date)
		}
		return map[string]market.ShareCapital{"sh600000": {Float: 5000, Total: 10000}}, nil
	}))
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		t.Error("offline rebuild attempted to download quote JSON")
		return nil, resolve.ErrNotCached
	}, offlineRankTransport{t}))
	clock := testkit.ResolveClock(testkit.At(day+" 20:00"), testkit.Calendar{})
	t.Cleanup(Use(NewResolver(clock, store, names, market.FetchMarketQuotes)))
	q, state := Get(resolve.WithOffline(t.Context()))
	if q.Provider != SourceTDX || state.Partial || state.Stale || state.Error != "" || len(q.Rows) != 1 ||
		q.Rows[0].Turnover == nil || *q.Rows[0].Turnover != 2 {
		t.Fatalf("offline rank source: provider=%s rows=%+v state=%+v", q.Provider, q.Rows, state)
	}
}

type offlineRankTransport struct{ t *testing.T }

func (rt offlineRankTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.t.Errorf("offline rebuild attempted %s", r.URL)
	return nil, resolve.ErrNotCached
}
