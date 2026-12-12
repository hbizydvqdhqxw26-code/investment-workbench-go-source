package data

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
)

func TestCustomIndicatorsStoreCRUDAndSummaryGate(t *testing.T) {
	file := filepath.Join(t.TempDir(), "custom-indicators.json")
	ConfigureCustomIndicatorsFile(file)
	t.Cleanup(func() { ConfigureCustomIndicatorsFile("") })

	list, err := ListCustomIndicators()
	if err != nil {
		t.Fatalf("ListCustomIndicators empty: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 initial custom indicators, got %d", len(list))
	}

	templates := screener.BuiltinCustomIndicatorTemplates()
	if len(templates) < 2 {
		t.Fatalf("expected at least 2 builtin templates, got %d", len(templates))
	}

	// Empty glossary.summary must be rejected.
	bad := templates[0]
	bad.Glossary.Summary = "   "
	if _, err := SaveCustomIndicator(bad); err == nil {
		t.Fatalf("expected SaveCustomIndicator to reject empty glossary.summary")
	}

	// Valid save + reload from disk.
	saved, err := SaveCustomIndicator(templates[0])
	if err != nil {
		t.Fatalf("SaveCustomIndicator valid: %v", err)
	}
	if saved.CreatedAt == "" || saved.UpdatedAt == "" {
		t.Fatalf("expected timestamps populated, got created=%q updated=%q", saved.CreatedAt, saved.UpdatedAt)
	}

	// Force cold reload from disk.
	ConfigureCustomIndicatorsFile(file)
	reloaded, err := ListCustomIndicators()
	if err != nil {
		t.Fatalf("ListCustomIndicators reload: %v", err)
	}
	if len(reloaded) != 1 || reloaded[0].ID != templates[0].ID {
		t.Fatalf("unexpected reloaded custom indicators: %+v", reloaded)
	}

	// Catalog exposes glossary + custom indicators.
	cat := GetScreenerCatalog()
	if len(cat.IndicatorGlossary) != 24 {
		t.Fatalf("expected 24 indicator glossary entries, got %d", len(cat.IndicatorGlossary))
	}
	if len(cat.CustomIndicators) != 1 || cat.CustomIndicators[0].ID != templates[0].ID {
		t.Fatalf("expected catalog to include saved custom indicator, got %+v", cat.CustomIndicators)
	}

	if err := DeleteCustomIndicator(templates[0].ID); err != nil {
		t.Fatalf("DeleteCustomIndicator: %v", err)
	}
	afterDel, err := ListCustomIndicators()
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("expected empty after delete, got len=%d err=%v", len(afterDel), err)
	}
}

