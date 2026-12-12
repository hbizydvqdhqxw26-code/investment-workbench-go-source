package capability

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"math"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func p5CandidatePanel(stocks, bars int) (*screener.Panel, []string, string) {
	panel := &screener.Panel{ByCode: map[string]*screener.Series{}}
	codes := make([]string, stocks)
	for j := range codes {
		code := fmt.Sprintf("sh%06d", 600000+j)
		codes[j] = code
		s := &screener.Series{Code: code, Name: "sample"}
		for i := 0; i < bars; i++ {
			price := 100 + float64(i)/10
			s.Dates = append(s.Dates, fmt.Sprintf("%08d", i))
			s.Open = append(s.Open, price-.1)
			s.High = append(s.High, price+1)
			s.Low = append(s.Low, price-1)
			s.Close = append(s.Close, price)
			s.PrevClose = append(s.PrevClose, price-.1)
			s.Volume = append(s.Volume, 100)
			s.Amount = append(s.Amount, price*10000)
			s.Turnover = append(s.Turnover, 5)
			s.FloatMV = append(s.FloatMV, 1e9)
			s.TotalMV = append(s.TotalMV, 2e9)
			s.IsZT = append(s.IsZT, 0)
			s.IsDT = append(s.IsDT, 0)
		}
		panel.ByCode[code] = s
	}
	panel.Coverage.HasTargetTDX = true
	return panel, codes, panel.ByCode[codes[0]].Dates[bars-1]
}

func BenchmarkScreenerCandidatesDerived(b *testing.B) {
	panel, codes, day := p5CandidatePanel(5400, 251)
	for _, expr := range []string{"close > ma(close, 20)", "pct_20d > 0", "chip_profit_ratio > 50"} {
		spec := screener.ScreenSpec{Rules: []screener.ScreenRule{{Field: "expr", Op: "==", Value: expr, Enabled: true}}}
		draft := screener.ValidateDraftWithCustom(spec, nil)
		needs, maxBars, _, _ := screenerScanDatasets(draft, nil)
		b.Run(expr, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if len(buildScanCandidates(panel, map[string]market.MarketSnapshotRow{}, screenerScanData{}, codes, day, maxBars, needs, draft.Normalized, nil)) != len(codes) {
					b.Fatal("candidates")
				}
			}
		})
	}
}

