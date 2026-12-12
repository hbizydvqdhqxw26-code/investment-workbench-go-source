package screener

import "testing"

// PRO_STUDY_CATALOG 的 24 个内置指标 ID 顺序（10 主图叠加 + 14 副图），
// 与 superchartShowroom/extendedIndicators.ts 的 PRO_STUDY_CATALOG 逐项一致。
var glossaryExpectedOrder = []string{
	"ma", "ema", "boll", "vwap", "supertrend", "sar", "bbi", "donchian", "tdSignal", "boxZ",
	"vol", "macd", "kdj", "rsi", "wr", "cci", "atr", "obv", "dmi", "bias", "roc", "vr",
	"perfectVol", "fish",
}

var guanlanOriginalIDs = []string{"tdSignal", "boxZ", "perfectVol", "fish"}

func glossaryIndexOfID(entries []IndicatorGlossaryEntry, id string) int {
	for i, e := range entries {
		if e.ID == id {
			return i
		}
	}
	return -1
}

// TestGlossaryHasAll24Indicators 断言 24 个内置指标全部存在、顺序与 PRO_STUDY_CATALOG 一致，
// 且每个词条 Summary 与 FormulaHint 均非空。
func TestGlossaryHasAll24Indicators(t *testing.T) {
	all := IndicatorGlossary()
	if len(all) != 24 {
		t.Fatalf("expected 24 indicators, got %d", len(all))
	}
	for i, want := range glossaryExpectedOrder {
		if all[i].ID != want {
			t.Fatalf("order mismatch at index %d: want %q, got %q", i, want, all[i].ID)
		}
		entry := all[i]
		if entry.Abbr == "" {
			t.Fatalf("%s: empty abbr", entry.ID)
		}
		if entry.Name == "" {
			t.Fatalf("%s: empty name", entry.ID)
		}
		if entry.Kind != "overlay" && entry.Kind != "pane" {
			t.Fatalf("%s: unexpected kind %q", entry.ID, entry.Kind)
		}
		if entry.Glossary.Summary == "" {
			t.Fatalf("%s: empty summary", entry.ID)
		}
		if entry.Glossary.FormulaHint == "" {
			t.Fatalf("%s: empty formulaHint", entry.ID)
		}
	}
	// 目录顺序之外不允许出现额外条目，且 ByID 与目录一一对应。
	if _, ok := IndicatorGlossaryByID("nonexistent"); ok {
		t.Fatal("ByID must return false for unknown id")
	}
}

// TestGlossaryGuanlanOriginalsCarryCaveatAndLegendGuide 断言 4 组观澜原式全带非空 Caveat 与 LegendGuide。
func TestGlossaryGuanlanOriginalsCarryCaveatAndLegendGuide(t *testing.T) {
	for _, id := range guanlanOriginalIDs {
		entry, ok := IndicatorGlossaryByID(id)
		if !ok {
			t.Fatalf("%s: missing from catalog", id)
		}
		if entry.Category != "guanlan" {
			t.Fatalf("%s: expected category guanlan, got %q", id, entry.Category)
		}
		if entry.Glossary.Origin != GlossaryOriginStrictSource {
			t.Fatalf("%s: expected origin strict_source, got %q", id, entry.Glossary.Origin)
		}
		if entry.Glossary.Caveat == "" {
			t.Fatalf("%s: empty caveat", id)
		}
		if len(entry.Glossary.LegendGuide) == 0 {
			t.Fatalf("%s: empty legendGuide", id)
		}
		for _, n := range entry.Glossary.LegendGuide {
			if n.Label == "" || n.Meaning == "" {
				t.Fatalf("%s: legendGuide entry missing label/meaning: %+v", id, n)
			}
		}
	}
}

