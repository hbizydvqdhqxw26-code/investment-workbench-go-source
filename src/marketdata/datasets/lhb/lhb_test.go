package lhb

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// M1 brief's live response, 2026-11-23; all tests use injected transport.
const emRow = `{"SECURITY_CODE":"000488","SECURITY_NAME_ABBR":"ST晨鸣","TRADE_DATE":"2026-11-23 00:00:00","EXPLANATION":"日跌幅偏离值达到7%的前5只证券","BILLBOARD_NET_AMT":-6999392.5,"BILLBOARD_BUY_AMT":8740317,"BILLBOARD_SELL_AMT":15739709.5,"BILLBOARD_DEAL_AMT":24480026.5,"DEAL_AMOUNT_RATIO":54.601698106512,"DEAL_NET_RATIO":-15.611858762244}`
const szRow = `{"dqrq":"2026-11-23","zqdm":"000488","zqjc":"ST晨鸣","cjje":"0.44","cjsl":"3,017.74","plyy":"日价格跌幅偏离值达到-9.21%"}`

func TestEastmoneyRowsPhase0SECUCODE(t *testing.T) {
	body, err := os.ReadFile("testdata/secucode_lhb_sample.json")
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err := eastmoneyRows(body, "2026-11-27")
	if err != nil || len(rows) == 0 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	canonical := regexp.MustCompile(`^(sh|sz|bj)\d{6}$`)
	for _, row := range rows {
		if !canonical.MatchString(row.Code) {
			t.Errorf("unexpected stock code %q", row.Code)
		}
	}
}

func TestEastmoneyRowsPreferSECUCODE(t *testing.T) {
	body := []byte(`{"result":{"pages":1,"data":[
		{"SECUCODE":"600519.SH","SECURITY_CODE":"000001","TRADE_DATE":"2026-11-23"},
		{"SECUCODE":"000001.SZ","SECURITY_CODE":"600519","TRADE_DATE":"2026-11-23"},
		{"SECUCODE":"920992.BJ","SECURITY_CODE":"000488","TRADE_DATE":"2026-11-23"},
		{"SECUCODE":"000001.SH","SECURITY_CODE":"000001","TRADE_DATE":"2026-11-23"},
		{"SECUCODE":"invalid","SECURITY_CODE":"000488","TRADE_DATE":"2026-11-23"}
	]}}`)
	rows, _, err := eastmoneyRows(body, "2026-11-23")
	var codes []string
	for _, row := range rows {
		codes = append(codes, row.Code)
	}
	want := []string{"sh600519", "sz000001", "bj920992"}
	if err != nil || !slices.Equal(codes, want) {
		t.Fatalf("codes=%v want=%v err=%v", codes, want, err)
	}
}