func TestScreenerDerivedReferenceFamiliesAndEagerJSONParity(t *testing.T) {
	customs := []screener.CustomIndicatorSpec{
		{ID: "daily", Name: "daily", Abbr: "D", Kind: "pane", Glossary: screener.TermGlossary{Summary: "test"}, Vars: []screener.CustomIndicatorVar{{Key: "x", Expression: "pct_20d"}}, Outputs: []screener.CustomIndicatorOutput{{Key: "out", Label: "out", Expression: "x", Type: "line"}}},
		{ID: "chip", Name: "chip", Abbr: "C", Kind: "pane", Glossary: screener.TermGlossary{Summary: "test"}, Outputs: []screener.CustomIndicatorOutput{{Key: "out", Label: "out", Expression: "chip_profit_ratio", Type: "line"}}},
		{ID: "nested", Name: "nested", Abbr: "N", Kind: "pane", Glossary: screener.TermGlossary{Summary: "test"}, Vars: []screener.CustomIndicatorVar{{Key: "a", Expression: "pct_20d"}, {Key: "b", Expression: "a"}}, Outputs: []screener.CustomIndicatorOutput{{Key: "out", Label: "out", Expression: "b", Type: "line"}}},
	}
	rule := func(field string, value any) screener.ScreenRule {
		return screener.ScreenRule{ID: "p5", Field: field, Op: ">", Value: value, Enabled: true}
	}
	whereRule := rule("pct_20d", 0)
	cases := []struct {
		name        string
		spec        screener.ScreenSpec
		daily, chip bool
	}{
		{"plain", screener.ScreenSpec{Rules: []screener.ScreenRule{rule("expr", "close > ma(close, 20)")}}, false, false},
		{"daily", screener.ScreenSpec{Rules: []screener.ScreenRule{rule("pct_20d", 0)}}, true, false},
		{"daily_expr", screener.ScreenSpec{Rules: []screener.ScreenRule{rule("expr", "pct_20d > 0")}}, true, false},
		{"chip", screener.ScreenSpec{Rules: []screener.ScreenRule{rule("expr", "chip_profit_ratio > 50")}}, false, true},
		{"both", screener.ScreenSpec{Rules: []screener.ScreenRule{rule("expr", "pct_20d > 0 and chip_profit_ratio > 50")}}, true, true},
		{"custom_daily", screener.ScreenSpec{Rules: []screener.ScreenRule{rule("expr", "custom.daily.out > 0")}}, true, false},
		{"custom_chip", screener.ScreenSpec{Rules: []screener.ScreenRule{rule("expr", "custom.chip.out > 50")}}, false, true},
		{"custom_nested", screener.ScreenSpec{Rules: []screener.ScreenRule{rule("expr", "custom.nested.out > 0")}}, true, false},
		{"sort", screener.ScreenSpec{SortBy: "pct_20d"}, true, false},
		{"sort_expr", screener.ScreenSpec{SortExpr: "custom.chip.out"}, false, true},
		{"where", screener.ScreenSpec{Where: &screener.ScreenRuleNode{ID: "where", Kind: "rule", Enabled: true, Rule: &whereRule}}, true, false},
	}
	panel, codes, day := p5CandidatePanel(3, 251)
	quotes := make(map[string]market.MarketSnapshotRow, len(codes))
	for _, code := range codes {
		s := panel.ByCode[code]
		quotes[code] = market.MarketSnapshotRow{Code: code, Name: s.Name, Price: &s.Close[250], Volume: &s.Volume[250]}
	}
	if err := panel.SetCustomIndicators(customs); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			draft := screener.ValidateDraftWithCustom(tc.spec, customs)
			if !draft.Valid {
				t.Fatalf("invalid fixture: %v", draft.Errors)
			}
			daily, chip := screenerDerivedNeeds(draft.Normalized, customs)
			if daily != tc.daily || chip != tc.chip {
				t.Fatalf("families got %v/%v want %v/%v", daily, chip, tc.daily, tc.chip)
			}
			needs, bars, criteria, _ := screenerScanDatasets(draft, customs)
			got := buildScanCandidates(panel, quotes, screenerScanData{}, codes, day, bars, needs, draft.Normalized, customs)
			want := legacyP5BuildScanCandidates(panel, quotes, screenerScanData{}, codes, day, bars, needs)
			for _, c := range got {
				if !chip && c.number("chip_profit_ratio") != nil {
					t.Fatal("unrequested chip computation ran")
				}
				if !daily && c.number("pct_20d") != nil {
					t.Fatal("unrequested daily computation ran")
				}
			}
			encode := func(c []screenerCandidate) []byte {
				hits, groups, funnel, evaluable, unknown, bj, items := evaluateScreenerScan(c, draft, "", screenerScanData{}, customs, criteria)
				if len(hits) != len(codes) {
					t.Fatalf("expected all sample hits, got %d, unknown %d", len(hits), unknown)
				}
				b, err := json.Marshal([]any{hits, groups, funnel, evaluable, unknown, bj, items})
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			if a, b := encode(got), encode(want); !bytes.Equal(a, b) {
				t.Fatalf("lazy/eager JSON differs:\n%s\n%s", a, b)
			}
		})
	}
	if daily, chip := screenerDerivedNeeds(screener.ScreenSpec{GroupBy: "pct_20d"}, nil); !daily || chip {
		t.Fatal("group dependency missed")
	}
	for _, field := range []string{"pct_5d", "pct_10d", "pct_20d", "pct_60d", "pct_120d", "pct_250d", "pos_60d", "drawdown_20d", "drawdown_60d", "vol_ratio_5d", "vol_ratio_20d", "bias_20", "atr14_pct", "consec_up", "zt_count_10d", "zt_count_20d"} {
		if daily, chip := screenerDerivedNeeds(screener.ScreenSpec{SortBy: field}, nil); !daily || chip {
			t.Fatalf("missed daily field %s", field)
		}
	}
}

