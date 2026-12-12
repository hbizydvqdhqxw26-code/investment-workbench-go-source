package capability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

type rankReadStore struct {
	resolve.Store
	defaults atomic.Int32
}

func (s *rankReadStore) Get(ctx context.Context, key resolve.Key) (resolve.Record, bool, error) {
	if key.Dataset == quotes.DatasetID && key.Subject == "" {
		s.defaults.Add(1)
	}
	return s.Store.Get(ctx, key)
}

type speedQuoteTransport func(*http.Request) (*http.Response, error)

func (f speedQuoteTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestMarketMainRankSkipsFullSnapshot(t *testing.T) {
	for _, mode := range []string{"single", "fallback", "exclude_st"} {
		for _, field := range []string{"main_net", "main_net_pct"} {
			t.Run(mode+"/"+field, func(t *testing.T) {
				oldBreaker := resolve.DefaultBreaker
				resolve.DefaultBreaker = resolve.NewBreaker()
				t.Cleanup(func() { resolve.DefaultBreaker = oldBreaker })
				clock := testkit.ResolveClock(testkit.At("2026-11-27 16:00"), testkit.Calendar{})
				store := &rankReadStore{Store: resolve.NewMemStore()}
				t.Cleanup(sources.Use(resolve.NewMemStore()))
				t.Cleanup(quotes.Use(quotes.NewResolver(clock, store, func(context.Context) ([]market.UniverseSecurity, string, error) {
					return []market.UniverseSecurity{{Code: "600001", Market: "sh"}, {Code: "300001", Market: "sz"}, {Code: "920799", Market: "bj"}}, "", nil
				}, market.FetchMarketQuotes)))
				var pages, full, wire atomic.Int32
				stamp := time.Date(2026, 11, 27, 15, 30, 0, 0, market.TradingLocation).Unix()
				entries := []map[string]any{}
				for i, code := range []string{"600001", "300001", "920799"} {
					exchange := 0
					if i == 0 {
						exchange = 1
					}
					name := "样本"
					if mode == "exclude_st" {
						name = "ST样本"
					}
					entries = append(entries, map[string]any{"f12": code, "f13": exchange, "f14": name, "f2": 11, "f18": 10, "f17": 10, "f15": 12, "f16": 9, "f5": 100, "f6": 110000, "f8": 1, "f20": 1e9, "f21": 1e9, "f115": 20, "f62": 300 - i*100, "f184": 3 - i, "f124": stamp})
				}
				body, _ := json.Marshal(map[string]any{"rc": 0, "data": map[string]any{"total": 3, "diff": entries}})
				t.Cleanup(market.UseSourceGetter(func(_ context.Context, endpoint, _ string) ([]byte, error) {
					parsed, _ := url.Parse(endpoint)
					if strings.Contains(endpoint, "/clist/get") {
						pages.Add(1)
						q := parsed.Query()
						want := "f62"
						if field == "main_net_pct" {
							want = "f184"
						}
						if q.Get("pn") != "1" || q.Get("pz") != "100" || q.Get("fid") != want {
							t.Errorf("unexpected single page %s", endpoint)
						}
						if mode == "fallback" {
							return nil, errors.New("source unavailable")
						}
						if mode == "exclude_st" {
							return []byte(strings.Replace(string(body), `"total":3`, `"total":1000`, 1)), nil
						}
						return body, nil
					}
					if strings.Contains(endpoint, "/ulist.np/get") {
						full.Add(1)
						return []byte(strings.ReplaceAll(string(body), "ST样本", "样本")), nil
					}
					return nil, fmt.Errorf("unexpected request %s", endpoint)
				}, speedQuoteTransport(func(*http.Request) (*http.Response, error) {
					wire.Add(1)
					return nil, errors.New("unexpected direct full-market quote")
				})))
				p, err := MarketRank(t.Context(), MarketRankInput{Field: field, Limit: 2, ExcludeST: mode == "exclude_st"})
				if err != nil || p.Data == nil {
					t.Fatalf("rank=%+v err=%v", p, err)
				}
				if _, err := p.JSON(); err != nil {
					t.Fatal(err)
				}
				if mode == "single" && p.Status != contract.StatusOK {
					t.Fatalf("single-page rank status=%s errors=%v", p.Status, p.Errors)
				}
				rows := p.Data.CurrentState.(map[string]any)["rows"].([]map[string]any)
				if len(rows) != 2 || rows[0]["code"] != "sh600001" {
					t.Fatalf("rows=%+v", rows)
				}
				if store.defaults.Load() != 0 || wire.Load() != 0 {
					t.Fatalf("quotes.Get/default snapshot reached: store=%d transport=%d", store.defaults.Load(), wire.Load())
				}
				if pages.Load() < 1 || (mode == "single" && (pages.Load() != 1 || full.Load() != 0)) || (mode != "single" && full.Load() == 0) {
					t.Fatalf("page=%d full=%d", pages.Load(), full.Load())
				}
			})
		}
	}
}

func TestPoolTransitionThreeMissingUsesBatchQuotes(t *testing.T) {
	oldCalendar := market.TradingDayLookup
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(time.Time) (bool, string, error) { return true, "", nil }
	t.Cleanup(func() { market.TradingDayLookup = oldCalendar; market.ClearCalendarFailure() })
	clock := resolve.SystemClock()
	day := clock.SessionDay(quotes.Spec().FinalizeAfter)
	store := &rankReadStore{Store: resolve.NewMemStore()}
	t.Cleanup(quotes.Use(resolve.New(quotes.Spec(), clock, store, 0)))
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	old := sources.TDXFetch
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) { return nil, resolve.ErrNotCached }
	t.Cleanup(func() { sources.TDXFetch = old })
	codes := []string{"sh600001", "sz300001", "bj920799"}
	var calls atomic.Int32
	t.Cleanup(market.UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		return nil, errors.New("no JSON source expected")
	}, speedQuoteTransport(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		for _, code := range codes {
			if !strings.Contains(req.URL.String(), code) {
				t.Errorf("batch omitted %s: %s", code, req.URL)
			}
		}
		var body strings.Builder
		for _, code := range codes {
			parts := make([]string, 80)
			parts[1], parts[2], parts[3], parts[4], parts[5] = "sample", code[2:], "11", "10", "10"
			parts[30] = strings.ReplaceAll(day, "-", "") + "153000"
			fmt.Fprintf(&body, `v_%s="%s";`, code, strings.Join(parts, "~"))
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader(body.String()))}, nil
	})))
	prev := market.PoolSnapshot{}
	for _, code := range codes {
		prev.ZB = append(prev.ZB, market.PoolStock{Code: code})
	}
	got := poolTransitionChanges(t.Context(), market.PoolSnapshot{Date: day}, prev)
	if len(got) != 3 || calls.Load() != 1 || store.defaults.Load() != 0 {
		t.Fatalf("changes=%v batch=%d quotes.Get=%d", got, calls.Load(), store.defaults.Load())
	}
	for _, pct := range got {
		if pct < 9.999 || pct > 10.001 {
			t.Fatalf("pct=%g", pct)
		}
	}
	if _, ok := contract.NormalizeCode("0.920799"); !ok {
		t.Fatal("fixture code invalid")
	}
}
