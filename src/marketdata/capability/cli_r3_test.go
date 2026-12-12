package capability

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func TestScreenerVWAPScansUseDailySeries(t *testing.T) {
	t.Cleanup(sources.Use(resolve.NewMemStore()))
	oldFetch := sources.TDXFetch
	t.Cleanup(func() { sources.TDXFetch = oldFetch })
	sources.TDXFetch = func(_ context.Context, day string) ([]market.TDXDailyRow, error) {
		rows := []market.TDXDailyRow{
			{Date: day, Market: "sh", Code: "600001", Close: 9, PrevClose: 9, Open: 9, Low: 7, High: 13, Volume: 10000, AmountYuan: 80000},
			{Date: day, Market: "sh", Code: "600002", Close: 11, PrevClose: 11, Open: 11, Low: 7, High: 13, Volume: 10000, AmountYuan: 120000},
		}
		if day == "2026-11-19" {
			rows[0].Close, rows[0].AmountYuan = 10, 110000
			rows[1].Close, rows[1].AmountYuan = 10, 90000
		}
		return rows, nil
	}
	for _, d := range []string{"2026-11-18", "2026-11-19"} {
		if _, err := sources.TDXDay(t.Context(), d, true); err != nil {
			t.Fatal(err)
		}
	}
	clk := testkit.ResolveClock(testkit.At("2026-11-19 20:00"), testkit.Calendar{})
	for expr, want := range map[string]string{"C > VWAP": "sh600002", "C > REF(VWAP, 1)": "sh600001"} {
		p, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Date: "2026-11-19", Offline: true, Expressions: []string{expr}})
		if err != nil || p.Data == nil {
			t.Fatalf("%s = %+v, %v", expr, p, err)
		}
		hits := p.Data.CurrentState.(map[string]any)["hits"].([]screenerScanHit)
		if len(hits) != 1 || hits[0].Code != want {
			t.Fatalf("%s hits=%+v, want %s", expr, hits, want)
		}
	}
	spec := screener.ScreenSpec{Rules: []screener.ScreenRule{{Field: "vwap", Op: ">", Value: 10, Enabled: true}}}
	p, err := screenerScanWithClock(t.Context(), clk, ScreenerScanInput{Date: "2026-11-19", Offline: true, Spec: &spec})
	if err != nil || p.Data == nil {
		t.Fatalf("catalog rule = %+v, %v", p, err)
	}
	hits := p.Data.CurrentState.(map[string]any)["hits"].([]screenerScanHit)
	if len(hits) != 1 || hits[0].Code != "sh600001" {
		t.Fatalf("catalog VWAP rule must use the same series: %+v", hits)
	}
}

func TestScreenerGroupingAndSortingWithoutExpressions(t *testing.T) {
	clk, dates := seedCapabilityTDXStore(t, "bj821001", "bj830799", "bj870204", "bj430047", "bj920001")
	for _, input := range []ScreenerScanInput{{GroupBy: "board"}, {SortExpr: "AMOUNT"}} {
		input.Date, input.Offline = dates[len(dates)-1], true
		p, err := screenerScanWithClock(t.Context(), clk, input)
		if err != nil || p.Data == nil || p.Status == contract.StatusUnavailable {
			t.Fatalf("scan = %+v, %v", p, err)
		}
		state := p.Data.CurrentState.(map[string]any)
		if state["universe_count"] != 5 || state["matched_count"] != 5 || state["unknown_count"] != 0 {
			t.Fatalf("bond leaked into candidates or unknown_items: %+v", state)
		}
		hits := state["hits"].([]screenerScanHit)
		for i, hit := range hits {
			if hit.Code == "bj821001" {
				t.Fatal("bond in hits")
			}
			if input.SortExpr != "" && (hit.SortScore == nil || i > 0 && *hits[i-1].SortScore < *hit.SortScore) {
				t.Fatalf("amount sort failed: %+v", hits)
			}
		}
		if input.GroupBy != "" && state["groups"] == nil {
			t.Fatal("group-only scan lost groups")
		}
		if _, err := p.JSON(); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []ScreenerScanInput{{}, {Expressions: []string{" "}}, {GroupBy: " "}} {
		p, err := screenerScanWithClock(t.Context(), clk, input)
		if err != nil || p.Data != nil || p.Errors["expressions"] == "" {
			t.Fatalf("empty query accepted: %+v, %v", p, err)
		}
	}
}

func TestLhbSeatsSameDepartmentNetPreservesOriginalSides(t *testing.T) {
	old := lhbLiveSeats
	t.Cleanup(func() { lhbLiveSeats = old })
	detail := &models.LhbSeatDetailData{
		TradeDate: "2026-12-01",
		BuySeats: []models.LhbSeatItem{
			{OperateDeptName: "沪股通专用", SeatType: "北向资金", Buy: 100, Net: 100},
			{OperateDeptName: "国泰海通证券股份有限公司总部", SeatType: "游资", HotMoneyName: "样本", Buy: 50, Sell: 200, Net: -150},
			{OperateDeptName: "仅买方", Buy: 300},
		},
		SellSeats: []models.LhbSeatItem{
			{OperateDeptName: "沪股通专用", SeatType: "北向资金", Sell: 40, Net: -40},
			{OperateDeptName: "国泰海通证券股份有限公司总部", SeatType: "游资", HotMoneyName: "样本", Buy: 50, Sell: 200, Net: -150},
			{OperateDeptName: "仅卖方", Sell: 300},
		},
	}
	before, _ := json.Marshal(detail)
	lhbLiveSeats = func(context.Context, string, string) (*models.LhbSeatDetailData, error) { return detail, nil }
	p := Lhb(t.Context(), LhbInput{View: "seats", Code: "sh603186", Date: detail.TradeDate})
	raw, err := p.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Data struct {
			CurrentState struct {
				models.LhbSeatDetailData
				SameDeptNet []models.LhbSeatItem `json:"same_dept_net"`
			} `json:"current_state"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	state := wire.Data.CurrentState
	if !reflect.DeepEqual(state.BuySeats, detail.BuySeats) || !reflect.DeepEqual(state.SellSeats, detail.SellSeats) {
		t.Fatal("legacy buySeats/sellSeats changed")
	}
	if len(state.SameDeptNet) != 2 || state.SameDeptNet[0].Net != -150 || state.SameDeptNet[0].Buy != 50 || state.SameDeptNet[0].Sell != 200 ||
		state.SameDeptNet[1].Net != 60 || state.SameDeptNet[1].Buy != 100 || state.SameDeptNet[1].Sell != 40 {
		t.Fatalf("wrong merged nets or duplicated cross-side amounts: %+v", state.SameDeptNet)
	}
	if state.SameDeptNet[0].HotMoneyName != "样本" || state.SameDeptNet[1].SeatType != "北向资金" || p.Note == nil || !strings.Contains(*p.Note, "3 日榜") {
		t.Fatalf("missing metadata or basis: %s", raw)
	}
	after, _ := json.Marshal(detail)
	if string(before) != string(after) {
		t.Fatal("provider detail mutated")
	}
}