func TestSZSERowsUseSourceMarket(t *testing.T) {
	body := []byte(`[{"metadata":{"pagecount":1},"data":[
		{"zqdm":" 000488 ","dqrq":"2026-11-23"},
		{"zqdm":"600519","dqrq":"2026-11-23"}
	]}]`)
	rows, _, err := szseRows(body, "2026-11-23")
	if err != nil || len(rows) != 1 || rows[0].Code != "sz000488" {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
}

func TestEastmoneyOfflineMissWithOnlyOldURLCached(t *testing.T) {
	const day = "2026-11-23"
	const oldURL = "https://datacenter-web.eastmoney.com/api/data/v1/get?columns=SECURITY_CODE%2CSECURITY_NAME_ABBR%2CTRADE_DATE%2CEXPLANATION%2CBILLBOARD_NET_AMT%2CBILLBOARD_BUY_AMT%2CBILLBOARD_SELL_AMT%2CBILLBOARD_DEAL_AMT%2CDEAL_AMOUNT_RATIO%2CDEAL_NET_RATIO&filter=%28TRADE_DATE%3D%272026-11-23%27%29&pageNumber=1&pageSize=500&reportName=RPT_DAILYBILLBOARD_DETAILSNEW&sortColumns=SECURITY_CODE&sortTypes=1"
	r, _ := fixture(t, day+" 17:10", nil)
	ctx := t.Context()
	rawCache := sources.Cache()
	rawCache.Now = r.Clock.Now
	if err := rawCache.Keep(ctx, SourceEastmoney, day, oldURL, []byte(`{"result":{"pages":1,"data":[`+emRow+`]}}`)); err != nil {
		t.Fatal(err)
	}
	p := eastmoneyProvider{clock: r.Clock, get: func(context.Context, string, string) ([]byte, error) {
		t.Fatal("offline fetch called the transport")
		return nil, nil
	}}
	req := resolve.Request{Key: resolve.Key{Date: day}, Settlement: resolve.Settled}
	if _, _, err := p.Fetch(resolve.WithOffline(ctx), req); !errors.Is(err, resolve.ErrNotCached) {
		t.Fatalf("got %v, want ErrNotCached with only the old URL cached", err)
	}
}

func fixture(t *testing.T, at string, get Getter) (*resolve.Resolver[DailySnapshot], *testkit.Clock) {
	t.Helper()
	clock := testkit.At(at)
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	r := NewResolver(testkit.ResolveClock(clock, testkit.Calendar{}), get, 0)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	t.Cleanup(r.Backfill.Wait)
	return r, clock
}

func TestDailyPaginationDedupeAndOffline(t *testing.T) {
	calls := 0
	get := func(_ context.Context, endpoint, referer string) ([]byte, error) {
		calls++
		u, _ := url.Parse(endpoint)
		if u.Host != "datacenter-web.eastmoney.com" || referer != "https://data.eastmoney.com/stock/tradedetail.html" || u.Query().Get("filter") != "(TRADE_DATE='2026-11-23')" {
			return nil, fmt.Errorf("unexpected endpoint %s", endpoint)
		}
		if !slices.Contains(strings.Split(u.Query().Get("columns"), ","), "SECUCODE") {
			return nil, errors.New("Eastmoney request is missing SECUCODE")
		}
		row := emRow
		if u.Query().Get("pageNumber") == "2" {
			row = strings.ReplaceAll(row, "24480026.5", "30000000")
			row = strings.ReplaceAll(row, "-6999392.5", "123")
			row = strings.ReplaceAll(row, "日跌幅偏离值达到7%的前5只证券", "连续三日偏离")
		}
		return []byte(`{"result":{"pages":2,"data":[` + row + `,` + strings.ReplaceAll(emRow, "000488", "510300") + `]}}`), nil
	}
	r, _ := fixture(t, "2026-11-23 17:10", get)
	snap, env := Daily(context.Background(), "20261123")
	if env.Status != contract.StatusOK || len(snap.Rows) != 1 || calls != 2 {
		t.Fatalf("snapshot=%+v env=%+v calls=%d", snap, env, calls)
	}
	row := snap.Rows[0]
	if row.Code != "sz000488" || *row.NetBuy != 123 || *row.DealAmt != 30000000 || row.Reason != "日跌幅偏离值达到7%的前5只证券；连续三日偏离" || *row.DealRatio != 54.601698106512 {
		t.Fatalf("row=%+v", row)
	}
	// A new resolver proves durable reads, not only process-local memoization.
	t.Cleanup(Use(NewResolver(r.Clock, get, 0)))
	stored, ok := SettledOn(context.Background(), "2026-11-23")
	if !ok || len(stored.Rows) != 1 || calls != 2 {
		t.Fatalf("offline=%+v ok=%v calls=%d", stored, ok, calls)
	}
	if _, ok := SettledOn(context.Background(), "2026-11-20"); ok || calls != 2 {
		t.Fatal("offline miss fetched or returned a value")
	}
}

func TestSZSEFallbackUnitsAndReasons(t *testing.T) {
	calls := 0
	fixture(t, "2026-11-23 17:10", func(_ context.Context, endpoint, _ string) ([]byte, error) {
		u, _ := url.Parse(endpoint)
		if u.Host == "datacenter-web.eastmoney.com" {
			return nil, errors.New("primary unavailable")
		}
		calls++
		row := szRow
		if u.Query().Get("PAGENO") == "2" {
			row = strings.ReplaceAll(row, "0.44", "0.55")
			row = strings.ReplaceAll(row, "日价格跌幅偏离值达到-9.21%", "第二原因")
		}
		return []byte(`[{"metadata":{"pagecount":2},"data":[` + row + `]}]`), nil
	})
	snap, env := Daily(context.Background(), "2026-11-23")
	if env.Status != contract.StatusPartial || env.Provider != SourceSZSE || calls != 2 || len(snap.Rows) != 1 {
		t.Fatalf("expected partial SZSE fallback, env=%+v calls=%d", env, calls)
	}
	if !snap.CoversMarket("sz000488") || snap.CoversMarket("sh600519") || snap.CoversMarket("bj920001") || snap.CoversAllMarkets() {
		t.Fatalf("unexpected market coverage: %+v", snap.CoveredMarkets)
	}
	if _, settled := SettledOn(context.Background(), "2026-11-23"); settled {
		t.Fatal("SZSE-only partial backup must not freeze as full-market settled LHB")
	}
	r := snap.Rows[0]
	if math.Abs(*r.DealAmt-55000000) > 1e-7 || r.NetBuy != nil || r.BuyAmt != nil || !strings.Contains(r.Reason, "；第二原因") || len(env.Issues) == 0 {
		t.Fatalf("row=%+v issues=%v", r, env.Issues)
	}
}

func TestEmptyBeforePublicationDoesNotFreeze(t *testing.T) {
	ready := false
	r, clock := fixture(t, "2026-11-23 16:50", func(_ context.Context, endpoint, _ string) ([]byte, error) {
		if strings.Contains(endpoint, "szse.cn") {
			return nil, errors.New("unavailable")
		}
		rows := ""
		if ready {
			rows = emRow
		}
		return []byte(`{"result":{"pages":1,"count":0,"data":[` + rows + `]}}`), nil
	})
	_, env := Daily(context.Background(), "2026-11-23")
	if env.Status == contract.StatusOK {
		t.Fatal("premature empty result was complete")
	}
	ready = true
	clock.Set("2026-11-23 17:10")
	r.Breaker = resolve.NewBreaker()
	snap, env := Daily(context.Background(), "2026-11-23")
	if env.Status != contract.StatusOK || len(snap.Rows) != 1 {
		t.Fatalf("env=%+v", env)
	}
}

func TestProviderBoundariesAndBadResponses(t *testing.T) {
	for _, age := range []int{0, 60, 61, 250, 251} {
		req := resolve.Request{Age: age}
		_, em := (eastmoneyProvider{}).Supports(req)
		_, sz := (szseProvider{}).Supports(req)
		if em != (age <= 250) || sz != (age <= 60) {
			t.Fatalf("age=%d em=%v sz=%v", age, em, sz)
		}
	}
	for _, body := range []string{`null`, `{}`, `{"result":{"data":{}}}`, `{"success":false,"result":{"data":[]}}`, `{"result":{"data":[` + strings.ReplaceAll(emRow, "2026-11-23", "2026-11-20") + `]}}`} {
		if _, _, err := eastmoneyRows([]byte(body), "2026-11-23"); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	if _, _, err := szseRows([]byte(`[{"data":[`+strings.ReplaceAll(szRow, "2026-11-23", "2026-11-20")+`]}]`), "2026-11-23"); err == nil {
		t.Fatal("accepted wrong SZSE date")
	}
	buy, sell, lower := 20.0, 30.0, 40.0
	rows := mergeRows([]Row{{Code: "sz000488", Reason: "A", DealAmt: &lower}, {Code: "sz000488", Reason: "B", BuyAmt: &buy, SellAmt: &sell}, {Code: "sz000488", Reason: "A"}})
	if len(rows) != 1 || rows[0].BuyAmt == nil || rows[0].Reason != "A；B" {
		t.Fatalf("fallback ranking=%+v", rows)
	}
}

func TestPaginationCapsCancellationAndFailure(t *testing.T) {
	for _, szse := range []bool{false, true} {
		calls := 0
		r, _ := fixture(t, "2026-11-23 17:10", func(context.Context, string, string) ([]byte, error) {
			calls++
			if szse {
				return []byte(`[{"metadata":{"pagecount":11},"data":[` + szRow + `]}]`), nil
			}
			return []byte(`{"result":{"pages":6,"data":[` + emRow + `]}}`), nil
		})
		index, limit := 0, 5
		if szse {
			index, limit = 1, 10
		}
		p := r.Providers[index]
		req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}, Settlement: resolve.Live}
		if _, _, err := p.Fetch(context.Background(), req); err == nil || calls != limit {
			t.Fatalf("cap: calls=%d err=%v", calls, err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, _, err := p.Fetch(ctx, req); !errors.Is(err, context.Canceled) || calls != limit {
			t.Fatalf("cancel: calls=%d err=%v", calls, err)
		}
	}
}

func TestRawResponseRecomputesOfflineAndRejectsStaleInput(t *testing.T) {
	calls := 0
	wrongDate := true
	r, _ := fixture(t, "2026-11-23 17:10", func(context.Context, string, string) ([]byte, error) {
		calls++
		row := emRow
		if wrongDate {
			row = strings.ReplaceAll(row, "2026-11-23", "2026-11-20")
		}
		return []byte(`{"result":{"pages":1,"data":[` + row + `]}}`), nil
	})
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}, Settlement: resolve.Settled}
	p := r.Providers[0]
	if _, _, err := p.Fetch(context.Background(), req); err == nil {
		t.Fatal("accepted stale input")
	}
	wrongDate = false
	if _, _, err := p.Fetch(context.Background(), req); err != nil || calls != 2 {
		t.Fatalf("stale input persisted: calls=%d err=%v", calls, err)
	}
	// Fetch stores only raw input. A fresh resolver must derive the snapshot locally.
	t.Cleanup(Use(NewResolver(r.Clock, func(context.Context, string, string) ([]byte, error) {
		t.Error("offline network")
		return nil, errors.New("offline")
	}, 0)))
	snap, ok := SettledOn(context.Background(), "2026-11-23")
	if !ok || len(snap.Rows) != 1 || calls != 2 {
		t.Fatalf("raw recomputation ok=%v calls=%d rows=%d", ok, calls, len(snap.Rows))
	}
}