// Frozen from 2428918e: eager candidate construction oracle.
func legacyP5BuildScanCandidates(panel *screener.Panel, quotes map[string]market.MarketSnapshotRow, data screenerScanData,
	codes []string, day string, maxBars int, needs map[string]bool) []screenerCandidate {
	candidates := make([]screenerCandidate, 0, len(codes))
	for _, code := range codes {
		q, quoted := quotes[code]
		c := screenerCandidate{
			hit:     screenerScanHit{Code: code, Board: scanStockBoard(code), SignalDate: day, TriggerDate: day},
			numbers: map[string]float64{}, strings: map[string]string{},
		}
		_, barPresent := panel.ByCode[code].BarAtDate(day)
		if panel.Coverage.HasTargetTDX && !barPresent {
			if s := panel.ByCode[code]; s != nil {
				c.hit.Name = s.Name
			}
			candidates = append(candidates, c)
			continue
		}
		poolPresent := false
		if !panel.Coverage.HasTargetTDX {
			for _, pool := range data.pools {
				if _, ok := pool[code]; ok {
					poolPresent = true
					break
				}
			}
		}
		c.present = quoted || barPresent || poolPresent
		c.settledTDX = panel.Coverage.HasTargetTDX && barPresent
		c.applyQuote(q, day)
		if c.number("list_days") == nil {
			if days := screener.ComputeListDays(data.listDates[code], day); days != nil {
				c.numbers["list_days"] = float64(*days)
			}
		}
		c.applyAux(data, day)
		c.series = panel.ByCode[code]
		if c.present && (quoted || len(c.numbers) > 0 || len(c.scalarBounds) > 0) {
			live := screener.LiveBar{Date: day, Name: c.hit.Name, IsST: c.numbers["is_st"] == 1, Scalars: c.numbers, ScalarBounds: c.scalarBounds}
			if quoted && !panel.Coverage.HasTargetTDX {
				live.Open, live.High, live.Low, live.Close = q.Open, q.High, q.Low, q.Price
				live.PrevClose, live.Volume, live.Amount = q.PreClose, q.Volume, q.Amount
				if v, ok := c.numbers["in_zt"]; ok {
					b := v != 0
					live.InZT = &b
				}
				if v, ok := c.numbers["in_dt"]; ok {
					b := v != 0
					live.InDT = &b
				}
			}
			c.attachLiveBar(code, live, quoted && !panel.Coverage.HasTargetTDX && q.Suspended)
		}
		if c.hit.Name == "" && c.series != nil {
			c.hit.Name = c.series.Name
		}
		c.legacyP5ApplySeries(day, maxBars, needs[screener.DatasetPools], q)
		c.hit.Amount, c.hit.Turnover = c.number("amount"), c.number("turnover")
		c.hit.TotalMV, c.hit.FloatMV = c.number("total_mv"), c.number("float_mv")
		c.hit.VWAP = c.dailyVWAP(day)
		c.applyPoolRatios()
		c.strings["code"], c.strings["name"] = code, c.hit.Name
		c.strings["board"], c.strings["industry"] = c.hit.Board, c.hit.Industry
		candidates = append(candidates, c)
	}
	return candidates
}
func (c *screenerCandidate) legacyP5ApplySeries(day string, maxBars int, poolNeeded bool, q market.MarketSnapshotRow) {
	price, open, preClose, high, low := c.number("price"), q.Open, q.PreClose, q.High, q.Low
	suspended := q.Suspended
	bar, hasBar := c.series.BarAtDate(day)
	if hasBar {
		price, open, preClose, high, low = &bar.Close, &bar.Open, &bar.PrevClose, &bar.High, &bar.Low
		suspended = suspended || (c.settledTDX && bar.Volume == 0)
	}
	derived, _ := contract.DeriveQuoteRow(c.hit.Code, suspended, price, open, preClose, high, low, q.LimitUp)
	c.hit.ChangeAmount, c.hit.ChangePct, c.hit.OpenPct = derived.ChangeAmount, derived.ChangePct, derived.OpenPct
	c.hit.Amplitude, c.hit.LimitUpDistPct = derived.Amplitude, derived.LimitUpDistPct
	c.putNumber("limit_up_dist_pct", derived.LimitUpDistPct)
	if suspended {
		delete(c.numbers, "change_pct")
		delete(c.numbers, "amplitude")
	} else {
		if derived.ChangePct != nil {
			c.putNumber("change_pct", derived.ChangePct)
		} else if source := c.number("change_pct"); source != nil {
			c.hit.ChangePct = source
		}
		if derived.Amplitude != nil {
			c.putNumber("amplitude", derived.Amplitude)
		} else if source := c.number("amplitude"); source != nil && *source >= 0 {
			c.hit.Amplitude = source
		} else {
			delete(c.numbers, "amplitude")
		}
	}

	if c.series.Len() == 0 || c.series.Dates[c.series.Len()-1] != day {
		c.hit.Close = c.number("price")
		c.hit.VolumeHands = c.number("volume")
		return
	}
	idx := c.series.Len() - 1
	if hasBar {
		close := math.Round(bar.Close*100) / 100
		c.hit.Close = &close
		c.numbers["price"] = bar.Close
		c.putNumber("amount", &bar.Amount)
		c.putNumber("volume", &bar.Volume)
		if _, known := c.numbers["is_st"]; !known && bar.Name != "" {
			c.numbers["is_st"] = scanBool(bar.IsST)
		}
		c.putNumber("in_zt", &bar.IsZT)
		c.putNumber("in_dt", &bar.IsDT)
	}
	if volume, ok := c.numbers["volume"]; ok {
		v := math.Round(volume*100) / 100
		c.hit.VolumeHands = &v
		if _, known := c.numbers["suspended"]; !known {
			c.numbers["suspended"] = scanBool(volume == 0)
		}
	}
	if c.hit.Close == nil {
		c.hit.Close = c.number("price")
	}
	if poolNeeded {
		for _, kind := range []string{"zt", "dt"} {
			field := "in_" + kind
			if v, ok := c.numbers[field]; ok {
				// A same-day pool fills an unknown flag; the settled bar has priority.
				c.series = c.series.WithPoolLimitFlag(idx, kind == "zt", v)
			}
		}
	}
	for field, values := range map[string][]float64{"turnover": c.series.Turnover, "float_mv": c.series.FloatMV, "total_mv": c.series.TotalMV} {
		if idx < len(values) {
			c.putNumber(field, &values[idx])
		}
	}
	d := screener.ComputeDerivedMetrics(c.series, idx)
	if maxBars > 1 {
		for field, value := range map[string]*float64{
			"pct_5d": d.Pct5D, "pct_10d": d.Pct10D, "pct_20d": d.Pct20D, "pct_60d": d.Pct60D,
			"pct_120d": d.Pct120D, "pct_250d": d.Pct250D, "pos_60d": d.Pos60D,
			"drawdown_20d": d.Drawdown20D, "drawdown_60d": d.Drawdown60D, "vol_ratio_5d": d.VolRatio5D,
			"vol_ratio_20d": d.VolRatio20D, "bias_20": d.Bias20, "atr14_pct": d.ATR14Pct, "chip_profit_ratio": d.ChipProfitRatio,
		} {
			c.putNumber(field, value)
		}
		c.putCount("consec_up", d.ConsecUp)
		c.putCount("zt_count_10d", d.ZTCount10D)
		c.putCount("zt_count_20d", d.ZTCount20D)
	}
}

