package kline

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type minuteCalendar struct{}

func (minuteCalendar) IsTradingDay(time.Time) (bool, bool) { return true, true }

type minuteTransport func(*http.Request) (*http.Response, error)

func (tr minuteTransport) RoundTrip(req *http.Request) (*http.Response, error) { return tr(req) }

func TestM3cTickFlowNative1m(t *testing.T) {
	const code, day = "sz002261", "2026-12-03"
	raw, err := os.ReadFile("testdata/tickflow_1m_002261_20261203.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(market.UseProviderKeysFile(filepath.Join(t.TempDir(), "keys.json")))
	t.Setenv("TICKFLOW_API_KEY", "test-minute-key")
	requests := 0
	body := raw
	t.Cleanup(market.UseSourceTransport(minuteTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		query := req.URL.Query()
		if req.URL.Host != "api.tickflow.org" || req.URL.Path != "/v1/klines/batch" ||
			query.Get("symbols") != "002261.SZ" || query.Get("period") != "1m" || query.Get("adjust") != "none" ||
			query.Get("start_time") != "1796227200000" || query.Get("end_time") != "1796313599999" ||
			req.Header.Get("X-API-Key") != "test-minute-key" {
			t.Errorf("incorrect native 1m request: %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})))
	clock := resolve.Clock{
		Now:      func() time.Time { return time.Date(2026, 12, 4, 16, 0, 0, 0, market.TradingLocation) },
		Calendar: minuteCalendar{}, Location: market.TradingLocation,
	}
	store := resolve.NewMemStore()
	key := resolve.Key{Subject: code, Date: day}
	online := newMinuteBarsResolver(clock, store).Resolve(t.Context(), key)
	if online.Status != contract.StatusOK || len(online.Value.Rows) != 241 {
		t.Fatalf("native 1m day: status=%s issues=%v tried=%v rows=%d", online.Status, online.Issues, online.Tried, len(online.Value.Rows))
	}
	rows := online.Value.Rows
	high, low := rows[0].High, rows[0].Low
	for _, row := range rows {
		high, low = max(high, row.High), min(low, row.Low)
	}
	last := rows[len(rows)-1]
	// Independent unadjusted daily data in the source audit: O/H/L/C 30/32.5/29.56/30.88.
	if rows[0].Time != "09:30:00" || rows[0].Open != 30 || high != 32.5 || low != 29.56 || last.Close != 30.88 ||
		rows[0].Volume != 54691 || rows[0].Amount != 164073000 || last.CumVWAP == nil || math.Abs(*last.CumVWAP-31.342314827566724) > 1e-10 {
		t.Fatalf("native fields, daily extremes or cumulative VWAP changed: first=%+v high=%v low=%v last=%+v", rows[0], high, low, last)
	}
	t.Setenv("TICKFLOW_API_KEY", "")
	offline := newMinuteBarsResolver(clock, store).Resolve(resolve.WithOffline(t.Context()), key)
	if requests != 1 || offline.Status != contract.StatusOK || !reflect.DeepEqual(online.Value, offline.Value) {
		t.Fatalf("offline 1m changed or went outbound: status=%s requests=%d", offline.Status, requests)
	}
	missing := newMinuteBarsResolver(clock, resolve.NewMemStore()).Resolve(t.Context(), key)
	var tried string
	if len(missing.Tried) > 0 {
		attempts, _ := json.Marshal(missing.Tried)
		tried = string(attempts)
	}
	if requests != 1 || missing.Status != contract.StatusUnavailable || !strings.Contains(tried, "TickFlow Key") {
		t.Fatalf("no Key has to refuse native 1m without a fallback: %+v, requests=%d", missing, requests)
	}
	var data struct {
		Data map[string]map[string][]json.RawMessage
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	for field, values := range data.Data["002261.SZ"] {
		data.Data["002261.SZ"][field] = values[1:]
	}
	body, err = json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TICKFLOW_API_KEY", "test-minute-key")
	partial := newMinuteBarsResolver(clock, resolve.NewMemStore()).Resolve(t.Context(), key)
	if partial.Status != contract.StatusPartial || len(partial.Value.Rows) != 240 {
		t.Fatalf("missing open should return observed native bars as partial: %+v", partial.Issues)
	}
	for _, row := range partial.Value.Rows {
		if row.CumVWAP != nil {
			t.Fatalf("fabricated cumulative VWAP without opening data at %s", row.Time)
		}
	}
}