func TestValidateCustomIndicatorDraftAndEvalSingleStock(t *testing.T) {
	file := filepath.Join(t.TempDir(), "custom-indicators.json")
	ConfigureCustomIndicatorsFile(file)
	t.Cleanup(func() { ConfigureCustomIndicatorsFile("") })

	templates := screener.BuiltinCustomIndicatorTemplates()
	for _, tpl := range templates {
		if _, err := SaveCustomIndicator(tpl); err != nil {
			t.Fatalf("save template %s: %v", tpl.ID, err)
		}
	}

	// Draft validation with TDX paste syntax.
	raw := "N:=5;\nMV5:MA(V,N),COLORCYAN;\nSTICKLINE(C>O AND V>MA(V,N),0,V,2,0),COLORRED;"
	draft := ValidateCustomIndicatorDraft(raw, screener.CustomIndicatorSpec{
		ID:   "my_vol_test",
		Name: "我的放量柱",
		Abbr: "MYVOL",
		Kind: "pane",
		Glossary: screener.TermGlossary{
			Summary: "放量阳线标红并叠加5日均量线",
		},
	})
	if !draft.Validation.Valid {
		t.Fatalf("expected draft valid, errors=%v parseErrors=%v", draft.Validation.Errors, draft.ParseErrors)
	}

	// Build 60 deterministic bars and evaluate saved templates in-memory (zero network).
	bars := make([]KLineData, 60)
	for i := range bars {
		base := 10.0 + float64(i)*0.15
		o := base - 0.1
		c := base + 0.2
		v := 1000.0 + float64(i)*50.0
		if i%3 == 0 {
			o = base + 0.2
			c = base - 0.15
			v = 3500.0
		}
		bars[i] = KLineData{
			Day:          fmt.Sprintf("2026-09-%02d", (i%28)+1),
			Open:         fmt.Sprintf("%.2f", o),
			High:         fmt.Sprintf("%.2f", base+0.35),
			Low:          fmt.Sprintf("%.2f", base-0.3),
			Close:        fmt.Sprintf("%.2f", c),
			Volume:       fmt.Sprintf("%.0f", v),
			Amount:       fmt.Sprintf("%.0f", v*100*c),
			TurnoverRate: "3.5",
		}
	}

	results, err := EvalCustomIndicators(context.Background(), EvalCustomIndicatorsRequest{
		Code:         "sh600519",
		Bars:         bars,
		IndicatorIDs: []string{templates[0].ID, templates[1].ID},
	})
	if err != nil {
		t.Fatalf("EvalCustomIndicators: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 evaluated results, got %d", len(results))
	}
	for _, r := range results {
		if len(r.Errors) > 0 {
			t.Fatalf("indicator %s returned errors: %v", r.ID, r.Errors)
		}
		if len(r.Series) == 0 || len(r.Series[0].Values) != len(bars) {
			t.Fatalf("indicator %s unexpected series length", r.ID)
		}
	}

	// ScreenSpec draft validation recognizing custom.<id>.<out> and new catalog fields.
	v := ValidateScreenSpecDraft(ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r1", Field: "pvol_heap_wma5", Op: ">=", Value: 2.0, Enabled: true},
			{ID: "r2", Field: "expr", Op: "eval", Value: fmt.Sprintf("custom.%s.xys1 > custom.%s.xys2", templates[1].ID, templates[1].ID), Enabled: true},
		},
	})
	if !v.Valid {
		t.Fatalf("expected screen spec with pvol_heap_wma5 + custom.xys valid, errors=%v", v.Errors)
	}
	if v.RequiredBars < 250 {
		t.Fatalf("expected RequiredBars >= 250 for pvol_heap_wma5, got %d", v.RequiredBars)
	}
}

