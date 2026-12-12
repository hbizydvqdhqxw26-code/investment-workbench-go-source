package data

import (
	"testing"
)

func TestTencentKLinePreservesRowsWithCorporateActionTail(t *testing.T) {
	wire := []byte(`{"code":0,"data":{"sz300750":{"qfqday":[
		["2026-11-18", "238.24", "241.01", "242.66", "237.28", "287868", {"action":{"cash":1.01,"tags":["dividend"]}}],
		["2026-11-19", 239.93, "234.58", 240.79, 233.3, 373862, "opaque"],
		["2026-11-20", "-", "235", "237", "233", "300000", {"ignored":true}]
	]}}}`)
	got, err := (&TencentKLineApi{}).decodeActivityDay(wire, "sz300750")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Data == nil || len(*got.Data) != 2 || got.Adjustment != "qfq" || got.Source != "tencent" {
		t.Fatalf("lost a valid adjusted series: %+v", got)
	}
	prepareStockDayActivity(got, "sz300750", "101", "qfq")
	first, last := (*got.Data)[0], (*got.Data)[1]
	if first.Day != "2026-11-18" || first.Close != "241.01" || first.Volume != "287868" || first.Amount != "" ||
		last.Day != "2026-11-19" || last.Open != "239.93" || last.Volume != "373862" || last.VolumeUnit != "hands" {
		t.Fatalf("unexpected price or volume: first=%+v last=%+v", first, last)
	}
}

func TestKLineProviderActivityDoesNotTurnMissingIntoZero(t *testing.T) {
	const wire = "2026-11-18,10,10.25,10.50,10,0,-,5,2.5,0.25,null"
	api := &EastMoneyKLineApi{}
	east := api.parseKLine(wire, "0", true)
	if east.Volume != "0" || east.Amount != "" || east.TurnoverRate != "" {
		t.Fatalf("unexpected Eastern Money fields: %+v", east)
	}
	legacy := api.parseKLine(wire, "1", false)
	if legacy.Volume != "0" || legacy.Amount != "0" || legacy.TurnoverRate != "0" {
		t.Fatalf("legacy East Money parsing changed: %+v", legacy)
	}
}

func TestPrepareStockDayActivityKeepsPricePriorityAndAdjustmentBasis(t *testing.T) {
	row := KLineData{Day: "2026-11-18", Open: "10", Close: "10.25", High: "10.50", Low: "10", Volume: "100", Amount: "1020", TurnoverRate: "1.23"}
	cases := []struct {
		name      string
		code      string
		source    string
		period    string
		requested string
		explicit  string
		unit      string
		adjust    string
		avg       string
		turnover  string
	}{
		{"same raw TDX data", "sz300750", "tdx-mac", "101", "none", "", "shares", "none", "10.2", "1.23"},
		{"cannot carry raw VWAP into qfq", "sz300750", "tdx-mac", "101", "qfq", "", "shares", "qfq", "", "1.23"},
		{"cannot carry raw VWAP into hfq", "sz300750", "tdx-mac", "101", "hfq", "", "shares", "hfq", "", "1.23"},
		{"ordinary TDX historical float not known", "sz300750", "tdx", "101", "none", "", "shares", "none", "10.2", ""},
		{"no exact sublot shares for Eastern Money", "sz300750", "eastmoney", "101", "none", "", "hands", "none", "", "1.23"},
		{"Tencent reported actual adjustment wins", "sh688256", "tencent", "101", "hfq", "qfq", "shares", "qfq", "", "1.23"},
		{"Tencent Shenzhen lots", "sz300750", "tencent", "101", "none", "none", "hands", "none", "", "1.23"},
		{"WS and other periods are untouched", "sh688256", "tencent", "5", "none", "none", "", "none", "", "1.23"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			rows := []KLineData{row}
			result := &KLineSourceResult{Data: &rows, Source: tt.source, Adjustment: tt.explicit}
			prepareStockDayActivity(result, tt.code, tt.period, tt.requested)
			got := rows[0]
			if got.Close != row.Close || result.Source != tt.source || result.Adjustment != tt.adjust ||
				got.VolumeUnit != tt.unit || got.AvgPrice != tt.avg || got.TurnoverRate != tt.turnover {
				t.Fatalf("result=%+v row=%+v", result, got)
			}
			if tt.period == "101" && tt.adjust == "none" {
				if got.RawClose != row.Close || got.RawHigh != row.High {
					t.Fatalf("raw OHLC not forwarded: %+v", got)
				}
			} else if got.RawClose != "" {
				t.Fatalf("adjusted output claimed raw OHLC: %+v", got)
			}
		})
	}
}

func TestStockDayAvgPriceRejectsNonmatchingOrUnknownFields(t *testing.T) {
	row := KLineData{Low: "10", High: "10.50", VolumeUnit: "shares", Volume: "100", Amount: "6000"}
	if got := stockDayAvgPrice(row); got != "" {
		t.Fatalf("impossible mean %q", got)
	}
	row.Amount = "Inf"
	if got := stockDayAvgPrice(row); got != "" {
		t.Fatalf("non-finite mean %q", got)
	}
}
