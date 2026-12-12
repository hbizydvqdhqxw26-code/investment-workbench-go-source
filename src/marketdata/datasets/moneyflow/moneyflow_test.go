package moneyflow

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// M1 brief's sina_money_flow_rank stock response. Ratios are fractions upstream.
const flowRow = `{"symbol":"sh600410","name":"华胜天成","trade":"17.1600","changeratio":"0.0306306","amount":"6651666322.0000","netamount":"1868995437.1400","ratioamount":"0.280982","r0_net":"1544681656.7000","r0_ratio":"0.232225","r3_net":"24784395.2000","r3_ratio":"0.00372604"}`

func fixture(t *testing.T, get Getter) (*resolve.Resolver[MarketFlow], *testkit.Clock) {
	t.Helper()
	clock := testkit.At("2026-11-23 16:00")
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	r := NewResolver(testkit.ResolveClock(clock, testkit.Calendar{}), get, 0)
	r.Breaker = resolve.NewBreaker()
	t.Cleanup(Use(r))
	t.Cleanup(r.Backfill.Wait)
	return r, clock
}

func TestGetPaginationUnitsAndOffline(t *testing.T) {
	calls := 0
	get := func(_ context.Context, endpoint, referer string) ([]byte, error) {
		calls++
		u, _ := url.Parse(endpoint)
		page, _ := strconv.Atoi(u.Query().Get("page"))
		if page != calls || u.Query().Get("num") != "100" || u.Query().Get("sort") != "r0_net" || u.Query().Get("asc") != "0" || referer != "https://vip.stock.finance.sina.com.cn/" {
			return nil, fmt.Errorf("unexpected %s", endpoint)
		}
		if page == 7 {
			return []byte(`[` + flowRow + `,` + strings.ReplaceAll(flowRow, "sh600410", "bj920001") + `,` + strings.ReplaceAll(flowRow, "sh600410", "sh510300") + `]`), nil
		}
		rows := []string{flowRow}
		for i := 0; i < 99; i++ {
			rows = append(rows, strings.ReplaceAll(flowRow, "sh600410", fmt.Sprintf("sh%06d", 600000+(page-1)*100+i)))
		}
		return []byte(`[` + strings.Join(rows, ",") + `]`), nil
	}
	r, clock := fixture(t, get)
	snap, env := Get(context.Background())
	if env.Status != contract.StatusOK || len(snap.Rows) != 595 || calls != 7 || snap.Rows[594].Code != "bj920001" {
		t.Fatalf("status=%s rows=%d calls=%d", env.Status, len(snap.Rows), calls)
	}
	row := snap.Rows[0]
	if *row.Amount != 6651666322 || *row.NetAmount != 1868995437.14 || *row.MainNet != 1544681656.7 || *row.RetailNet != 24784395.2 || math.Abs(*row.NetPct-28.0982) > 1e-9 || math.Abs(*row.MainNetPct-23.2225) > 1e-9 || math.Abs(*row.RetailPct-0.372604) > 1e-9 {
		t.Fatalf("units=%+v", row)
	}
	clock.Set("2026-11-24 16:00")
	t.Cleanup(Use(NewResolver(r.Clock, get, 0)))
	stored, ok := SettledOn(context.Background(), "2026-11-23")
	if !ok || len(stored.Rows) != 595 || calls != 7 {
		t.Fatalf("offline ok=%v rows=%d calls=%d", ok, len(stored.Rows), calls)
	}
	if _, ok := SettledOn(context.Background(), "2026-11-20"); ok || calls != 7 {
		t.Fatal("offline miss used network or returned value")
	}
}

func TestShortSnapshotIsPartialAndMissingNumbersStayNil(t *testing.T) {
	calls := 0
	fixture(t, func(context.Context, string, string) ([]byte, error) {
		calls++
		return []byte(`[{
		"symbol":"sz000001","name":"平安银行","amount":"-","netamount":null,"ratioamount":"-0.01","r0_net":"0","r0_ratio":"-","r3_ratio":null
	}]`), nil
	})
	snap, env := Get(context.Background())
	if env.Status != contract.StatusPartial || len(snap.Rows) != 1 || calls != 1 {
		t.Fatalf("snap=%+v env=%+v", snap, env)
	}
	r := snap.Rows[0]
	if r.Amount != nil || r.NetAmount != nil || r.MainNet == nil || *r.MainNet != 0 || *r.NetPct != -1 || r.MainNetPct != nil || r.RetailPct != nil {
		t.Fatalf("nil/zero=%+v", r)
	}
	if _, ok := SettledOn(context.Background(), "2026-11-23"); ok || calls != 1 {
		t.Fatal("partial result finalized or offline used network")
	}
}

