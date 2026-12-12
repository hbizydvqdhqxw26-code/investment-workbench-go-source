package contract

import (
	"encoding/json"
	"testing"
)

func TestBeijingStockClassificationExcludesBonds(t *testing.T) {
	for _, code := range []string{"bj830799", "bj870204", "bj430047", "bj920001", "bj880001"} {
		if got, kind, ok := ClassifyCode(code); !ok || got != code || kind != KindStock {
			t.Errorf("%s = %s/%s/%v, want stock", code, got, kind, ok)
		}
	}
	for _, code := range []string{"bj821001", "bj820001", "bj840001", "bj400001"} {
		if _, kind, ok := ClassifyCode(code); ok && kind == KindStock {
			t.Errorf("%s incorrectly classified as stock", code)
		}
		if BoardForCode(code) != "" {
			t.Errorf("%s incorrectly assigned an A-share board", code)
		}
	}
	if _, kind, ok := ClassifyCode("bj899050"); !ok || kind != KindIndex {
		t.Fatal("Beijing index classification changed")
	}
}

func TestCodeFormatVectors(t *testing.T) {
	rawCode := func(code string, ok bool) any {
		if !ok && code == "" {
			return nil
		}
		if !ok {
			return []any{code, ok}
		}
		return code
	}
	optional := func(code string) any { return rawCode(code, code != "") }
	formats := map[string]func(string) any{
		"NormalizeQuoteCode":  func(raw string) any { return rawCode(NormalizeQuoteCode(raw)) },
		"NormalizeQuoteInput": func(raw string) any { return NormalizeQuoteInput(raw) },
		"NormalizeBoardCode":  func(raw string) any { return rawCode(NormalizeBoardCode(raw)) },
		"ParseTHSBoardCode":   func(raw string) any { return rawCode(ParseTHSBoardCode(raw)) },
		"ClassifyCode": func(raw string) any {
			code, kind, ok := ClassifyCode(raw)
			if !ok && code == "" && kind == "" {
				return nil
			}
			if !ok {
				return []any{code, kind, ok}
			}
			return struct {
				Code string   `json:"code"`
				Kind CodeKind `json:"kind"`
			}{code, kind}
		},
		"BoardForCode":   func(raw string) any { return BoardForCode(raw) },
		"BareCode":       func(raw string) any { return optional(BareCode(raw)) },
		"SuffixCode":     func(raw string) any { return optional(SuffixCode(raw)) },
		"EastmoneySecID": func(raw string) any { return optional(EastmoneySecID(raw)) },
		"TDXMarket": func(raw string) any {
			market, ok := TDXMarket(raw)
			if !ok && market == 0 {
				return nil
			}
			if !ok {
				return []any{market, ok}
			}
			return market
		},
	}
	var sections map[string][]struct {
		Raw  *string         `json:"raw"`
		Want json.RawMessage `json:"want"`
		Note string          `json:"note"`
	}
	readVectorFile(t, "code_formats.json", &sections)
	if len(sections) != len(formats) {
		t.Fatalf("code_formats.json: got %d sections, want %d", len(sections), len(formats))
	}
	total := 0
	for name, run := range formats {
		cases := sections[name]
		total += len(cases)
		t.Run(name, func(t *testing.T) {
			if len(cases) < 36 {
				t.Fatalf("got %d cases, want at least 36", len(cases))
			}
			seen := make(map[string]bool, len(cases))
			for _, tc := range cases {
				if tc.Raw == nil || tc.Note == "" || tc.Want == nil {
					t.Fatalf("incomplete vector: %+v", tc)
				}
				raw := *tc.Raw
				if seen[raw] {
					t.Fatalf("duplicate raw %q", raw)
				}
				seen[raw] = true
				got, err := json.Marshal(run(raw))
				if err != nil {
					t.Fatal(err)
				}
				// Compare JSON encodings without making the fixture's whitespace significant.
				compactWant, err := json.Marshal(tc.Want)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != string(compactWant) {
					t.Errorf("%s(%q) = %s, want %s (%s)", name, raw, got, tc.Want, tc.Note)
				}
			}
		})
	}
	t.Logf("code_formats.json: %d sections, %d cases", len(sections), total)
}

func TestNormalizeQuoteCodeUSSuffixStartingWithUS(t *testing.T) {
	for _, tc := range []struct {
		raw, want, bare, suffix string
	}{
		{"USB.US", "gb_usb", "USB", "USB.US"},
		{"USMV.US", "gb_usmv", "USMV", "USMV.US"},
		{"usAAPL", "gb_aapl", "AAPL", "AAPL.US"},
		{"us_nvda", "gb_nvda", "NVDA", "NVDA.US"},
	} {
		got, ok := NormalizeQuoteCode(tc.raw)
		if !ok || got != tc.want {
			t.Fatalf("NormalizeQuoteCode(%q) = (%q, %v), want (%q, true)", tc.raw, got, ok, tc.want)
		}
		if bare := BareCode(tc.raw); bare != tc.bare {
			t.Fatalf("BareCode(%q) = %q, want %q", tc.raw, bare, tc.bare)
		}
		if suffix := SuffixCode(tc.raw); suffix != tc.suffix {
			t.Fatalf("SuffixCode(%q) = %q, want %q", tc.raw, suffix, tc.suffix)
		}
	}
}