func TestScreenerCandidateVWAPMatchesExpression(t *testing.T) {
	const code, day = "sh600410", "2026-12-01"
	const low, high, volume = 9.0, 11.0, 100.0
	// The full-precision value is below close. Rounding it to three decimals
	// would make C > VWAP false.
	const vwap, close = 10.1236, 10.124
	value, err := screener.Compile("vwap")
	if err != nil {
		t.Fatal(err)
	}
	comparison, err := screener.Compile("C > VWAP")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		edit       func(*market.MarketSnapshotRow)
		seriesOnly bool
		settled    bool
		gap        bool
		known      bool
	}{
		{name: "full precision live", known: true},
		{name: "full precision settled", seriesOnly: true, settled: true, known: true},
		{name: "live suspension", edit: func(q *market.MarketSnapshotRow) { q.Suspended = true }},
		{name: "settled suspension", seriesOnly: true, settled: true},
		{name: "calendar gap", seriesOnly: true, settled: true, gap: true},
		{name: "missing target bar", settled: true},
		{name: "missing low", edit: func(q *market.MarketSnapshotRow) { q.Low = nil }},
		{name: "missing high", edit: func(q *market.MarketSnapshotRow) { q.High = nil }},
		{name: "shares instead of hands", edit: func(q *market.MarketSnapshotRow) { q.Volume = testF64(volume * 100) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := market.MarketSnapshotRow{
				Open: testF64(close), Price: testF64(close), Low: testF64(low), High: testF64(high),
				Amount: testF64(vwap * volume * 100), Volume: testF64(volume),
			}
			if tc.edit != nil {
				tc.edit(&q)
			}
			panel := &screener.Panel{ByCode: map[string]*screener.Series{}}
			panel.Coverage.HasTargetTDX = tc.settled
			quotes := map[string]market.MarketSnapshotRow{code: q}
			if tc.seriesOnly {
				s := screener.WithLiveBar(nil, code, screener.LiveBar{
					Date: day, Open: q.Open, High: q.High, Low: q.Low, Close: q.Price,
					Amount: q.Amount, Volume: q.Volume,
				})
				s.Suspended = []bool{!tc.known && !tc.gap}
				s.MarketGap = []bool{tc.gap}
				panel.ByCode[code] = s
				delete(quotes, code)
			}
			c := buildScanCandidates(panel, quotes, screenerScanData{}, []string{code},
				day, 1, nil, screener.ScreenSpec{}, nil)[0]
			got, known := value.EvalValueAtDate(c.series, day)
			outcome := comparison.EvalAtDate(c.series, day)
			if !tc.known {
				if known || c.hit.VWAP != nil || outcome != screener.EvalUnknown {
					t.Fatalf("VWAP = (%g, %v), hit.VWAP = %v, comparison = %v; all should be unknown", got, known, c.hit.VWAP, outcome)
				}
				return
			}
			if !known || c.hit.VWAP == nil || *c.hit.VWAP != got || got != vwap || outcome != screener.EvalHit {
				t.Fatalf("VWAP = (%g, %v), hit.VWAP = %v, comparison = %v; want equal unrounded VWAP %g and a hit", got, known, c.hit.VWAP, outcome, vwap)
			}
		})
	}
}
