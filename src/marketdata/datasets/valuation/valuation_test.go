package valuation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestValuationStaticPERequestAndStorage(t *testing.T) {
	const day = "2026-11-30"
	store := resolve.NewMemStore()
	t.Cleanup(sources.Use(store))
	clock := testkit.ResolveClock(testkit.At(day+" 19:00"), testkit.Calendar{})
	provider := eastmoneyProvider{clock: clock, get: func(_ context.Context, endpoint, _ string) ([]byte, error) {
		u, err := url.Parse(endpoint)
		if err != nil || !strings.Contains(","+u.Query().Get("columns")+",", ",PE_LAR,") {
			t.Fatalf("missing PE_LAR: %s %v", endpoint, err)
		}
		return []byte(`{"success":true,"result":{"pages":1,"count":3,"data":[{"SECURITY_CODE":"603580","TRADE_DATE":"2026-11-30 00:00:00","PE_TTM":203.57,"PE_LAR":175.18,"PB_MRQ":5.1},{"SECURITY_CODE":"000001","TRADE_DATE":"2026-11-30 00:00:00","PE_TTM":5.49,"PE_LAR":5.60,"PB_MRQ":0.5},{"SECURITY_CODE":"600000","TRADE_DATE":"2026-11-30 00:00:00","PE_TTM":-5,"PE_LAR":null}]}}`), nil
	}}
	snap, _, err := provider.Fetch(t.Context(), resolve.Request{Key: resolve.Key{Date: day}})
	if err != nil || len(snap.Rows) != 3 || snap.Rows[0].PEStatic == nil || *snap.Rows[0].PEStatic != 175.18 || snap.Rows[0].PETTM == nil || *snap.Rows[0].PETTM != 203.57 || snap.Rows[1].PEStatic == nil || *snap.Rows[1].PEStatic != 5.6 || snap.Rows[2].PEStatic != nil {
		t.Fatalf("valuation parse: %+v %v", snap, err)
	}
	body, err := json.Marshal(snap)
	if err != nil || !strings.Contains(string(body), `"pe_static":175.18`) || !strings.HasSuffix(Basis, "+code-v3") {
		t.Fatalf("storage contract: %s %v %s", body, err, Basis)
	}
	key := resolve.Key{Dataset: DatasetID, Date: day}
	if err := store.Put(t.Context(), resolve.Record{Key: key, Basis: Basis, Payload: body, Finalized: true, Status: contract.StatusPartial}); err != nil {
		t.Fatal(err)
	}
	record, ok, err := store.Get(t.Context(), key)
	var restored DailySnapshot
	if err != nil || !ok || json.Unmarshal(record.Payload, &restored) != nil || restored.Rows[0].PEStatic == nil || *restored.Rows[0].PEStatic != 175.18 {
		t.Fatalf("static PE lost on store round trip: %+v %v", restored, err)
	}
}

func TestValuation3YRankReusesMarketPositionAndSkipsNonPositive(t *testing.T) {
	store := resolve.NewMemStore()
	defer sources.Use(store)()

	clk := testkit.ResolveClock(testkit.At("2026-11-24 15:30"), testkit.Calendar{})
	anchors := MonthlyAnchorDatesWithClock(clk, "2026-11-24", 6)
	if len(anchors) != 6 {
		t.Fatalf("expected 6 anchors, got %d", len(anchors))
	}
	r := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		for idx, d := range anchors {
			if len(d) == 10 && strings.Contains(endpoint, d) {
				pe := 10.0 + float64(idx)*10.0 // 10, 20, 30, 40, 50, 60
				pb := 1.0 + float64(idx)*0.5   // 1.0, 1.5, 2.0, 2.5, 3.0, 3.5
				return []byte(fmt.Sprintf(`{"success":true,"result":{"pages":1,"count":2,"data":[
					{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","TRADE_DATE":"%s 00:00:00","PE_TTM":%.2f,"PB_MRQ":%.2f},
					{"SECURITY_CODE":"000001","SECURITY_NAME_ABBR":"平安银行","TRADE_DATE":"%s 00:00:00","PE_TTM":-15.0,"PB_MRQ":0.5}
				]}}`, d, pe, pb, d)), nil
			}
		}
		return []byte(`{"success":false,"message":"返回数据为空"}`), nil
	}, 0)
	defer Use(r)()

	ctx := context.Background()
	for _, d := range anchors {
		if _, env := Daily(ctx, d); len(env.Value.Rows) == 0 {
			t.Fatalf("failed to seed anchor %s: status=%s", d, env.Status)
		}
	}

	hist := LoadHistory3Y(resolve.WithOffline(ctx), "2026-11-24")
	// B5 regression: 2-row synthetic monthly snapshots (<3500) are StatusPartial, so ReadyMonths MUST be 0
	// while preview samples in ByCode are still available for interactive Rank3Y!
	if hist.ReadyMonths != 0 {
		t.Fatalf("B5 regression: StatusPartial monthly anchors (<3500 rows) must NOT count toward ReadyMonths, got %d", hist.ReadyMonths)
	}
	if len(hist.ByCode["sh600519"].PE) != 6 {
		t.Fatalf("expected 6 preview PE samples in ByCode, got %d", len(hist.ByCode["sh600519"].PE))
	}

	// Current PE=25 among [10,20,30,40,50,60]: 2 below / 6 = 33.33%
	curPE := 25.0
	peRank := Rank3Y(&curPE, hist.ByCode["sh600519"].PE, "2026-11-24")
	if peRank == nil || *peRank < 33.3 || *peRank > 33.4 {
		t.Fatalf("expected PE rank ~33.33%%, got %v", peRank)
	}

	// Negative PE must yield nil (never fake rank for loss-making stock)
	negPE := -8.0
	if got := Rank3Y(&negPE, hist.ByCode["sh600519"].PE, "2026-11-24"); got != nil {
		t.Fatalf("expected nil for negative PE, got %v", *got)
	}
	// Stock with only negative historical PEs has 0 usable samples -> nil
	posPE := 12.0
	if got := Rank3Y(&posPE, hist.ByCode["sz000001"].PE, "2026-11-24"); got != nil {
		t.Fatalf("expected nil when historical positive samples < 5, got %v", *got)
	}
}

