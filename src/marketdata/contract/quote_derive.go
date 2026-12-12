package contract

import "math"

// QuoteDerived contains the normalized mainland code and the derived quote fields.
// Nil fields indicate unavailable values. Percentages are in percentage points.
type QuoteDerived struct {
	Code           string
	ChangeAmount   *float64
	ChangePct      *float64
	OpenPct        *float64
	Amplitude      *float64
	LimitUpDistPct *float64
}

// DeriveQuoteRow calculates quote metrics from valid prices. The boolean reports
// whether rawCode normalized as a mainland security code.
func DeriveQuoteRow(rawCode string, suspended bool, price, open, preClose, high, low, limitUp *float64) (QuoteDerived, bool) {
	code, ok := NormalizeCode(rawCode)
	row := QuoteDerived{Code: code}
	if suspended || !positiveQuotePrice(preClose) {
		return row, ok
	}
	if positiveQuotePrice(price) {
		change := *price - *preClose
		pct := change / *preClose * 100
		row.ChangeAmount, row.ChangePct = &change, &pct
	}
	if positiveQuotePrice(open) {
		v := (*open - *preClose) / *preClose * 100
		row.OpenPct = &v
	}
	if positiveQuotePrice(high) && positiveQuotePrice(low) && *high >= *low {
		v := (*high - *low) / *preClose * 100
		row.Amplitude = &v
	}
	row.LimitUpDistPct = LimitUpDistance(price, limitUp)
	return row, ok
}

// LimitUpDistance returns the percentage distance from a valid price to its limit.
func LimitUpDistance(price, limitUp *float64) *float64 {
	if !positiveQuotePrice(price) || !positiveQuotePrice(limitUp) {
		return nil
	}
	v := math.Round((*limitUp / *price - 1)*10000) / 100
	return &v
}

func positiveQuotePrice(p *float64) bool {
	return p != nil && *p > 0 && !math.IsInf(*p, 0)
}