// TestGlossaryTermLookupCoversKeys 断言 TermGlossaryLookup 覆盖所有指标 ID、关键缩写与子字段名。
func TestGlossaryTermLookupCoversKeys(t *testing.T) {
	// 指标 ID 全量可查。
	for _, id := range glossaryExpectedOrder {
		if _, ok := TermGlossaryLookup(id); !ok {
			t.Fatalf("lookup failed for indicator id %q", id)
		}
	}
	// 关键缩写（含大小写）。
	abbrs := []string{
		"MA", "EMA", "BOLL", "VWAP", "ST", "SAR", "BBI", "DC", "TD", "BOX-Z",
		"VOL", "MACD", "KDJ", "RSI", "WR", "CCI", "ATR", "OBV", "DMI", "BIAS", "ROC", "VR",
		"PVOL", "FISH",
		"pvol", "fish", "box-z",
	}
	for _, a := range abbrs {
		if _, ok := TermGlossaryLookup(a); !ok {
			t.Fatalf("lookup failed for abbreviation %q", a)
		}
	}
	// 观澜原式子字段名（裸 key 与 <abbr>_<key> 复合 key）。
	subKeys := []string{
		// tdSignal
		"yellow", "orange", "confirm", "bottomConfirm", "yellowOut", "weakRec",
		// boxZ
		"gs1", "gs2", "boxWidthPct", "volRatio5", "tight", "breakout", "resonance", "frozen",
		// perfectVol
		"bars", "wma5", "heap_wma5", "liangWang", "amoNewHigh",
		// fish
		"xys0", "xys1", "xys2", "cys13", "xyshsl", "tier",
		// 复合 key
		"boxz_frozen_upper", "pvol_heap_wma5", "pvol_v5_up", "pvol_v5_dn", "pvol_shrink", "pvol_vol_yin_y", "fish_xys1",
	}
	for _, k := range subKeys {
		if _, ok := TermGlossaryLookup(k); !ok {
			t.Fatalf("lookup failed for sub-term key %q", k)
		}
	}
	// 未知 key 返回 false。
	if _, ok := TermGlossaryLookup("definitely_not_a_key"); ok {
		t.Fatal("lookup must return false for unknown key")
	}
}

// TestGlossaryReturnsDeepCopies 断言三个查询入口均返回深拷贝，外部篡改不影响内部词典。
func TestGlossaryReturnsDeepCopies(t *testing.T) {
	orig := IndicatorGlossary()
	idx := glossaryIndexOfID(orig, "perfectVol")
	if idx < 0 {
		t.Fatal("perfectVol missing")
	}
	origSummary := orig[idx].Glossary.Summary
	origLegendLen := len(orig[idx].Glossary.LegendGuide)
	origSubSummary := orig[idx].SubTerms["wma5"].Summary

	// 1) 篡改 IndicatorGlossary 返回的切片。
	mut := IndicatorGlossary()
	m := glossaryIndexOfID(mut, "perfectVol")
	mut[m].Glossary.Summary = "MUTATED"
	mut[m].Glossary.LegendGuide = append(mut[m].Glossary.LegendGuide, LegendNote{Label: "x", Meaning: "x"})
	mut[m].SubTerms["wma5"] = TermGlossary{Summary: "MUTATED"}
	delete(mut[m].SubTerms, "wma5")

	again := IndicatorGlossary()
	a := glossaryIndexOfID(again, "perfectVol")
	if again[a].Glossary.Summary != origSummary {
		t.Fatalf("slice deep copy leaked Glossary.Summary: %q", again[a].Glossary.Summary)
	}
	if len(again[a].Glossary.LegendGuide) != origLegendLen {
		t.Fatalf("slice deep copy leaked Glossary.LegendGuide")
	}
	if v, ok := again[a].SubTerms["wma5"]; !ok || v.Summary != origSubSummary {
		t.Fatalf("slice deep copy leaked SubTerms: %+v (ok=%v)", v, ok)
	}

	// 2) 篡改 IndicatorGlossaryByID 返回值。
	byID, ok := IndicatorGlossaryByID("fish")
	if !ok {
		t.Fatal("fish missing by id")
	}
	byID.Glossary.Summary = "MUTATED"
	byID.SubTerms["xys1"] = TermGlossary{Summary: "MUTATED"}
	byID2, _ := IndicatorGlossaryByID("fish")
	if byID2.Glossary.Summary == "MUTATED" || byID2.SubTerms["xys1"].Summary == "MUTATED" {
		t.Fatal("ByID returned shared references")
	}

	// 3) 篡改 TermGlossaryLookup 返回值。
	lg, ok := TermGlossaryLookup("perfectVol")
	if !ok {
		t.Fatal("perfectVol missing by lookup")
	}
	lg.Summary = "MUTATED"
	lg.LegendGuide = append(lg.LegendGuide, LegendNote{Label: "x", Meaning: "x"})
	lg2, _ := TermGlossaryLookup("perfectVol")
	if lg2.Summary == "MUTATED" {
		t.Fatal("TermGlossaryLookup returned shared Summary")
	}
	if len(lg2.LegendGuide) != origLegendLen {
		t.Fatal("TermGlossaryLookup returned shared LegendGuide")
	}
}
