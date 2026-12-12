package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// G1：Go 侧实现直接读 contracts/vectors 的共用样例，逐条断言；
// 前端 TS 实现读同一批文件。样例是两端唯一的事实来源，改口径先改样例。
const vectorsDir = "../contracts/vectors"

func readVectorFile(t *testing.T, name string, v any) {
	t.Helper()
	path := filepath.Join(vectorsDir, name)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读样例 %s：%v", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("解析样例 %s：%v", path, err)
	}
}

func rawString(t *testing.T, i int, raw any) (string, bool) {
	t.Helper()
	if raw == nil {
		return "", false
	}
	s, ok := raw.(string)
	if !ok {
		t.Fatalf("样例第 %d 条 raw 不是字符串：%#v", i+1, raw)
	}
	return s, true
}

func TestNormalizeAsOfVectors(t *testing.T) {
	var f struct {
		Rule  string `json:"rule"`
		Cases []struct {
			Raw  any     `json:"raw"`
			Date string  `json:"date"`
			Ref  string  `json:"ref"`
			Want *string `json:"want"`
			Note string  `json:"note"`
		} `json:"cases"`
	}
	readVectorFile(t, "asof.json", &f)
	// 条数是下限棘轮（只防删、不防加）：样例只会补，补一条不该让测试回头改数字；少一条当场失败。
	// 27 = 24 条现役 + 月日推年份 31 天规则的三条（两条判未知、一条 30 天 9 小时仍有效）。
	// 后定稿为 29 条：31 天规则共补 5 条样例。
	if len(f.Cases) < 29 {
		t.Fatalf("asof.json 只有 %d 条样例，至少 29 条", len(f.Cases))
	}
	t.Logf("asof.json：%d 条样例", len(f.Cases))
	for i, c := range f.Cases {
		raw, _ := rawString(t, i, c.Raw)
		got, ok := NormalizeAsOf(raw, c.Date, c.Ref)
		if c.Want == nil {
			if ok {
				t.Errorf("第 %d 条 raw=%q date=%q ref=%q 应为 null，得到 %q（%s）", i+1, raw, c.Date, c.Ref, got, c.Note)
			}
			continue
		}
		if !ok || got != *c.Want {
			t.Errorf("第 %d 条 raw=%q date=%q ref=%q 应为 %q，得到 %q（%s）", i+1, raw, c.Date, c.Ref, *c.Want, got, c.Note)
		}
	}
}

func TestNormalizeCodeVectors(t *testing.T) {
	var f struct {
		Rule  string `json:"rule"`
		Cases []struct {
			Raw  any     `json:"raw"`
			Want *string `json:"want"`
			Note string  `json:"note"`
		} `json:"cases"`
	}
	readVectorFile(t, "code.json", &f)
	// 条数是下限棘轮（只防删、不防加），与 asof 同一个口径。
	if len(f.Cases) < 40 {
		t.Fatalf("code.json 只有 %d 条样例，至少 40 条", len(f.Cases))
	}
	t.Logf("code.json：%d 条样例", len(f.Cases))
	for i, c := range f.Cases {
		raw, _ := rawString(t, i, c.Raw)
		got, ok := NormalizeCode(raw)
		if c.Want == nil {
			if ok {
				t.Errorf("第 %d 条 raw=%q 应为 null，得到 %q（%s）", i+1, raw, got, c.Note)
			}
			continue
		}
		if !ok || got != *c.Want {
			t.Errorf("第 %d 条 raw=%q 应为 %q，得到 %q（%s）", i+1, raw, *c.Want, got, c.Note)
		}
	}
}

func TestNumVectors(t *testing.T) {
	var f struct {
		Rule  string `json:"rule"`
		Cases []struct {
			Raw  any      `json:"raw"`
			Want *float64 `json:"want"`
		} `json:"cases"`
	}
	readVectorFile(t, "num.json", &f)
	// 条数是下限棘轮（只防删、不防加），与 asof 同一个口径。
	if len(f.Cases) < 22 {
		t.Fatalf("num.json 只有 %d 条样例，至少 22 条", len(f.Cases))
	}
	t.Logf("num.json：%d 条样例", len(f.Cases))
	for i, c := range f.Cases {
		got, ok := Num(c.Raw)
		if c.Want == nil {
			if ok {
				t.Errorf("第 %d 条 raw=%#v 应为 null，得到 %v", i+1, c.Raw, got)
			}
			continue
		}
		if !ok || got != *c.Want {
			t.Errorf("第 %d 条 raw=%#v 应为 %v，得到 %v（ok=%v）", i+1, c.Raw, *c.Want, got, ok)
		}
	}
}

func TestUnitsVectors(t *testing.T) {
	var f struct {
		Rule       string            `json:"rule"`
		Vocabulary []string          `json:"vocabulary"`
		Base       map[string]string `json:"base"`
		Notes      []string          `json:"notes"`
	}
	readVectorFile(t, "units.json", &f)
	// 条数是下限棘轮（只防删、不防加）；词汇表本身由下面的 DeepEqual 逐项比对。
	if len(f.Vocabulary) < 9 {
		t.Fatalf("units.json 只有 %d 个单位值，至少 9 个", len(f.Vocabulary))
	}
	t.Logf("units.json：%d 个单位值、%d 个基本单位字段", len(f.Vocabulary), len(f.Base))
	if got := UnitVocabulary(); !reflect.DeepEqual(got, f.Vocabulary) {
		t.Errorf("UnitVocabulary 与样例不一致\n样例：%v\n实现：%v", f.Vocabulary, got)
	}
	base := BaseUnits()
	for field, want := range f.Base {
		got, ok := base[field]
		if !ok {
			t.Errorf("BaseUnits 缺字段 %s（样例为 %s）", field, want)
			continue
		}
		if got != want {
			t.Errorf("BaseUnits[%s] 应为 %s，得到 %s", field, want, got)
		}
	}
	for field := range base {
		if _, ok := f.Base[field]; !ok {
			t.Errorf("BaseUnits 多出样例里没有的字段 %s", field)
		}
	}
	for _, u := range f.Vocabulary {
		if !UnitKnown(u) {
			t.Errorf("UnitKnown(%q) 应为 true", u)
		}
	}
	if UnitKnown("亿元") {
		t.Error("UnitKnown(\"亿元\") 应为 false：换算单位不进词表")
	}
}

func ExampleNormalizeCode() {
	code, ok := NormalizeCode("920001")
	fmt.Println(code, ok)
	// Output: bj920001 true
}