func TestCapsEarlyEmptyAndCancellation(t *testing.T) {
	for _, emptyPage := range []int{2, 11} {
		calls := 0
		r, _ := fixture(t, func(context.Context, string, string) ([]byte, error) {
			calls++
			if calls == emptyPage {
				return []byte(`[]`), nil
			}
			rows := make([]string, 100)
			for i := range rows {
				rows[i] = strings.ReplaceAll(flowRow, "sh600410", fmt.Sprintf("sh%06d", 600000+(calls-1)*100+i))
			}
			return []byte(`[` + strings.Join(rows, ",") + `]`), nil
		})
		p := r.Providers[0]
		req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}, Settlement: resolve.Live}
		snap, _, err := p.Fetch(context.Background(), req)
		wantRows := 100
		if emptyPage == 11 {
			wantRows = 1000
		}
		if err != nil || calls != min(emptyPage, 10) || len(snap.Rows) != wantRows {
			t.Fatalf("rows=%d calls=%d err=%v", len(snap.Rows), calls, err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, _, err := p.Fetch(ctx, req); !errors.Is(err, context.Canceled) || calls != min(emptyPage, 10) {
			t.Fatalf("cancel err=%v calls=%d", err, calls)
		}
	}
}

func TestMalformedResponsesAndCapabilities(t *testing.T) {
	for _, body := range []string{`null`, `{}`, `{"error":"denied"}`, `[{"symbol":"sh600410"}`} {
		if _, _, err := flowRows([]byte(body)); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	rows, _, err := flowRows([]byte(`[{"symbol":"sh510300"},{"symbol":"sz123001"},{"symbol":"bad"},{"symbol":"920001.BJ"}]`))
	if err != nil || len(rows) != 1 || rows[0].Code != "bj920001" {
		t.Fatalf("filter=%+v err=%v", rows, err)
	}
	for _, req := range []resolve.Request{{Age: 1}, {Age: -1}, {Key: resolve.Key{Subject: "sh600410"}}} {
		if _, ok := (sinaProvider{}).Supports(req); ok {
			t.Fatalf("supported %+v", req)
		}
	}
	fixture(t, func(context.Context, string, string) ([]byte, error) { return nil, errors.New("source unavailable") })
	if _, env := Get(context.Background()); env.Status != contract.StatusUnavailable {
		t.Fatalf("status=%s", env.Status)
	}
}

func TestSinaMoneyFlowBeforeOpenAcceptsUnquotedKeys(t *testing.T) {
	_, clock := fixture(t, func(context.Context, string, string) ([]byte, error) {
		return []byte("[{symbol:\"sh600410\",name:\"含有,a:b\",netamount:\"-10\",ratioamount:\"-0.02\"}]"), nil
	})
	clock.Set("2026-11-24 08:30")
	snap, env := Get(t.Context())
	if snap.Date != "2026-11-23" || env.Status != contract.StatusPartial || len(snap.Rows) != 1 {
		t.Fatalf("latest session flow: %+v, status=%s", snap, env.Status)
	}
	row := snap.Rows[0]
	if row.Name != "含有,a:b" || row.NetAmount == nil || *row.NetAmount != -10 || row.NetPct == nil || *row.NetPct != -2 {
		t.Fatalf("flow=%+v", row)
	}
}

func TestW3MoneyflowCoverage(t *testing.T) {
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}}
	v := MarketFlow{Date: req.Key.Date, Rows: make([]Row, 500)}
	x := 0.0
	for i := 0; i < 400; i++ {
		v.Rows[i] = Row{Code: fmt.Sprintf("sh%06d", 600000+i), NetAmount: &x, MainNet: &x}
	}
	if !Spec().Validate(req, v).Complete {
		t.Fatal("80 percent rejected")
	}
	v.Rows[0].MainNet = nil
	if Spec().Validate(req, v).Complete {
		t.Fatal("low coverage accepted")
	}
	v.Rows = v.Rows[:100]
	if Spec().Validate(req, v).Complete {
		t.Fatal("one page finalized")
	}
}