func TestCustomIndicatorsRejectDuplicateCreateCrossProcessRMWAndTransitiveDeps(t *testing.T) {
	file := filepath.Join(t.TempDir(), "custom-indicators.json")
	ConfigureCustomIndicatorsFile(file)
	t.Cleanup(func() { ConfigureCustomIndicatorsFile("") })

	base := screener.BuiltinCustomIndicatorTemplates()[0]
	base.ID = "dup_check_ind"
	base.CreatedAt = ""
	saved, err := SaveCustomIndicator(base)
	if err != nil {
		t.Fatalf("first create failed: %v", err)
	}

	// 1. 新建（CreatedAt 为空）使用已存在的 ID 必须报错，绝不静默覆盖旧公式
	dup := base
	dup.Name = "试图覆盖"
	dup.CreatedAt = ""
	if _, err := SaveCustomIndicator(dup); err == nil {
		t.Fatalf("expected duplicate create without CreatedAt to be rejected")
	}

	// 2. 带 CreatedAt 的编辑更新必须允许并保留原 CreatedAt
	edit := saved
	edit.Name = "合法更新"
	updated, err := SaveCustomIndicator(edit)
	if err != nil {
		t.Fatalf("update with CreatedAt failed: %v", err)
	}
	if updated.CreatedAt != saved.CreatedAt || updated.Name != "合法更新" {
		t.Fatalf("unexpected updated spec: %+v", updated)
	}

	// 3. 模拟另一进程直接向同一 JSON 文件写入新指标，本进程再新建第三个指标不得覆盖另一进程的写入
	external := screener.BuiltinCustomIndicatorTemplates()[1]
	external.ID = "other_proc_ind"
	external.CreatedAt = "2026-11-25T00:00:00Z"
	external.UpdatedAt = "2026-11-25T00:00:00Z"
	rawDoc, err := json.MarshalIndent(customIndicatorsDoc{
		Version:    1,
		Indicators: []screener.CustomIndicatorSpec{updated, external},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, rawDoc, 0o600); err != nil {
		t.Fatal(err)
	}

	third := screener.CustomIndicatorSpec{
		ID:   "roe_custom_ind",
		Name: "高ROE信号",
		Abbr: "ROESIG",
		Kind: "pane",
		Outputs: []screener.CustomIndicatorOutput{
			{Key: "sig", Label: "ROE线", Expression: "roe", Type: "line", Color: "accent"},
		},
		Glossary: screener.TermGlossary{Summary: "引用财务指标 ROE 的自定义信号"},
	}
	if _, err := SaveCustomIndicator(third); err != nil {
		t.Fatalf("save third after external write failed: %v", err)
	}
	all, err := ListCustomIndicators()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 indicators preserved across process write, got %d", len(all))
	}

	// 4. 桌面 compileScreen 编译引用 custom.roe_custom_ind.sig 时，plan.fields 必须展开底层依赖 roe（触发财务懒加载）
	plan, err := compileScreen(ScreenSpec{
		Scope: ScreenScope{Kind: "all"},
		Rules: []ScreenRule{
			{ID: "r_roe", Field: "custom.roe_custom_ind.sig", Op: ">=", Value: 15, Enabled: true},
		},
	})
	if err != nil {
		t.Fatalf("compileScreen custom roe indicator: %v", err)
	}
	if !slices.Contains(plan.fields, "roe") || !slices.Contains(plan.criteriaFields, "roe") {
		t.Fatalf("compileScreen missed transitive custom dependency roe: fields=%v criteria=%v", plan.fields, plan.criteriaFields)
	}

	// 5. 编辑态改 ID 指向另一条已有指标必须拒绝覆盖（CreatedAt 不匹配）；已删除记录也必须拒绝更新
	hijack := updated
	hijack.ID = external.ID
	if _, err := SaveCustomIndicator(hijack); err == nil {
		t.Fatalf("expected editing indicator A into existing ID B to be rejected")
	}
	if err := DeleteCustomIndicator(updated.ID); err != nil {
		t.Fatalf("delete updated failed: %v", err)
	}
	if _, err := SaveCustomIndicator(updated); err == nil {
		t.Fatalf("expected updating a deleted indicator to be rejected")
	}

	// 6. 不复权 tdx-cache 无交易所除权昨收：pct 与 pvol_fake_yin 必须返回缺测而非用前收盘算出错误 -45%
	exDivBars := []KLineData{
		{Day: "2026-09-01", Open: "20", High: "20", Low: "20", Close: "20", RawOpen: "20", RawHigh: "20", RawLow: "20", RawClose: "20", Volume: "10000", Amount: "200000"},
		{Day: "2026-09-02", Open: "11.5", High: "12", Low: "10.5", Close: "11", RawOpen: "11.5", RawHigh: "12", RawLow: "10.5", RawClose: "11", PreClose: "20", Volume: "10000", Amount: "110000"},
	}
	unverifiedSpec := screener.CustomIndicatorSpec{
		ID:   "pct_and_fake_yin",
		Name: "涨跌幅与假阴",
		Abbr: "PFY",
		Kind: "pane",
		Outputs: []screener.CustomIndicatorOutput{
			{Key: "p", Label: "涨幅", Expression: "pct", Type: "line", Color: "up"},
			{Key: "fy", Label: "假阴", Expression: "pvol_fake_yin", Type: "line", Color: "warn"},
		},
		Glossary: screener.TermGlossary{Summary: "检验不复权缺交易所昨收时保留缺测"},
	}
	evalRes, err := EvalCustomIndicators(context.Background(), EvalCustomIndicatorsRequest{
		Code:   "sh600001",
		Bars:   exDivBars,
		Drafts: []screener.CustomIndicatorSpec{unverifiedSpec},
		Source: tdxDailyCacheSource,
		Adjust: "none",
	})
	if err != nil || len(evalRes) != 1 || len(evalRes[0].Series) != 2 {
		t.Fatalf("EvalCustomIndicators unverified preClose failed: res=%+v err=%v", evalRes, err)
	}
	if evalRes[0].Series[0].Values[1] != nil || evalRes[0].Series[1].Values[1] != nil {
		t.Fatalf("unadjusted tdx-cache without exchange prevClose must keep pct/pvol_fake_yin nil, got pct=%v fy=%v",
			evalRes[0].Series[0].Values[1], evalRes[0].Series[1].Values[1])
	}
}