func TestValuationNeverFallsBackToPrevDayOnFetchErrorAndRejectsDupPages(t *testing.T) {
	store := resolve.NewMemStore()
	defer sources.Use(store)()

	clk := testkit.ResolveClock(testkit.At("2026-11-25 18:00"), testkit.Calendar{})
	r := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		if strings.Contains(endpoint, "2026-11-24") {
			return nil, fmt.Errorf("HTTP 502 upstream timeout")
		}
		if strings.Contains(endpoint, "2026-11-23") {
			return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[
				{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","TRADE_DATE":"2026-11-23 00:00:00","PE_TTM":20.0,"PB_MRQ":6.0}
			]}}`), nil
		}
		return []byte(`{"success":false,"message":"返回数据为空"}`), nil
	}, 0)
	defer Use(r)()

	// Fetch failure on 2026-11-24 MUST fail — NEVER fall back to 2026-11-23 and stamp onto 2026-11-24!
	_, env := Daily(context.Background(), "2026-11-24")
	if env.Status == contract.StatusOK || env.Status == contract.StatusPartial || len(env.Value.Rows) > 0 {
		t.Fatalf("valuation must NOT substitute T-1 on T fetch error, got status=%s rows=%d", env.Status, len(env.Value.Rows))
	}

	// Duplicate page 2 must be rejected
	rDup := NewResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":true,"result":{"pages":2,"count":2,"data":[
			{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","TRADE_DATE":"2026-11-20 00:00:00","PE_TTM":20.0,"PB_MRQ":6.0}
		]}}`), nil
	}, 0)
	defer Use(rDup)()
	_, envDup := Daily(context.Background(), "2026-11-20")
	if envDup.Status == contract.StatusOK || envDup.Status == contract.StatusPartial {
		t.Fatalf("expected duplicate page 2 to fail, got status=%s", envDup.Status)
	}
}

type coldValuationCalendar struct {
	failed bool
}

func (c *coldValuationCalendar) IsTradingDay(day time.Time) (bool, bool) {
	if !c.failed {
		c.failed = true
		return false, false // First local lookup misses an uncached month.
	}
	return (testkit.Calendar{}).IsTradingDay(day)
}

