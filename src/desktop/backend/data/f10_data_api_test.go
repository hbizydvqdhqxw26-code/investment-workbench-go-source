package data

import (
	"encoding/json"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"go-stock/backend/models"
	"math"
	"testing"
)

// F10 取数入口的代码归一：920xxx 是北交所新号段，不能落到「9 → 沪市」那条
// （R-WB-137；与 msPrefixed / contract.EastmoneySecID / 前端 exchangeOf6 同结论）。
// 900xxx 是沪 B，仍按沪市；已带交易所的输入原样返回。
func TestNormalizeF10Code(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		// 北交所新号段 92：改前会被判成 .SH
		{"920982", "920982.BJ"},
		{"920007", "920007.BJ"},
		// 沪 B 不是北交所
		{"900901", "900901.SH"},
		// 北交所老号段 43/83/87
		{"430047", "430047.BJ"},
		{"830799", "830799.BJ"},
		{"870199", "870199.BJ"},
		// 沪市主板 / 科创板
		{"600519", "600519.SH"},
		{"688981", "688981.SH"},
		// 深市主板 / 创业板
		{"000001", "000001.SZ"},
		{"300750", "300750.SZ"},
		// 场内基金仍按沪市
		{"510300", "510300.SH"},
		// 已带后缀：原样返回（不在本函数里纠正别人的判断）
		{"920982.SH", "920982.SH"},
		{"920982.BJ", "920982.BJ"},
		// 前缀输入经 contract.SuffixCode 归一
		{"bj920982", "920982.BJ"},
		{"sh600519", "600519.SH"},
		{"sz000001", "000001.SZ"},
		{"110001", "110001.SH"},
		{"128136", "128136.SZ"},
		{"sh000001", "000001.SH"},
		{"sz399001", "399001.SZ"},
		{"bj899050", "899050.BJ"},
		{"", ""},
		{"sh60000", ""},
	}
	for _, tt := range tests {
		if got := contract.SuffixCode(tt.in); got != tt.want {
			t.Errorf("contract.SuffixCode(%q) = %q，期望 %q", tt.in, got, tt.want)
		}
	}
}

// 同号段的判定必须同结论：F10 与同仓两处东财口径一致（92/8/4 归北交所，9 里只有 90 归沪市）。
func TestF10CodeSegmentAgreesWithOtherJudges(t *testing.T) {
	for _, code := range []string{"920982", "900901", "430047", "830799", "870199",
		"600519", "688981", "000001", "300750"} {
		f10 := contract.SuffixCode(code)
		prefixed := msPrefixed(code)
		secid := contract.EastmoneySecID(code)
		want := map[string]string{"SH": "sh", "SZ": "sz", "BJ": "bj"}[f10[len(f10)-2:]]
		if prefixed != want+code {
			t.Errorf("%s：contract.SuffixCode=%s 但 msPrefixed=%s", code, f10, prefixed)
		}
		wantSecid := map[string]string{"SH": "1.", "SZ": "0.", "BJ": "0."}[f10[len(f10)-2:]]
		if secid != wantSecid+code {
			t.Errorf("%s：contract.SuffixCode=%s 但 contract.EastmoneySecID=%s", code, f10, secid)
		}
	}
}

func TestF10FormatNumberDecimalPercentFields(t *testing.T) {
	cases := []struct {
		key  string
		val  float64
		want string
	}{
		{"PREMIUM_RATIO", -0.110114777618, "-11.01%"},
		{"TOTAL_BUYRIOTOP", 0.223948, "22.39%"},
		{"TOTAL_SELLRIOTOP", 0.176443, "17.64%"},
		{"DISCOUNT_RATIO", -12.8862, "-12.89%"},
	}
	for _, tc := range cases {
		if got := f10FormatNumber(tc.key, tc.val); got != tc.want {
			t.Errorf("f10FormatNumber(%q, %v) = %q, want %q", tc.key, tc.val, got, tc.want)
		}
	}
}

func TestMacroAndRZRQDecimalUnmarshal(t *testing.T) {
	var gdp models.GDP
	if err := json.Unmarshal([]byte(`{"FIRST_SAME":3.5,"SECOND_SAME":5.1}`), &gdp); err != nil {
		t.Fatalf("GDP unmarshal failed: %v", err)
	}
	if math.Abs(gdp.FIRSTSAME-3.5) > 1e-9 {
		t.Fatalf("GDP.FIRSTSAME = %v, want 3.5", gdp.FIRSTSAME)
	}

	var cpi models.CPI
	if err := json.Unmarshal([]byte(`{"CITY_ACCUMULATE":100.2,"RURAL_SEQUENTIAL":-0.3}`), &cpi); err != nil {
		t.Fatalf("CPI unmarshal failed: %v", err)
	}
	if math.Abs(cpi.CITYACCUMULATE-100.2) > 1e-9 || math.Abs(cpi.RURALSEQUENTIAL-(-0.3)) > 1e-9 {
		t.Fatalf("CPI = %+v", cpi)
	}

	var rzrq models.StockRZRQInfo
	if err := json.Unmarshal([]byte(`{"FIN_BUY_AMT":123456.78,"FIN_REPAY_AMT":23456.12,"FIN_NETBUY_AMT":100000.66,"MARGIN_BALANCE":14710898893.5}`), &rzrq); err != nil {
		t.Fatalf("StockRZRQInfo unmarshal failed: %v", err)
	}
	if math.Abs(rzrq.FINNETBUYAMT-100000.66) > 1e-9 {
		t.Fatalf("FINNETBUYAMT = %v", rzrq.FINNETBUYAMT)
	}
}
