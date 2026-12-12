package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// G1：指标注册表直接读 contracts/indicators.json，与 Go 侧清单逐字段对照；
// 单位词表同时对照 contracts/vectors/units.json，避免注册表引用词表外的单位。
func TestIndicatorRegistryMatchesContractFile(t *testing.T) {
	path := filepath.Join("..", "contracts", "indicators.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读指标注册表 %s：%v", path, err)
	}
	defs, err := ValidateIndicatorRegistry(raw)
	if err != nil {
		t.Fatalf("校验指标注册表：%v", err)
	}

	// 条数与三面板分布：短线情绪 5、涨跌分布 4、大盘温度 2（卡面 §二）。
	if len(defs) != 11 {
		t.Fatalf("首批指标应为 11 项，实际 %d 项", len(defs))
	}
	byPanel := map[string]int{}
	for _, d := range defs {
		byPanel[d.Panel]++
	}
	wantPanel := map[string]int{"sentiment": 5, "breadth": 4, "markettemp": 2}
	if !reflect.DeepEqual(byPanel, wantPanel) {
		t.Fatalf("面板分布应为 %v，实际 %v", wantPanel, byPanel)
	}

	goDefs := IndicatorDefinitions()
	if !reflect.DeepEqual(defs, goDefs) {
		t.Fatalf("Go 清单与 contracts/indicators.json 不一致\n文件：%#v\nGo：  %#v", defs, goDefs)
	}

	var unitsFile struct {
		Vocabulary []string `json:"vocabulary"`
	}
	unitsRaw, err := os.ReadFile(filepath.Join("..", "contracts", "vectors", "units.json"))
	if err != nil {
		t.Fatalf("读单位样例：%v", err)
	}
	if err := json.Unmarshal(unitsRaw, &unitsFile); err != nil {
		t.Fatalf("解析单位样例：%v", err)
	}
	inVocabulary := make(map[string]bool, len(unitsFile.Vocabulary))
	for _, u := range unitsFile.Vocabulary {
		inVocabulary[u] = true
	}
	for _, d := range defs {
		if !inVocabulary[d.Unit] {
			t.Fatalf("指标 %s 的单位 %q 不在 units.json 词表内", d.ID, d.Unit)
		}
	}
}

// 校验器要挡住结构错误，而不是只认这一份文件。
func TestValidateIndicatorRegistryRejectsBadDefinitions(t *testing.T) {
	base := IndicatorDef{ID: "zt_count", Panel: "sentiment", Label: "涨停数", Unit: UnitHouse, Precision: 0, CompareMode: ComparePrevClose, HigherIs: HigherIsUp, Source: "东财涨停池"}
	cases := []struct {
		name string
		def  IndicatorDef
	}{
		{"单位不在词表", func() IndicatorDef { d := base; d.Unit = "盒"; return d }()},
		{"compare_mode 非法", func() IndicatorDef { d := base; d.CompareMode = "yesterday"; return d }()},
		{"higher_is 非法", func() IndicatorDef { d := base; d.HigherIs = "good"; return d }()},
		{"precision 为负", func() IndicatorDef { d := base; d.Precision = -1; return d }()},
		{"id 非蛇形", func() IndicatorDef { d := base; d.ID = "ZT-Count"; return d }()},
		{"缺 label", func() IndicatorDef { d := base; d.Label = ""; return d }()},
		{"缺 source", func() IndicatorDef { d := base; d.Source = ""; return d }()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, err := json.Marshal(IndicatorRegistry{Indicators: []IndicatorDef{c.def}})
			if err != nil {
				t.Fatalf("构造样例：%v", err)
			}
			if _, err := ValidateIndicatorRegistry(raw); err == nil {
				t.Fatalf("应当拒绝：%s", c.name)
			}
		})
	}

	dup, err := json.Marshal(IndicatorRegistry{Indicators: []IndicatorDef{base, base}})
	if err != nil {
		t.Fatalf("构造重复样例：%v", err)
	}
	if _, err := ValidateIndicatorRegistry(dup); err == nil {
		t.Fatal("重复 id 应当被拒绝")
	}
}
