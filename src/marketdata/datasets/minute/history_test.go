package minute

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type historyTestCalendar struct{}

func (historyTestCalendar) IsTradingDay(day time.Time) (bool, bool) {
	return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday, true
}

func TestM3cTDXHistoryMinute(t *testing.T) {
	const code, day = "sz002261", "2026-12-03"
	raw, err := os.ReadFile("testdata/tdx_history_002261_20261203.json")
	if err != nil {
		t.Fatal(err)
	}
	clock := resolve.Clock{
		Now:      func() time.Time { return time.Date(2026, 12, 4, 10, 30, 0, 0, market.TradingLocation) },
		Calendar: historyTestCalendar{}, Location: market.TradingLocation,
	}
	store := resolve.NewMemStore()
	hits := 0
	fetch := func(_ context.Context, gotCode, gotDay string) ([]byte, error) {
		hits++
		if gotCode != code || gotDay != day {
			t.Errorf("unexpected outbound TDX request %s %s", gotCode, gotDay)
		}
		return raw, nil
	}
	key := resolve.Key{Subject: code, Date: day}
	online := newTDXHistoryResolver(clock, store, fetch).Resolve(t.Context(), key)
	if online.Status != contract.StatusOK || len(online.Value.Rows) != 240 {
		t.Fatalf("complete TDX day: status=%s issues=%v rows=%d", online.Status, online.Issues, len(online.Value.Rows))
	}
	rows := online.Value.Rows
	if rows[0] != (TDXHistoryPoint{Date: day, Time: "09:31:00", Seq: 1, Price: 31.15, VendorAvg: 30.1905, Volume: 225373}) ||
		rows[119].Time != "11:30:00" || rows[120].Time != "13:01:00" || rows[239].Time != "15:00:00" {
		t.Fatalf("wrong exchange time mapping or source values: %+v / %+v / %+v / %+v", rows[0], rows[119], rows[120], rows[239])
	}
	if encoded, err := json.Marshal(rows[0]); err != nil || string(encoded) !=
		`{"date":"2026-12-03","time":"09:31:00","seq":1,"price":31.15,"vendor_avg":30.1905,"volume":225373}` {
		t.Fatalf("TDX point wire fields: %s (%v)", encoded, err)
	}
	stored, found, err := store.Get(t.Context(), online.Key)
	if err != nil || !found || !stored.Finalized {
		t.Fatalf("missing finalized TDX day: %+v %v", stored.Key, err)
	}
	offline := newTDXHistoryResolver(clock, store, fetch).Resolve(resolve.WithOffline(t.Context()), key)
	if hits != 1 || offline.Status != contract.StatusOK || !reflect.DeepEqual(online.Value, offline.Value) || offline.FetchedAt != online.FetchedAt {
		t.Fatalf("offline TDX read changed or went outbound: hits=%d, status=%s", hits, offline.Status)
	}
	cold := newTDXHistoryResolver(clock, resolve.NewMemStore(), fetch).Resolve(resolve.WithOffline(t.Context()), key)
	if hits != 1 || cold.Status != contract.StatusUnavailable {
		t.Fatalf("offline TDX cache miss went outbound or invented rows: hits=%d, status=%s", hits, cold.Status)
	}
	var packet struct {
		Count int
		List  []json.RawMessage
	}
	if err := json.Unmarshal(raw, &packet); err != nil {
		t.Fatal(err)
	}
	packet.List = append(packet.List[:80], packet.List[81:]...)
	packet.Count = len(packet.List)
	short, err := json.Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	r := newTDXHistoryResolver(clock, resolve.NewMemStore(), func(context.Context, string, string) ([]byte, error) {
		hits++
		return short, nil
	})
	for _, tc := range []struct{ day, status string }{
		{day, contract.StatusUnavailable},
		{"2026-12-04", contract.StatusUnavailable},
		{"2026-11-28", contract.StatusEmpty},
		{"2026-12-07", contract.StatusUnavailable},
	} {
		result := r.Resolve(t.Context(), resolve.Key{Subject: code, Date: tc.day})
		if result.Status != tc.status || len(result.Value.Rows) != 0 {
			t.Errorf("%s status=%s rows=%d; want %s without rows", tc.day, result.Status, len(result.Value.Rows), tc.status)
		}
	}
	if hits != 2 {
		t.Fatalf("unfinished, closed or future session reached TDX: hits=%d", hits)
	}
}
