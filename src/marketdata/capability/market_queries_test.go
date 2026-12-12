package capability

import (
	"context"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

func TestMarketRankToolPreservesTimesCoverageAndUnknown(t *testing.T) {
	const quoteTime = "2026-11-13 15:34:33"
	const fetched = "2026-11-15 14:08:10"
	var zero float64
	var req market.MarketRankRequest
	p, err := readMarketRank(t.Context(), MarketRankInput{Boards: []string{"主板"}, Limit: 1, ExcludeST: true},
		func(in market.MarketRankRequest) market.MarketRankResult {
			req = in
			return market.MarketRankResult{Field: in.Field, Provider: "东财", AsOf: quoteTime, FetchedAt: fetched,
				Universe: 3, Quoted: 3, Matched: 2, Rows: []market.MarketSnapshotRow{
					{Code: "sh600519", AsOf: quoteTime, Volume: &zero},
				}}
		})
	if err != nil || p.Status != "ok" || req.Field != "change_pct" || req.Limit != 1 || !req.ExcludeST ||
		len(req.Boards) != 1 || p.AsOf == nil || *p.AsOf != quoteTime || p.FetchedAt == nil || *p.FetchedAt != fetched {
		t.Fatalf("rank: %+v, request: %+v, error %v", p, req, err)
	}
	if evidence := p.Data.Evidence.(map[string]any); evidence["truncated"] != true || evidence["returned"] != 1 {
		t.Fatalf("coverage: %v", evidence)
	}
	raw, err := p.JSON()
	if err != nil || !strings.Contains(string(raw), `"price":null`) || !strings.Contains(string(raw), `"volume":0`) {
		t.Fatalf("zero and unknown must differ: %s, %v", raw, err)
	}
}

func TestMarketRankToolDistinguishesAbsentPartialEmptyAndStale(t *testing.T) {
	available := market.MarketRankResult{Field: "change_pct", Quoted: 3, Universe: 3,
		Rows: []market.MarketSnapshotRow{}, AsOf: "2026-11-13 15:00:00", FetchedAt: "2026-11-15 14:08:10"}
	for _, tc := range []struct {
		name, want string
		edit       func(*market.MarketRankResult)
	}{
		{"missing", "unavailable", func(r *market.MarketRankResult) { r.Quoted = 0 }},
		{"empty", "empty", func(r *market.MarketRankResult) {}},
		{"partial", "partial", func(r *market.MarketRankResult) { r.Universe = 4 }},
		{"confirmed empty keeps ok", "empty", func(r *market.MarketRankResult) { r.Universe = 4; r.EmptyCount = 1 }},
		{"stale", "stale", func(r *market.MarketRankResult) { r.Stale, r.Error = true, "source timeout" }},
		{"mismatched query", "unavailable", func(r *market.MarketRankResult) { r.Field = "speed" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := available
			tc.edit(&res)
			p, err := readMarketRank(t.Context(), MarketRankInput{Boards: []string{"科创板"}},
				func(market.MarketRankRequest) market.MarketRankResult { return res })
			if err != nil || p.Status != tc.want || ((p.Data == nil) != (tc.want == "unavailable")) {
				t.Fatalf("rank: %+v, %v", p, err)
			}
			if _, err := p.JSON(); err != nil {
				t.Fatal(err)
			}
		})
	}
	invalid, err := readMarketRank(t.Context(), MarketRankInput{Field: "unknown", Limit: 101, Boards: []string{"other"}}, nil)
	if err != nil || len(invalid.Errors) != 3 || invalid.Data != nil {
		t.Fatalf("rank should reject invalid parameters without fetching: %+v, %v", invalid, err)
	}
}

func TestMinuteSparksToolPreservesSourcePointsAndRejectsMismatchingDay(t *testing.T) {
	var price = 10.25
	const date = "2026-11-13"
	const fetched = "2026-11-15 14:08:04"
	p, err := readMinuteSparks(t.Context(), MinuteSparksInput{Codes: []string{"600519.SH", "sz000001", "bj920007", "sh600519"}},
		func(codes []string) market.MinuteSparks {
			if strings.Join(codes, ",") != "sh600519,sz000001,bj920007" {
				t.Errorf("unexpected requested codes: %v", codes)
			}
			return market.MinuteSparks{TradeDate: date, FetchedAt: fetched, Errors: map[string]string{"bj920007": "source error"},
				Items: []market.MinuteSpark{
					{Code: "sz000001", Date: "2026-11-12", PreClose: 9, Provider: "腾讯", Points: []market.MinutePoint{{Time: "14:01", Price: &price}}},
					{Code: "sh600519", Date: date, PreClose: 9.88, Provider: "东财", Points: []market.MinutePoint{
						{Time: "15:29", Price: &price}, {Time: "15:30", Price: nil},
					}},
				}}
		})
	if err != nil || p.Status != "partial" || p.AsOf == nil || *p.AsOf != date+" 15:29:00" ||
		p.FetchedAt == nil || *p.FetchedAt != fetched || p.Errors["bj920007"] != "source error" || p.Errors["sz000001"] == "" ||
		p.Provider == nil || *p.Provider != "东财" {
		t.Fatalf("sparks: %+v, error %v", p, err)
	}
	if items := p.Data.Process.([]market.MinuteSpark); len(items) != 1 || items[0].Points[1].Price != nil {
		t.Fatalf("points: %+v", items)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatal(err)
	}

	empty, err := readMinuteSparks(t.Context(), MinuteSparksInput{Codes: []string{"sh600519"}},
		func([]string) market.MinuteSparks {
			return market.MinuteSparks{TradeDate: date, Items: []market.MinuteSpark{}}
		})
	if err != nil || empty.Status != "unavailable" || empty.Data != nil || empty.Errors["sh600519"] == "" || empty.Provider != nil {
		t.Fatalf("empty transport isn't a known empty source: %+v, %v", empty, err)
	}
	for _, codes := range [][]string{nil, make([]string, 41), {"000001"}, {"sh399001"}, {"sz510300"}, {"sh159915"}, {"sz920223"}, {"0.600519"}, {"BK0545"}} {
		invalid, err := readMinuteSparks(t.Context(), MinuteSparksInput{Codes: codes}, nil)
		if err != nil || len(invalid.Errors) == 0 || invalid.Data != nil {
			t.Fatalf("sparks should reject invalid input without fetching: %+v, %v", invalid, err)
		}
	}
}

func TestMinuteSparksToolNormalizesExplicitInstrumentsAndReportsActualProviders(t *testing.T) {
	const date = "2026-11-13"
	price := 10.25
	p, err := readMinuteSparks(t.Context(), MinuteSparksInput{
		Codes: []string{"sh000001", "0.399001", "510300.SH", "sz159915", "899050.BJ", "399001.SZ", "0.899050"},
	}, func(codes []string) market.MinuteSparks {
		if want := "sh000001,sz399001,sh510300,sz159915,bj899050"; strings.Join(codes, ",") != want {
			t.Errorf("normalized codes: got %v, want %s", codes, want)
		}
		res := market.MinuteSparks{TradeDate: date, FetchedAt: date + " 15:07:00", Errors: map[string]string{"159915.SZ": "保留上一份分时"}}
		for _, pair := range [][2]string{
			{"SH000001", "腾讯"}, {"sz399001", "腾讯"}, {"sh510300", "东财"},
			{"sz159915", "东财"}, {"bj899050", "TickFlow"},
		} {
			res.Items = append(res.Items, market.MinuteSpark{
				Code: pair[0], Date: date, Provider: pair[1], PreClose: 10,
				Points: []market.MinutePoint{{Time: "15:00", Price: &price}},
			})
		}
		return res
	})
	if err != nil || p.Status != "partial" || p.Provider == nil || *p.Provider != "腾讯 + 东财 + TickFlow" ||
		p.Errors["sz159915"] == "" {
		t.Fatalf("sparks with mixed providers: %+v, error %v", p, err)
	}
	items := p.Data.Process.([]market.MinuteSpark)
	if len(items) != 5 || items[0].Code != "sh000001" || items[2].Provider != "东财" || items[4].Code != "bj899050" ||
		items[4].Provider != "TickFlow" {
		t.Fatalf("normalized sparks: %+v", items)
	}
}

func TestMarketQueriesSkipCanceledRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := readMarketRank(ctx, MarketRankInput{}, nil); err != context.Canceled {
		t.Fatalf("rank did not honor canceled request: %v", err)
	}
	if _, err := readMinuteSparks(ctx, MinuteSparksInput{Codes: []string{"sh600519"}}, nil); err != context.Canceled {
		t.Fatalf("sparks did not honor canceled request: %v", err)
	}
}

func TestMinuteSparksPacketRetainsStaleWithOriginalDate(t *testing.T) {
	price := 10.5
	p, err := readMinuteSparks(t.Context(), MinuteSparksInput{Codes: []string{"sh600519"}},
		func([]string) market.MinuteSparks {
			return market.MinuteSparks{
				TradeDate:  "2026-11-20",
				FetchedAt:  "2026-11-19 15:00:05",
				Stale:      true,
				RetryError: "sh600519 分时来源暂不可用",
				Items: []market.MinuteSpark{{
					Code: "sh600519", Date: "2026-11-19", PreClose: 10.0, Stale: true, FetchedAt: "2026-11-19 15:00:05",
					Points: []market.MinutePoint{{Time: "14:55", Price: &price}},
				}},
			}
		})
	if err != nil || p.Status != "stale" || p.Layer != "live" || p.AsOf == nil || *p.AsOf != "2026-11-19 14:55:00" ||
		p.FetchedAt == nil || *p.FetchedAt != "2026-11-19 15:00:05" {
		t.Fatalf("stale sparks packet unexpected: %+v err=%v", p, err)
	}
	if _, err := p.JSON(); err != nil {
		t.Fatalf("stale sparks packet schema invalid: %v", err)
	}
}
