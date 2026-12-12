package events

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

func TestEventsDatasetsPreventLookaheadAndParseAccurately(t *testing.T) {
	store := resolve.NewMemStore()
	defer sources.Use(store)()
	clk := testkit.ResolveClock(testkit.At("2026-11-24 15:30"), testkit.Calendar{})

	// 1. Forecast: filters future notice date, picks latest report_date, falls back to avg amp
	fr := NewForecastResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":true,"result":{"pages":1,"count":4,"data":[
			{"SECURITY_CODE":"301661","SECURITY_NAME_ABBR":"猎奇智能","NOTICE_DATE":"2026-11-18 00:00:00","REPORT_DATE":"2026-12-31 00:00:00","PREDICT_TYPE":"预增","INCREASE_JZ":242.17},
			{"SECURITY_CODE":"301661","SECURITY_NAME_ABBR":"猎奇智能","NOTICE_DATE":"2026-10-10 00:00:00","REPORT_DATE":"2026-09-30 00:00:00","PREDICT_TYPE":"略增","INCREASE_JZ":50.0},
			{"SECURITY_CODE":"000001","SECURITY_NAME_ABBR":"平安银行","NOTICE_DATE":"2026-11-26 00:00:00","REPORT_DATE":"2026-12-31 00:00:00","PREDICT_TYPE":"预增","INCREASE_JZ":10.0},
			{"SECURITY_CODE":"600519","SECURITY_NAME_ABBR":"贵州茅台","NOTICE_DATE":"2026-11-15 00:00:00","REPORT_DATE":"2026-12-31 00:00:00","PREDICT_TYPE":"略增","INCREASE_JZ":null,"ADD_AMP_LOWER":10,"ADD_AMP_UPPER":20}
		]}}`), nil
	}, 0)

	// 2. Unlock: picks nearest future unlock date on today; blocks historical online fetch (no lookahead!)
	var unlockCalls atomic.Int32
	ur := NewUnlockResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		unlockCalls.Add(1)
		return []byte(`{"success":true,"result":{"pages":1,"count":2,"data":[
			{"SECURITY_CODE":"301399","SECURITY_NAME_ABBR":"英特科技","FREE_DATE":"2026-12-04 00:00:00","FREE_SHARES":1000,"FREE_RATIO":0.05},
			{"SECURITY_CODE":"301399","SECURITY_NAME_ABBR":"英特科技","FREE_DATE":"2027-01-24 00:00:00","FREE_SHARES":2000,"FREE_RATIO":0.10}
		]}}`), nil
	}, 0)

	// 3. Reduce: counts 30d notices
	rr := NewReduceResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":true,"result":{"pages":1,"count":2,"data":[
			{"SECURITY_CODE":"600779","SECURITY_NAME_ABBR":"水井坊","NOTICE_DATE":"2026-11-24 00:00:00","DIRECTION":"减持","HOLDER_NAME":"甲","END_DATE":"2026-11-23","CHANGE_NUM":100},
			{"SECURITY_CODE":"600779","SECURITY_NAME_ABBR":"水井坊","NOTICE_DATE":"2026-11-10 00:00:00","DIRECTION":"减持","HOLDER_NAME":"乙","END_DATE":"2026-11-09","CHANGE_NUM":200}
		]}}`), nil
	}, 0)

	// 4. Buyback: active progress only on today; blocks historical online fetch (no lookahead/retroactive loss!)
	var buybackCalls atomic.Int32
	br := NewBuybackResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		buybackCalls.Add(1)
		return []byte(`{"success":true,"result":{"pages":1,"count":3,"data":[
			{"DIM_SCODE":"000608","SECURITYSHORTNAME":"阳光股份","REPURPROGRESS":"004","UPDATEDATE":"2026-11-24 00:00:00","REPURSTARTDATE":"2026-11-18 00:00:00","REPURCODE":"RP1"},
			{"DIM_SCODE":"000002","SECURITYSHORTNAME":"万科A","REPURPROGRESS":"006","UPDATEDATE":"2026-11-20 00:00:00","REPURSTARTDATE":"2026-01-01 00:00:00","REPURCODE":"RP2"},
			{"DIM_SCODE":"600519","SECURITYSHORTNAME":"贵州茅台","REPURPROGRESS":"001","UPDATEDATE":"2026-11-25 00:00:00","REPURSTARTDATE":"2026-11-26 00:00:00","REPURCODE":"RP3"}
		]}}`), nil
	}, 0)

	// 5. Pledge: probes stat date respecting next-trading-day disclosure, excludes BJ
	pr := NewPledgeResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		if strings.Contains(endpoint, "pageSize=1") {
			if strings.Contains(endpoint, "%3C%272026-11-20") || strings.Contains(endpoint, "<'2026-11-20") {
				return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[{"TRADE_DATE":"2026-11-13 00:00:00","SECURITY_CODE":"000001"}]}}`), nil
			}
			return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[{"TRADE_DATE":"2026-11-20 00:00:00","SECURITY_CODE":"000001"}]}}`), nil
		}
		if strings.Contains(endpoint, "2026-11-13") {
			return []byte(`{"success":true,"result":{"pages":1,"count":1,"data":[
				{"SECURITY_CODE":"000001","SECURITY_NAME_ABBR":"平安银行","TRADE_DATE":"2026-11-13 00:00:00","PLEDGE_RATIO":0.19}
			]}}`), nil
		}
		return []byte(`{"success":true,"result":{"pages":1,"count":2,"data":[
			{"SECURITY_CODE":"000001","SECURITY_NAME_ABBR":"平安银行","TRADE_DATE":"2026-11-20 00:00:00","PLEDGE_RATIO":0.23},
			{"SECURITY_CODE":"920002","SECURITY_NAME_ABBR":"万达轴承","TRADE_DATE":"2026-11-20 00:00:00","PLEDGE_RATIO":5.0}
		]}}`), nil
	}, 0)

	// 6. Survey: aggregates 30d count
	sr := NewSurveyResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":true,"result":{"pages":1,"count":3,"data":[
			{"SECURITY_CODE":"601606","SECURITY_NAME_ABBR":"长城军工","NOTICE_DATE":"2026-11-24 00:00:00","RECEIVE_START_DATE":"2026-11-23 00:00:00","RECEIVE_END_DATE":"2026-11-23","RECEIVE_WAY":"现场","RECEIVE_PLACE":"公司"},
			{"SECURITY_CODE":"601606","SECURITY_NAME_ABBR":"长城军工","NOTICE_DATE":"2026-11-10 00:00:00","RECEIVE_START_DATE":"2026-11-09 00:00:00","RECEIVE_END_DATE":"2026-11-09","RECEIVE_WAY":"电话","RECEIVE_PLACE":"线上"},
			{"SECURITY_CODE":"601606","SECURITY_NAME_ABBR":"长城军工","NOTICE_DATE":"2026-11-26 00:00:00","RECEIVE_START_DATE":"2026-11-25 00:00:00","RECEIVE_END_DATE":"2026-11-25","RECEIVE_WAY":"现场","RECEIVE_PLACE":"公司"}
		]}}`), nil
	}, 0)

	defer UseResolvers(fr, ur, rr, br, pr, sr)()
	ctx := context.Background()

	fs, ok := ForecastAsOf(ctx, "2026-11-24")
	if !ok || !fs.Complete || len(fs.Rows) != 2 {
		t.Fatalf("forecast expected 2 rows (future 000001 excluded), got ok=%v complete=%v rows=%+v", ok, fs.Complete, fs.Rows)
	}
	if fs.Rows[0].Code != "sh600519" || fs.Rows[0].ProfitYoY == nil || *fs.Rows[0].ProfitYoY != 15 {
		t.Fatalf("expected sh600519 midpoint 15, got %+v", fs.Rows[0])
	}
	if fs.Rows[1].Code != "sz301661" || fs.Rows[1].ForecastType != "预增" || *fs.Rows[1].ProfitYoY != 242.17 {
		t.Fatalf("expected sz301661 latest report 242.17, got %+v", fs.Rows[1])
	}

	us, ok := UnlockAsOf(ctx, "2026-11-24")
	if !ok || !us.Complete || len(us.Rows) != 1 || us.Rows[0].UnlockDays != 10 {
		t.Fatalf("unlock expected 10 days, got ok=%v rows=%+v", ok, us.Rows)
	}
	// Historical unlock (unarchived 2026-11-20 < today 2026-11-24) must NOT call network!
	prevUnlockCalls := unlockCalls.Load()
	if _, histOK := UnlockAsOf(ctx, "2026-11-20"); histOK || unlockCalls.Load() != prevUnlockCalls {
		t.Fatalf("historical unarchived unlock must stay unknown without network fetch: ok=%v calls=%d->%d",
			histOK, prevUnlockCalls, unlockCalls.Load())
	}

	rs, ok := ReduceAsOf(ctx, "2026-11-24")
	if !ok || !rs.Complete || len(rs.Rows) != 1 || rs.Rows[0].Count != 2 {
		t.Fatalf("reduce expected count 2, got ok=%v rows=%+v", ok, rs.Rows)
	}

	bs, ok := BuybackAsOf(ctx, "2026-11-24")
	if !ok || !bs.Complete || len(bs.Rows) != 1 || bs.Rows[0].Code != "sz000608" || bs.Rows[0].Progress != "实施中" {
		t.Fatalf("buyback expected only sz000608 active, got ok=%v rows=%+v", ok, bs.Rows)
	}
	// Historical buyback (unarchived 2026-11-20 < today 2026-11-24) must NOT call network!
	prevBuybackCalls := buybackCalls.Load()
	if _, histOK := BuybackAsOf(ctx, "2026-11-20"); histOK || buybackCalls.Load() != prevBuybackCalls {
		t.Fatalf("historical unarchived buyback must stay unknown without network fetch: ok=%v calls=%d->%d",
			histOK, prevBuybackCalls, buybackCalls.Load())
	}

	// Pledge on 2026-11-24 uses 2026-11-20 (available 2026-11-23); pledge on Friday 2026-11-20 must step back to 2026-11-13!
	ps, ok := PledgeAsOf(ctx, "2026-11-24")
	if !ok || ps.StatDate != "2026-11-20" || ps.AvailableDate != "2026-11-23" || len(ps.Rows) != 1 || ps.CoversMarket("bj920002") {
		t.Fatalf("pledge expected 1 sh/sz row (avail 11-23) and bj uncovered, got ok=%v snap=%+v", ok, ps)
	}
	psFri, okFri := PledgeAsOf(ctx, "2026-11-20")
	if !okFri || psFri.StatDate != "2026-11-13" {
		t.Fatalf("Friday 2026-11-20 pledge must NOT leak 2026-11-20 stat before Monday; expected 2026-11-13, got ok=%v stat=%s", okFri, psFri.StatDate)
	}

	ss, ok := SurveyAsOf(ctx, "2026-11-24")
	if !ok || !ss.Complete || len(ss.Rows) != 1 || ss.Rows[0].SurveyCount30D != 2 {
		t.Fatalf("survey expected 2 (future excluded), got ok=%v rows=%+v", ok, ss.Rows)
	}

	// Duplicate page 2 in Survey MUST be rejected (never double-count!) and never persisted to RawCache
	srDup := NewSurveyResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":true,"result":{"pages":2,"count":2,"data":[
			{"SECURITY_CODE":"601606","SECURITY_NAME_ABBR":"长城军工","NOTICE_DATE":"2026-11-20 00:00:00","RECEIVE_START_DATE":"2026-11-19","RECEIVE_END_DATE":"2026-11-19","RECEIVE_WAY":"现场","RECEIVE_PLACE":"公司"}
		]}}`), nil
	}, 0)
	defer UseResolvers(nil, nil, nil, nil, nil, srDup)()
	if _, dupOK := SurveyAsOf(ctx, "2026-11-20"); dupOK {
		t.Fatalf("duplicate survey page 2 must be rejected, not double-counted")
	}

	// B3 regression: Pledge with only 1 row (<1000) must NOT set Complete=true!
	if ps.Complete {
		t.Fatalf("B3 regression: pledge with 1 row (<1000) must have Complete=false")
	}

	// B4 regression: success:true + non-empty data WITHOUT result.pages/result.count must FAIL (never Complete empty!)
	rrBadMeta := NewReduceResolver(clk, func(ctx context.Context, endpoint, referer string) ([]byte, error) {
		return []byte(`{"success":true,"result":{"data":[{"SECURITY_CODE":"600779","NOTICE_DATE":"2026-11-20","DIRECTION":"减持"}]}}`), nil
	}, 0)
	defer UseResolvers(nil, nil, rrBadMeta, nil, nil, nil)()
	if _, badOK := ReduceAsOf(ctx, "2026-11-20"); badOK {
		t.Fatalf("B4 regression: missing pages/count metadata must fail, not succeed as Complete empty")
	}
}

