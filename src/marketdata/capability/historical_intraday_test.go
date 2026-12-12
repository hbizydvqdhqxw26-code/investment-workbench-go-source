package capability

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/tidwall/gjson"
)

type intradayNoHTTP struct{ t *testing.T }

func (rt intradayNoHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.t.Errorf("unexpected upstream HTTP: %s", req.URL.Host)
	return nil, fmt.Errorf("offline")
}

func TestM3cHistoricalBarsMinuteAnd1m(t *testing.T) {
	const code, day = "sz002261", "2026-12-03"
	t.Setenv("WB_SNAPSHOT_CONFIG", filepath.Join(t.TempDir(), "absent.json"))
	t.Setenv("TICKFLOW_API_KEY", "")
	t.Cleanup(resolve.FreezeSystemNow(time.Date(2026, 12, 4, 16, 0, 0, 0, market.TradingLocation)))
	t.Cleanup(market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
		t.Errorf("unexpected offline getter: %s", endpoint)
		return nil, fmt.Errorf("offline")
	}, intradayNoHTTP{t}))
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	for _, test := range []struct {
		period, source, path, first, columns string
		cutRows, fullRows                    int
	}{
		{"minute", minute.SourceTDXHistory, "../datasets/minute/testdata/tdx_history_002261_20261203.json", "09:31:00",
			`["time","seq","price","vendor_avg","volume"]`, 60, 240},
		{"1m", kline.SourceMinuteBars, "../datasets/kline/testdata/tickflow_1m_002261_20261203.json", "09:30:00",
			`["time","open","high","low","close","volume","amount","cum_vwap"]`, 61, 241},
	} {
		t.Run(test.period, func(t *testing.T) {
			body, err := os.ReadFile(test.path)
			if err != nil {
				t.Fatal(err)
			}
			if err := sources.Cache().Keep(t.Context(), test.source, day, code, body); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				cut, last string
				count     int
			}{{"10:30", "10:30:00", test.cutRows}, {"", "15:00:00", test.fullRows}} {
				raw, err := HistoricalBars(resolve.WithOffline(t.Context()), HistoricalBarsInput{
					Code: code, Period: test.period, StartDate: day, EndDate: day, Time: tc.cut,
				})
				if err != nil {
					t.Fatal(err)
				}
				doc := gjson.ParseBytes(raw)
				state := doc.Get("data.current_state")
				rows := state.Get("rows").Array()
				if doc.Get("status").String() != contract.StatusOK || doc.Get("provider").String() != test.source ||
					len(raw) > DefaultPacketMaxBytes || len(rows) != tc.count || state.Get("columns").Raw != test.columns {
					t.Fatalf("period=%s cut=%s status=%s bytes=%d rows=%d columns=%s errors=%s", test.period, tc.cut, doc.Get("status"), len(raw), len(rows), state.Get("columns"), doc.Get("errors"))
				}
				if rows[0].Get("0").String() != test.first || rows[len(rows)-1].Get("0").String() != tc.last || doc.Get("as_of").String() != day+" "+tc.last {
					t.Fatalf("wrong cutoff or disclosure: first=%s last=%s as_of=%s", rows[0], rows[len(rows)-1], doc.Get("as_of"))
				}
			}
		})
	}
}
