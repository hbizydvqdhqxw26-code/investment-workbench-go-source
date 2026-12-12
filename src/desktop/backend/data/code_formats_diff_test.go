package data

import (
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

const (
	codeFormatsGolden = "testdata/code_formats_legacy.golden.json"
	codeFormatsDiff   = "testdata/code_formats_diff.json"
)

var updateCodeFormatsGolden = flag.Bool("update-code-formats-golden", false,
	"rewrite the frozen legacy code-format outputs from live functions")

// Pointer fields distinguish a returned false or zero from a function that
// has no such result. A missing code encodes the empty string.
type codeFormatValue struct {
	Code   string `json:"code,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Market *byte  `json:"market,omitempty"`
	OK     *bool  `json:"ok,omitempty"`
}

func codeFormatString(run func(string) string) func(string) codeFormatValue {
	return func(raw string) codeFormatValue { return codeFormatValue{Code: run(raw)} }
}

func codeFormatBool(run func(string) bool) func(string) codeFormatValue {
	return func(raw string) codeFormatValue {
		ok := run(raw)
		return codeFormatValue{OK: &ok}
	}
}

func codeFormatChecked(run func(string) (string, bool)) func(string) codeFormatValue {
	return func(raw string) codeFormatValue {
		code, ok := run(raw)
		return codeFormatValue{Code: code, OK: &ok}
	}
}

func codeFormatClassified[K ~string](run func(string) (string, K, bool)) func(string) codeFormatValue {
	return func(raw string) codeFormatValue {
		code, kind, ok := run(raw)
		return codeFormatValue{Code: code, Kind: string(kind), OK: &ok}
	}
}

func codeFormatCorpus(t *testing.T) ([]string, map[string]string) {
	t.Helper()
	const vectorsDir = "../../../marketdata/contracts/vectors/"
	var base struct {
		Cases []struct {
			Raw  *string         `json:"raw"`
			Want json.RawMessage `json:"want"`
		} `json:"cases"`
	}
	readCodeFormatsJSON(t, vectorsDir+"code.json", &base)
	var sections map[string][]struct {
		Raw string `json:"raw"`
	}
	readCodeFormatsJSON(t, vectorsDir+"code_formats.json", &sections)

	raws := map[string]bool{"": true} // A null raw reaches the Go string API as "".
	commonWants := make(map[string]string, len(base.Cases))
	for _, tc := range base.Cases {
		if tc.Raw == nil {
			continue
		}
		var want string
		if err := json.Unmarshal(tc.Want, &want); err != nil {
			t.Fatalf("code.json want for %q: %v", *tc.Raw, err)
		}
		if _, duplicate := commonWants[*tc.Raw]; duplicate {
			t.Fatalf("duplicate code.json raw %q", *tc.Raw)
		}
		raws[*tc.Raw] = true
		commonWants[*tc.Raw] = want
	}
	for section, cases := range sections {
		if section == "BoardForCode" {
			continue
		}
		for _, tc := range cases {
			raws[tc.Raw] = true
		}
	}
	for _, raw := range []string{
		"600000.SH", "SH600000", "usAAPL", "00700.HK", "399001", "000300",
		"204001", "430047", "bj430047", "113050",
	} {
		raws[raw] = true
	}
	corpus := make([]string, 0, len(raws))
	for raw := range raws {
		corpus = append(corpus, raw)
	}
	slices.Sort(corpus)
	return corpus, commonWants
}

func readCodeFormatsJSON(t *testing.T, path string, target any) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, target); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func codeFormatBareSix(raw string) bool {
	return len(raw) == 6 && strings.Trim(raw, "0123456789") == ""
}

func codeFormatQuote(raw string) string {
	code, _ := contract.NormalizeQuoteCode(raw)
	return code
}

func codeFormatStock(raw string) (string, bool) {
	code, kind, ok := contract.ClassifyCode(raw)
	if !ok || kind != contract.KindStock {
		return "", false
	}
	return code, true
}

type codeFormatDifference struct {
	Function string           `json:"function"`
	Raw      *string          `json:"raw"`
	Old      *codeFormatValue `json:"old"`
	New      *codeFormatValue `json:"new"`
	Reason   string           `json:"reason"`
}

func TestCodeFormatLegacyFreeze(t *testing.T) {
	corpus, commonWants := codeFormatCorpus(t)
	pairs := map[string]struct {
		newFormat func(string) codeFormatValue
		bareOnly  bool
	}{
		"market.NormalizeQuoteCode":               {codeFormatChecked(contract.NormalizeQuoteCode), false},
		"market.PrefixedCode":                     {codeFormatString(codeFormatQuote), true},
		"market.IsAShareCode":                     {codeFormatBool(func(raw string) bool { _, ok := codeFormatStock(raw); return ok }), true},
		"market.NormalizeBoardCode":               {codeFormatChecked(contract.NormalizeBoardCode), false},
		"market.ParseTHSBoardCode":                {codeFormatChecked(contract.ParseTHSBoardCode), false},
		"market.EastmoneySecID":                   {codeFormatString(contract.EastmoneySecID), true},
		"kline.Classify":                          {codeFormatClassified(contract.ClassifyCode), false},
		"data.normalizeStockCode":                 {codeFormatString(contract.NormalizeQuoteInput), false},
		"data.normalizeF10Code":                   {codeFormatString(contract.SuffixCode), false},
		"data.ConvertStockCodeToTushareCode":      {codeFormatString(contract.SuffixCode), false},
		"data.ConvertTushareCodeToStockCode":      {codeFormatString(codeFormatQuote), false},
		"data.normalizeLhbCode":                   {codeFormatString(contract.BareCode), false},
		"data.sinaSymbolFromStockCode":            {codeFormatString(codeFormatQuote), false},
		"data.tencentSymbolFromStockCode":         {codeFormatString(codeFormatQuote), false},
		"data.kLineAShareStock":                   {codeFormatChecked(codeFormatStock), false},
		"data.EastMoneyKLineApi.convertStockCode": {codeFormatString(contract.EastmoneySecID), false},
		"data.tdxMarketFromStockCode": {func(raw string) codeFormatValue {
			market, ok := contract.TDXMarket(raw)
			if !ok {
				return codeFormatValue{}
			}
			return codeFormatValue{Market: &market, Code: contract.BareCode(raw)}
		}, false},
	}

	type goldenOutputs map[string]map[string]codeFormatValue
	var golden goldenOutputs
	if *updateCodeFormatsGolden && len(liveCodeFormats) == len(pairs) {
		golden = make(goldenOutputs, len(pairs))
	} else {
		readCodeFormatsJSON(t, codeFormatsGolden, &golden)
	}
	for name := range liveCodeFormats {
		if _, paired := pairs[name]; !paired {
			t.Fatalf("unexpected legacy registration %s", name)
		}
	}
	if *updateCodeFormatsGolden {
		for name, live := range liveCodeFormats {
			got := make(map[string]codeFormatValue, len(corpus))
			for _, raw := range corpus {
				got[raw] = live(raw)
			}
			golden[name] = got
		}
		content, err := json.MarshalIndent(golden, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(codeFormatsGolden, append(content, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if len(golden) != len(pairs) {
		t.Fatalf("golden covers %d functions, want %d", len(golden), len(pairs))
	}

	var differences []codeFormatDifference
	readCodeFormatsJSON(t, codeFormatsDiff, &differences)
	type key struct{ name, raw string }
	expected := make(map[key]codeFormatDifference, len(differences))
	codeJSONReasons := 0
	for _, d := range differences {
		if d.Function == "" || d.Raw == nil || d.Old == nil || d.New == nil || strings.TrimSpace(d.Reason) == "" {
			t.Fatalf("incomplete difference for %s: %+v", d.Function, d)
		}
		raw := *d.Raw
		k := key{d.Function, raw}
		if _, duplicate := expected[k]; duplicate {
			t.Fatalf("duplicate difference: %s(%q)", d.Function, raw)
		}
		expected[k] = d
		if strings.Contains(strings.ToLower(d.Reason), "code.json") {
			codeJSONReasons++
			want, found := commonWants[raw]
			if !found || !codeFormatEqual(*d.New, codeFormatValue{Code: want}) {
				t.Errorf("%s(%q): reason cites code.json, new=%s, want=%q (found=%t)",
					d.Function, raw, codeFormatJSON(d.New), want, found)
			}
		}
	}
	corpusSet := make(map[string]bool, len(corpus))
	for _, raw := range corpus {
		corpusSet[raw] = true
	}
	actual := 0
	for name, pair := range pairs {
		outputs := golden[name]
		live, registered := liveCodeFormats[name]
		inputs := corpus
		if !registered {
			t.Logf("%s: legacy function removed; skipping live-to-golden check", name)
			if len(outputs) == 0 {
				t.Fatalf("%s: golden is empty", name)
			}
			inputs = make([]string, 0, len(outputs))
			for raw := range outputs {
				if !corpusSet[raw] {
					t.Fatalf("%s(%q): golden input missing from corpus", name, raw)
				}
				inputs = append(inputs, raw)
			}
			slices.Sort(inputs)
		} else if len(outputs) != len(corpus) {
			t.Fatalf("%s: golden has %d inputs, want %d", name, len(outputs), len(corpus))
		}
		for _, raw := range inputs {
			old, found := outputs[raw]
			if !found {
				t.Fatalf("%s(%q): missing golden output", name, raw)
			}
			if registered {
				got := live(raw)
				if !codeFormatEqual(got, old) {
					t.Errorf("%s(%q): live=%s, golden=%s", name, raw, codeFormatJSON(got), codeFormatJSON(old))
				}
			}
			if pair.bareOnly && !codeFormatBareSix(raw) {
				continue
			}
			newValue := pair.newFormat(raw)
			if codeFormatEqual(old, newValue) {
				continue
			}
			actual++
			k := key{name, raw}
			d, listed := expected[k]
			if !listed {
				t.Errorf("unlisted difference: %s", codeFormatJSON(codeFormatDifference{
					Function: name, Raw: &raw, Old: &old, New: &newValue,
				}))
				continue
			}
			delete(expected, k)
			if !codeFormatEqual(*d.Old, old) || !codeFormatEqual(*d.New, newValue) {
				t.Errorf("%s(%q): listed old=%s new=%s, actual old=%s new=%s", name, raw,
					codeFormatJSON(d.Old), codeFormatJSON(d.New), codeFormatJSON(old), codeFormatJSON(newValue))
			}
		}
	}
	for k := range expected {
		t.Errorf("listed difference no longer occurs: %s(%q)", k.name, k.raw)
	}
	t.Logf("%d legacy functions × %d raw inputs; %d differences (%d code.json / %d other)",
		len(pairs), len(corpus), actual, codeJSONReasons, len(differences)-codeJSONReasons)
}

func codeFormatEqual(left, right codeFormatValue) bool {
	return left.Code == right.Code && left.Kind == right.Kind &&
		codeFormatOptionalEqual(left.Market, right.Market) && codeFormatOptionalEqual(left.OK, right.OK)
}

func codeFormatOptionalEqual[T comparable](left, right *T) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func codeFormatJSON(value any) string {
	content, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(content)
}