func TestUnlockAndBuybackReadLatestSessionAcrossMidnight(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	clk := testkit.ResolveClock(testkit.At("2026-11-25 00:01"), testkit.Calendar{})
	ur := NewUnlockResolver(clk, func(context.Context, string, string) ([]byte, error) {
		return []byte("{\"success\":true,\"result\":{\"pages\":1,\"count\":1,\"data\":[{\"SECURITY_CODE\":\"301399\",\"FREE_DATE\":\"2026-12-04 00:00:00\",\"FREE_SHARES\":1000}]}}"), nil
	}, 0)
	br := NewBuybackResolver(clk, func(_ context.Context, endpoint, _ string) ([]byte, error) {
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		page, _ := strconv.Atoi(u.Query().Get("pageNumber"))
		items := make([]string, 0, 500)
		for i := (page - 1) * 500; i < min(page*500, 3001); i++ {
			items = append(items, fmt.Sprintf("{\"DIM_SCODE\":\"%06d\",\"REPURCODE\":\"RP%d\",\"REPURPROGRESS\":\"004\",\"UPDATEDATE\":\"2026-11-23\"}", 600000+i, i))
		}
		return []byte("{\"success\":true,\"result\":{\"pages\":7,\"count\":3001,\"data\":[" + strings.Join(items, ",") + "]}}"), nil
	}, 0)
	t.Cleanup(UseResolvers(nil, ur, nil, br, nil, nil))
	unlock, ok := UnlockAsOf(t.Context(), "2026-11-24")
	if !ok || !unlock.Complete || len(unlock.Rows) != 1 || unlock.Rows[0].UnlockDays != 10 {
		t.Fatalf("unlock: ok=%v, result=%+v", ok, unlock)
	}
	buyback, ok := BuybackAsOf(t.Context(), "2026-11-24")
	if !ok || !buyback.Complete || len(buyback.Rows) != 3001 || buyback.Rows[3000].Code != "sh603000" {
		t.Fatalf("buyback: ok=%v complete=%v rows=%d", ok, buyback.Complete, len(buyback.Rows))
	}
}
