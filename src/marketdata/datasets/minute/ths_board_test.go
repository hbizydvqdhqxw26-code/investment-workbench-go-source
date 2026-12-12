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

func TestTHSBoardMinuteDoesNotUseSecurityProviders(t *testing.T) {
	const day = "2026-11-23"
	const code = "886042.TI"
	const response = `quotebridge_v6_time_bk_886042_last({"bk_886042":{"name":"存储芯片","date":"20261123","pre":"1795.250","data":"0930,1758.889,2270319000,40.418,56171724"}})`
	clock := testkit.ResolveClock(testkit.At(day+" 09:31"), testkit.Calendar{})
	fail := func(context.Context, string, int) (market.MinuteSeries, error) {
		t.Error("board request entered a securities provider")
		return market.MinuteSeries{}, errors.New("unexpected provider")
	}
	r := NewResolver(clock, nil, fail, fail, newTHSBoardProvider(clock))
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	calls := 0
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, url, _ string) ([]byte, error) {
		calls++
		if !strings.HasSuffix(url, "/bk_886042/last.js") {
			t.Errorf("wrong native identity in request: %s", url)
		}
		return []byte(response), nil
	}))

	sparks := Sparks(context.Background(), []string{" 886042.ti ", code})
	if len(sparks.Items) != 1 || calls != 1 {
		t.Fatalf("canonical selection=%+v requests=%d", sparks, calls)
	}
	item := sparks.Items[0]
	if item.Code != code || item.Provider != "同花顺" || item.Date != day || item.PreClose != 1795.25 || len(item.Points) != 1 || item.Points[0].Volume == nil || *item.Points[0].Volume != 561717.24 {
		t.Fatalf("minute provenance=%+v", item)
	}
	if older := Get(context.Background(), code, "2026-11-20"); older.Status != contract.StatusUnavailable || calls != 1 {
		t.Fatalf("past date queried latest-session endpoint: status=%s requests=%d", older.Status, calls)
	}
}
