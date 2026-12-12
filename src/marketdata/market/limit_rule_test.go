package market

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

// 涨停口径：板块与 ST 规则、切换日、北交所取整（R-WB-357）。
func TestLimitPctForBoardsAndST(t *testing.T) {
	cases := []struct {
		code, name, date string
		want             int
	}{
		{"sh600519", "贵州茅台", "2026-11-14", 10},
		{"sz000001", "平安银行", "2026-11-14", 10},
		{"sz300750", "宁德时代", "2026-11-14", 20},
		{"sh688981", "中芯国际", "2026-11-14", 20},
		{"bj920007", "某北交所", "2026-11-14", 30},
		// ST：切换日之前 5%，切换日起 10%（用户指出规则早已改）
		{"sh600001", "*ST某某", "2026-07-03", 5},
		{"sh600001", "*ST某某", "2026-07-06", 10},
		{"sh600001", "某某", "2026-07-03", 10},
		// 创业板 ST 仍是 20%
		{"sz300001", "ST某创", "2026-07-03", 20},
	}
	for _, c := range cases {
		if got := LimitPctFor(c.code, c.name, c.date); got != c.want {
			t.Fatalf("%s %s %s → %d%%，期望 %d%%", c.code, c.name, c.date, got, c.want)
		}
	}
}

// TestLimitRulesAllCodeFormatVectors freezes the pre-F2 algorithm against every
// raw vector, allowing only the three adjudicated prefix-classification bugs.
func TestLimitRulesAllCodeFormatVectors(t *testing.T) {
	data, err := os.ReadFile("../contracts/vectors/code_formats.json")
	if err != nil {
		t.Fatal(err)
	}
	var sections map[string][]struct {
		Raw string `json:"raw"`
	}
	if err := json.Unmarshal(data, &sections); err != nil {
		t.Fatal(err)
	}
	unique := map[string]bool{}
	for _, rows := range sections {
		for _, row := range rows {
			unique[row.Raw] = true
		}
	}
	raws := make([]string, 0, len(unique))
	for raw := range unique {
		raws = append(raws, raw)
	}
	sort.Strings(raws)
	fixes := map[string]struct {
		old, ordinary, beforeST, afterST int
		reason                           string
	}{
		"bj899050":    {30, 10, 5, 10, "北证指数必须先于北交8号段个股分类"},
		" 881101.ti ": {30, 10, 5, 10, "同花顺板块后缀不是北交所个股"},
		"88110x.TI":   {30, 10, 5, 10, "非法同花顺代码不能按8前缀认作北交个股"},
		"0.920001":    {10, 30, 30, 30, "东财0市场号包含北交，C02保留92北交号段"},
	}
	cases := []struct{ name, date string }{
		{"某某", "2026-07-03"},
		{"*ST某某", "2026-07-03"},
		{"*ST某某", "2026-07-06"},
	}
	// Independently hand-calculated prices for a 10.05 previous close: the
	// 30% case exercises Beijing floor-to-cent, others half-up rounding.
	prices := map[int]float64{5: 10.55, 10: 11.06, 20: 12.06, 30: 13.06}
	for raw := range fixes {
		if !unique[raw] {
			t.Fatalf("missing corrected vector %q", raw)
		}
	}
	for _, raw := range raws {
		t.Run(raw, func(t *testing.T) {
			for i, c := range cases {
				want := legacyLimitPctForVector(raw, c.name, c.date)
				if fix, changed := fixes[raw]; changed {
					if got := legacyLimitPctForVector(raw, "某某", c.date); got != fix.old {
						t.Fatalf("legacy baseline %q = %d, want %d", raw, got, fix.old)
					}
					want = []int{fix.ordinary, fix.beforeST, fix.afterST}[i]
					t.Logf("修正原因：%s", fix.reason)
				}
				if got := LimitPctFor(raw, c.name, c.date); got != want {
					t.Errorf("%q %s %s pct=%d, want=%d", raw, c.name, c.date, got, want)
				}
				if got := LimitPriceFor(10.05, raw, c.name, c.date); got != prices[want] {
					t.Errorf("%q %s %s price=%v, want=%v", raw, c.name, c.date, got, prices[want])
				}
			}
		})
	}
	t.Logf("%d sections, %d unique raw inputs: %d unchanged, %d corrected inputs (3 bug classes), %d pct/price pairs", len(sections), len(raws), len(raws)-len(fixes), len(fixes), len(raws)*len(cases))
}

// Frozen test-only bareLimitCode + BoardForCode from 2c018be. This must not
// call contract: the comparison needs an independent pre-migration baseline.
func legacyLimitPctForVector(code, name, date string) int {
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) == 8 && (code[:2] == "sh" || code[:2] == "sz" || code[:2] == "bj") {
		code = code[2:]
	}
	switch {
	case strings.HasPrefix(code, "300"), strings.HasPrefix(code, "301"), strings.HasPrefix(code, "302"), strings.HasPrefix(code, "688"), strings.HasPrefix(code, "689"):
		return 20
	case strings.HasPrefix(code, "4"), strings.HasPrefix(code, "8"), strings.HasPrefix(code, "92"):
		return 30
	}
	if strings.Contains(strings.ToUpper(name), "ST") && (date == "" || date < "2026-07-06") {
		return 5
	}
	return 10
}

