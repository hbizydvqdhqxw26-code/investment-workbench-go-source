package minute

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestBKBoardMinuteUsesSharedResolverWithoutSecurityProviders(t *testing.T) {
	const day = "2026-11-25"
	const code = "BK0475"
	const response = `{"rc":0,"data":{"preKPrice":1000.0,"klines":["2026-11-25 09:30,1001,1005,1006,1000,100,100000,1002","2026-11-25 09:31,1005,1010,1011,1004,120,120000,1006"]}}`
	clock := testkit.ResolveClock(testkit.At(day+" 09:32"), testkit.Calendar{})
	fail := func(context.Context, string, int) (market.MinuteSeries, error) {
		t.Error("BK board request entered a securities provider")
		return market.MinuteSeries{}, errors.New("unexpected provider")
	}
	r := NewResolver(clock, nil, fail, fail, newBKBoardProvider(clock))
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	calls := 0
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, url, _ string) ([]byte, error) {
		calls++
		if !strings.Contains(url, "secid=90.BK0475") {
			t.Errorf("wrong BK secid in request: %s", url)
		}
		return []byte(response), nil
	}))

	sparks := Sparks(context.Background(), []string{" bk0475 ", code})
	if len(sparks.Items) != 1 || calls != 1 {
		t.Fatalf("sparks=%+v calls=%d", sparks, calls)
	}
	item := sparks.Items[0]
	if item.Code != code || item.Provider != market.TrendProviderEastmoney || item.Date != day || item.PreClose != 1000 || len(item.Points) != 2 {
		t.Fatalf("minute item=%+v", item)
	}
	if item.Points[0].Volume == nil || *item.Points[0].Volume != 100 || item.Points[1].Volume == nil || *item.Points[1].Volume != 120 {
		t.Fatalf("expected BK volume preserved, got %+v", item.Points)
	}
	// BoardContext Trend shares the exact same resolver observation (still 1 HTTP call!).
	trend, err := BoardTrend(context.Background(), "bk0475")
	if err != nil || trend.Date != day || trend.PreClose != 1000 || len(trend.Points) != 2 || calls != 1 {
		t.Fatalf("BoardTrend=%+v err=%v calls=%d", trend, err, calls)
	}
	// Past date must not query the latest-session endpoint.
	if older := Get(context.Background(), code, "2026-11-24"); older.Status != contract.StatusUnavailable || calls != 1 {
		t.Fatalf("past date queried latest-session endpoint: status=%s calls=%d", older.Status, calls)
	}
}

func TestBKBoardMinuteFinalizes240BarDayAndReadsOffline(t *testing.T) {
	const day = "2026-11-25"
	const code = "BK0475"
	// Build a complete 240-bar Eastmoney klt=1 response (09:31..11:30 + 13:01..15:00).
	var klines []string
	appendRange := func(startMin, endMin int) {
		for m := startMin; m <= endMin; m++ {
			klines = append(klines, `"`+day+` `+fmtClock(m)+`,1000,1010,1012,998,500,505000,1005"`)
		}
	}
	session := market.TradingSessionBounds()
	appendRange(session.Open+1, session.MorningClose)
	appendRange(session.AfternoonOpen+1, session.Close)
	body := []byte(`{"rc":0,"data":{"preKPrice":1000.0,"klines":[` + strings.Join(klines, ",") + `]}}`)

	store := resolve.NewMemStore()
	clock := testkit.ResolveClock(testkit.At(day+" 15:20"), testkit.Calendar{})
	fail := func(context.Context, string, int) (market.MinuteSeries, error) {
		return market.MinuteSeries{}, errors.New("unexpected security provider")
	}
	calls := 0
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, url, _ string) ([]byte, error) {
		calls++
		if !strings.Contains(url, "lmt=250") {
			t.Errorf("expected lmt=250 in BK kline URL, got %s", url)
		}
		return body, nil
	}))

	r1 := NewResolver(clock, store, fail, fail, newBKBoardProvider(clock))
	r1.Breaker = resolve.NewBreaker()
	env1 := r1.Resolve(context.Background(), resolve.Key{Subject: code, Date: day})
	if env1.Status != contract.StatusOK || len(env1.Value.Rows) != 240 || calls != 1 {
		t.Fatalf("expected settled 240-bar BK minute to finalize OK, got status=%s rows=%d issues=%+v calls=%d", env1.Status, len(env1.Value.Rows), env1.Issues, calls)
	}
	if env1.Value.Rows[0].Volume == nil || *env1.Value.Rows[0].Volume != 500 || env1.Value.Rows[0].Amount == nil || *env1.Value.Rows[0].Amount != 505000 {
		t.Fatalf("expected volume and amount preserved: %+v", env1.Value.Rows[0])
	}

	// Brand-new resolver with network down must read finalized frozen record with 0 network calls.
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		calls++
		return nil, errors.New("network down")
	}))
	r2 := NewResolver(clock, store, fail, fail, newBKBoardProvider(clock))
	r2.Breaker = resolve.NewBreaker()
	env2 := r2.Resolve(context.Background(), resolve.Key{Subject: code, Date: day})
	if env2.Status != contract.StatusOK || env2.Layer != resolve.LayerFrozen || len(env2.Value.Rows) != 240 || calls != 1 {
		t.Fatalf("fresh offline resolver failed to read frozen BK minute: status=%s layer=%s rows=%d calls=%d", env2.Status, env2.Layer, len(env2.Value.Rows), calls)
	}
}

func fmtClock(mod int) string {
	h, m := mod/60, mod%60
	return string([]byte{byte('0' + h/10), byte('0' + h%10), ':', byte('0' + m/10), byte('0' + m%10)})
}
