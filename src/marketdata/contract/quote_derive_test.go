package contract

import (
	"math"
	"testing"
)

func TestDeriveQuoteRow(t *testing.T) {
	number := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		name                      string
		suspended                 bool
		price, open, prev, hi, lo *float64
		limit                     *float64
		want                      [5]*float64
	}{
		{"traded", false, number(10.5), number(10.25), number(10), number(11), number(9.8), number(11),
			[5]*float64{number(0.5), number(5), number(2.5), number(12), number(4.76)}},
		{"flat", false, number(10), number(10), number(10), number(10), number(10), number(10),
			[5]*float64{number(0), number(0), number(0), number(0), number(0)}},
		{"suspended", true, number(10.5), number(10), number(10), number(11), number(9.8), number(11), [5]*float64{}},
		{"missing previous close", false, number(10.5), number(10), nil, number(11), number(9.8), number(11), [5]*float64{}},
		{"zero previous close", false, number(10.5), number(10), number(0), number(11), number(9.8), number(11), [5]*float64{}},
		{"missing open", false, number(10.5), nil, number(10), number(11), number(9.8), number(11),
			[5]*float64{number(0.5), number(5), nil, number(12), number(4.76)}},
		{"zero open and reversed range", false, number(10), number(0), number(10), number(9), number(11), nil,
			[5]*float64{number(0), number(0)}},
		{"non-finite current price and open", false, number(math.Inf(1)), number(math.NaN()), number(10), nil, number(9.8), number(11),
			[5]*float64{}},
		{"missing current price", false, nil, number(10.25), number(10), number(11), number(10), number(11),
			[5]*float64{nil, nil, number(2.5), number(10)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row, ok := DeriveQuoteRow(" 600519.SH ", tc.suspended, tc.price, tc.open, tc.prev, tc.hi, tc.lo, tc.limit)
			if !ok || row.Code != "sh600519" {
				t.Fatalf("normalized code = %q, ok = %v", row.Code, ok)
			}
			got := [5]*float64{row.ChangeAmount, row.ChangePct, row.OpenPct, row.Amplitude, row.LimitUpDistPct}
			for i, want := range tc.want {
				if want == nil {
					if got[i] != nil {
						t.Errorf("field %d = %v, want nil", i, *got[i])
					}
				} else if got[i] == nil || !(math.Abs(*got[i]-*want) < 1e-9) {
					t.Errorf("field %d = %v, want %v", i, got[i], *want)
				}
			}
		})
	}
}

func TestDeriveQuoteRowCode(t *testing.T) {
	for raw, want := range map[string]string{
		"1.600519": "sh600519", "000001.SZ": "sz000001", "920007": "bj920007", "sh000001": "sh000001", "bad-code": "",
	} {
		row, ok := DeriveQuoteRow(raw, false, nil, nil, nil, nil, nil, nil)
		if row.Code != want || ok != (want != "") {
			t.Errorf("%q normalized to %q, %v, want %q", raw, row.Code, ok, want)
		}
	}
}