func TestLimitPriceRounding(t *testing.T) {
	// 主板 10%：先按分定昨收再算，四舍五入到分（12.34×1.1=13.574→13.57；12.35×1.1=13.585→13.59）
	if got := LimitPriceFor(12.34, "sh600001", "某某", "2026-11-14"); got != 13.57 {
		t.Fatalf("主板涨停价 %v，期望 13.57", got)
	}
	if got := LimitPriceFor(12.35, "sh600001", "某某", "2026-11-14"); got != 13.59 {
		t.Fatalf("主板涨停价 %v，期望 13.59", got)
	}
	// 北交所 30%：向下取整到分
	if got := LimitPriceFor(10.01, "bj920007", "某某", "2026-11-14"); got != 13.01 {
		t.Fatalf("北交所涨停价 %v，期望 13.01", got)
	}
	// ST 5% 与切换后 10%
	if got := LimitPriceFor(10, "sh600001", "*ST某某", "2026-07-03"); got != 10.50 {
		t.Fatalf("ST 5%% 涨停价 %v，期望 10.50", got)
	}
	if got := LimitPriceFor(10, "sh600001", "*ST某某", "2026-07-06"); got != 11.00 {
		t.Fatalf("ST 10%% 涨停价 %v，期望 11.00", got)
	}
	// 跌停价同一套规则
	if got := LimitDownPriceFor(10, "sh600001", "*ST某某", "2026-07-03"); got != 9.50 {
		t.Fatalf("ST 跌停价 %v，期望 9.50", got)
	}
	if got := LimitPriceFor(0, "sh600001", "某某", "2026-11-14"); got != 0 {
		t.Fatalf("昨收未知应返回 0，实际 %v", got)
	}
}

func TestAtLimitUpUsesPriceNotPercent(t *testing.T) {
	// ST 5%：涨 5% 就是涨停，按 10% 阈值会漏
	if !AtLimitUp(10.50, 10, "sh600001", "*ST某某", "2026-07-03") {
		t.Fatal("ST 涨 5% 应判涨停")
	}
	if AtLimitUp(10.40, 10, "sh600001", "*ST某某", "2026-07-03") {
		t.Fatal("ST 涨 4% 不应判涨停")
	}
	// 切换后 ST 10%：涨 5% 不再涨停
	if AtLimitUp(10.50, 10, "sh600001", "*ST某某", "2026-07-06") {
		t.Fatal("2026-07-06 起 ST 涨 5% 不应判涨停")
	}
	if !AtLimitUp(11.00, 10, "sh600001", "*ST某某", "2026-07-06") {
		t.Fatal("2026-07-06 起 ST 涨 10% 应判涨停")
	}
	// 北交所 30%：涨 20% 不是涨停
	if AtLimitUp(12.00, 10, "bj920007", "某某", "2026-11-14") {
		t.Fatal("北交所涨 20% 不应判涨停")
	}
	if !AtLimitUp(13.00, 10, "bj920007", "某某", "2026-11-14") {
		t.Fatal("北交所涨 30% 应判涨停")
	}
}

func TestMarketOverviewLimitStateUsesSharedCurrentRules(t *testing.T) {
	row := MarketSnapshotRow{Code: "sh600001", Name: "*ST某某", AsOf: "2026-11-13 10:00:00"}
	price, preClose := 10.50, 10.0
	row.Price, row.PreClose = &price, &preClose
	if up, down := msLimitState(&row); up || down {
		t.Fatal("ST 新规则下涨 5% 不得再判涨停")
	}
	price = 11.00
	row.Price = &price
	if up, down := msLimitState(&row); !up || down {
		t.Fatal("ST 新规则下达到 10% 涨停价应判涨停")
	}
}

func TestNewListingWithoutFixedPriceLimit(t *testing.T) {
	for _, tc := range []struct {
		code, name, day string
		noLimit         bool
	}{
		{"bj920309", "N菊乐", "2026-11-17", true},
		{"sh688827", "N铂钛", "2026-11-10", true},
		{"sh688827", "C铂钛", "2026-11-16", true},
		{"sz300001", "C新股", "2026-11-16", true},
		{"sh688827", "铂钛锡", "2026-11-17", false},
		{"bj920309", "菊乐股份", "2026-11-18", false},
		{"sh600001", "CNC材料", "2026-11-16", false},
		{"sh600001", "N主板", "2022-11-16", false},
	} {
		if got := IsIPOWithoutPriceLimit(tc.code, tc.name, tc.day); got != tc.noLimit {
			t.Fatalf("%s %s %s no price limit = %t, want %t", tc.code, tc.name, tc.day, got, tc.noLimit)
		}
		if up, down := AtLimitUp(18, 10, tc.code, tc.name, tc.day), AtLimitDown(5, 10, tc.code, tc.name, tc.day); up == tc.noLimit || down == tc.noLimit {
			t.Fatalf("%s %s %s unexpected limit detection: up=%t down=%t", tc.code, tc.name, tc.day, up, down)
		}
	}
}