func TestValuationColdHistoryBackfillsMonthlyAnchors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		t.Cleanup(sources.Use(resolve.NewMemStore()))
		clk := testkit.ResolveClock(testkit.At("2026-11-25 18:30"), testkit.Calendar{})
		clk.Calendar = &coldValuationCalendar{}
		attempts := map[string]bool{}
		r := NewResolver(clk, func(_ context.Context, endpoint, _ string) ([]byte, error) {
			for _, d := range MonthlyAnchorDatesWithClock(clk, "2026-11-25", 36) {
				if strings.Contains(endpoint, d) {
					attempts[d] = true
					return []byte(fmt.Sprintf("{\"success\":true,\"result\":{\"pages\":1,\"count\":1,\"data\":[{\"SECURITY_CODE\":\"600519\",\"TRADE_DATE\":\"%s\",\"PE_TTM\":10}]}}", d)), nil
				}
			}
			return nil, fmt.Errorf("unexpected request: %s", endpoint)
		}, 0)
		t.Cleanup(Use(r))
		defer func() { mu.Lock(); backfiller = nil; mu.Unlock() }()
		initial := LoadHistory3Y(t.Context(), "2026-11-25")
		if initial.ReadyMonths != 0 || initial.TargetMonths != 36 {
			t.Fatalf("initial coverage=%d/%d", initial.ReadyMonths, initial.TargetMonths)
		}
		mu.Lock()
		bf := backfiller
		mu.Unlock()
		if bf == nil {
			t.Fatal("missing valuation backfiller")
		}
		bf.Wait()
		history := LoadHistory3Y(resolve.WithOffline(t.Context()), "2026-11-25")
		if len(attempts) != 36 || len(history.ByCode["sh600519"].PE) != 36 || history.ReadyMonths != 0 {
			t.Fatalf("attempts=%d samples=%d complete anchors=%d", len(attempts), len(history.ByCode["sh600519"].PE), history.ReadyMonths)
		}
		value := 15.0
		if rank := Rank3Y(&value, history.ByCode["sh600519"].PE, "2026-11-25"); rank == nil || *rank != 100 {
			t.Fatalf("rank=%v", rank)
		}
	})
}

func TestValuationCompletesMoreThanSixteenSerialPages(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	const day = "2026-11-25"
	clk := testkit.ResolveClock(testkit.At("2026-11-26 18:30"), testkit.Calendar{})
	calls := 0
	r := NewResolver(clk, func(_ context.Context, endpoint, _ string) ([]byte, error) {
		calls++
		if !strings.Contains(endpoint, fmt.Sprintf("pageNumber=%d&", calls)) {
			return nil, fmt.Errorf("unexpected pagination: %s", endpoint)
		}
		rows := make([]string, 0, 500)
		for i := (calls - 1) * 500; i < min(calls*500, 8001); i++ {
			rows = append(rows, fmt.Sprintf("{\"SECURITY_CODE\":\"%06d\",\"TRADE_DATE\":\"%s\",\"PE_TTM\":10,\"PB_MRQ\":2}", 600000+i, day))
		}
		return []byte("{\"success\":true,\"result\":{\"pages\":17,\"count\":8001,\"data\":[" + strings.Join(rows, ",") + "]}}"), nil
	}, 0)
	env := r.Resolve(t.Context(), resolve.Key{Date: day})
	if env.Status != contract.StatusOK || len(env.Value.Rows) != 8001 || calls != 17 {
		t.Fatalf("valuation result: status=%s rows=%d calls=%d issues=%+v", env.Status, len(env.Value.Rows), calls, env.Issues)
	}
}

func TestValuationCapturedPELAR(t *testing.T) {
	// Exact RPT_VALUEANALYSIS_DET response retained in 603580-direct-valuation.json on 2026-12-01.
	const raw = `{"version":"1b47990a922a8750093f1eba1491af04","result":{"pages":1,"data":[{"SECURITY_CODE":"603580","TRADE_DATE":"2026-12-01 00:00:00","CLOSE_PRICE":58.77,"PE_TTM":203.57366257,"PE_LAR":175.17538022,"PB_MRQ":17.08831023}],"count":1},"success":true,"message":"ok","code":0}`
	parsed, err := parseValuationPage([]byte(raw), "2026-12-01", 500)
	if err != nil || len(parsed.rows) != 1 {
		t.Fatalf("parse: %+v %v", parsed, err)
	}
	row := parsed.rows[0]
	if row.PEStatic == nil || *row.PEStatic != 175.17538022 || row.PETTM == nil || *row.PETTM != 203.57366257 || row.PB == nil || *row.PB != 17.08831023 {
		t.Fatalf("captured valuation: %+v", row)
	}
}

func TestW3ValuationCoverage(t *testing.T) {
	req := resolve.Request{Key: resolve.Key{Date: "2026-11-23"}}
	v := DailySnapshot{Date: req.Key.Date, Rows: make([]Row, minCompleteRows)}
	x := 0.0
	for i := range v.Rows {
		v.Rows[i].Date = req.Key.Date
		if i < len(v.Rows)/2 {
			v.Rows[i].PETTM = &x
			v.Rows[i].PB = &x
		}
	}
	if !Spec().Validate(req, v).Complete {
		t.Fatal("50 percent rejected")
	}
	v.Rows[0].PB = nil
	if Spec().Validate(req, v).Complete {
		t.Fatal("low PB coverage accepted")
	}
	for i := range v.Rows {
		v.Rows[i].PETTM = nil
		v.Rows[i].PB = nil
	}
	if Spec().Validate(req, v).Complete {
		t.Fatal("empty valuation accepted")
	}
}
